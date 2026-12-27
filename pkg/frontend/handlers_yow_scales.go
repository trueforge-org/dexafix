package frontend

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/units"
)

// Admin -> Scales: the scales that run YOW firmware, enrolled by pasting a record, with the people
// on each. The frontend parses the forms and renders; the backend (yow_admin.go) validates and
// changes. The scale's secret is sent once, in the pasted record, and is never shown again.

// maxScaleRecord is the biggest pasted record, the same as the backend takes (4 KB).
const maxScaleRecord = 4 << 10

type yowScalesView struct {
	Available  bool // false when this server has no YOW support
	Scales     []apiclient.YOWScale
	Households []apiclient.AdminHousehold // where an unbound scale can go
	Bridges    []bridgeRow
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
	mux.HandleFunc("POST /admin/scales/enroll", s.admin(s.adminScaleEnroll))
	mux.HandleFunc("POST /admin/scales/{id}", s.admin(s.adminScaleSave))
	mux.HandleFunc("POST /admin/scales/{id}/delete", s.admin(s.adminScaleDelete))
	mux.HandleFunc("POST /admin/scales/{id}/slots", s.admin(s.adminScaleSlots))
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
		if err := s.scaleExtras(r, u, v); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.render(w, "yow_scales.html", http.StatusOK, pageData{Title: "Scales · DexaFix", Tab: "admin", Section: "scales", User: &u, Msg: flashParam(r), YOWScales: v})
}

// scaleExtras adds the households a scale can go in and the paired bridges.
func (s *Frontend) scaleExtras(r *http.Request, u models.User, v *yowScalesView) error {
	households, err := s.api.AdminHouseholds(r.Context())
	if err != nil {
		return err
	}
	v.Households = households.Households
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

func (s *Frontend) adminScaleBind(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	household, _ := strconv.ParseInt(r.PostFormValue("household"), 10, 64) // 0 is none, which is not found
	res, err := s.api.AdminYOWBind(r.Context(), id, household)
	s.adminSaid(w, r, "/admin/scales", res.Message, err)
}

func (s *Frontend) adminScaleBridgeRevoke(w http.ResponseWriter, r *http.Request, _ models.User) {
	err := s.api.AdminRevokeYOWBridge(r.Context(), r.PathValue("helper"))
	s.adminSaid(w, r, "/admin/scales", "The pairing was ended.", err)
}

// scalesDone shows a message on the scales page.
func (s *Frontend) scalesDone(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	http.Redirect(w, r, "/admin/scales?"+apiclient.FlashQuery(msg), http.StatusSeeOther)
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
		s.scalesDone(w, r, "Paste the whole enrolment record: it is a text in JSON, at most 4 KB.", nil)
		return
	}
	res, err := s.api.AdminYOWEnroll(r.Context(), apiclient.YOWEnrollForm{
		Device: json.RawMessage(record), Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Current: r.PostFormValue("current"),
	})
	s.scalesDone(w, r, res.Message, err)
}

func (s *Frontend) adminScaleSave(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWSaveScale(r.Context(), id, apiclient.YOWScaleForm{
		Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Enabled: r.PostFormValue("enabled") == "1",
	})
	s.scalesDone(w, r, res.Message, err)
}

func (s *Frontend) adminScaleDelete(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWDeleteScale(r.Context(), id, apiclient.YOWDeleteForm{Current: r.PostFormValue("current")})
	s.scalesDone(w, r, res.Message, err)
}

func (s *Frontend) adminScaleCapture(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := scaleID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminYOWCapture(r.Context(), id)
	s.scalesDone(w, r, res.Message, err)
}

// maxSlotRows bounds what the page reads: a scale has room for 8, the backend refuses more.
const maxSlotRows = 16

// parseSlots reads the rows of the slot editor: parallel lists of user, slot number, short name,
// screens and body type. A row without a user is an empty row of the form and is skipped.
func parseSlots(r *http.Request) ([]apiclient.YOWSlot, string) {
	users, ids, shorts, screens, weights := r.PostForm["slot_user"], r.PostForm["slot_id"], r.PostForm["slot_short"], r.PostForm["slot_screens"], r.PostForm["slot_weight"]
	bodies := r.PostForm["slot_body_type"] // only on a scale that uses body types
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
		out = append(out, apiclient.YOWSlot{YOWUserID: n, Username: at(users, i), ShortName: at(shorts, i), Screens: at(screens, i), BodyType: at(bodies, i), ReferenceKg: kg})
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
		s.scalesDone(w, r, msg, nil)
		return
	}
	res, err := s.api.AdminYOWSaveSlots(r.Context(), id, slots)
	s.scalesDone(w, r, res.Message, err)
}
