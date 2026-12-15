package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The Withings model page of the Admin section: how Withings turns what its scale measures into body
// composition, fitted month by month (the maths is pkg/estimate/withingsmodel.go, the fit runs in the
// body service, which holds the readings). It is about the scale's own numbers; it has nothing to do
// with DEXA scans or their calibration.
//
// It is fitted per user, on that user's own readings, never pooled: the formulas depend on settings
// the API does not show (athlete mode above all), so another user's readings would blur them. A user
// is in it only while they have the Withings details allowed (by an administrator) and switched on
// (by themselves). The latest fit is one value in the settings, which are sealed with the encryption
// key like the rest, and it can be made again from the readings at any time.

const (
	// settingWithingsModel holds the latest fit as JSON (storedWithingsModel).
	settingWithingsModel = "withings_model_fit"
	// withingsModelEvery is how old a fit may get before the maintenance loop makes a new one.
	withingsModelEvery = 24 * time.Hour
)

type storedWithingsModel struct {
	ComputedAt time.Time                   `json:"computed_at"`
	Result     bodyapi.WithingsModelResult `json:"result"`
}

func (s *Backend) loadWithingsModel(ctx context.Context) (*storedWithingsModel, error) {
	raw, err := s.store.GetSetting(ctx, settingWithingsModel)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m storedWithingsModel
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// refitWithingsModel asks the body service for the model of each user who has the Withings details
// allowed and switched on, and stores it.
func (s *Backend) refitWithingsModel(ctx context.Context) error {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return err
	}
	req := bodyapi.WithingsModelRequest{Users: []bodyapi.WithingsModelUser{}}
	for _, u := range users {
		if u.WithingsVerboseAllowed && u.WithingsVerbose {
			req.Users = append(req.Users, bodyapi.WithingsModelUser{ID: u.ID, HeightCm: u.HeightCm, BirthDate: u.BirthDate, Sex: u.Sex})
		}
	}
	res, err := s.body.c.WithingsModel(ctx, req)
	if err != nil {
		return bodyErr(err)
	}
	raw := must.Value(json.Marshal(storedWithingsModel{ComputedAt: time.Now().UTC(), Result: res})) // finite numbers only
	return s.store.PutSetting(ctx, settingWithingsModel, string(raw))
}

// refitWithingsModelIfStale is the maintenance loop's part: a missing or old fit is made again. A
// failure (the body service is down, say) is logged and tried again at the next round.
func (s *Backend) refitWithingsModelIfStale(ctx context.Context) {
	m, err := s.loadWithingsModel(ctx)
	if err == nil && m != nil && time.Since(m.ComputedAt) < withingsModelEvery {
		return
	}
	if err != nil {
		log.Warn().Err(err).Msg("the stored Withings model cannot be read, fitting it again")
	}
	if err := s.refitWithingsModel(ctx); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("fit the Withings model")
	}
}

func (s *Backend) internalAdminWithingsModelRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/admin/withings-model"
	mux.HandleFunc("GET "+p, s.internalAdmin(s.internalAdminWithingsModel))
	mux.HandleFunc("POST "+p+"/refit", s.internalAdmin(s.internalAdminRefitWithingsModel))
	// A hidden research page: not linked from the Admin page.
	mux.HandleFunc("GET "+apiclient.Prefix+"/admin/withings-versions", s.internalAdmin(s.internalAdminWithingsVersions))
}

func (s *Backend) internalAdminWithingsVersions(w http.ResponseWriter, r *http.Request, _ models.User) {
	v, err := s.body.WithingsVersions(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, apiclient.WithingsVersionsPage{Devices: orEmpty(v)})
}

func (s *Backend) internalAdminWithingsModel(w http.ResponseWriter, r *http.Request, _ models.User) {
	ctx := r.Context()
	page := apiclient.WithingsModelPage{Users: []apiclient.WithingsModelUser{}}
	m, err := s.loadWithingsModel(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	if m == nil {
		internalJSON(w, http.StatusOK, page)
		return
	}
	page.Fitted, page.ComputedAt = true, m.ComputedAt.UTC().Format("2006-01-02 15:04 UTC")
	// A user is shown only while they have the details allowed and switched on: taking either away
	// hides them at once, without a new fit.
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	names := map[int64]string{}
	for _, u := range users {
		if u.WithingsVerboseAllowed && u.WithingsVerbose {
			names[u.ID] = u.Username
		}
	}
	for _, o := range m.Result.Users {
		if name, ok := names[o.User]; ok {
			page.Users = append(page.Users, apiclient.WithingsModelUser{Username: name, Model: o.Model})
		}
	}
	sort.Slice(page.Users, func(i, j int) bool { return page.Users[i].Username < page.Users[j].Username })
	internalJSON(w, http.StatusOK, page)
}

func (s *Backend) internalAdminRefitWithingsModel(w http.ResponseWriter, r *http.Request, _ models.User) {
	if err := s.refitWithingsModel(r.Context()); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditWithingsModelRefit, "")
	adminMsg(w, "The Withings model was fitted again.")
}
