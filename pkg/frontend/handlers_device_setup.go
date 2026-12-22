package frontend

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Admin -> Scale setup: the wizard that sets a scale up through the bridge on the administrator's
// computer. The page is filled in by static/device-setup.js, which talks to the routes of
// handlers_yow_bridge.go; this handler only draws it and suggests the server the scale should use.

type scaleSetupView struct {
	Available bool // false when this server has no YOW support
	Enabled   bool
	Origin    string // the YOW public origin, without which there is no invitation
	Host      string // the suggestion for the scale's server
	Transport string // "http" or "https"
	TimeZone  string
}

// scaleSetup takes the suggestions from the YOW settings: the public origin, or else the YOW host.
func scaleSetup(y apiclient.YOWView, zone string) *scaleSetupView {
	v := &scaleSetupView{Available: y.Available, Enabled: y.Enabled, Origin: y.PublicOrigin, Transport: "https", TimeZone: zone}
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
	s.render(w, "device_setup.html", http.StatusOK, pageData{Title: "Scale setup · DexaFix", Tab: "scale-setup", User: &u, ScaleSetup: scaleSetup(page.YOW, u.Timezone)})
}
