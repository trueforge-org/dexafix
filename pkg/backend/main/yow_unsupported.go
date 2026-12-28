package mainbackend

import (
	"context"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

const (
	maxUnsupportedReport     = 64
	maxUnsupportedBody       = 1 << 20
	maxUnsupportedVerified   = 400
	maxUnsupportedUnverified = 100
)

// yowUnsupportedIngest receives bounded sanitized observations from the gateway's background
// observer. It trusts nothing in the payload and verifies the session itself before marking a call
// as coming from an authorised scale.
func (s *Backend) yowUnsupportedIngest(w http.ResponseWriter, r *http.Request) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in scaleapi.UnsupportedCallsReport
	if err := decodeLimited(w, r, maxUnsupportedBody, &in); err != nil || len(in.Calls) > maxUnsupportedReport {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid observation report")
		return
	}
	cfg := s.cfg().yow
	if !cfg.enabled || !cfg.observeUnsupported {
		internalJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	now := time.Now().UTC()
	calls := make([]yowstore.UnsupportedCall, 0, len(in.Calls))
	for _, item := range in.Calls {
		obs, err := scaleproto.DecodeUnsupportedRequest(item.Detail)
		if err != nil {
			continue
		}
		detail := must.Value(scaleproto.EncodeUnsupportedRequest(obs))
		row := yowstore.UnsupportedCall{
			Verified: false, Method: obs.Method, Path: obs.Path, Action: obs.Action, Status: obs.Status,
			Transport: obs.Transport, ClaimedModel: obs.Claims.Model, Detail: string(detail),
		}
		row.ClaimedFirmware = atod(obs.Claims.Firmware)
		info, ok, err := s.yow.svc.VerifySession(r.Context(), item.SessionID, item.ClientAddr)
		if err != nil {
			log.Error().Msg("could not verify an unsupported scale call session")
			continue
		}
		if ok {
			row.Verified, row.Model, row.Firmware = true, info.Model, info.Firmware
		} else if !cfg.observeUnverified {
			continue
		}
		calls = append(calls, row)
	}
	if _, err := s.yow.stores.RecordUnsupportedCalls(r.Context(), calls, now, maxUnsupportedVerified, maxUnsupportedUnverified); err != nil {
		log.Error().Msg("could not store unsupported scale calls")
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// atod keeps only a short decimal firmware claim; an unparseable claim is zero.
func atod(v string) int {
	n := 0
	if v == "" || len(v) > 9 {
		return 0
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func (s *Backend) yowAdminUnsupportedCalls(w http.ResponseWriter, r *http.Request, _ models.User) {
	rows, err := s.yow.stores.ListUnsupportedCalls(r.Context())
	if err != nil {
		log.Error().Msg("could not read unsupported scale calls")
		internalFail(w, http.StatusInternalServerError, apiclient.CodeInternal, "internal error")
		return
	}
	cfg := s.cfg().yow
	out := apiclient.YOWScaleUnsupportedCallsPage{
		Rows:         make([]apiclient.YOWScaleUnsupportedCall, 0, len(rows)),
		ObserveCalls: cfg.observeUnsupported, ObserveUnverified: cfg.observeUnverified,
	}
	for _, row := range rows {
		out.Rows = append(out.Rows, apiclient.YOWScaleUnsupportedCall{
			Verified: row.Verified, Path: row.Path, Action: row.Action, Method: row.Method, Status: row.Status,
			Transport: row.Transport, Model: row.Model, Firmware: row.Firmware,
			ClaimedModel: row.ClaimedModel, ClaimedFirmware: row.ClaimedFirmware,
			Detail: row.Detail, FirstSeen: row.FirstSeen.Unix(), LastSeen: row.LastSeen.Unix(), Count: row.Count,
		})
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) internalAdminSaveYowUnsupportedCalls(w http.ResponseWriter, r *http.Request, _ models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	var in apiclient.YOWScaleUnsupportedCallsForm
	if !internalDecode(w, r, &in) {
		return
	}
	if !in.ObserveCalls {
		in.ObserveUnverified = false
	}
	onOff := func(on bool) string {
		if on {
			return valueEnabled
		}
		return valueDisabled
	}
	for _, p := range []struct{ name, value string }{
		{settingYowUnsupportedCalls, onOff(in.ObserveCalls)},
		{settingYowUnsupportedUnverified, onOff(in.ObserveUnverified)},
	} {
		if err := s.putOrClear(r.Context(), p.name, p.value); err != nil {
			internalError(w, err)
			return
		}
	}
	if err := s.reloadSettings(r.Context()); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "yow_unsupported_calls")
	adminMsg(w, "Observation settings saved. The gateway picks them up within 30 seconds.")
}

func (s *Backend) internalAdminClearYowUnsupportedCalls(w http.ResponseWriter, r *http.Request, u models.User) {
	if s.yow == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if err := s.yow.stores.ClearUnsupportedCalls(r.Context()); err != nil {
		log.Error().Msg("could not clear unsupported scale calls")
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditSettingChanged, "yow_unsupported_calls_cleared")
	adminMsg(w, "Observed unsupported scale calls cleared.")
}

const unsupportedCallRetentionDays = 90

// purgeUnsupportedCalls removes unsupported calls older than the fixed diagnostic retention.
func (s *Backend) purgeUnsupportedCalls(ctx context.Context, now time.Time) {
	if s.yow == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := s.yow.stores.PurgeUnsupportedCalls(ctx, now.Add(-unsupportedCallRetentionDays*24*time.Hour)); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge unsupported scale calls")
	}
}
