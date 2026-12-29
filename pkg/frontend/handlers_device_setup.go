package frontend

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The scale setup wizard, which sets a scale up through the bridge on a person's computer: Admin ->
// Scale setup for administrators, with a household to choose, and the page of a household for its
// owners. The page is filled in by static/device-setup.js, which talks to the routes of
// handlers_yow_bridge.go; these handlers only draw it and suggest the server the scale should use.

type scaleSetupView struct {
	Available bool // false when this server has no YOW support
	Enabled   bool
	Origin    string // the YOW public origin, without which there is no invitation
	Host      string // the suggestion for the scale's server
	Transport string // "http" or "https"
	TimeZone  string
	// WSM02 is true when Sleep mats can be set up too; WSM02Host is their owner target host.
	WSM02     bool
	WSM02Host string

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
		Admin: true, Back: "/admin/scales", Verify: "/admin/verify"}
	if y.WSM02.Enabled && y.WSM02.Host != "" {
		v.WSM02, v.WSM02Host = true, y.WSM02.Host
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

func (s *Frontend) adminScaleSetup(w http.ResponseWriter, r *http.Request, u models.User) {
	page, err := s.api.AdminPage(r.Context(), "")
	if err != nil {
		s.fail(w, err)
		return
	}
	v := scaleSetup(page.YOW, u.Timezone)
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
				v.HouseholdID = h.ID
			}
		}
		if v.Recipes, err = s.setupRecipes(r, v.HouseholdID); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: "Scale setup · DexaFix", Tab: "admin", Section: "setup", User: &u, ScaleSetup: v})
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
