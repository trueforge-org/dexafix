package mainbackend

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The worker endpoints, /internal/v1/worker. Workers are processes without a database that talk to
// outside services for the backend (see pkg/workers). They are authenticated with a worker secret
// that opens nothing else; the web frontend's service secret does not open these, and the worker
// secret does not open the pages' endpoints. What a worker may do is narrow: lease a job, renew
// the lease, hand over renewed credentials, and report how the attempt ended. Every call about a
// job carries its lease token, so a worker that lost its job cannot change anything.
//
// The backend never trusts what a worker says: results are validated by the kind's Apply, the
// error text is clipped, and nothing a worker sends picks the user, the kind or the credentials.

const (
	workerMaxBody         = 64 << 20 // an import result can hold years of readings and the raw groups they come from
	workerMaxProgress     = 16 << 10
	workerMaxCredential   = 64 << 10
	workerMaxErrorText    = 500
	workerMaxStoredResult = 1 << 20 // what a job keeps of its result

	workerMaxInFlight = 64
	workerMaxQueue    = 128
	workerRate        = 100
	workerBurst       = 200
	maxLeasePolls     = 64 // worker requests held open waiting for a job
	leaseRate         = 50 // lease requests per second for one worker secret
	leaseBurst        = 100
)

// WorkerSecrets is a group of secrets that open the worker endpoints for the named providers only.
// A worker that holds one of them can register for, lease and report on the kinds of those
// providers and no others, so a compromised worker of one provider never sees the credentials of
// another.
type WorkerSecrets struct {
	Providers []string
	Secrets   []string
}

type workerSecret struct {
	hash      [32]byte
	providers map[string]bool
}

// workerProvidersKey carries the providers the worker secret of a request opens.
type workerProvidersKey struct{}

// SetWorkerSecrets sets the secrets the worker endpoints accept, each group for its providers. In a
// group the first secret is the one workers send; the others are accepted so that a secret can be
// rotated without downtime. Without any, the worker endpoints refuse every call. A group without a
// provider or secret, an unknown provider, and a secret that is in two groups are refused: a secret
// must never open more than its worker needs.
func (s *Backend) SetWorkerSecrets(groups ...WorkerSecrets) error {
	var accepted []workerSecret
	seen := map[[32]byte]bool{}
	for _, g := range groups {
		providers := map[string]bool{}
		for _, name := range g.Providers {
			if _, ok := s.providerNamed(name); !ok {
				return fmt.Errorf("worker secret for unknown provider %q", name)
			}
			providers[name] = true
		}
		if len(providers) == 0 {
			return errors.New("a worker secret needs the providers it opens")
		}
		n := 0
		for _, sec := range g.Secrets {
			if sec = strings.TrimSpace(sec); sec == "" {
				continue
			}
			h := sha256.Sum256([]byte(sec))
			if seen[h] {
				return errors.New("a worker secret may belong to one group of providers only")
			}
			seen[h] = true
			accepted = append(accepted, workerSecret{hash: h, providers: providers})
			n++
		}
		if n == 0 {
			return errors.New("a worker secret group holds no secret")
		}
	}
	s.workerSecrets = accepted
	return nil
}

// matchSecret compares a presented secret with all accepted ones, in constant time.
func matchSecret(accepted [][32]byte, presented string) bool {
	if presented == "" {
		return false
	}
	sum := sha256.Sum256([]byte(presented))
	ok := 0
	for _, h := range accepted { // all of them, so timing does not say which one matched
		ok |= subtle.ConstantTimeCompare(sum[:], h[:])
	}
	return ok == 1
}

// matchWorkerSecret compares a presented secret with all accepted ones, in constant time, and
// returns the providers the matching one opens.
func matchWorkerSecret(accepted []workerSecret, presented string) (map[string]bool, bool) {
	if presented == "" {
		return nil, false
	}
	sum := sha256.Sum256([]byte(presented))
	var found map[string]bool
	ok := 0
	for _, a := range accepted { // all of them, so timing does not say which one matched
		m := subtle.ConstantTimeCompare(sum[:], a.hash[:])
		if m == 1 {
			found = a.providers
		}
		ok |= m
	}
	return found, ok == 1
}

func (s *Backend) workerAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providers, ok := matchWorkerSecret(s.workerSecrets, r.Header.Get(workerapi.HeaderWorker))
		if !ok || !roleAllowed(r, mtls.RoleWorker) { // only a worker's certificate opens the workers' door
			internalFail(w, http.StatusUnauthorized, apiclient.CodeUnauthorized, "worker authentication required")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), workerProvidersKey{}, providers)))
	})
}

// workerHandler serves the worker endpoints.
func (s *Backend) workerHandler() http.Handler {
	p := workerapi.Prefix
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+p+"/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("POST "+p+"/register", s.workerRegister)
	mux.HandleFunc("GET "+p+"/config", s.workerConfig)
	mux.HandleFunc("POST "+p+"/lease", s.workerLease)
	mux.HandleFunc("POST "+p+"/jobs/{id}/heartbeat", s.workerHeartbeat)
	mux.HandleFunc("POST "+p+"/jobs/{id}/credentials", s.workerCredentials)
	mux.HandleFunc("POST "+p+"/jobs/{id}/complete", s.workerComplete)
	mux.HandleFunc("POST "+p+"/jobs/{id}/release", s.workerRelease)
	mux.HandleFunc("POST "+p+"/diagnostics", s.internalWorkerDiagnostics)
	mux.HandleFunc(p+"/", func(w http.ResponseWriter, r *http.Request) {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
	})
	var h http.Handler = mux
	if s.workerBudget != nil {
		h = s.workerBudget.Middleware(h)
	}
	if s.leaseBudget != nil {
		h = s.leaseBudget.Middleware(h)
	}
	return s.workerAuth(h)
}

// newLeaseBudget limits how often one worker secret may ask for a job. A lease waits for work for up
// to 20 seconds, so a worker that behaves asks about once per wait; one that asks without waiting,
// over and over, is slowed down instead of making the database answer every time.
func newLeaseBudget() *edge.Limiter {
	return &edge.Limiter{
		Rate: leaseRate, Burst: leaseBurst,
		Key:  func(r *http.Request) string { return hashToken(r.Header.Get(workerapi.HeaderWorker)) },
		Skip: func(r *http.Request) bool { return !strings.HasSuffix(r.URL.Path, "/lease") },
	}
}

func newWorkerBudget() *edge.Limiter {
	return &edge.Limiter{
		MaxInFlight: workerMaxInFlight, MaxQueue: workerMaxQueue, MaxWait: budgetMaxWait,
		Rate: workerRate, Burst: workerBurst,
		// A request that waits for a job would hold a slot for up to 20 seconds; leases have their own cap.
		Skip: func(r *http.Request) bool {
			return strings.HasSuffix(r.URL.Path, "/lease") || strings.HasSuffix(r.URL.Path, "/healthz")
		},
	}
}

func workerDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, workerMaxBody)).Decode(v); err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid request: "+err.Error())
		return false
	}
	return true
}

// encodeJSON turns a payload into the text kept with a job; nil is empty.
func encodeJSON(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	if raw, ok := v.(json.RawMessage); ok {
		return string(raw), nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func newLeaseToken() (token, hash string) {
	token = randomHex(32)
	return token, hashToken(token)
}

// ---- configuration ----

func (s *Backend) workerConfigNow() workerapi.Config {
	live := s.cfg()
	cfg := workerapi.Config{Generation: live.generation, LeaseSeconds: int(workerLease.Get() / time.Second), Kinds: map[string]workerapi.KindConfig{}}
	for kind, ks := range live.workers.Kinds {
		cfg.Kinds[kind] = workerapi.KindConfig{Enabled: ks.Enabled, Options: ks.optionStrings()}
	}
	return cfg
}

func (s *Backend) workerConfig(w http.ResponseWriter, r *http.Request) {
	internalJSON(w, http.StatusOK, s.workerConfigNow())
}

// workerRowID is the id a worker's row is kept under: the id it chose, behind the providers its
// secret opens. A worker of one provider can therefore never overwrite the row of another's.
func workerRowID(ctx context.Context, id string) string {
	allowed, _ := ctx.Value(workerProvidersKey{}).(map[string]bool)
	names := make([]string, 0, len(allowed))
	for n := range allowed {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, "+") + ":" + id
}

// knownKinds keeps the kinds that exist and belong to a provider the request's worker secret
// opens, once each. A worker therefore cannot name kinds of another provider, and the list is never
// longer than the number of kinds there are.
func (s *Backend) knownKinds(ctx context.Context, kinds []string) []string {
	allowed, _ := ctx.Value(workerProvidersKey{}).(map[string]bool)
	seen := map[string]bool{}
	var out []string
	for _, k := range kinds {
		if _, ok := s.kinds[k]; !ok || seen[k] || !allowed[s.kindProvider(k)] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func (s *Backend) workerRegister(w http.ResponseWriter, r *http.Request) {
	var in workerapi.RegisterRequest
	if !workerDecode(w, r, &in) {
		return
	}
	if in.ID == "" || len(in.ID) > 64 || len(in.Version) > 64 {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid worker id")
		return
	}
	if err := s.store.TouchWorker(r.Context(), workerRowID(r.Context(), in.ID), s.knownKinds(r.Context(), in.Kinds), in.Version, time.Now()); err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, s.workerConfigNow())
}

// ---- leasing ----

func (s *Backend) workerLease(w http.ResponseWriter, r *http.Request) {
	var in workerapi.LeaseRequest
	if !workerDecode(w, r, &in) {
		return
	}
	kinds := s.knownKinds(r.Context(), in.Kinds)
	if len(kinds) == 0 || in.Worker == "" || len(in.Worker) > 64 {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "name the worker and the kinds of job it runs")
		return
	}
	select {
	case s.leasePolls <- struct{}{}:
		defer func() { <-s.leasePolls }()
	default:
		internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, "too many workers are waiting for jobs")
		return
	}
	wait := min(max(in.WaitSeconds, 0), workerapi.MaxWaitSeconds)
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	ctx := r.Context()

	for {
		live := s.cfg().workers
		req := models.LeaseRequest{Kinds: kinds, Owner: in.Worker, LeaseFor: workerLease.Get(), MaxRunning: map[string]int{}}
		for _, k := range kinds {
			if !live.Kinds[k].Enabled {
				req.Paused = append(req.Paused, k)
			}
			if n := live.Kinds[k].MaxRunning; n > 0 {
				req.MaxRunning[k] = n
			}
		}
		token, hash := newLeaseToken()
		req.TokenHash = hash
		if err := s.store.TouchWorker(ctx, workerRowID(ctx, in.Worker), kinds, "", time.Now()); err != nil && ctx.Err() == nil {
			log.Warn().Err(err).Msg("record the worker")
		}
		s.maintainQueue(ctx)
		job, ok, err := s.store.LeaseJob(ctx, req, time.Now())
		if err != nil {
			if ctx.Err() == nil {
				internalError(w, err)
			}
			return
		}
		if ok {
			s.answerLease(ctx, w, job, token, hash, in.Worker)
			return
		}
		if !time.Now().Before(deadline) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(leasePollEvery.Get(), time.Until(deadline))):
		}
	}
}

// answerLease builds the payload of a leased job and sends it. When that is impossible the job is
// ended or given back here, so it never sits leased to a worker that does not know about it.
func (s *Backend) answerLease(ctx context.Context, w http.ResponseWriter, job models.Job, token, hash, worker string) {
	spec := s.kinds[job.Kind]
	payload, err := spec.Lease(ctx, s, job)
	if err == nil {
		var text string
		if text, err = encodeJSON(payload); err == nil {
			if text == "" {
				text = "{}"
			}
			// The payload may hold the user's credentials: leave a trace of who got them.
			s.auditBackground(job.UserID, auditWorkerLease, job.Kind+" worker="+clip(worker, 64))
			internalJSON(w, http.StatusOK, workerapi.Lease{
				Job: workerapi.Job{ID: job.PublicID, Kind: job.Kind, UserID: job.UserID, Attempt: job.Attempts,
					MaxAttempts: job.MaxAttempts, Payload: json.RawMessage(text)},
				Token: token, TimeoutSeconds: int(job.Timeout / time.Second), LeaseSeconds: int(workerLease.Get() / time.Second),
			})
			return
		}
	}
	rctx := context.WithoutCancel(ctx)
	var p permanentError
	if errors.As(err, &p) {
		done, cerr := s.store.CompleteJob(rctx, job.PublicID, hash, models.Completion{Outcome: models.OutcomeFail, Error: clip(p.Error(), workerMaxErrorText)}, time.Now())
		if cerr == nil {
			s.afterJob(rctx, done)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	log.Error().Err(err).Str("job", job.PublicID).Str("kind", job.Kind).Msg("could not prepare the job for a worker")
	// The attempt counts and the job waits its back-off, like any other temporary failure: a job
	// that cannot be prepared must not be leased again at once, ahead of the scheduled work, forever.
	retry := models.Completion{Outcome: models.OutcomeRetry, Error: "could not prepare the job", RetryAt: time.Now().Add(s.kindBackoff(job))}
	if done, rerr := s.store.CompleteJob(rctx, job.PublicID, hash, retry, time.Now()); rerr != nil {
		log.Error().Err(rerr).Msg("could not give the job back")
	} else {
		s.afterJob(rctx, done)
	}
	internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, "could not prepare the job")
}

// ---- calls about a job ----

// leaseOf returns the hash of the token a call carries.
func leaseOf(r *http.Request) string {
	t := r.Header.Get(workerapi.HeaderLease)
	if t == "" {
		return ""
	}
	return hashToken(t)
}

func leaseLost(w http.ResponseWriter) {
	internalFail(w, http.StatusConflict, apiclient.CodeExists, "the job is no longer leased to this worker")
}

func (s *Backend) workerHeartbeat(w http.ResponseWriter, r *http.Request) {
	var in workerapi.Heartbeat
	if !workerDecode(w, r, &in) {
		return
	}
	var progress *string
	if len(in.Progress) > 0 {
		if len(in.Progress) > workerMaxProgress || !json.Valid(in.Progress) {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid progress")
			return
		}
		p := string(in.Progress)
		progress = &p
	}
	cancel, err := s.store.HeartbeatJob(r.Context(), r.PathValue("id"), leaseOf(r), workerLease.Get(), progress, time.Now())
	switch {
	case errors.Is(err, store.ErrLeaseLost), errors.Is(err, store.ErrNotFound):
		leaseLost(w)
	case err != nil:
		internalError(w, err)
	default:
		internalJSON(w, http.StatusOK, workerapi.HeartbeatAnswer{Cancel: cancel})
	}
}

func (s *Backend) workerCredentials(w http.ResponseWriter, r *http.Request) {
	var in workerapi.Credentials
	if !workerDecode(w, r, &in) {
		return
	}
	if len(in.Data) == 0 || len(in.Data) > workerMaxCredential || !json.Valid(in.Data) {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid credentials")
		return
	}
	job, err := s.store.RunningJob(r.Context(), r.PathValue("id"), leaseOf(r))
	if errors.Is(err, store.ErrLeaseLost) {
		leaseLost(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if job.CancelRequested { // a connection the user removed must not come back with a late result
		leaseLost(w)
		return
	}
	spec := s.kinds[job.Kind]
	if spec == nil || spec.Credentials == nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "this kind of job does not take credentials")
		return
	}
	if err := spec.Credentials(r.Context(), s, job, in.Data); err != nil {
		if errors.Is(err, errBadResult) {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid credentials")
			return
		}
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Backend) workerComplete(w http.ResponseWriter, r *http.Request) {
	var in workerapi.Completion
	if !workerDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	id, hash := r.PathValue("id"), leaseOf(r)
	job, err := s.store.RunningJob(ctx, id, hash)
	if errors.Is(err, store.ErrLeaseLost) {
		leaseLost(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	// Two reports of one attempt at the same moment must not both be applied: the second is turned away
	// as a lost lease. (The store ends the attempt once; this guard keeps Apply from running twice.)
	if _, busy := s.completing.LoadOrStore(id, struct{}{}); busy {
		leaseLost(w)
		return
	}
	defer s.completing.Delete(id)
	spec := s.kinds[job.Kind]
	comp := models.Completion{Outcome: in.Outcome, Error: clip(in.Error, workerMaxErrorText)}
	if job.CancelRequested && in.Outcome == models.OutcomeOK {
		// Canceled while it ran: the result is not applied (a removed login or connection would come
		// back with it). The job ends as canceled.
		comp = models.Completion{Outcome: models.OutcomeRetry, Error: "canceled", RetryAt: time.Now()}
		in.Outcome = models.OutcomeRetry
	}
	switch in.Outcome {
	case models.OutcomeOK:
		stored, err := spec.Apply(ctx, s, job, in.Result)
		var refused refusedResult
		switch {
		case errors.As(err, &refused):
			comp = models.Completion{Outcome: models.OutcomeFail, Error: refused.Error()}
		case errors.Is(err, errStaleKeys):
			comp = models.Completion{Outcome: models.OutcomeFail, Error: errStaleKeys.Error()}
		case errors.Is(err, errBadResult):
			log.Warn().Err(err).Str("job", job.PublicID).Str("kind", job.Kind).Msg("a worker's result was refused")
			comp = models.Completion{Outcome: models.OutcomeFail, Error: "the worker's result could not be used"}
		case err != nil:
			// Our own trouble (the database): the worker reports again, and the job is not lost.
			log.Error().Err(err).Str("job", job.PublicID).Str("kind", job.Kind).Msg("could not apply a worker's result")
			internalFail(w, http.StatusServiceUnavailable, apiclient.CodeUnavailable, "could not store the result")
			return
		case len(stored) > workerMaxStoredResult:
			// What a kind keeps of a result is a summary; one this large is not, and is stored in the
			// database for as long as the job history is kept.
			log.Warn().Str("job", job.PublicID).Str("kind", job.Kind).Int("bytes", len(stored)).Msg("a worker's result is too large to keep")
			comp = models.Completion{Outcome: models.OutcomeFail, Error: "the result was too large to keep"}
		default:
			comp.Result = stored
		}
	case models.OutcomeRetry:
		delay := s.kindBackoff(job)
		if hint := time.Duration(max(in.RetryAfterSeconds, 0)) * time.Second; hint > delay {
			delay = min(hint, maxRetryDelay)
		}
		comp.RetryAt = time.Now().Add(delay)
		if comp.Error == "" {
			comp.Error = "a temporary problem"
		}
	case models.OutcomeFail:
		if comp.Error == "" {
			comp.Error = "failed"
		}
	default:
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown outcome")
		return
	}
	done, err := s.store.CompleteJob(ctx, id, hash, comp, time.Now())
	if errors.Is(err, store.ErrLeaseLost) {
		leaseLost(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	s.afterJob(context.WithoutCancel(ctx), done)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Backend) workerRelease(w http.ResponseWriter, r *http.Request) {
	// The release counts as an attempt and waits the kind's back-off (see Store.ReleaseJob).
	job, err := s.store.RunningJob(r.Context(), r.PathValue("id"), leaseOf(r))
	if err == nil {
		err = s.store.ReleaseJob(r.Context(), job.PublicID, leaseOf(r), time.Now(), time.Now().Add(s.kindBackoff(job)))
	}
	switch {
	case errors.Is(err, store.ErrLeaseLost), errors.Is(err, store.ErrNotFound):
		leaseLost(w)
	case err != nil:
		internalError(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
