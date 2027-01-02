package frontend

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// Admin -> Scales and mats: the scales that run YOW firmware, enrolled by pasting a record, with the people
// on each. The frontend parses the forms and renders; the backend (yow_admin.go) validates and
// changes. The scale's secret is sent once, in the pasted record, and is never shown again.

// maxScaleRecord is the biggest pasted record, the same as the backend takes (4 KB).
const maxScaleRecord = 4 << 10

const adminScalesPath = "/admin/scales"

type yowScalesView struct {
	Available bool // false when this server has no YOW support
	Scales    []apiclient.YOWScale
	Bridges   []bridgeRow
	Mats      *sleepDevicesView // the Sleep mats of the list page
	// One is the scale of /admin/scales/{id}; Households is where it can go while it is in none.
	One        *apiclient.YOWScale
	Households []apiclient.AdminHousehold
}

// bridgeRow is a live pairing of somebody's setup bridge.
type bridgeRow struct {
	apiclient.AdminYOWBridge
	LastSeen, Paired, Expires string
}

func (s *Frontend) yowScaleRoutes(mux *http.ServeMux) {
	s.yowBridgeRoutes(mux)
	mux.HandleFunc("GET /admin/scales/setup", s.admin(s.adminScaleSetup))
	mux.HandleFunc("GET /admin/scales", s.admin(s.adminScalesHome))
	mux.HandleFunc("GET /admin/scales/{id}", s.admin(s.adminScalePage))
	mux.HandleFunc("POST /admin/scales/enroll", s.admin(s.adminScaleEnroll))
	mux.HandleFunc("POST /admin/scales/{id}", s.admin(s.adminScaleSave))
	mux.HandleFunc("POST /admin/scales/{id}/delete", s.admin(s.adminScaleDelete))
	mux.HandleFunc("POST /admin/scales/{id}/slots", s.admin(s.adminScaleSlots))
	mux.HandleFunc("POST /admin/scales/{id}/setup", s.admin(s.adminScaleSetupSettings))
	mux.HandleFunc("POST /admin/scales/{id}/capture", s.admin(s.adminScaleCapture))
	mux.HandleFunc("POST /admin/scales/{id}/household", s.admin(s.adminScaleBind))
	mux.HandleFunc("POST /admin/scales/bridges/{helper}/revoke", s.admin(s.adminScaleBridgeRevoke))
}

func (s *Frontend) adminScalesHome(w http.ResponseWriter, r *http.Request, u models.User) {
	v := &yowScalesView{Available: true}
	scales, err := s.api.AdminYOWScales(r.Context())
	switch {
	case apiclient.IsCode(err, apiclient.CodeNotFound):
		v.Available = false
	case err != nil:
		s.fail(w, err)
		return
	}
	v.Scales = scales
	if v.Available {
		if err := s.scaleBridges(r, u, v); err != nil {
			s.fail(w, err)
			return
		}
	}
	mats, err := s.adminMats(r, u)
	if err != nil {
		s.fail(w, err)
		return
	}
	v.Mats = mats
	s.renderScales(w, r, u, v)
}

func (s *Frontend) renderScales(w http.ResponseWriter, r *http.Request, u models.User, v *yowScalesView) {
	s.render(w, "yow_scales.html", http.StatusOK, pageData{Title: "Scales and mats · DexaFix", Tab: "admin", Section: "scales", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), YOWScales: v})
}

// adminScalePage is one scale. A Sleep mat is a device of a household too, and the household's page
// lists both alike, so the number of a mat leads on to the mat's page.
func (s *Frontend) adminScalePage(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	scales, err := s.api.AdminYOWScales(r.Context())
	if err != nil && !apiclient.IsCode(err, apiclient.CodeNotFound) {
		s.fail(w, err)
		return
	}
	i := slices.IndexFunc(scales, func(x apiclient.YOWScale) bool { return x.ID == id })
	if i < 0 {
		mats, err := s.adminMats(r, u)
		switch {
		case err != nil:
			s.fail(w, err)
		case slices.ContainsFunc(mats.Devices, func(d sleepDeviceRow) bool { return d.DeviceID == id }):
			http.Redirect(w, r, adminMatPath(id), http.StatusSeeOther)
		default:
			http.NotFound(w, r)
		}
		return
	}
	v := &yowScalesView{Available: true, One: &scales[i]}
	if v.One.HouseholdID == 0 {
		households, err := s.api.AdminHouseholds(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		v.Households = households.Households
	}
	s.renderScales(w, r, u, v)
}

// scaleBridges adds the paired bridges.
func (s *Frontend) scaleBridges(r *http.Request, u models.User, v *yowScalesView) error {
	bridges, err := s.api.AdminYOWBridges(r.Context())
	if err != nil {
		return err
	}
	at := func(unix int64) string {
		if unix == 0 {
			return ""
		}
		return whenIn(time.Unix(unix, 0), u)
	}
	for _, b := range bridges.Bridges {
		v.Bridges = append(v.Bridges, bridgeRow{AdminYOWBridge: b, LastSeen: at(b.LastPing), Paired: at(b.CreatedAt), Expires: at(b.ExpiresAt)})
	}
	return nil
}

// adminScalePath is the page of one scale.
func adminScalePath(id int64) string { return adminScalesPath + "/" + strconv.FormatInt(id, 10) }

func (s *Frontend) adminScaleBind(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	household, _ := strconv.ParseInt(r.PostFormValue("household"), 10, 64) // 0 is none, which is not found
	res, err := s.api.AdminYOWBind(r.Context(), id, household)
	s.adminSaid(w, r, adminScalePath(id), res.Message, err)
}

func (s *Frontend) adminScaleBridgeRevoke(w http.ResponseWriter, r *http.Request, _ models.User) {
	err := s.api.AdminRevokeYOWBridge(r.Context(), r.PathValue("helper"))
	s.adminSaid(w, r, adminScalesPath, "The pairing was ended.", err)
}

// scalesDone shows a message on the page at to: the list, or the page of a scale.
func (s *Frontend) scalesDone(w http.ResponseWriter, r *http.Request, to, msg string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	http.Redirect(w, r, to+"?"+apiclient.FlashQuery(msg), http.StatusSeeOther)
}

func scaleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

func (s *Frontend) adminScaleEnroll(w http.ResponseWriter, r *http.Request, _ models.User) {
	record := strings.TrimSpace(r.PostFormValue("record"))
	if len(record) > maxScaleRecord || !json.Valid([]byte(record)) {
		s.scalesDone(w, r, adminScalesPath, "Paste the whole enrolment record: it is a text in JSON, at most 4 KB.", nil)
		return
	}
	res, err := s.api.AdminYOWEnroll(r.Context(), apiclient.YOWEnrollForm{
		Device: json.RawMessage(record), Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"),
	})
	s.scalesDone(w, r, adminScalesPath, res.Message, err)
}

func (s *Frontend) adminScaleSave(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWSaveScale(r.Context(), id, apiclient.YOWScaleForm{
		Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Enabled: r.PostFormValue("enabled") == "1",
	})
	s.scalesDone(w, r, adminScalePath(id), res.Message, err)
}

func (s *Frontend) adminScaleDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWDeleteScale(r.Context(), id)
	s.scalesDone(w, r, adminScalesPath, res.Message, err)
}

func (s *Frontend) adminScaleCapture(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWCapture(r.Context(), id)
	s.scalesDone(w, r, adminScalePath(id), res.Message, err)
}

// maxSlotRows bounds what the page reads: a scale has room for 8, the backend refuses more.
const maxSlotRows = 16

// parseSlots reads the rows of the slot editor: parallel lists of user, slot number, short name,
// screens and body type. A row without a user is an empty row of the form and is skipped.
func parseSlots(r *http.Request) ([]apiclient.YOWSlot, string) {
	users, ids, shorts, screens, weights := r.PostForm["slot_user"], r.PostForm["slot_id"], r.PostForm["slot_short"], r.PostForm["slot_screens"], r.PostForm["slot_weight"]
	bodies := r.PostForm["slot_body_type"] // only on a scale that uses body types
	pacemakers := r.PostForm["slot_pacemaker"]
	var pounds []string
	if parseUnits(r) == units.Stone {
		weights, pounds = r.PostForm["slot_weight_st"], r.PostForm["slot_weight_lb"]
	}
	at := func(l []string, i int) string {
		if i < len(l) {
			return strings.TrimSpace(l[i])
		}
		return ""
	}
	var out []apiclient.YOWSlot
	for i := 0; i < len(users) && i < maxSlotRows; i++ {
		if at(users, i) == "" {
			continue
		}
		n := 0
		if v := at(ids, i); v != "" {
			var err error
			if n, err = strconv.Atoi(v); err != nil {
				return nil, "A slot number is a whole number."
			}
		}
		kg, msg := referenceKg(parseUnits(r), at(weights, i), at(pounds, i))
		if msg != "" {
			return nil, msg
		}
		out = append(out, apiclient.YOWSlot{YOWUserID: n, Username: at(users, i), ShortName: at(shorts, i), Screens: at(screens, i), BodyType: at(bodies, i), Pacemaker: at(pacemakers, i) == "1", ReferenceKg: kg})
	}
	return out, ""
}

// referenceKg reads the reference weight of a slot, typed in w, as kg: 0 when it is empty, and a
// message for one that is not a weight a scale can have.
func referenceKg(w units.Weight, value, pounds string) (float64, string) {
	const lo, hi = 2.0, 500.0
	var v *float64
	var err error
	if w == units.Stone {
		v, err = stoneWeight(value, pounds, "Weight")
	} else if v, err = typedNumber(value, "Weight"); v != nil {
		kg := w.ToKg(*v)
		v = &kg
	}
	if err == nil {
		if v == nil {
			return 0, ""
		}
		if *v >= lo && *v <= hi {
			return *v, ""
		}
	}
	if w.Mass() == units.Kilogram {
		return 0, "A reference weight is between 2 and 500 kg."
	}
	// Rounded inwards, so that the limits as written are accepted.
	say := func(kg float64) string { return strings.TrimSpace(w.Body(kg, 1) + " " + w.BodyUnit()) }
	low, high := w.ToKg(math.Ceil(w.FromKg(lo)*10)/10), w.ToKg(math.Floor(w.FromKg(hi)*10)/10)
	return 0, "A reference weight is between " + say(low) + " and " + say(high) + "."
}

func (s *Frontend) adminScaleSlots(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	_ = r.ParseForm()
	slots, msg := parseSlots(r)
	if msg != "" {
		s.scalesDone(w, r, adminScalePath(id), msg, nil)
		return
	}
	res, err := s.api.AdminYOWSaveSlots(r.Context(), id, slots)
	s.scalesDone(w, r, adminScalePath(id), res.Message, err)
}
