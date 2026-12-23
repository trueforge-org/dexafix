package scalebackend

import (
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	yowbackup "github.com/trueforge-org/dexafix/pkg/yow/backup"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Imported is one group of a YourOwnWeigh backup, mapped like a group a scale uploads.
type Imported struct {
	Reading     *models.ScaleReading // nil for a group without a weight
	Measurement models.Measurement
}

// ImportGroup maps a group of a backup as measure does a group of an upload. scale is nil when the
// backup does not name it. ok is false for a group that is not imported: the clock of the scale was
// wrong, or nothing in it can be stored.
//
// The external id is that of an upload with the device number 0, which no device has. It does not
// depend on the backup's own ids, so importing the same readings again changes nothing.
func ImportGroup(r yowbackup.Reading, scale *yowbackup.Scale, now time.Time) (Imported, bool) {
	if !r.Trusted() || r.MeasTime < scaleproto.TrustedFrom || r.MeasTime > now.Unix()+86400 {
		return Imported{}, false
	}
	g := scaleproto.Group{MeasTime: r.MeasTime, Algo: r.Algo, Raw: r.Group}
	for _, m := range r.Measures {
		x := scaleproto.Measure{Type: int(m.Type), Value: m.Value, Unit: int(m.Unit)}
		if m.Position != nil {
			p := int(*m.Position)
			x.Position = &p
		}
		g.Measures = append(g.Measures, x)
	}
	sc := &sessionCtx{}
	known := false
	if scale != nil {
		var mac string
		if mac, known = yowprofile.CanonicalMAC(scale.MAC); known {
			sc.scale, sc.model = yowstore.Scale{MAC: mac}, devicemodel.Model{Profile: yowprofile.Profile{Name: scale.Model}}
		}
	}
	out, ok, err := convert(sc, g)
	if err != nil || !ok { // the parser bounds the values, so convert has no error to give
		return Imported{}, false
	}
	if !known {
		if out.meas.Device = nil; out.reading != nil {
			out.reading.Device = nil
		}
	}
	return Imported{Reading: out.reading, Measurement: out.meas}, true
}
