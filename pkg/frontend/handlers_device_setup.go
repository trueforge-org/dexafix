package frontend

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// The scale setup wizard, which sets a scale up through the bridge on a person's computer: Admin ->
// Scale setup for administrators, with a household to choose, and the page of a household for its
// owners. The page is filled in by static/device-setup.js, which talks to the routes of
// handlers_yow_bridge.go; these handlers only draw it and suggest the server the scale should use.
// ?kind=sleep opens the same wizard for a Sleep mat; any other kind is the scale wizard.

const (
	setupKindScale = "scale"
	setupKindSleep = "sleep"
)

// setupKind returns the allowlisted kind of device the wizard sets up.
func setupKind(q url.Values) string {
	if q.Get("kind") == setupKindSleep {
		return setupKindSleep
	}
	return setupKindScale
}

// setupKindGiven reports whether the address names a valid kind of device.
func setupKindGiven(q url.Values) bool {
	k := q.Get("kind")
	return k == setupKindScale || k == setupKindSleep
}

type scaleSetupView struct {
	ChangeID  int64
	Target    *apiclient.YOWBridgeDevice
	Available bool // false when this server has no YOW support
	Enabled   bool
	Origin    string // the YOW public origin, without which there is no invitation
	Host      string // the suggestion for the scale's server
	Transport string // "http" or "https"
	TimeZone  string
	// WSM02 is true when Sleep mats can be set up too; WSM02Host is their owner target host.
	WSM02     bool
	WSM02Host string
	// DeviceHosts are the configured host names per device model: a scale of such a model is
	// pointed at its own host name, with the origin's transport.
	DeviceHosts map[string]string
	BaseURL     string // the DexaFix Base URL, which invitations need

	Kind      string // "scale" or "sleep"
	Sleep     bool   // the explicit Sleep mat wizard
	KindGiven bool   // the address named a valid kind of device
	// Owner reports an active owner membership of the chosen household. The backend decides
	// whether the person may enroll a Sleep mat, also for an administrator.
	Owner  bool
	Switch string // the same wizard in the scale mode, when this one is for a Sleep mat

	// Admin is the wizard of an administrator: it may upload an image, flash an unknown one and
	// choose the server and the household. An owner's has the household of the page.
	Admin         bool
	Households    []apiclient.AdminHousehold // the choice of an administrator
	HouseholdID   int64
	HouseholdName string
	Back          string                      // the page the wizard was opened from
	Verify        string                      // where the two-step code is entered
	Recipes       []apiclient.YOWBridgeRecipe // the firmware recipes a set-up may choose
}

// scaleSetup takes the suggestions from the YOW settings: the public origin, or else the YOW host.
func scaleSetup(y apiclient.YOWView, zone string) *scaleSetupView {
	v := &scaleSetupView{Available: y.Available, Enabled: y.Enabled, Origin: y.PublicOrigin, Transport: "https", TimeZone: zone,
		Kind: setupKindScale, Admin: true, Back: "/admin/scales", Verify: "/admin/verify"}
	if y.WSM02.Enabled && y.WSM02.Host != "" {
		v.WSM02, v.WSM02Host = true, y.WSM02.Host
	}
	if len(y.DeviceHosts) > 0 {
		v.DeviceHosts = make(map[string]string, len(y.DeviceHosts))
		for _, h := range y.DeviceHosts {
			if h.Host != "" {
				v.DeviceHosts[h.Model] = h.Host
			}
		}
	}
	if o, err := url.Parse(y.PublicOrigin); err == nil && o.Host != "" {
		v.Host, v.Transport = o.Hostname(), o.Scheme
		return v
	}
	v.Host = y.Host
	if h, _, err := net.SplitHostPort(y.Host); err == nil {
		v.Host = h
	}
	v.Host = strings.Trim(v.Host, "[]")
	return v
}

// Problems reports whether something that is missing keeps the set-up from working. The page names
// only what is missing.
func (v *scaleSetupView) Problems() bool {
	return !v.Enabled || v.Origin == "" || v.BaseURL == "" ||
		v.Sleep && (!v.WSM02 || v.ChangeID == 0 && v.Admin && (v.HouseholdID == 0 || !v.Owner))
}

// DeviceHostsJSON is DeviceHosts as the JSON object the wizard script reads, or empty when there
// is none.
func (v *scaleSetupView) DeviceHostsJSON() string {
	if len(v.DeviceHosts) == 0 {
		return ""
	}
	return string(must.Value(json.Marshal(v.DeviceHosts)))
}

func (s *Frontend) adminScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminPage(r.Context(), "")
	if err != nil {
		s.fail(w, err)
		return
	}
	v := scaleSetup(page.YOW, u.Timezone)
	v.BaseURL = page.Server.BaseURL
	v.KindGiven = setupKindGiven(r.URL.Query())
	change, ok := apiclient.BridgeChangeID(r.URL.Query())
	if !ok {
		http.NotFound(w, r)
		return
	}
	if setupKind(r.URL.Query()) == setupKindSleep {
		v.Kind, v.Sleep = setupKindSleep, true
	}
	if v.Available {
		households, err := s.api.AdminHouseholds(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		v.Households = households.Households
		// The wizard is about the bridge of one household, which the address names.
		asked, _ := apiclient.BridgeHousehold(r.URL.Query())
		for _, h := range households.Households {
			if h.ID == asked {
				v.HouseholdID, v.HouseholdName = h.ID, h.Name
			}
		}
		v.Owner = adminOwnsHousehold(households.Households, v.HouseholdID, u.ID)
		if change == 0 {
			if v.Recipes, err = s.setupRecipes(r, v.HouseholdID); err != nil {
				s.fail(w, err)
				return
			}
		} else {
			st, err := s.api.BridgeStatus(r.Context(), v.HouseholdID, change)
			if !s.setupChange(w, r, v, change, st, err, u.ID) {
				return
			}
		}
	}
	if v.Sleep {
		v.Switch = "/admin/scales/setup?kind=scale"
		if v.HouseholdID != 0 {
			v.Switch += "&household=" + strconv.FormatInt(v.HouseholdID, 10)
		}
	}
	title := "Scale setup · DexaFix"
	if v.Sleep {
		title = "Sleep mat setup · DexaFix"
	}
	if change != 0 && v.Target == nil {
		http.NotFound(w, r)
		return
	}
	if v.Target != nil {
		title = "Change Wi-Fi or server · DexaFix"
	}
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: title, Tab: "admin", Section: "setup", User: &u, ScaleSetup: v})
}

// adminOwnsHousehold reports whether the administrator is an active owner of the household. It is
// only a notice: the backend checks ownership again when a Sleep mat is enrolled.
func adminOwnsHousehold(list []apiclient.AdminHousehold, id, user int64) bool {
	for _, h := range list {
		if h.ID != id {
			continue
		}
		for _, m := range h.Members {
			if m.UserID == user && m.Owner && m.State == models.HouseholdMemberActive {
				return true
			}
		}
	}
	return false
}

// setupRecipes are the firmware recipes a set-up of a household's bridge may choose. A server
// without YOW support has none.
func (s *Frontend) setupRecipes(r *http.Request, household int64) ([]apiclient.YOWBridgeRecipe, error) {
	list, err := s.api.BridgeRecipes(r.Context(), household)
	if apiclient.IsCode(err, apiclient.CodeNotFound) {
		return nil, nil
	}
	return list.Recipes, err
}

func adminChangeBack(r *http.Request) string {
	q := r.URL.Query()
	id, ok := apiclient.BridgeChangeID(q)
	household, valid := apiclient.BridgeHousehold(q)
	if !ok || !valid || id == 0 {
		return "/admin"
	}
	return "/admin/scales/setup?kind=" + setupKind(q) + "&household=" + strconv.FormatInt(household, 10) + "&change=" + strconv.FormatInt(id, 10)
}
