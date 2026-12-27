package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

const (
	maxBodyBytes  = 4 << 20
	maxBatchItems = 5000
)

// userSettings are the per-user estimation settings.
type userSettings struct {
	AthleteDefault bool     `json:"athlete_default"`
	MethodRanking  []string `json:"method_ranking"`
	// WeightSmoothing and DexaCalibration are nil in a PUT that leaves them out; they then stay
	// as they are.
	WeightSmoothing *bool `json:"weight_smoothing"`
	DexaCalibration *bool `json:"dexa_calibration"`
}

// userSettingsOf is the settings of a user as the API shows them.
func userSettingsOf(u models.User) userSettings {
	smoothing, calibration := !u.WeightSmoothingOff, !u.DexaCalibrationOff
	return userSettings{AthleteDefault: u.AthleteDefault, MethodRanking: u.MethodRanking,
		WeightSmoothing: &smoothing, DexaCalibration: &calibration}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil { // a value that cannot be encoded is an error, not an empty 200
		log.Error().Err(err).Msg("could not encode an answer")
		status, body = http.StatusInternalServerError, []byte(`{"error":"the answer could not be encoded"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(append(body, '\n'))
}

func apiError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	msg := "internal error"
	switch {
	case errors.Is(err, store.ErrNotFound):
		status, msg = http.StatusNotFound, "not found"
	case errors.Is(err, store.ErrExists):
		status, msg = http.StatusConflict, err.Error()
	case errors.Is(err, store.ErrInvalid):
		status, msg = http.StatusBadRequest, err.Error()
	case errors.Is(err, bodyapi.ErrUnavailable):
		log.Warn().Err(err).Msg("the body service is unavailable")
		status, msg = http.StatusServiceUnavailable, "the readings and scans are unavailable, try again shortly"
	case errors.Is(err, errBusy):
		status, msg = http.StatusServiceUnavailable, busyMessage
	default:
		log.Error().Err(err).Msg("api request failed")
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
}

// isJSON reports whether the request says its body is JSON. A form or text/plain body is what a web
// page can send to another origin without a preflight, so the API only reads what a page cannot:
// together with the cross-origin check this closes the door on a page of another site acting as the
// signed-in user.
//
// A request with no Content-Type at all is let through: a browser always names one for a form or a
// text post, so such a request is a script (older ones sent bodies that way), and the cross-origin
// check has already refused a browser of another origin.
func isJSON(r *http.Request) bool {
	h := r.Header.Get("Content-Type")
	if h == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(h)
	return err == nil && mt == "application/json"
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if !isJSON(r) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "send the body as application/json (Content-Type: application/json)"})
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		badRequest(w, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// apiUser allows a request to act only on the authenticated user's own data.
func (s *Backend) apiUser(h func(http.ResponseWriter, *http.Request, models.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			apiUnauthorized(w)
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id != u.ID {
			apiError(w, store.ErrNotFound)
			return
		}
		h(w, r, *u)
	}
}

// apiAdmin restricts an endpoint to administrators.
func (s *Backend) apiAdmin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r)
		if u == nil {
			apiUnauthorized(w)
			return
		}
		if !u.IsAdmin() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "administrator role required"})
			return
		}
		// The Admin pages ask an administrator with two-step verification for a code again, so that a
		// stolen session cookie is not enough. That proof is a cookie for /admin only and never
		// reaches this API, so here the session cookie of such an administrator is refused: use an
		// access token, which has no second step by design.
		if authMethodOf(r) == methodSession {
			has, err := s.hasTwoFactor(r.Context(), u.ID)
			if err != nil {
				apiError(w, err)
				return
			}
			if has {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "an administrator with two-step verification uses an access token here"})
				return
			}
		}
		h(w, r)
	}
}

func apiUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="DexaFix"`)
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
}

// apiUserJSON is a user as the public API shows it: the user, and "name" with the username as well,
// which is what v0.0.1 called it.
type apiUserJSON struct {
	models.User
	Name string `json:"name"`
}

func apiUserOf(u models.User) apiUserJSON { return apiUserJSON{User: u, Name: u.Username} }

func (s *Backend) apiRoutes(mux routeMux) {
	mux.HandleFunc("GET /api/v1/users", s.apiAdmin(func(w http.ResponseWriter, r *http.Request) {
		us, err := s.store.ListUsers(r.Context())
		if err != nil {
			apiError(w, err)
			return
		}
		out := make([]apiUserJSON, len(us))
		for i, u := range us {
			out[i] = apiUserOf(u)
		}
		writeJSON(w, http.StatusOK, out)
	}))
	mux.HandleFunc("POST /api/v1/users", s.apiAdmin(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Username string `json:"username"`
			Name     string `json:"name"` // what v0.0.1 called the username: still accepted
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Username == "" {
			in.Username = in.Name
		}
		email, ok := parseEmail(in.Email)
		if !ok {
			badRequest(w, "a valid email is required")
			return
		}
		var (
			u   models.User
			err error
		)
		if in.Password == "" { // such a user signs in after an admin sets a password
			if u, err = s.createUser(r.Context(), in.Username); err == nil {
				if err = s.store.UpdateUserProfile(r.Context(), u.ID, u.Username, "", "", email, nil); err != nil {
					_ = s.store.DeleteUser(r.Context(), u.ID) // do not leave an account behind without its address
				}
				u.Email = email
			}
		} else {
			if msg := validatePassword(in.Password, in.Password); msg != "" {
				badRequest(w, msg)
				return
			}
			var hash string
			if hash, err = s.hashInSlot(r.Context(), in.Password); err == nil { // the password was just checked to fit bcrypt's limit
				u, err = s.createUserWithIdentity(r.Context(), in.Username, email, models.Identity{Provider: models.ProviderLocal, Secret: hash})
			}
		}
		if err != nil {
			apiError(w, err)
			return
		}
		s.audit(r, u.ID, auditUserAdded, "api")
		writeJSON(w, http.StatusCreated, apiUserOf(u))
	}))

	mux.HandleFunc("GET /api/v1/users/{id}/dexa-scans", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		f, ok := listFilter(w, r)
		if !ok {
			return
		}
		scans, next, err := s.body.Scans(r.Context(), u, pageOf(f))
		if err != nil {
			apiError(w, err)
			return
		}
		setNextCursor(w, next)
		writeJSON(w, http.StatusOK, orEmpty(scans))
	}))
	mux.HandleFunc("POST /api/v1/users/{id}/dexa-scans", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		var scan models.DexaScan
		if !decode(w, r, &scan) {
			return
		}
		if scan.MeasuredAt.IsZero() && scan.TakenAt != nil {
			scan.MeasuredAt = *scan.TakenAt // the time says the day
		}
		if scan.MeasuredAt.IsZero() {
			badRequest(w, "measured_at is required (RFC 3339)")
			return
		}
		if err := validDexaScan(&scan); err != nil {
			badRequest(w, err.Error())
			return
		}
		// A scan is a calendar date: take the date the client's timestamp has in the user's zone.
		scan.MeasuredAt = calendarDate(scan.MeasuredAt, u.Location())
		if err := checkScanTime(&scan, u.Location()); err != nil {
			badRequest(w, err.Error())
			return
		}
		scan.ID, scan.UserID = 0, u.ID
		if err := s.body.CreateScan(r.Context(), u, &scan); err != nil {
			apiError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, scan)
	}))

	mux.HandleFunc("GET /api/v1/users/{id}/scale-readings", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		f, ok := listFilter(w, r)
		if !ok {
			return
		}
		rs, next, err := s.body.Readings(r.Context(), u, pageOf(f))
		if err != nil {
			apiError(w, err)
			return
		}
		setNextCursor(w, next)
		writeJSON(w, http.StatusOK, orEmpty(rs))
	}))
	// Every measure group an integration returned (blood pressure, temperature, pulse wave velocity,
	// ...), with the raw group. ?kind= selects scale, blood_pressure, temperature or other.
	mux.HandleFunc("GET /api/v1/users/{id}/measurements", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		f, ok := listFilter(w, r)
		if !ok {
			return
		}
		kind := r.URL.Query().Get("kind")
		switch kind {
		case "", models.KindScale, models.KindBloodPressure, models.KindTemperature, models.KindOther:
		default:
			badRequest(w, "kind must be scale, blood_pressure, temperature or other")
			return
		}
		p := pageOf(f)
		p.Kind = kind
		ms, next, err := s.body.Measurements(r.Context(), u, p)
		if err != nil {
			apiError(w, err)
			return
		}
		setNextCursor(w, next)
		writeJSON(w, http.StatusOK, orEmpty(ms))
	}))
	// POST takes a batch. Readings with an external_id are upserted on (source, external_id),
	// which makes repeated imports (e.g. from Withings) idempotent.
	mux.HandleFunc("POST /api/v1/users/{id}/scale-readings", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		// athlete_mode is optional: when omitted the user's default applies.
		var in []struct {
			models.ScaleReading
			AthleteMode *bool `json:"athlete_mode"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in) > maxBatchItems {
			badRequest(w, "batch too large")
			return
		}
		// The phone app writes what a person types and what Apple Health holds, never in the name
		// of an import.
		if limitedToken(r) {
			for i := range in {
				if src := in[i].Source; src != "" && src != models.SourceManual && src != models.SourceAppleHealth {
					appScopeForbidden(w)
					return
				}
			}
		}
		batch := make([]models.ScaleReading, len(in))
		for i := range in {
			batch[i] = in[i].ScaleReading
			err := validReadingOrigin(&batch[i])
			if err == nil && batch[i].Source != "" {
				if cerr := s.refuseConnectedProviderName(r.Context(), u.ID, batch[i].Source); errors.Is(cerr, errSourceClash) {
					err = cerr
				} else if cerr != nil { // our own trouble, not the caller's mistake
					apiError(w, cerr)
					return
				}
			}
			if err == nil {
				err = validScaleReading(&batch[i])
			}
			if err != nil {
				badRequest(w, fmt.Sprintf("item %d: %s", i, err))
				return
			}
			batch[i].AthleteMode, batch[i].AthleteSet = u.AthleteDefault, in[i].AthleteMode != nil
			if in[i].AthleteMode != nil {
				batch[i].AthleteMode = *in[i].AthleteMode
			}
		}
		n, err := s.body.UpsertReadings(r.Context(), u, batch)
		if err != nil {
			apiError(w, err)
			return
		}
		if n > 0 {
			s.pushStrengthLevelAfterScale(r.Context(), u)
		}
		writeJSON(w, http.StatusOK, map[string]int{"upserted": n})
	}))

	mux.HandleFunc("GET /api/v1/users/{id}/settings", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		writeJSON(w, http.StatusOK, userSettingsOf(u))
	}))
	// PUT replaces the settings; a ranking may list only some methods, the rest follow in default order.
	// The two switches are the exception: one that is left out keeps its value.
	mux.HandleFunc("PUT /api/v1/users/{id}/settings", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		var in userSettings
		if !decode(w, r, &in) {
			return
		}
		for _, k := range in.MethodRanking {
			if !models.ValidMethod(k) {
				badRequest(w, "unknown method: "+k)
				return
			}
		}
		in.MethodRanking = models.NormalizeRanking(in.MethodRanking)
		u.AthleteDefault, u.MethodRanking = in.AthleteDefault, in.MethodRanking
		if in.WeightSmoothing != nil {
			u.WeightSmoothingOff = !*in.WeightSmoothing
		}
		if in.DexaCalibration != nil {
			u.DexaCalibrationOff = !*in.DexaCalibration
		}
		if err := s.store.UpdateUserSettings(r.Context(), u.ID, store.UserSettings{
			AthleteDefault: u.AthleteDefault, MethodRanking: u.MethodRanking,
			WeightSmoothingOff: u.WeightSmoothingOff, DexaCalibrationOff: u.DexaCalibrationOff,
		}); err != nil {
			apiError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, userSettingsOf(u))
	}))

	mux.HandleFunc("GET /api/v1/users/{id}/estimates", s.apiUser(func(w http.ResponseWriter, r *http.Request, u models.User) {
		// The response only changes with the user's data and the day, so a client that kept an
		// earlier copy can ask whether it is still good without the server computing anything.
		// The body service decides, and names the copy.
		reply, err := s.body.Estimates(r.Context(), u, r.Header.Get("If-None-Match"))
		if err != nil {
			apiError(w, err)
			return
		}
		w.Header().Set("ETag", reply.ETag)
		w.Header().Set("Cache-Control", "private, no-cache")
		if reply.NotModified {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		res := reply.Result
		res.Days, res.Calibrations = orEmpty(res.Days), orEmpty(res.Calibrations)
		writeJSON(w, http.StatusOK, res)
	}))
}

const (
	defaultListLimit = 1000
	maxListLimit     = 10000
)

// listFilter reads the paging and window parameters of a list endpoint: limit (default 1000, at
// most 10000), before (the cursor from the previous page's X-Next-Cursor header), and since and
// until (RFC 3339 or YYYY-MM-DD, both inclusive; a plain date as until covers that whole day).
func listFilter(w http.ResponseWriter, r *http.Request) (store.ListFilter, bool) {
	q := r.URL.Query()
	f := store.ListFilter{Limit: defaultListLimit}
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxListLimit {
			badRequest(w, "limit must be between 1 and "+strconv.Itoa(maxListLimit))
			return f, false
		}
		f.Limit = n
	}
	if raw := q.Get("before"); raw != "" {
		c, err := store.ParseCursor(raw)
		if err != nil {
			badRequest(w, "before is not a cursor from an earlier response")
			return f, false
		}
		f.After = &c
	}
	for _, p := range []struct {
		name string
		dst  *time.Time
		end  bool
	}{{"since", &f.Since, false}, {"until", &f.Until, true}} {
		raw := q.Get(p.name)
		if raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			d, derr := time.Parse(dateLayout, raw)
			if derr != nil {
				badRequest(w, p.name+" must be an RFC 3339 time or a YYYY-MM-DD date")
				return f, false
			}
			t = d
			if p.end {
				t = d.AddDate(0, 0, 1).Add(-time.Nanosecond)
			}
		}
		*p.dst = t
	}
	return f, true
}

// setNextCursor tells the client how to fetch the next, older page. It is absent on the last page.
func setNextCursor(w http.ResponseWriter, next string) {
	if next != "" {
		w.Header().Set("X-Next-Cursor", next)
	}
}

// pageOf turns the window of a list request into what the body service takes.
func pageOf(f store.ListFilter) bodyapi.Page {
	p := bodyapi.Page{Limit: f.Limit, Since: f.Since, Until: f.Until}
	if f.After != nil {
		p.Before = f.After.String()
	}
	return p
}

var errSourceClash = errors.New("source clash")

// refuseConnectedProviderName refuses a source that is the name of a provider the user has connected:
// the next import from that provider would replace what was posted under its name (or the other way
// round). A provider that is not connected is no clash, so scripts that used the name keep working.
func (s *Backend) refuseConnectedProviderName(ctx context.Context, userID int64, source string) error {
	if source == models.SourceYOW { // always: the YOW scale's readings own that name, connected or not
		return fmt.Errorf("%w: source %q is reserved for readings a YOW scale sends, use another one for your own readings", errSourceClash, source)
	}
	if _, ok := s.providerNamed(source); !ok {
		return nil
	}
	if _, err := s.store.GetIntegration(ctx, userID, source); err == nil {
		return fmt.Errorf("%w: source %q is a provider you have connected: its imports own that name, use another one for your own readings", errSourceClash, source)
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}
