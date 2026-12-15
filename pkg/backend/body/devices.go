package bodybackend

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
)

// maxDevices is the most devices one import may list: a person has a handful.
const maxDevices = 100

// validDevice checks a device a source listed: it belongs to that source, has an id and its text
// fields are short. The times are the source's own and only shown.
func validDevice(d *models.Device, source string) error {
	switch {
	case d.Source != source || d.ExternalID == "":
		return errors.New("a device needs the source of the import and an id")
	case len(d.ExternalID) > maxDeviceText || len(d.Model) > maxDeviceText || len(d.Type) > maxDeviceText ||
		len(d.Battery) > maxDeviceText || len(d.Firmware) > maxDeviceText:
		return fmt.Errorf("a device id, type, model, battery and firmware are limited to %d characters", maxDeviceText)
	case len(d.Timezone) > maxTimezone:
		return fmt.Errorf("timezone is limited to %d characters", maxTimezone)
	case d.ModelID != nil && (*d.ModelID < 0 || *d.ModelID > maxMetaNumber):
		return errors.New("model_id is out of range")
	}
	for _, t := range []struct {
		name string
		ok   bool
	}{{"first_session", d.FirstSession == nil || !d.FirstSession.Before(earliestMeasurement)}, {"last_session", d.LastSession == nil || !d.LastSession.Before(earliestMeasurement)}} {
		if !t.ok {
			return fmt.Errorf("%s is not a real time", t.name)
		}
	}
	return nil
}

func (s *Service) listDevices(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	ds, err := s.store.ListDevices(r.Context(), c.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": orEmpty(ds)})
}
