package frontend

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// User -> Households: the households a person is in, the invitations that wait for an answer, and for
// an owner the members and scales of a household. The backend decides who may see and change what.

type householdsView struct {
	Households []apiclient.MyHousehold
	Invites    []householdInviteRow
	CanCreate  bool
}

type householdInviteRow struct {
	ID                  int64
	Name, InvitedBy, At string
}

type householdView struct {
	ID      int64
	Name    string
	Owner   bool
	Self    int64 // the person looking, who leaves with the Leave button and is not removed
	Members []apiclient.HouseholdPerson
	Scales  []householdScaleRow
	Mats    []householdMatRow

	// The unassigned weigh-ins of the scales, for owners.
	Waiting      []householdWeighInRow
	Unread       []string // scales whose weigh-ins could not be read
	WaitingPager pager
}

// The pages a change of a household can come back to. A form or the code page names one of them;
// the address is always built here, never taken from the request.
const (
	backOverview = ""
	backPeople   = "people"
	backDevices  = "devices"
	backSettings = "settings"
	backScale    = "scale" // the page of one scale
	backSleep    = "sleep" // the page of one Sleep mat
	backSetup    = "setup"
	backImport   = "import"
)

const householdNotOwner = "Only an owner of this household can do that."

type householdWeighInRow struct {
	ID, DeviceID                  int64
	Scale, When, Weight, Fat, Why string
}

// whyUnassigned says why a weigh-in has no owner.
func whyUnassigned(reason string) string {
	switch reason {
	case "unsure_user":
		return "The scale could not tell who it was"
	case "untrusted_time":
		return "The scale's clock was wrong"
	case "day_taken":
		return "That day already has a reading from another source"
	case "rejected":
		return "Sent back as not theirs"
	}
	return "Unknown"
}

type householdScaleRow struct {
	apiclient.HouseholdScale
	LastSeen string
}

type householdMatRow struct {
	apiclient.HouseholdMat
	LastSeen string
}

const householdAsksCode = "Changing a household or one of its scales asks for your two-step code."

func (s *Frontend) householdRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households", s.user(s.householdsPage))
	mux.HandleFunc("POST /u/{id}/households", s.user(s.householdCreate))
	mux.HandleFunc("GET /u/{id}/households/{hid}", s.user(s.householdOverviewPage))
	mux.HandleFunc("GET /u/{id}/households/{hid}/people", s.user(s.householdPeoplePage))
	mux.HandleFunc("GET /u/{id}/households/{hid}/devices", s.user(s.householdDevicesPage))
	mux.HandleFunc("GET /u/{id}/households/{hid}/settings", s.user(s.householdSettingsPage))
	mux.HandleFunc("GET /u/{id}/households/{hid}/sleep/{device}", s.user(s.householdSleepPage))
	mux.HandleFunc("POST /u/{id}/households/{hid}", s.user(s.householdAction(backSettings, s.householdRename)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/delete", s.user(s.householdAction(backSettings, s.householdDelete)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/members", s.user(s.householdAction(backPeople, s.householdMembers)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/answer", s.user(s.householdAction(backOverview, s.householdAnswer)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/leave", s.user(s.householdAction(backOverview, s.householdLeave)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/devices/{device}", s.user(s.householdAction(backScale, s.householdScaleSave)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/devices/{device}/delete", s.user(s.householdAction(backScale, s.householdScaleDelete)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/devices/{device}/capture", s.user(s.householdAction(backScale, s.householdCapture)))
	mux.HandleFunc("POST /u/{id}/households/{hid}/devices/{device}/assign/{item}", s.user(s.householdAction(backOverview, s.householdAssign)))
	s.importRoutes(mux)
	mux.HandleFunc("POST /u/{id}/households/{hid}/devices/{device}/unassigned/{item}/delete", s.user(s.householdAction(backOverview, s.householdDiscard)))
	mux.HandleFunc("GET /u/{id}/households/{hid}/verify", s.user(s.householdVerifyPage))
	mux.HandleFunc("POST /u/{id}/households/{hid}/verify", s.user(s.householdVerify))
}

func householdPath(userID, householdID int64) string {
	return userPath(userID, "households") + "/" + strconv.FormatInt(householdID, 10)
}

// householdVerifyPath is where a change of a household that the backend answers with CodeStepUp goes.
// With setup, a good code leads back to the scale setup wizard instead of the household's page.
func householdVerifyPath(userID, householdID int64, setup bool) string {
	name := backOverview
	if setup {
		name = backSetup
	}
	_, verify := householdReturn(userID, householdID, name, 0)
	return verify
}

// householdReturn is the page called name of a household, and the code page that leads back to it.
// device names the scale or mat of backScale and backSleep. Any other name is the overview.
func householdReturn(userID, householdID int64, name string, device int64) (page, verify string) {
	page = householdPath(userID, householdID)
	verify = page + "/verify"
	query := "?back=" + name
	switch name {
	case backPeople, backDevices, backSettings, backSetup, backImport:
		page += "/" + name
	case backScale, backSleep:
		if device <= 0 {
			return page, verify
		}
		query += "&device=" + strconv.FormatInt(device, 10)
		if name == backScale {
			page = ownerScalePath(userID, device)
		} else {
			page += "/sleep/" + strconv.FormatInt(device, 10)
		}
	default:
		return page, verify
	}
	return page, verify + query
}

func (s *Frontend) householdsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	p, err := s.api.Households(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	// The menu's link (?open=1) goes straight to the only household, unless an invitation waits.
	if r.URL.Query().Get("open") == "1" && len(p.Households) == 1 && len(p.Invites) == 0 {
		http.Redirect(w, r, householdPath(u.ID, p.Households[0].ID), http.StatusSeeOther)
		return
	}
	v := &householdsView{Households: p.Households, CanCreate: p.CanCreate}
	for _, x := range p.Invites {
		v.Invites = append(v.Invites, householdInviteRow{ID: x.HouseholdID, Name: x.Name, InvitedBy: x.InvitedBy, At: whenIn(x.At, u)})
	}
	s.render(w, "households.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · Households", Tab: "households", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), Households: v,
	})
}

// householdFor loads the household of the path for one of its pages. ownerOnly refuses another
// member as the backend refuses them.
func (s *Frontend) householdFor(w http.ResponseWriter, r *http.Request, u models.User, ownerOnly bool) (*householdView, bool) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return nil, false
	}
	h, err := s.api.Household(r.Context(), u.ID, hid)
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	if ownerOnly && !h.Owner {
		s.fail(w, &apiclient.Error{Status: http.StatusForbidden, Code: apiclient.CodeForbidden, Message: householdNotOwner})
		return nil, false
	}
	v := &householdView{ID: h.ID, Name: h.Name, Owner: h.Owner, Self: u.ID, Members: h.Members}
	for _, x := range h.Scales {
		v.Scales = append(v.Scales, scaleRow(x, u))
	}
	for _, x := range h.Mats {
		v.Mats = append(v.Mats, matRow(x, u))
	}
	return v, true
}

func scaleRow(x apiclient.HouseholdScale, u models.User) householdScaleRow {
	row := householdScaleRow{HouseholdScale: x}
	if x.LastSeenAt != nil {
		row.LastSeen = whenIn(*x.LastSeenAt, u)
	}
	return row
}

func matRow(x apiclient.HouseholdMat, u models.User) householdMatRow {
	row := householdMatRow{HouseholdMat: x}
	if x.LastSeenAt != nil {
		row.LastSeen = whenIn(*x.LastSeenAt, u)
	}
	return row
}

func (s *Frontend) renderHousehold(w http.ResponseWriter, r *http.Request, u models.User, section string, v *householdView, sleep *sleepDevicesView) {
	s.render(w, "household.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + v.Name, Tab: "households", Section: section, User: &u, Msg: flashParam(r),
		Timezone: u.Location().String(), Household: v, HouseholdSleep: sleep,
	})
}

// householdOverviewPage is what needs doing in a household; a member who does not own it has only
// this page.
func (s *Frontend) householdOverviewPage(w http.ResponseWriter, r *http.Request, u models.User) {
	v, ok := s.householdFor(w, r, u, false)
	if !ok {
		return
	}
	var sleep *sleepDevicesView
	if v.Owner {
		before := r.URL.Query().Get("waiting")
		p, err := s.api.HouseholdWaiting(r.Context(), u.ID, v.ID, before)
		if err != nil {
			s.fail(w, err)
			return
		}
		v.Unread, v.WaitingPager = p.Unread, pager{Paged: before != "", Next: p.Next}
		for _, x := range p.Weighins {
			v.Waiting = append(v.Waiting, householdWeighInRow{ID: x.ID, DeviceID: x.DeviceID, Scale: x.Label, When: whenIn(x.MeasuredAt, u),
				Weight: weighInWeight(x.WeightKg, u), Fat: optionalNumber(x.FatRatioPct), Why: whyUnassigned(x.Reason)})
		}
		if sleep, err = s.householdSleepFor(r, u, v.ID); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.renderHousehold(w, r, u, backOverview, v, sleep)
}

func (s *Frontend) householdPeoplePage(w http.ResponseWriter, r *http.Request, u models.User) {
	if v, ok := s.householdFor(w, r, u, true); ok {
		s.renderHousehold(w, r, u, backPeople, v, nil)
	}
}

func (s *Frontend) householdDevicesPage(w http.ResponseWriter, r *http.Request, u models.User) {
	v, ok := s.householdFor(w, r, u, true)
	if !ok {
		return
	}
	sleep, err := s.householdSleepFor(r, u, v.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.renderHousehold(w, r, u, backDevices, v, sleep)
}

func (s *Frontend) householdSettingsPage(w http.ResponseWriter, r *http.Request, u models.User) {
	if v, ok := s.householdFor(w, r, u, true); ok {
		s.renderHousehold(w, r, u, backSettings, v, nil)
	}
}

// householdSleepPage is the page of one Sleep mat of a household.
func (s *Frontend) householdSleepPage(w http.ResponseWriter, r *http.Request, u models.User) {
	v, ok := s.householdFor(w, r, u, true)
	if !ok {
		return
	}
	device, ok := pathNumber(w, r, "device")
	if !ok {
		return
	}
	if device <= 0 {
		http.NotFound(w, r)
		return
	}
	sleep, err := s.householdSleepFor(r, u, v.ID)
	if err == nil && sleep.Error != "" { // a refused range must not hide the mat
		plain := r.Clone(r.Context())
		plain.URL.RawQuery = ""
		refused := sleep.Error
		if sleep, err = s.householdSleepFor(plain, u, v.ID); err == nil {
			sleep.Error = refused
		}
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	sleep.Devices = slices.DeleteFunc(sleep.Devices, func(d sleepDeviceRow) bool { return d.DeviceID != device })
	// Without the mat there is only something to show when the backend says why it is not there.
	title := v.Name
	switch {
	case len(sleep.Devices) > 0:
		title = sleep.Devices[0].Label
	case sleep.Error == "":
		http.NotFound(w, r)
		return
	}
	s.render(w, "household.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + title, Tab: "households", Section: backDevices, User: &u, Msg: flashParam(r),
		Timezone: u.Location().String(), Household: v, HouseholdSleep: sleep, HouseholdMat: device,
	})
}

func (s *Frontend) householdCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	res, err := s.api.CreateHousehold(r.Context(), u.ID, r.PostFormValue("name"))
	// The form of "Add a device" goes on to the wizard, and shows a refusal where it was typed.
	setup := r.PostFormValue("next") == backSetup
	kind := deviceKind(r.PostFormValue("kind"))
	to := userPath(u.ID, "households")
	if setup {
		to = deviceAddStepPath(u.ID, kind, 0)
	}
	if err == nil && !res.Refused {
		to = householdPath(u.ID, res.ID)
		if setup {
			to = deviceSetupPath(u.ID, res.ID, kind)
		}
	}
	s.devicesDone(w, r, to, apiclient.DeviceResult{Message: res.Message}, err)
}

// householdChange is one change of a household: what the backend answered, and whether what the
// form was about is gone after it (they left, the household or the device was removed).
type householdChange func(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (res apiclient.DeviceResult, gone bool, err error)

// householdAction answers a change: the code page when the backend asks for a code, and otherwise
// the backend's message on the page the form was on (from, unless the form names another page of
// the household). When the change took that page away, it goes one level up.
func (s *Frontend) householdAction(from string, change householdChange) func(http.ResponseWriter, *http.Request, models.User) {
	return func(w http.ResponseWriter, r *http.Request, u models.User) {
		hid, ok := pathNumber(w, r, "hid")
		if !ok {
			return
		}
		res, gone, err := change(w, r, u, hid)
		if errors.Is(err, errAnswered) {
			return
		}
		name := from
		switch back := r.PostFormValue("back"); back {
		case backPeople, backDevices, backSettings:
			name = back
		}
		device, _ := strconv.ParseInt(r.PathValue("device"), 10, 64) // 0 where the path has none
		to, verify := householdReturn(u.ID, hid, name, device)
		if apiclient.IsCode(err, apiclient.CodeStepUp) {
			http.Redirect(w, r, verify, http.StatusSeeOther)
			return
		}
		if gone && err == nil && !res.Refused {
			to = userPath(u.ID, "households")
			if name == backScale || name == backSleep {
				to, _ = householdReturn(u.ID, hid, backDevices, 0)
			}
		}
		s.devicesDone(w, r, to, res, err)
	}
}

// errAnswered says that a change wrote its own answer (a path that is not a page).
var errAnswered = errors.New("answered")

func (s *Frontend) householdRename(_ http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, err := s.api.RenameHousehold(r.Context(), u.ID, hid, r.PostFormValue("name"))
	return res, false, err
}

func (s *Frontend) householdDelete(_ http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, err := s.api.DeleteHousehold(r.Context(), u.ID, hid)
	return res, true, err
}

// The changes of the members form ("do").
const (
	memberInvite = "invite"
	memberCancel = "cancel"
	memberRemove = "remove"
	memberOwner  = "owner"
	memberNoMore = "not-owner"
)

// parseMembers reads a change of the members. A form that names none of them sends none: the
// backend says to choose one.
func parseMembers(r *http.Request) apiclient.HouseholdMembersForm {
	var f apiclient.HouseholdMembersForm
	member, _ := strconv.ParseInt(r.PostFormValue("member"), 10, 64) // 0 is nobody
	switch r.PostFormValue("do") {
	case memberInvite:
		f.Invite = strings.TrimSpace(r.PostFormValue("login"))
	case memberCancel:
		f.Cancel = strings.TrimSpace(r.PostFormValue("login"))
	case memberRemove:
		f.Remove = member
	case memberOwner:
		f.Owner = &apiclient.HouseholdOwnerForm{UserID: member, Owner: true}
	case memberNoMore:
		f.Owner = &apiclient.HouseholdOwnerForm{UserID: member}
	}
	return f
}

func (s *Frontend) householdMembers(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	f := parseMembers(r)
	res, err := s.api.HouseholdMembers(r.Context(), u.ID, hid, f)
	// Who gave up their own owner role may no longer see the People page: go to the overview.
	if o := f.Owner; err == nil && !res.Refused && o != nil && o.UserID == u.ID && !o.Owner {
		s.devicesDone(w, r, householdPath(u.ID, hid), res, nil)
		return res, false, errAnswered
	}
	return res, f.Remove == u.ID, err
}

// householdAnswer accepts or declines an invitation. The answer is shown on the list, where the
// invitation was.
func (s *Frontend) householdAnswer(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, err := s.api.HouseholdInviteAnswer(r.Context(), u.ID, hid, r.PostFormValue("action"))
	s.devicesDone(w, r, userPath(u.ID, "households"), res, err)
	return res, false, errAnswered
}

func (s *Frontend) householdLeave(_ http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, err := s.api.HouseholdLeave(r.Context(), u.ID, hid)
	return res, true, err
}

// scaleChange is a change of one scale of a household.
func scaleChange(w http.ResponseWriter, r *http.Request, do func(device int64) (apiclient.DeviceResult, error)) (apiclient.DeviceResult, bool, error) {
	device, ok := pathNumber(w, r, "device")
	if !ok {
		return apiclient.DeviceResult{}, false, errAnswered
	}
	res, err := do(device)
	return res, false, err
}

func (s *Frontend) householdScaleSave(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdSaveScale(r.Context(), u.ID, hid, device, apiclient.YOWScaleForm{
			Label: r.PostFormValue("label"), TimeZone: r.PostFormValue("time_zone"), Enabled: r.PostFormValue("enabled") == "1",
		})
	})
}

func (s *Frontend) householdScaleDelete(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	res, _, err := scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdDeleteScale(r.Context(), u.ID, hid, device)
	})
	return res, true, err
}

func (s *Frontend) householdCapture(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		return s.api.HouseholdCapture(r.Context(), u.ID, hid, device)
	})
}

// householdAssign gives an unassigned weigh-in of one of the household's scales to a member.
func (s *Frontend) householdAssign(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		item, ok := pathNumber(w, r, "item")
		if !ok {
			return apiclient.DeviceResult{}, errAnswered
		}
		to, err := strconv.ParseInt(r.PostFormValue("to"), 10, 64)
		if err != nil {
			return apiclient.DeviceResult{Message: "Choose who the weigh-in belongs to."}, nil
		}
		return s.api.HouseholdAssign(r.Context(), u.ID, hid, device, item, to)
	})
}

// householdDiscard deletes an unassigned weigh-in of one of the household's scales.
func (s *Frontend) householdDiscard(w http.ResponseWriter, r *http.Request, u models.User, hid int64) (apiclient.DeviceResult, bool, error) {
	return scaleChange(w, r, func(device int64) (apiclient.DeviceResult, error) {
		item, ok := pathNumber(w, r, "item")
		if !ok {
			return apiclient.DeviceResult{}, errAnswered
		}
		return s.api.HouseholdDiscard(r.Context(), u.ID, hid, device, item)
	})
}

// householdBack is the page of the household of the path that the code page leads back to, and the
// path of the code page itself.
func householdBack(w http.ResponseWriter, r *http.Request, u models.User) (back, verify string, ok bool) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return "", "", false
	}
	// Only the places householdReturn knows: never an address from the request.
	q := r.URL.Query()
	device, _ := strconv.ParseInt(q.Get("device"), 10, 64) // 0 is no device
	back, verify = householdReturn(u.ID, hid, q.Get("back"), device)
	if q.Get("back") == backSetup && setupKind(q) == setupKindSleep {
		back, verify = back+"?kind=sleep", verify+"&kind=sleep"
	}
	if q.Get("back") == backSetup {
		if change, ok := apiclient.BridgeChangeID(q); ok && change != 0 {
			if setupKind(q) != setupKindSleep {
				back += "?kind=scale"
			}
			param := "&change=" + strconv.FormatInt(change, 10)
			back, verify = back+param, verify+param
		}
	}
	return back, verify, true
}

// householdVerifyPage asks for the two-step code that a risky change of a household needs.
func (s *Frontend) householdVerifyPage(w http.ResponseWriter, r *http.Request, u models.User) {
	back, verify, ok := householdBack(w, r, u)
	if !ok {
		return
	}
	need, err := s.api.StepUp(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !need {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.renderSecondStep(w, twoFactorView{Mode: "admin", Action: verify, Why: householdAsksCode}, http.StatusOK)
}

// householdVerify checks the code and goes back, where the change is made again.
func (s *Frontend) householdVerify(w http.ResponseWriter, r *http.Request, u models.User) {
	back, verify, ok := householdBack(w, r, u)
	if !ok {
		return
	}
	o, err := s.api.StepUpVerify(r.Context(), u.ID, r.PostFormValue("code"))
	switch {
	case err != nil:
		s.fail(w, err)
	case o.Redirect != "": // the backend's own way back is the list of households
		s.devicesDone(w, r, back, apiclient.DeviceResult{Message: "Code accepted. Make the change again."}, nil)
	default:
		s.renderSecondStep(w, twoFactorView{Mode: o.Mode, Error: o.Error, Action: verify, Why: householdAsksCode}, o.Status)
	}
}
