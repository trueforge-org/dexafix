package frontend

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// The verbose Withings details: every value and the raw group of each Withings measurement, for a
// user an administrator allowed them for and who switched them on.

// detailRow is one Withings measurement on the details page.
type detailRow struct {
	ID                 int64
	When, Kind, Method string
	Source             string
	Device             string // the device that measured it, "Body Scan"
	Values             []detailValue
	Raw                string // the group as Withings sent it, indented; empty when it was not kept
}

// detailValue is one value of a measurement: its key and the name of it for people, the number and
// its unit, and what Withings says about the value (Meta, see metaText).
type detailValue struct{ Key, Label, Value, Unit, Meta string }

// deviceView is one device on the details page.
type deviceView struct {
	Model, Type, Battery, Firmware string
	FirstSeen, LastSeen            string // dates of its first and last connection to Withings
	Listed                         string // the date of the last import that listed it
}

// metaText is what Withings says about a value, as a short line: the version of the algorithm that
// calculated it, the fm flag (the body-fat calculation), the body position and the app that relayed it.
func metaText(m models.ValueMeta) string {
	var parts []string
	if v := m.AlgoVersion(); v != "" {
		parts = append(parts, "algorithm "+v)
	}
	if m.FM != nil {
		fm := "fm " + strconv.Itoa(*m.FM)
		if name := fatMethodName(m.FatMethod()); name != "" {
			fm += " (" + name + " fat method)"
		}
		parts = append(parts, fm)
	}
	if m.Position != nil {
		parts = append(parts, "position "+strconv.Itoa(*m.Position))
	}
	if m.AppPlatform != nil && m.AppVersion != nil {
		parts = append(parts, "app "+strconv.Itoa(*m.AppPlatform)+"/"+strconv.Itoa(*m.AppVersion))
	}
	return strings.Join(parts, ", ")
}

// fatMethodName is a fat method for people; "" when nothing is known about the number.
func fatMethodName(m models.FatMethod) string {
	if m == models.FatMethodStandardPlus5 {
		return "standard +5"
	}
	return string(m) // "none", "standard" and "athlete" read as they are
}

// readingFatMethod is the fat method of a scale reading when it is not the usual one, for the list
// of readings; a weight without body composition and a standard one are not remarked on.
func readingFatMethod(m *models.ValueMeta) string {
	if m == nil {
		return ""
	}
	if f := m.FatMethod(); f == models.FatMethodAthlete || f == models.FatMethodStandardPlus5 {
		return fatMethodName(f)
	}
	return ""
}

// deviceName is the model of the device that made a measurement.
func deviceName(d *models.DeviceRef) string {
	if d == nil {
		return ""
	}
	return d.Name()
}

// guessView is one stretch of a device's life in which every algorithm kept its version.
type guessView struct {
	From, To string
	Versions string
	Readings int
	Users    int
}

// versionView is the versions of one device (or model of device), on the details page and on the
// hidden administrator's page. Versions are only ever shown per device: the same number on two
// types of device means nothing.
type versionView struct {
	Name        string
	Users       int
	Spans       []spanView
	Generations []guessView
}

type spanView struct {
	Family, Version, First, Last string
	Readings, Users              int
}

func versionViews(ds []models.DeviceVersions, loc *time.Location) []versionView {
	day := func(t time.Time) string { return t.In(loc).Format("2006-01-02") }
	out := make([]versionView, 0, len(ds))
	for _, d := range ds {
		v := versionView{Name: d.Name(), Users: d.Users}
		for _, s := range d.Spans {
			v.Spans = append(v.Spans, spanView{Family: s.Family, Version: s.Version, First: day(s.First), Last: day(s.Last), Readings: s.Readings, Users: s.Users})
		}
		for _, g := range d.Generations {
			fams := make([]string, 0, len(g.Versions))
			for f := range g.Versions {
				fams = append(fams, f)
			}
			sort.Strings(fams)
			parts := make([]string, 0, len(fams))
			for _, f := range fams {
				parts = append(parts, f+" "+g.Versions[f])
			}
			v.Generations = append(v.Generations, guessView{From: day(g.From), To: day(g.To), Versions: strings.Join(parts, ", "), Readings: g.Readings, Users: g.Users})
		}
		out = append(out, v)
	}
	return out
}

// sortedValues lists the values of a measurement by key, with the unit of each key when it has one.
// Masses and the height are shown in the units of u; the raw group below them stays as it was sent.
func sortedValues(values map[string]float64, meta map[string]models.ValueMeta, u models.User) []detailValue {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]detailValue, 0, len(keys))
	for _, k := range keys {
		value, unit := detailNumber(k, values[k], u)
		out = append(out, detailValue{Key: k, Label: models.MeasureLabel(k), Value: value, Unit: unit, Meta: metaText(meta[k])})
	}
	return out
}

// detailNumber is one value of a measurement as the user reads it: unchanged in kg and cm, else
// converted and rounded to two decimals (a weight in stone to one).
func detailNumber(key string, v float64, u models.User) (value, unit string) {
	unit = models.MeasureUnit(key)
	w := weightUnit(u)
	switch {
	case unit == kgUnit && w.Mass() == units.Pound:
		if key == weightKey && w == units.Stone {
			return w.Body(v, 1), ""
		}
		return strconv.FormatFloat(math.Round(w.FromKg(v)*100)/100, 'f', -1, 64), string(w.Mass())
	case unit == "m" && heightUnit(u) == units.FootInch:
		return units.Feet(v * 100), ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64), unit
}

func (s *Frontend) withingsVerbose(w http.ResponseWriter, r *http.Request, u models.User) {
	f, err := s.api.SetWithingsVerbose(r.Context(), u.ID, r.PostFormValue("enabled") == "1")
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, userPath(u.ID, "settings")+"?"+apiclient.FlashQuery(f.Message)+"#withings", http.StatusSeeOther)
}

func (s *Frontend) withingsDetailsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	before := r.URL.Query().Get("before")
	page, err := s.api.WithingsDetails(r.Context(), u.ID, before)
	if err != nil {
		s.fail(w, err)
		return
	}
	rows := make([]detailRow, 0, len(page.Measurements))
	for _, m := range page.Measurements {
		d := detailRow{When: m.MeasuredAt.In(u.Location()).Format("2006-01-02 15:04:05"), Kind: m.Kind, Method: measurementMethod(m.Method), Device: deviceName(m.Device)}
		d.Values = sortedValues(m.Values, m.Meta, u)
		var buf bytes.Buffer
		if json.Indent(&buf, m.Raw, "", "  ") == nil {
			d.Raw = buf.String()
		}
		rows = append(rows, d)
	}
	devices := make([]deviceView, 0, len(page.Devices))
	day := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.In(u.Location()).Format("2006-01-02")
	}
	for _, d := range page.Devices {
		devices = append(devices, deviceView{Model: models.DeviceName(d.Model, d.ModelID), Type: d.Type, Battery: d.Battery, Firmware: d.Firmware,
			FirstSeen: day(d.FirstSession), LastSeen: day(d.LastSession), Listed: day(&d.LastSeen)})
	}
	s.render(w, "withings_details.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · Withings details", Tab: "withings-details", User: &u,
		Devices: devices, Versions: versionViews(page.Versions, u.Location()), Details: rows, Timezone: u.Location().String(), Pager: &pager{Paged: before != "", Next: page.Next},
	})
}

func (s *Frontend) adminSetWithingsVerbose(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminSetWithingsVerbose(r.Context(), id, r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, res, err)
}
