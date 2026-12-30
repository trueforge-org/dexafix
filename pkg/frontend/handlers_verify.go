package frontend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Confirmed e-mail addresses: the page of a sign-in that waits for one, and the page of the link in
// the e-mail. Opening the link only shows a button, so that a mail scanner does not use it up.

const emailConfirmPath = "/email/confirm"

// verifyView is the data of the confirmation pages.
type verifyView struct {
	Mode   string // "waiting", "confirm" or "invalid"
	Notice string
	Error  string
	Token  string
}

func (s *Frontend) verifyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+emailConfirmPath, s.emailConfirmPage)
	mux.HandleFunc("POST "+emailConfirmPath, s.emailConfirm)
	mux.HandleFunc("POST "+emailConfirmPath+"/resend", s.emailResend)
	mux.HandleFunc("POST /admin/verify-email", s.admin(s.adminVerifyEmail))
	mux.HandleFunc("POST /admin/users/{id}/email-confirm", s.admin(s.adminConfirmEmail))
}

func (s *Frontend) renderVerify(w http.ResponseWriter, v verifyView, status int) {
	w.Header().Set("Referrer-Policy", "no-referrer") // the link carries the secret in its query
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "email_confirm.html", status, pageData{Title: "Confirm your e-mail · DexaFix", Verify: &v})
}

func (s *Frontend) emailStep(w http.ResponseWriter, r *http.Request, o apiclient.EmailStep, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	if o.Redirect != "" {
		http.Redirect(w, r, o.Redirect, http.StatusSeeOther)
		return
	}
	status := o.Status
	if status == 0 {
		status = http.StatusOK
	}
	s.renderVerify(w, verifyView{Mode: o.Mode, Notice: o.Notice, Error: o.Error}, status)
}

func (s *Frontend) emailConfirmPage(w http.ResponseWriter, r *http.Request) {
	if token := r.URL.Query().Get("t"); token != "" {
		s.renderVerify(w, verifyView{Mode: "confirm", Token: token}, http.StatusOK)
		return
	}
	o, err := s.api.EmailConfirmPage(r.Context())
	s.emailStep(w, r, o, err)
}

func (s *Frontend) emailConfirm(w http.ResponseWriter, r *http.Request) {
	o, err := s.api.EmailConfirm(r.Context(), r.PostFormValue("t"))
	s.emailStep(w, r, o, err)
}

func (s *Frontend) emailResend(w http.ResponseWriter, r *http.Request) {
	o, err := s.api.EmailResend(r.Context())
	s.emailStep(w, r, o, err)
}

func (s *Frontend) adminVerifyEmail(w http.ResponseWriter, r *http.Request, _ models.User) {
	res, err := s.api.AdminVerifyEmail(r.Context(), r.PostFormValue("enabled") == "1")
	s.adminDone(w, r, adminSignInPath, res, err)
}

func (s *Frontend) adminConfirmEmail(w http.ResponseWriter, r *http.Request, _ models.User) {
	id, ok := targetID(w, r)
	if !ok {
		return
	}
	res, err := s.api.AdminConfirmEmail(r.Context(), id)
	s.adminDone(w, r, adminUserPath(id), res, err)
}
