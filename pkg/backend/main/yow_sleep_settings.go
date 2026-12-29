package mainbackend

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

var sleepLocale = regexp.MustCompile(`^[a-z]{2}_[A-Z]{2}$`)

func sleepIndSettings(raw string) apiclient.SleepIndSettings {
	var out apiclient.SleepIndSettings
	if raw != "" && json.Unmarshal([]byte(raw), &out) != nil {
		return apiclient.SleepIndSettings{}
	}
	if !sleepLocale.MatchString(out.Locale) {
		out.Locale = ""
	}
	return out
}

// Keep other settings (including settings introduced by other firmware features) intact.
func mergeSleepInd(raw string, in apiclient.SleepIndSettings) (string, error) {
	settings := map[string]json.RawMessage{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &settings); err != nil {
			return "", err
		}
	}
	if settings == nil {
		settings = map[string]json.RawMessage{}
	}
	for _, key := range []string{"lg", "mm", "ps", "apnea", "highfreqsync"} {
		delete(settings, key)
	}
	data, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return "", err
	}
	result, err := json.Marshal(settings)
	return string(result), err
}

func (s *Backend) sleepSaveSettings(ctx context.Context, d models.SharedDevice, in apiclient.SleepIndSettings) (string, error) {
	in.Locale = strings.TrimSpace(in.Locale)
	if in.Locale != "" && !sleepLocale.MatchString(in.Locale) {
		return "The locale must look like en_US, or be empty for the default.", nil
	}
	if s.yow == nil || s.yow.mats == nil {
		return "", store.ErrNotFound
	}
	mat, err := s.yow.mats.DeviceByID(ctx, d.ID)
	if err != nil {
		return "", s.yowSleepErr(err)
	}
	raw, err := mergeSleepInd(mat.Settings, in)
	if err != nil {
		return "", err
	}
	if err := s.yow.mats.SetSettings(ctx, d.ID, raw, time.Now().UTC()); err != nil {
		return "", s.yowSleepErr(err)
	}
	return "", nil
}

func (s *Backend) internalAdminSleepSettings(w http.ResponseWriter, r *http.Request, _ models.User) {
	dev, ok := s.adminSleepDevice(w, r)
	if !ok {
		return
	}
	var in apiclient.SleepIndSettings
	if !internalDecode(w, r, &in) {
		return
	}
	msg, err := s.sleepSaveSettings(r.Context(), dev, in)
	if err != nil {
		internalError(w, err)
		return
	}
	if msg != "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, msg)
		return
	}
	s.audit(r, 0, auditSleepDevice, sleepDeviceDetail(dev.ID)+" settings changed")
	adminMsg(w, "The Sleep mat settings were saved for its next check-in.")
}
