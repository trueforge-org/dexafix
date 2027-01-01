package frontend

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// User -> Households -> Add a scale or Sleep mat: the setup wizard for the owners of a household.

func (s *Frontend) householdSetupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /u/{id}/households/{hid}/setup", s.user(s.householdScaleSetup))
}

// ownerServer is the server an owner's scale is set to, which is the YOW public origin and nothing
// else: its host name. Never a port: a scale has its own (443 or 80).
func ownerServer(origin string) (host, transport string) {
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return "", ""
	}
	return o.Hostname(), o.Scheme
}

func (s *Frontend) householdScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	hid, ok := pathNumber(w, r, "hid")
	if !ok {
		return
	}
	h, err := s.api.Household(r.Context(), u.ID, hid)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !h.Owner {
		msg := "Only an owner of this household can add a scale."
		if setupKind(r.URL.Query()) == setupKindSleep {
			msg = "Only an owner of this household can add a Sleep mat."
		}
		s.fail(w, &apiclient.Error{Status: http.StatusForbidden, Code: apiclient.CodeForbidden, Message: msg})
		return
	}
	change, ok := apiclient.BridgeChangeID(r.URL.Query())
	if !ok {
		http.NotFound(w, r)
		return
	}
	kind := setupKind(r.URL.Query())
	v := &scaleSetupView{TimeZone: u.Timezone, HouseholdID: h.ID, HouseholdName: h.Name,
		Back: householdPath(u.ID, hid), Verify: householdVerifyPath(u.ID, hid, true),
		Kind: kind, KindGiven: setupKindGiven(r.URL.Query()), Sleep: kind == setupKindSleep, Owner: true}
	if base := s.cfg().baseURL; base != nil {
		v.BaseURL = base.String()
	}
	if v.Sleep {
		v.Verify += "&kind=sleep"
		v.Switch = householdPath(u.ID, hid) + "/setup?kind=scale"
	}
	st, err := s.api.BridgeStatus(r.Context(), h.ID, change)
	if change != 0 && !s.setupChange(w, r, v, change, st, err, u.ID) {
		return
	}
	switch {
	case apiclient.IsCode(err, apiclient.CodeNotFound): // no YOW support: the api has no such route
	case err != nil:
		s.fail(w, err)
		return
	default:
		v.Available, v.Enabled, v.Origin = true, st.Enabled, st.Origin
		v.Host, v.Transport = ownerServer(st.Origin)
		if change == 0 {
			if v.Recipes, err = s.setupRecipes(r, h.ID); err != nil {
				s.fail(w, err)
				return
			}
		}
		v.WSM02, v.WSM02Host = st.WSM02Enabled && st.WSM02Host != "", st.WSM02Host
		if len(st.DeviceHosts) > 0 {
			v.DeviceHosts = st.DeviceHosts
		}
	}
	title := "Scale setup · DexaFix"
	if v.Sleep {
		title = "Sleep mat setup · DexaFix"
	}
	if v.Target != nil {
		title = "Change Wi-Fi or server · DexaFix"
	}
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: title, Tab: "households", User: &u, ScaleSetup: v})
}

// setupChange takes the registered identity from the backend, never the setup URL or browser.
func (s *Frontend) setupChange(w http.ResponseWriter, r *http.Request, v *scaleSetupView, id int64, st apiclient.YOWBridgeStatus, err error, userID int64) bool {
	if err != nil {
		s.fail(w, err)
		return false
	}
	if st.Change == nil || v.Sleep != (st.Change.Model == "WSM02") {
		http.NotFound(w, r)
		return false
	}
	v.ChangeID, v.Target = id, st.Change
	device := strconv.FormatInt(id, 10)
	if v.Admin {
		v.Verify = "/admin/verify?household=" + strconv.FormatInt(v.HouseholdID, 10) + "&kind=" + v.Kind
		if v.Sleep {
			v.Back = "/admin/sleep/" + device
		} else {
			v.Back = "/admin/scales/" + device
		}
	} else if v.Sleep {
		v.Back = householdSleepBase(userID, v.HouseholdID) + "/" + device
	} else {
		v.Back = ownerScalePath(userID, id)
	}
	v.Verify += "&change=" + device
	return true
}
