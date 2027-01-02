package frontend

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Owner -> Scale: the slots of the members of a shared scale, the readings taken on it in the last 90 days and
// the weigh-ins nobody owns. The backend refuses everyone who is not an owner.

const moveAsksCode = "Moving readings asks for your two-step code."

type ownerScaleView struct {
	apiclient.ScaleOptions
	DeviceID int64
	Label    string
	// CanBodyType: the scale calculates body fat by each member's body type.
	CanBodyType  bool
	CanPacemaker bool
	Members      []apiclient.DevicePerson
	Readings     []ownerReadingRow
	Unassigned   []weighInRow
	Pager        pager
	Waiting      pager // of the unassigned weigh-ins

	// Scale is the scale in its household, whose name, sync and removal are on this page too; nil
	// when the household could not be told.
	HouseholdID   int64
	HouseholdName string
	Scale         *householdScaleRow
}

type ownerReadingRow struct {
	ID                      int64
	When, Name, Weight, Fat string
	MovedFrom               int64 // 0 when it was never moved, or its old owner left
	MovedFromName           string
}

func (s *Frontend) deviceOwnerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/scales/{scale}", s.user(s.ownerScalePage))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/move", s.user(s.ownerScaleMove))
	mux.HandleFunc("GET /u/{id}/scales/{scale}/verify", s.user(s.ownerScaleVerifyPage))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/verify", s.user(s.ownerScaleVerify))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/assign/{item}", s.user(s.ownerScaleAssign))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/unassigned/{item}/delete", s.user(s.ownerScaleDiscard))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/slots", s.user(s.ownerScaleSlot))
	mux.HandleFunc("POST /u/{id}/scales/{scale}/setup", s.user(s.ownerScaleSetup))
}

func ownerScalePath(userID, scale int64) string {
	return userPath(userID, "scales") + "/" + strconv.FormatInt(scale, 10)
}

func (s *Frontend) ownerScalePage(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	before := r.URL.Query().Get("before")
	waiting := r.URL.Query().Get("waiting")
	p, err := s.api.OwnerDevice(r.Context(), u.ID, scale, before, waiting)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &ownerScaleView{ScaleOptions: p.ScaleOptions, HouseholdID: p.HouseholdID, DeviceID: p.DeviceID, Label: p.Label, CanBodyType: p.CanBodyType, CanPacemaker: p.CanPacemaker, Members: p.Members, Pager: pager{Paged: before != "", Next: p.Next},
		Waiting: pager{Paged: waiting != "", Next: p.WaitingNext}}
	names := map[int64]string{}
	for _, m := range p.Members {
		names[m.UserID] = m.Name
	}
	for _, x := range p.Readings {
		v.Readings = append(v.Readings, ownerReadingRow{ID: x.ID, When: whenIn(x.MeasuredAt, u), Name: names[x.UserID],
			Weight: weighInWeight(x.WeightKg, u), Fat: optionalNumber(x.FatRatioPct), MovedFrom: x.MovedFrom, MovedFromName: names[x.MovedFrom]})
	}
	for _, x := range p.Unassigned {
		v.Unassigned = append(v.Unassigned, weighInRow{ID: x.ID, When: whenIn(x.MeasuredAt, u), Weight: weighInWeight(x.WeightKg, u), Fat: optionalNumber(x.FatRatioPct)})
	}
	if err := s.ownerScaleHousehold(r, u, v); err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "devices_owner.html", http.StatusOK, pageData{
		Title: u.DisplayName() + " · " + p.Label, Tab: "scales", User: &u, Msg: flashParam(r), Timezone: u.Location().String(), OwnerScale: v,
	})
}

// ownerScaleHousehold adds the scale as its household knows it. The person's list of devices says
// which household that is.
func (s *Frontend) ownerScaleHousehold(r *http.Request, u models.User, v *ownerScaleView) error {
	p, err := s.api.Devices(r.Context(), u.ID)
	if err != nil {
		return err
	}
	for _, d := range p.Devices {
		if d.DeviceID != v.DeviceID || d.HouseholdID == 0 {
			continue
		}
		h, err := s.api.Household(r.Context(), u.ID, d.HouseholdID)
		if err != nil {
			return err
		}
		for _, x := range h.Scales {
			if h.Owner && x.DeviceID == v.DeviceID {
				row := scaleRow(x, u)
				v.HouseholdID, v.HouseholdName, v.Scale = h.ID, h.Name, &row
			}
		}
	}
	return nil
}

// parseMove reads the move form: the checked readings and the member to give them to, or the button
// of one reading that moves it back ("reading:member").
func parseMove(r *http.Request) (apiclient.DeviceMoveForm, bool) {
	var f apiclient.DeviceMoveForm
	// PostFormValue parses the form before PostForm can be read.
	to := r.PostFormValue("to")
	ids := r.PostForm["reading"]
	if back := r.PostFormValue("back"); back != "" {
		id, from, _ := strings.Cut(back, ":")
		ids, to = []string{id}, from
	}
	var err error
	if f.ToUserID, err = strconv.ParseInt(to, 10, 64); err != nil {
		return f, false
	}
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return f, false
		}
		f.ReadingIDs = append(f.ReadingIDs, id)
	}
	return f, true
}

func (s *Frontend) ownerScaleMove(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	f, ok := parseMove(r)
	if !ok {
		s.devicesDone(w, r, ownerScalePath(u.ID, scale), apiclient.DeviceResult{Message: "Choose the readings and who to move them to."}, nil)
		return
	}
	res, err := s.api.DeviceMove(r.Context(), u.ID, scale, f)
	var apiErr *apiclient.Error
	if errors.As(err, &apiErr) && apiErr.Code == apiclient.CodeStepUp {
		http.Redirect(w, r, ownerScalePath(u.ID, scale)+"/verify", http.StatusSeeOther)
		return
	}
	s.devicesDone(w, r, ownerScalePath(u.ID, scale), res, err)
}

// ownerScaleVerifyPage asks for the two-step code that moving a reading needs.
func (s *Frontend) ownerScaleVerifyPage(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	need, err := s.api.StepUp(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !need {
		http.Redirect(w, r, ownerScalePath(u.ID, scale), http.StatusSeeOther)
		return
	}
	s.renderSecondStep(w, twoFactorView{Mode: "admin", Action: ownerScalePath(u.ID, scale) + "/verify", Why: moveAsksCode}, http.StatusOK)
}

// ownerScaleVerify checks the code and goes back to the scale, where the move is made again.
func (s *Frontend) ownerScaleVerify(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	o, err := s.api.StepUpVerify(r.Context(), u.ID, r.PostFormValue("code"))
	switch {
	case err != nil:
		s.fail(w, err)
	case o.Redirect != "": // the backend's own way back is for the household pages
		s.devicesDone(w, r, ownerScalePath(u.ID, scale), apiclient.DeviceResult{Message: "Code accepted. Move the readings again."}, nil)
	default:
		s.renderSecondStep(w, twoFactorView{Mode: o.Mode, Error: o.Error, Action: ownerScalePath(u.ID, scale) + "/verify", Why: moveAsksCode}, o.Status)
	}
}

func (s *Frontend) ownerScaleAssign(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	item, ok := pathNumber(w, r, "item")
	if !ok {
		return
	}
	to, err := strconv.ParseInt(r.PostFormValue("to"), 10, 64)
	if err != nil {
		s.devicesDone(w, r, ownerScalePath(u.ID, scale), apiclient.DeviceResult{Message: "Choose who the weigh-in belongs to."}, nil)
		return
	}
	res, err := s.api.DeviceAssign(r.Context(), u.ID, scale, item, to)
	s.devicesDone(w, r, ownerScalePath(u.ID, scale), res, err)
}

// ownerScaleDiscard deletes an unassigned weigh-in.
func (s *Frontend) ownerScaleDiscard(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	item, ok := pathNumber(w, r, "item")
	if !ok {
		return
	}
	res, err := s.api.DeviceDiscard(r.Context(), u.ID, scale, item)
	s.devicesDone(w, r, ownerScalePath(u.ID, scale), res, err)
}

// ownerScaleSlot saves how the scale knows one member.
func (s *Frontend) ownerScaleSlot(w http.ResponseWriter, r *http.Request, u models.User) {
	scale, ok := pathNumber(w, r, "scale")
	if !ok {
		return
	}
	member, _ := strconv.ParseInt(r.PostFormValue("member"), 10, 64) // 0 is nobody: the backend says not found
	res, err := s.api.DeviceSlot(r.Context(), u.ID, scale, apiclient.DeviceSlotForm{UserID: member, ShortName: r.PostFormValue("short_name"), Screens: r.PostFormValue("screens"), BodyType: r.PostFormValue("body_type"), Pacemaker: r.PostFormValue("pacemaker") == "1"})
	s.devicesDone(w, r, ownerScalePath(u.ID, scale), res, err)
}
