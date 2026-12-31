package frontend

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// User -> Scales: the shared scales a person is on, the weigh-ins nobody owns, the
// readings somebody else gave them and the notices. The backend decides who may see and change what.

type devicesView struct {
	Devices    []apiclient.MyDevice
	Mats       []householdMatRow
	Unassigned []weighInRow
	Received   []receivedRow
	Notices    []noticeRow
	Unread     bool
}

// weighInRow is a weigh-in that nobody owns; the weight is empty for who may not see it.
type weighInRow struct {
	ID                       int64
	Label, When, Weight, Fat string
}

type receivedRow struct {
	ReadingID, DeviceID     int64
	Label, By, When, Weight string
}

type noticeRow struct {
	ID         int64
	Text, When string
	Read       bool
	Household  bool // it is about a household: the Households page is where to look
	Invite     bool // it is an invitation, which waits for an answer there
}

// inviteNotice is the kind of the notice of an invitation.
const inviteNotice = "household.invite"

func (s *Frontend) deviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/scales", s.user(s.devicesPage))
	mux.HandleFunc("GET /u/{id}/devices/add", s.user(s.deviceAddPage))
	mux.HandleFunc("POST /u/{id}/scale-notices/read", s.user(s.deviceNoticesRead))
	mux.HandleFunc("POST /u/{id}/scale-weighins/{item}", s.user(s.deviceWeighInAnswer))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/readings/{item}/reject", s.user(s.deviceSendBack))
	s.deviceOwnerRoutes(mux)
}

// pathNumber is a numeric id of the path; anything else is not a page.
func pathNumber(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// whenIn is a date and time in the person's zone.
func whenIn(t time.Time, u models.User) string {
	return t.In(u.Location()).Format("2006-01-02 15:04")
}

// optionalNumber is a value with one decimal, or nothing.
func optionalNumber(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', 1, 64)
}

// devicesDone goes back to the page to, with the message of the backend. A refusal the person can do
// something about (a wrong password, a limit) is a message on the page too.
func (s *Frontend) devicesDone(w http.ResponseWriter, r *http.Request, to string, res apiclient.DeviceResult, err error) {
	msg := res.Message
	if err != nil {
		var apiErr *apiclient.Error
		if !errors.As(err, &apiErr) || (apiErr.Code != apiclient.CodeInvalid && apiErr.Code != apiclient.CodeThrottled) {
			s.fail(w, err)
			return
		}
		msg = apiErr.Message
	}
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	if msg != "" {
		sep := "?"
		if strings.Contains(to, "?") {
			sep = "&"
		}
		to += sep + apiclient.FlashQuery(msg)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Frontend) devicesPage(w http.ResponseWriter, r *http.Request, u models.User) {
	p, err := s.api.Devices(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &devicesView{Devices: p.Devices}
	for _, x := range p.Mats {
		v.Mats = append(v.Mats, matRow(x, u))
	}
	for _, x := range p.Unassigned {
		v.Unassigned = append(v.Unassigned, weighInRow{ID: x.ID, Label: x.Label, When: whenIn(x.MeasuredAt, u), Weight: weighInWeight(x.WeightKg, u), Fat: optionalNumber(x.FatRatioPct)})
	}
	for _, x := range p.Received {
		v.Received = append(v.Received, receivedRow{ReadingID: x.ReadingID, DeviceID: x.DeviceID, Label: x.Label, By: x.By, When: whenIn(x.MeasuredAt, u), Weight: weighInWeight(x.WeightKg, u)})
	}
	for _, n := range p.Notices {
		v.Notices = append(v.Notices, noticeRow{ID: n.ID, Text: n.Text, When: whenIn(n.At, u), Read: n.Read,
			Household: n.HouseholdID != 0, Invite: n.Kind == inviteNotice})
		v.Unread = v.Unread || !n.Read
	}
	s.render(w, "devices.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · My devices", Tab: "scales", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), MyScales: v,
	})
}

func (s *Frontend) deviceNoticesRead(w http.ResponseWriter, r *http.Request, u models.User) {
	var ids []int64
	if raw := r.PostFormValue("notice"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		ids = []int64{id}
	}
	res, err := s.api.DeviceNoticesMarkRead(r.Context(), u.ID, ids)
	s.devicesDone(w, r, userPath(u.ID, "scales"), res, err)
}

func (s *Frontend) deviceWeighInAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	item, ok := pathNumber(w, r, "item")
	if !ok {
		return
	}
	res, err := s.api.DeviceWeighInAnswer(r.Context(), u.ID, item, r.PostFormValue("action"))
	s.devicesDone(w, r, userPath(u.ID, "scales"), res, err)
}

func (s *Frontend) deviceSendBack(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	item, ok := pathNumber(w, r, "item")
	if !ok {
		return
	}
	res, err := s.api.DeviceSendBack(r.Context(), u.ID, scale, item)
	s.devicesDone(w, r, userPath(u.ID, "scales"), res, err)
}
