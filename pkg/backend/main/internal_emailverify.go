package mainbackend

import (
	"errors"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

const emailConfirmedMessage = "Your e-mail address is confirmed. Sign in to continue."

func (s *Backend) internalEmailVerifyRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix
	mux.HandleFunc("GET "+p+"/pages/email/confirm", s.internalEmailPage)
	mux.HandleFunc("POST "+p+"/auth/email/resend", s.internalEmailResend)
	mux.HandleFunc("POST "+p+"/auth/email/confirm", s.internalEmailConfirm)
	mux.HandleFunc("POST "+p+"/admin/verify-email", s.internalAdmin(s.internalAdminVerifyEmail))
	mux.HandleFunc("POST "+p+"/admin/users/{id}/email-confirm", s.internalAdmin(s.internalAdminConfirmEmail))
}

func emailStepPage(w http.ResponseWriter, v apiclient.EmailStep) {
	internalJSON(w, http.StatusOK, v)
}

// heldAccount is the account of a sign-in that waits for its address, from the cookie. It answers
// the request itself when there is none, or nothing left to wait for.
func (s *Backend) heldAccount(w http.ResponseWriter, r *http.Request) (models.User, bool) {
	var st emailState
	c, err := r.Cookie(emailCookie)
	if err == nil {
		if _, _, ok := s.openValue(sealEmail, c.Value, &st); !ok {
			st.UID = 0
		}
	}
	if st.UID == 0 {
		emailStepPage(w, apiclient.EmailStep{Redirect: "/"})
		return models.User{}, false
	}
	u, err := s.store.GetUser(r.Context(), st.UID)
	if errors.Is(err, store.ErrNotFound) {
		emailStepPage(w, apiclient.EmailStep{Redirect: "/"})
		return u, false
	}
	if err != nil {
		internalError(w, err)
		return u, false
	}
	if u.EmailVerifiedAt != nil {
		setEmailCookie(w, r, "", -1)
		emailStepPage(w, apiclient.EmailStep{Redirect: flashPath("/", emailConfirmedMessage)})
		return u, false
	}
	return u, true
}

func (s *Backend) internalEmailPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.heldAccount(w, r); ok {
		emailStepPage(w, apiclient.EmailStep{Mode: "waiting"})
	}
}

func (s *Backend) internalEmailResend(w http.ResponseWriter, r *http.Request) {
	u, ok := s.heldAccount(w, r)
	if !ok {
		return
	}
	// Other failures are logged and not told: the page says what to do when nothing arrives.
	if errors.Is(s.sendEmailConfirmation(r, u), errVerifyThrottled) {
		emailStepPage(w, apiclient.EmailStep{Mode: "waiting", Error: "Too many e-mails. Please wait a few minutes and try again.", Status: http.StatusTooManyRequests})
		return
	}
	emailStepPage(w, apiclient.EmailStep{Mode: "waiting", Notice: "We sent the e-mail again."})
}

// internalEmailConfirm uses a link up. It signs nobody in.
func (s *Backend) internalEmailConfirm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.limiter.Blocked(ctx, ipKey(r), maxIPFail) {
		emailStepPage(w, apiclient.EmailStep{Mode: "invalid", Error: "Too many attempts. Please wait a few minutes.", Status: http.StatusTooManyRequests})
		return
	}
	var (
		u   models.User
		err = store.ErrNotFound
	)
	if token := r.Header.Get(apiclient.HeaderEmailToken); token != "" && len(token) <= 128 {
		u, err = s.store.ConfirmEmail(ctx, hashToken(token))
	}
	if errors.Is(err, store.ErrNotFound) {
		s.limiter.Fail(ctx, ipKey(r))
		emailStepPage(w, apiclient.EmailStep{Mode: "invalid", Status: http.StatusNotFound})
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	s.auditAs(r, u.ID, u.ID, auditEmailConfirmed, "")
	setEmailCookie(w, r, "", -1)
	if me := currentUser(r); me != nil && me.ID == u.ID { // somebody who changed their address while signed in
		emailStepPage(w, apiclient.EmailStep{Redirect: settingsPath(u.ID, "Your e-mail address is confirmed.")})
		return
	}
	emailStepPage(w, apiclient.EmailStep{Redirect: flashPath("/", emailConfirmedMessage)})
}

func (s *Backend) internalAdminVerifyEmail(w http.ResponseWriter, r *http.Request, _ models.User) {
	var in struct{ Enabled bool }
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Enabled {
		if l := s.cfg(); l.mailer == nil || l.baseURL == nil {
			adminMsg(w, "Set up e-mail and the base URL first: without them nobody can confirm an address.")
			return
		}
		if err := s.store.PutSetting(ctx, settingVerifyEmail, valueEnabled); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, 0, auditSettingChanged, "verify_email=on")
		adminMsg(w, "Confirmed e-mail addresses are now required.")
		return
	}
	if err := s.store.DeleteSetting(ctx, settingVerifyEmail); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditSettingChanged, "verify_email=off")
	adminMsg(w, "Confirmed e-mail addresses are no longer required.")
}

func (s *Backend) internalAdminConfirmEmail(w http.ResponseWriter, r *http.Request, _ models.User) {
	t, ok := s.internalTarget(w, r)
	if !ok {
		return
	}
	if t.Email == "" {
		adminMsg(w, t.Username+" has no e-mail address.")
		return
	}
	if err := s.store.SetEmailVerified(r.Context(), t.ID, t.Email); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, t.ID, auditEmailConfirmedByAdmin, "")
	adminMsg(w, "The e-mail address of "+t.Username+" is marked as confirmed.")
}
