package frontend

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
)

// User -> Add a device: the one way in to the setup wizard. Its first steps pick the kind of
// device and the household that owns it; the household's setup page is the rest of the wizard.
// The backend decides who may set up a device or create a household.

const (
	deviceKindScale = "scale"
	deviceKindSleep = "sleep"
)

type deviceAddView struct {
	// Step is "what" or "where". Kind is set once the kind is chosen.
	Step, Kind           string
	ScaleHref, SleepHref string
	Selected             int64
	Notice               string
	// Owned are the households to choose from.
	Owned []deviceAddHousehold
	// Member are the households the person is in without owning one, with the owners to ask.
	Member  []deviceAddHousehold
	Invites []householdInviteRow
	// CanCreate offers to make a household, when the backend allows it now.
	CanCreate bool
}

type deviceAddHousehold struct {
	ID     int64
	Name   string
	Owners []string
}

func addDevicePath(userID int64) string { return userPath(userID, "devices/add") }

func deviceKind(raw string) string {
	switch strings.TrimSpace(raw) {
	case deviceKindScale:
		return deviceKindScale
	case deviceKindSleep:
		return deviceKindSleep
	}
	return ""
}

// deviceAddStepPath is the add-device page at a step, with only fixed kind values in the query.
func deviceAddStepPath(userID int64, kind string, hid int64) string {
	p := addDevicePath(userID)
	var q []string
	if kind = deviceKind(kind); kind != "" {
		q = append(q, "kind="+kind)
	}
	if hid > 0 {
		q = append(q, "hid="+strconv.FormatInt(hid, 10))
	}
	if len(q) > 0 {
		p += "?" + strings.Join(q, "&")
	}
	return p
}

// deviceSetupPath is a household's setup wizard, with the chosen kind when it is one we know.
func deviceSetupPath(userID, householdID int64, kind string) string {
	p := householdPath(userID, householdID) + "/setup"
	if kind = deviceKind(kind); kind != "" {
		p += "?kind=" + kind
	}
	return p
}

func (s *Frontend) deviceAddPage(w http.ResponseWriter, r *http.Request, u models.User) {
	p, err := s.api.Households(r.Context(), u.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := &deviceAddView{Step: "what", Kind: deviceKind(r.URL.Query().Get("kind")), CanCreate: p.CanCreate}
	owned := map[int64]bool{}
	for _, h := range p.Households {
		if h.Owner {
			v.Owned = append(v.Owned, deviceAddHousehold{ID: h.ID, Name: h.Name})
			owned[h.ID] = true
		}
	}
	if v.Kind != "" {
		v.Step = "where"
	}
	var linkedHID int64
	if raw := r.URL.Query().Get("hid"); raw != "" {
		if hid, err := strconv.ParseInt(raw, 10, 64); err == nil && owned[hid] {
			linkedHID = hid
		}
	}
	v.ScaleHref = deviceAddStepPath(u.ID, deviceKindScale, linkedHID)
	v.SleepHref = deviceAddStepPath(u.ID, deviceKindSleep, linkedHID)
	if v.Step == "what" {
		s.render(w, "devices_add.html", http.StatusOK, pageData{
			Title: u.DisplayName() + " · Add a device", Tab: "scales", User: &u, Msg: flashParam(r), DeviceAdd: v,
		})
		return
	}

	for _, x := range p.Invites {
		v.Invites = append(v.Invites, householdInviteRow{ID: x.HouseholdID, Name: x.Name, InvitedBy: x.InvitedBy, At: whenIn(x.At, u)})
	}
	for _, h := range p.Households {
		if h.Owner {
			continue
		}
		view, err := s.api.Household(r.Context(), u.ID, h.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		row := deviceAddHousehold{ID: h.ID, Name: h.Name}
		for _, m := range view.Members {
			if m.Owner {
				row.Owners = append(row.Owners, m.Name)
			}
		}
		v.Member = append(v.Member, row)
	}
	if linkedHID > 0 {
		v.Selected = linkedHID
	} else if len(v.Owned) == 1 {
		v.Selected = v.Owned[0].ID
	}
	status := http.StatusOK
	if r.URL.Query().Get("step") == "where" {
		chosen, err := strconv.ParseInt(r.URL.Query().Get("hid"), 10, 64)
		if err == nil && owned[chosen] {
			http.Redirect(w, r, deviceSetupPath(u.ID, chosen, v.Kind), http.StatusSeeOther)
			return
		}
		v.Notice = "Choose a household you own."
		status = http.StatusBadRequest
	}
	s.render(w, "devices_add.html", status, pageData{
		Title: u.DisplayName() + " · Add a device", Tab: "scales", User: &u, Msg: flashParam(r), DeviceAdd: v,
	})
}
