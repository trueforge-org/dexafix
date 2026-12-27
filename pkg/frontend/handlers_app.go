package frontend

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The pages the phone app opens in its browser sheet: the consent page of its sign-in and the way
// to the scale set-up wizard.

// appScheme is the start of every address that leads back into the app after signing in.
const appScheme = "dexafix://signed-in?"

type appConsentView struct {
	Request apiclient.AppRequest
	apiclient.AppConsent
	Account string
	// Link is the address of the app, once the person decided.
	Link    template.URL
	Allowed bool
}

type appScalesView struct {
	Invalid    bool
	Households []appSetupLink
}

type appSetupLink struct{ Name, Href string }

func (s *Frontend) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /app/authorize", s.appAuthorizePage)
	mux.HandleFunc("POST /app/authorize", s.appAuthorize)
	mux.HandleFunc("GET /app/scales", s.appScales)
}

// returnToApp sends a person who just signed in back to the page of the phone app they came from.
// The backend reads the cookie; here it is only looked for, so that other visits cost no call.
func (s *Frontend) returnToApp(w http.ResponseWriter, r *http.Request) bool {
	if _, err := r.Cookie(apiclient.ReturnCookie); err != nil {
		return false
	}
	target, err := s.api.AppReturn(r.Context())
	if err != nil {
		log.Warn().Err(err).Msg("could not look up where to return to")
		return false
	}
	if target == "" {
		return false
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
	return true
}

func (s *Frontend) renderAppConsent(w http.ResponseWriter, u *models.User, v appConsentView) {
	status := http.StatusOK
	switch {
	case v.Invalid:
		status = http.StatusBadRequest
	case v.Status != 0:
		status = v.Status
	}
	if u != nil {
		v.Account = u.DisplayName()
		if u.Email != "" && u.Email != v.Account {
			v.Account += " (" + u.Email + ")"
		}
	}
	s.render(w, "app_authorize.html", status, pageData{Title: "Allow this phone? · DexaFix", User: u, AppConsent: &v})
}

func (s *Frontend) appAuthorizePage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := apiclient.AppRequest{Challenge: q.Get("challenge"), State: q.Get("state"), Device: q.Get("device")}
	out, err := s.api.AppConsentPage(r.Context(), a)
	if err != nil {
		s.fail(w, err)
		return
	}
	if out.SignIn {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderAppConsent(w, currentUser(r), appConsentView{Request: a, AppConsent: out})
}

// appAuthorize answers with a page, never with a redirect to the app's scheme: browsers may apply
// the form-action policy to one. The page goes there by its Refresh header and its link.
func (s *Frontend) appAuthorize(w http.ResponseWriter, r *http.Request) {
	a := apiclient.AppRequest{Challenge: r.PostFormValue("challenge"), State: r.PostFormValue("state"), Device: r.PostFormValue("device")}
	u := currentUser(r)
	if u == nil { // the session ended while the page was open: sign in and come back
		out, err := s.api.AppConsentPage(r.Context(), a)
		switch {
		case err != nil:
			s.fail(w, err)
		case out.Invalid:
			s.renderAppConsent(w, nil, appConsentView{Request: a, AppConsent: out})
		default:
			http.Redirect(w, r, "/", http.StatusSeeOther)
		}
		return
	}
	d := apiclient.AppDecision{AppRequest: a, Action: r.PostFormValue("action"), Password: r.PostFormValue("current"), Code: r.PostFormValue("code")}
	out, err := s.api.AppDecide(r.Context(), d)
	if err != nil {
		s.fail(w, err)
		return
	}
	if out.SignIn {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	v := appConsentView{Request: a, AppConsent: out, Allowed: d.Action == apiclient.AppAllow}
	if strings.HasPrefix(out.Callback, appScheme) {
		// Built by the backend from the code it made and the checked state.
		v.Link = template.URL(out.Callback)
		w.Header().Set("Refresh", "0; url="+out.Callback)
	}
	s.renderAppConsent(w, u, v)
}

func (s *Frontend) appScales(w http.ResponseWriter, r *http.Request) {
	challenge := r.URL.Query().Get("challenge")
	out, err := s.api.AppScalesPage(r.Context(), challenge)
	if err != nil {
		s.fail(w, err)
		return
	}
	u := currentUser(r)
	v := &appScalesView{Invalid: out.Invalid}
	status := http.StatusOK
	switch {
	case out.Invalid:
		status = http.StatusBadRequest
	case out.SignIn || u == nil:
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	default:
		hs, err := s.api.Households(r.Context(), u.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		for _, h := range hs.Households {
			if h.Owner {
				// The challenge was checked by the backend: base64url, safe in a query.
				v.Households = append(v.Households, appSetupLink{Name: h.Name, Href: householdPath(u.ID, h.ID) + "/setup?app=" + challenge})
			}
		}
	}
	s.render(w, "app_scales.html", status, pageData{Title: "Set up a scale · DexaFix", User: u, AppScales: v})
}
