package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Confirmed e-mail addresses. While an administrator requires them, somebody who proved who they are
// but not that their address is theirs gets no session (completeSignIn): they get a link by e-mail,
// and a sealed cookie that only allows asking for that mail again. Administrators are exempt, so
// that nobody can lock themselves out, and so is an account without an address.

const (
	settingVerifyEmail = "auth.verify_email"

	emailConfirmPath = "/email/confirm"
	emailCookie      = "dexafix_email"
	sealEmail        = "email-confirm"
	emailCookieTTL   = time.Hour
	emailConfirmTTL  = 24 * time.Hour

	maxVerifyIP   = 10 // confirmation e-mails per client address within the failure window
	maxVerifyAddr = 3  // confirmation e-mails per e-mail address within the failure window
	maxVerifyDay  = 10 // confirmation e-mails one account causes in a day

	auditEmailConfirmRequested = "email_confirm_requested"
	auditEmailConfirmSent      = "email_confirm_sent"
	auditEmailConfirmed        = "email_confirmed"
	auditEmailConfirmedByAdmin = "email_confirmed_by_admin"
)

// emailState is what the cookie of a held sign-in carries.
type emailState struct {
	UID int64 `json:"u"`
}

var (
	errVerifyThrottled = errors.New("too many confirmation e-mails")
	errVerifyNoMail    = errors.New("a confirmation e-mail cannot be sent")
)

// emailVerificationRequired reports whether the administrator requires confirmed addresses. An
// error means that nothing is known: the caller must refuse.
func (s *Backend) emailVerificationRequired(ctx context.Context) (bool, error) {
	v, err := s.settingOrEmpty(ctx, settingVerifyEmail)
	return v == valueEnabled, err
}

// emailBlocks reports whether this account may not sign in until it confirms its address.
func (s *Backend) emailBlocks(ctx context.Context, u models.User) (bool, error) {
	if u.IsAdmin() || u.Email == "" || u.EmailVerifiedAt != nil {
		return false, nil
	}
	return s.emailVerificationRequired(ctx)
}

// holdForEmail answers a sign-in that has to wait for the address: it sends the link and returns the
// page that says so.
func (s *Backend) holdForEmail(w http.ResponseWriter, r *http.Request, u models.User) string {
	// A mail that could not be sent is logged; the page offers to send it again.
	_ = s.sendEmailConfirmation(r, u)
	sealed, _, _ := s.sealValue(sealEmail, emailState{UID: u.ID}, emailCookieTTL) // cannot fail: a plain struct
	setEmailCookie(w, r, sealed, int(emailCookieTTL.Seconds()))
	return emailConfirmPath
}

func setEmailCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: emailCookie, Value: value, Path: "/email/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isSecure(r),
	})
}

// sendEmailConfirmation makes a link for the account's address and sends it in the background. The
// link is built from the configured base URL only.
func (s *Backend) sendEmailConfirmation(r *http.Request, u models.User) error {
	ctx := r.Context()
	l := s.cfg()
	if l.mailer == nil || l.baseURL == nil {
		log.Warn().Int64("user", u.ID).Msg("no confirmation e-mail: the mail server or the base URL is not set")
		return errVerifyNoMail
	}
	if !s.limiter.Attempt(ctx, "verify-ip:"+ipKey(r), maxVerifyIP) || !s.limiter.Attempt(ctx, "verify-addr:"+hashToken(u.Email), maxVerifyAddr) {
		return errVerifyThrottled
	}
	// The window above is short: reserve daily quota before handing off the mail.
	requested := models.AuditEvent{ActorID: &u.ID, TargetID: &u.ID, Action: auditEmailConfirmRequested, IP: clientIP(r)}
	if added, err := s.store.AddAuditEventCapped(ctx, &requested, store.AuditCap{Since: time.Now().Add(-deviceDay), Max: maxVerifyDay}); err != nil {
		return err
	} else if !added {
		return errVerifyThrottled
	}
	token := randomHex(32)
	if err := s.store.CreateEmailVerification(ctx, hashToken(token), u.ID, u.Email, time.Now().Add(emailConfirmTTL)); err != nil {
		log.Error().Err(err).Int64("user", u.ID).Msg("could not store the confirmation link")
		return err
	}
	link := l.baseURL.Scheme + "://" + l.baseURL.Host + emailConfirmPath + "?t=" + url.QueryEscape(token)
	m := l.mailer
	s.bg.Start(func() {
		ctx, cancel := context.WithTimeout(s.bg.Ctx, 40*time.Second)
		defer cancel()
		subject, body := confirmMail(link)
		if err := m.Send(ctx, u.Email, subject, body); err != nil {
			log.Warn().Err(err).Int64("user", u.ID).Msg("could not send the confirmation e-mail")
			return
		}
		s.auditBackground(u.ID, auditEmailConfirmSent, "")
	})
	return nil
}

func confirmMail(link string) (subject, body string) {
	return "Confirm your e-mail address for DexaFix",
		"Hello,\n\n" +
			"To confirm that this e-mail address is yours, open this link within 24 hours:\n\n" + link + "\n\n" +
			"If you did not make a DexaFix account, ignore this e-mail: somebody else may have used your address.\n"
}

// proveByProvider marks the address as confirmed when a sign-in provider vouched for exactly it. A
// failure only leaves it unconfirmed.
func (s *Backend) proveByProvider(ctx context.Context, u *models.User, claims map[string]any) {
	email := verifiedEmail(claims)
	if email == "" || u.EmailVerifiedAt != nil || email != models.NormalizeEmail(u.Email) {
		return
	}
	if err := s.store.SetEmailVerified(ctx, u.ID, email); err != nil {
		log.Warn().Err(err).Int64("user", u.ID).Msg("could not mark the address from the provider as confirmed")
		return
	}
	now := time.Now()
	u.EmailVerifiedAt = &now
}

// removeUnprovenSignIns drops the passkeys and linked providers of an account whose address is not
// confirmed, while confirmed addresses are required. An administrator is exempt from that.
func (s *Backend) removeUnprovenSignIns(r *http.Request, u models.User) error {
	ctx := r.Context()
	if wait, err := s.emailBlocks(ctx, u); err != nil || !wait {
		return err
	}
	passkeys, err := s.store.ListPasskeys(ctx, u.ID)
	if err != nil {
		return err
	}
	for _, p := range passkeys {
		if err := s.store.DeletePasskey(ctx, u.ID, p.CredentialID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		s.audit(r, u.ID, auditPasskeyRemoved, "unconfirmed address")
	}
	identities, err := s.store.ListUserIdentities(ctx, u.ID)
	if err != nil {
		return err
	}
	for _, i := range identities {
		if i.Provider == models.ProviderLocal {
			continue
		}
		if err := s.store.DeleteIdentity(ctx, u.ID, i.Provider); err != nil {
			return err
		}
		s.audit(r, u.ID, auditIdentityUnlinked, i.Provider)
	}
	return nil
}
