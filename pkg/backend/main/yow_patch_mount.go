package mainbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
)

// Patching stored firmware: the backend half of the yow-patch worker and the administrator's routes.
// The backend never parses an image (pkg/yow/patch is the worker's alone). It knows from the recipes
// which bytes must come out, and stores a built image only when its size and SHA-256 are those.

const (
	auditYowFirmwarePatch    = "yow.firmware.patch"
	auditYowFirmwarePatchAsk = "yow.firmware.patch_asked"
	auditYowFirmwareVerify   = "yow.firmware.verify"

	patchRunning    = 1
	patchAttempts   = 3
	patchRetryBase  = time.Minute
	patchJobTimeout = 2 * time.Minute
	// maxAutoPatchesPerDay is how often a day a set-up may make the server build the release of one
	// model.
	maxAutoPatchesPerDay = 4
	// patchJobsRead are the latest jobs that are searched for the checks of the stored images.
	patchJobsRead = 200

	patchOne = "one"
	patchAll = "all"
)

func init() {
	auditLabels[auditYowFirmwarePatch] = "YOW firmware patched"
	auditLabels[auditYowFirmwarePatchAsk] = "YOW firmware patch asked"
	auditLabels[auditYowFirmwareVerify] = "YOW firmware check asked"
}

var embeddedRecipes = sync.OnceValue(func() recipe.Set { return must.Value(recipe.Embedded()) }) // a test holds them

// yowRecipes are the recipes; tests give recipes of synthetic images.
var yowRecipes = func() recipe.Set { return embeddedRecipes() }

func yowPatchProvider() workerProvider {
	return workerProvider{
		Name: bridgeapi.ProviderPatch, Label: "YOW firmware patching",
		Kinds: []kindSpec{{
			Kind: bridgeapi.KindPatch, Label: "YOW firmware patching",
			Defaults: kindDefaults{MaxRunning: patchRunning, MaxAttempts: patchAttempts, RetryBase: patchRetryBase, Timeout: patchJobTimeout},
			Lease:    leaseYowPatch,
			Apply:    applyYowPatch,
		}},
	}
}

// patchJob is the payload of a queued job: names and hashes only, never an image.
type patchJob struct {
	Mode   string `json:"mode"`
	Model  string `json:"model"`
	Recipe string `json:"recipe,omitempty"`
	SHA256 string `json:"sha256,omitempty"` // of the image to check
	By     int64  `json:"by,omitempty"`     // the administrator who asked
}

func patchJobOf(j models.Job) (patchJob, error) {
	var p patchJob
	err := json.Unmarshal([]byte(j.Payload), &p)
	return p, err
}

// patchImage reads a stored image for a lease.
func (s *Backend) patchImage(ctx context.Context, sha, missing string) ([]byte, error) {
	f, err := s.yow.stores.Firmware(ctx, sha)
	switch {
	case errors.Is(err, yowstore.ErrNotFound):
		return nil, permanent(errors.New(missing))
	case errors.Is(err, yowstore.ErrFirmwareHash):
		return nil, permanent(errors.New("the stored image is damaged; delete it and fetch it again"))
	case err != nil:
		return nil, err
	}
	return f.Data, nil
}

func leaseYowPatch(ctx context.Context, s *Backend, j models.Job) (any, error) {
	p, err := patchJobOf(j)
	if err != nil || s.yow == nil {
		return nil, permanent(errors.New("unreadable job"))
	}
	if !s.cfg().yow.firmwareStore {
		return nil, permanent(errors.New("the firmware store is off"))
	}
	set := yowRecipes()
	base, err := set.Recipe(p.Model)
	if err != nil {
		return nil, permanent(err)
	}
	out := bridgeapi.PatchPayload{Mode: p.Mode, Model: p.Model, Recipe: p.Recipe}
	switch p.Mode {
	case bridgeapi.PatchBuild:
		if _, err := set.Expected(p.Model, p.Recipe); err != nil {
			return nil, permanent(err)
		}
		out.Stock, err = s.patchImage(ctx, base.SourceSHA256, "the stock image is not stored")
	case bridgeapi.PatchInspect:
		out.Image, err = s.patchImage(ctx, p.SHA256, "the image is no longer stored")
	default:
		return nil, permanent(errors.New("unreadable job"))
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// applyYowPatch stores a built image that is the recipe's, or keeps the report of a check. The job
// never keeps an image.
func applyYowPatch(ctx context.Context, s *Backend, j models.Job, result json.RawMessage) (string, error) {
	var got bridgeapi.PatchResult
	p, err := patchJobOf(j)
	if err != nil || s.yow == nil || json.Unmarshal(result, &got) != nil {
		return "", errBadResult
	}
	switch p.Mode {
	case bridgeapi.PatchInspect:
		r := got.Report
		if r == nil || r.SHA256 != p.SHA256 || r.Model != p.Model ||
			!slices.Contains([]string{bridgeapi.PatchKnownRelease, bridgeapi.PatchKnownStock, bridgeapi.PatchCustom}, r.Classification) {
			return "", errBadResult
		}
		// The recipe, not the worker, says which image is YOW's release and how far it was tried.
		r.ReleaseStatus = ""
		if r.Classification == bridgeapi.PatchKnownRelease {
			base, err := yowRecipes().Recipe(p.Model)
			if err != nil || p.SHA256 != base.OutputSHA256 {
				return "", errBadResult
			}
			r.ReleaseStatus = base.Status()
		}
		out, _ := json.Marshal(r) // strings and numbers
		return string(out), nil
	case bridgeapi.PatchBuild:
		return s.storePatched(ctx, p, got.Image)
	}
	return "", errBadResult
}

func (s *Backend) storePatched(ctx context.Context, p patchJob, image []byte) (string, error) {
	if !s.cfg().yow.firmwareStore {
		return "", refusedResult("the firmware store is off; the image was not kept")
	}
	set := yowRecipes()
	want, err := set.Expected(p.Model, p.Recipe)
	if err != nil {
		return "", errBadResult
	}
	sum := sha256.Sum256(image)
	sha := hex.EncodeToString(sum[:])
	if len(image) != want.Size || sha != want.SHA256 {
		return "", errBadResult
	}
	base, err := set.Recipe(p.Model)
	if err != nil {
		return "", errBadResult
	}
	f := yowstore.Firmware{SHA256: sha, Model: want.Model, Version: int(base.Version), Kind: yowstore.FirmwarePatched,
		Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), StoredBy: p.By, Data: image}
	detail := ""
	if p.Recipe != "" {
		own, _ := set.Own(p.Model, p.Recipe) // Expected found it
		if own.Base == recipe.BaseStock {
			f.Version = int(base.StockVersion)
		}
		f.Origin, f.Verified, detail = yowstore.OriginCustom, yowstore.VerifiedNone, " recipe="+own.ID
	}
	switch err := s.yow.stores.PutFirmware(ctx, f); {
	case errors.Is(err, yowstore.ErrFirmwareFull):
		return "", refusedResult("the firmware store is full; delete an image first")
	case errors.Is(err, yowstore.ErrBadFirmware):
		return "", errBadResult
	case err != nil:
		return "", err
	}
	s.auditBackground(0, auditYowFirmwarePatch, firmwareDetail(f)+detail)
	out, _ := json.Marshal(map[string]any{"sha256": sha, "size": len(image)}) // a string and a number
	return string(out), nil
}

// patchKey keeps one job of the same thing waiting at a time.
func patchKey(p patchJob) string {
	what := p.SHA256
	if p.Mode == bridgeapi.PatchBuild {
		what = strings.TrimSpace(p.Model + " " + p.Recipe)
	}
	return bridgeapi.KindPatch + ":" + p.Mode + ":" + what
}

// ---- automatic patching (YOW's releases only) ----

// releaseWanted tells whether YOW's release of a recipe can be built and is not stored: its stock
// image is, and there is room.
func releaseWanted(all []yowstore.Firmware, r recipe.Recipe) bool {
	stock, stored, total := false, false, int64(0)
	for _, f := range all {
		stock = stock || f.SHA256 == r.SourceSHA256
		stored = stored || f.SHA256 == r.OutputSHA256
		total += f.Size
	}
	if !stock || stored {
		return false
	}
	if len(all) >= yowstore.MaxFirmwareImages || total+int64(r.OutputSize) > yowstore.MaxFirmwareTotal {
		log.Warn().Str("model", r.Model).Msg("the firmware store is full; the release was not built")
		return false
	}
	return true
}

// queueRelease queues the build of YOW's release of a model; a failure is logged and fails nothing.
func (s *Backend) queueRelease(ctx context.Context, model string) (created bool) {
	job := patchJob{Mode: bridgeapi.PatchBuild, Model: model}
	_, created, err := s.enqueueJob(ctx, enqueueSpec{Kind: bridgeapi.KindPatch, Origin: models.JobOriginSystem,
		Dedupe: patchKey(job), Payload: job, Expires: firmwareWanted})
	if err != nil {
		log.Warn().Err(err).Str("model", model).Msg("could not ask for the patched firmware")
	}
	return created
}

// patchOnArrival queues the release when a pinned stock image was just stored.
func (s *Backend) patchOnArrival(ctx context.Context, sha string) {
	for _, r := range yowRecipes().YOW {
		if r.SourceSHA256 != sha {
			continue
		}
		all, err := s.yow.stores.ListFirmware(ctx)
		if err != nil {
			log.Error().Err(err).Msg("could not read the firmware store")
			return
		}
		if releaseWanted(all, r) {
			p, _ := yowprofile.Lookup(r.Model) // a recipe is of a known model
			s.queueRelease(ctx, p.Name)
		}
	}
}

// wantPatched queues the release a set-up misses. Like wantStockFirmware it is counted in the
// database: per model at most once an hour and a few times a day.
func (s *Backend) wantPatched(ctx context.Context, a bridgebackend.Actor, model string, all []yowstore.Firmware) {
	r, err := yowRecipes().Recipe(model)
	if err != nil || !releaseWanted(all, r) {
		return
	}
	now := time.Now()
	detail := "mode=" + bridgeapi.PatchBuild + " model=" + strconv.Quote(model) + " for a set-up"
	id, ok, err := s.reserve(ctx, yowEnroller{UserID: a.UserID, IP: a.IP}, auditYowFirmwarePatchAsk, detail, store.AuditCap{
		Since: now.Add(-time.Hour), Max: 1, AnyActor: true, SameDetail: true,
		Also: []store.AuditCap{{Since: now.Add(-24 * time.Hour), Max: maxAutoPatchesPerDay, AnyActor: true, SameDetail: true}}})
	if err != nil {
		log.Error().Err(err).Msg("could not count the firmware patches")
		return
	}
	if ok && !s.queueRelease(ctx, model) {
		s.unreserve(ctx, id) // nothing new will be built
	}
}

// ---- the administrator's routes ----

func (s *Backend) yowPatchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST "+firmwarePath+"/patch", s.internalAdmin(s.yowFirmwarePatch))
	mux.HandleFunc("POST "+firmwarePath+"/{sha256}/verify", s.internalAdmin(s.yowFirmwareVerify))
}

// queuePatch queues the job an administrator asked for and audits it.
func (s *Backend) queuePatch(r *http.Request, job patchJob, action string, wait time.Duration) (models.Job, bool, error) {
	key := patchKey(job)
	queued, created, err := s.enqueueJob(r.Context(), enqueueSpec{Kind: bridgeapi.KindPatch, Origin: models.JobOriginAdmin, Interactive: true,
		Dedupe: key, Payload: job, Expires: wait})
	if err != nil {
		return queued, false, err
	}
	s.audit(r, 0, action, "what="+strconv.Quote(strings.TrimPrefix(key, bridgeapi.KindPatch+":"+job.Mode+":"))+" model="+strconv.Quote(job.Model))
	return queued, created, nil
}

func patchQueueFailed(w http.ResponseWriter, err error) {
	invalid := func(msg string) { internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg) }
	switch {
	case errors.Is(err, errNoWorker):
		invalid("No yow-patch worker is running.")
	case errors.Is(err, errKindPaused):
		invalid("Firmware patching is paused on the Workers page.")
	case errors.Is(err, errTooManyJobs):
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "Too many patch jobs are waiting; try again later.")
	default:
		internalError(w, err)
	}
}

// patchReady answers what both routes need: YOW and the store are on.
func (s *Backend) patchReady(w http.ResponseWriter) bool {
	if s.yowOff(w) {
		return false
	}
	if !s.cfg().yow.firmwareStore {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Turn the firmware store on first.")
		return false
	}
	return true
}

func (s *Backend) yowFirmwarePatch(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.YOWFirmwarePatch
	if !s.patchReady(w) || !internalDecode(w, r, &in) || !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	invalid := func(msg string) { internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg) }
	all, err := s.yow.stores.ListFirmware(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	stored := map[string]bool{}
	for _, f := range all {
		stored[f.SHA256] = true
	}
	switch in.Mode {
	case patchOne:
		s.patchOneImage(w, r, u, in, stored)
	case patchAll:
		s.patchAllImages(w, r, u, stored)
	default:
		invalid("Choose what to patch.")
	}
}

func (s *Backend) patchOneImage(w http.ResponseWriter, r *http.Request, u models.User, in apiclient.YOWFirmwarePatch, stored map[string]bool) {
	invalid := func(msg string) { internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg) }
	set := yowRecipes()
	want, err := set.Expected(in.Model, in.Recipe)
	base, baseErr := set.Recipe(in.Model)
	if err != nil || baseErr != nil {
		invalid("Choose a model and one of its recipes.")
		return
	}
	if !stored[base.SourceSHA256] {
		invalid("Fetch the stock image first.")
		return
	}
	if stored[want.SHA256] {
		internalJSON(w, http.StatusOK, apiclient.YOWFirmwareFetched{Message: "That patched image is already stored."})
		return
	}
	queued, created, err := s.queuePatch(r, patchJob{Mode: bridgeapi.PatchBuild, Model: want.Model, Recipe: want.ID, By: u.ID}, auditYowFirmwarePatchAsk, firmwareAsked)
	if err != nil {
		patchQueueFailed(w, err)
		return
	}
	out := apiclient.YOWFirmwareFetched{Message: "The patch was queued.", JobID: queued.PublicID}
	if !created {
		out.Message = "A patch of this is already waiting."
	}
	internalJSON(w, http.StatusOK, out)
}

// patchAllImages queues every missing image of every model whose stock image is stored.
func (s *Backend) patchAllImages(w http.ResponseWriter, r *http.Request, u models.User, stored map[string]bool) {
	set := yowRecipes()
	var jobs []patchJob
	anyStock := false
	for _, base := range set.YOW {
		if !stored[base.SourceSHA256] {
			continue
		}
		anyStock = true
		p, _ := yowprofile.Lookup(base.Model) // a recipe is of a known model
		if !stored[base.OutputSHA256] {
			jobs = append(jobs, patchJob{Mode: bridgeapi.PatchBuild, Model: p.Name, By: u.ID})
		}
		for _, c := range set.Custom {
			if (c.Model == p.Name || c.Model == p.YOWKey) && !stored[c.OutputSHA256] {
				jobs = append(jobs, patchJob{Mode: bridgeapi.PatchBuild, Model: p.Name, Recipe: c.ID, By: u.ID})
			}
		}
	}
	if !anyStock {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Fetch the stock image first.")
		return
	}
	out := apiclient.YOWFirmwareFetched{Message: "Every patched image is stored."}
	n := 0
	for _, job := range jobs {
		queued, created, err := s.queuePatch(r, job, auditYowFirmwarePatchAsk, firmwareWanted)
		if err != nil {
			patchQueueFailed(w, err)
			return
		}
		if out.JobID == "" {
			out.JobID = queued.PublicID
		}
		if created {
			n++
		}
	}
	switch {
	case n > 0:
		out.Message = fmt.Sprintf("%d patch jobs were queued.", n)
	case out.JobID != "":
		out.Message = "The missing images are already waiting."
	}
	internalJSON(w, http.StatusOK, out)
}

// yowFirmwareVerify queues the check of a stored image. The worker reads it, so a damaged one is
// reported by the job.
func (s *Backend) yowFirmwareVerify(w http.ResponseWriter, r *http.Request, u models.User) {
	if !s.patchReady(w) {
		return
	}
	all, err := s.yow.stores.ListFirmware(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	i := slices.IndexFunc(all, func(f yowstore.Firmware) bool { return f.SHA256 == r.PathValue("sha256") })
	if i < 0 {
		internalError(w, yowNotFound(yowstore.ErrNotFound))
		return
	}
	p, ok := yowprofile.Lookup(all[i].Model)
	if _, err := yowRecipes().Recipe(all[i].Model); !ok || err != nil {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "There is no check for this model.")
		return
	}
	queued, created, err := s.queuePatch(r, patchJob{Mode: bridgeapi.PatchInspect, Model: p.Name, SHA256: all[i].SHA256, By: u.ID}, auditYowFirmwareVerify, firmwareAsked)
	if err != nil {
		patchQueueFailed(w, err)
		return
	}
	out := apiclient.YOWFirmwareFetched{Message: "The check was queued.", JobID: queued.PublicID}
	if !created {
		out.Message = "A check of this image is already waiting."
	}
	internalJSON(w, http.StatusOK, out)
}

// ---- what the page shows ----

// firmwareChecks gives the latest check of each image that has one among the latest jobs.
func (s *Backend) firmwareChecks(ctx context.Context) (map[string]*apiclient.YOWFirmwareCheck, error) {
	jobs, err := s.store.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindPatch}, Limit: patchJobsRead})
	if err != nil {
		return nil, err
	}
	out := map[string]*apiclient.YOWFirmwareCheck{}
	for _, j := range jobs {
		sha, ok := strings.CutPrefix(j.DedupeKey, bridgeapi.KindPatch+":"+bridgeapi.PatchInspect+":")
		if !ok || out[sha] != nil {
			continue
		}
		c := &apiclient.YOWFirmwareCheck{JobID: j.PublicID, State: j.State, Error: j.Error, At: j.CreatedAt.Unix()}
		if j.FinishedAt != nil {
			c.At = j.FinishedAt.Unix()
		}
		if j.State == models.JobSucceeded {
			full, err := s.store.GetJob(ctx, j.PublicID) // a list leaves the results out
			if err != nil {
				return nil, err
			}
			var r bridgeapi.PatchReport
			if json.Unmarshal([]byte(full.Result), &r) == nil {
				c.Version, c.Bootloader, c.Classification, c.ReleaseStatus = r.Version, r.Bootloader, r.Classification, r.ReleaseStatus
			}
		}
		out[sha] = c
	}
	return out, nil
}

// ownRecipes lists DexaFix's own recipes and what of each is stored.
func ownRecipes(set recipe.Set, stored map[string]bool) []apiclient.YOWFirmwareRecipe {
	out := []apiclient.YOWFirmwareRecipe{}
	for _, c := range set.Custom {
		base, err := set.Recipe(c.Model)
		if err != nil {
			continue
		}
		p, _ := yowprofile.Lookup(c.Model) // Recipe found it
		out = append(out, apiclient.YOWFirmwareRecipe{ID: c.ID, Label: c.Label, Description: c.Description, Model: p.Name, Base: c.Base,
			StockStored: stored[base.SourceSHA256], Stored: stored[c.OutputSHA256]})
	}
	return out
}
