package mainbackend

// The consent page of the phone app's sign-in, and the way back to it after signing in.

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

const (
	appCallback = "dexafix://signed-in?"

	sealReturn = "return-to"
	returnTTL  = 10 * time.Minute

	maxDeviceNameRunes = 64
)

var (
	challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	statePattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// validDeviceName reports whether a phone's name can be shown: 1 to 64 characters, not blank, with
// nothing that could make it read as something else (control and text direction characters).
func validDeviceName(name string) bool {
	// A byte that is not text reads as utf8.RuneError, here or after a trip through JSON.
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= maxDeviceNameRunes &&
		strings.IndexFunc(name, func(r rune) bool {
			return r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
		}) < 0
}

func validAppRequest(a apiclient.AppRequest) bool {
	return challengePattern.MatchString(a.Challenge) && statePattern.MatchString(a.State) && validDeviceName(a.Device)
}

// returnPath is where to go after signing in: the consent page with its checked parameters and
// nothing else, never an address somebody sent.
func returnPath(a apiclient.AppRequest) (string, bool) {
	if !validAppRequest(a) {
		return "", false
	}
	return "/app/authorize?" + url.Values{"challenge": {a.Challenge}, "state": {a.State}, "device": {a.Device}}.Encode(), true
}

func (s *Backend) keepReturn(w http.ResponseWriter, r *http.Request, a apiclient.AppRequest) {
	v, _, err := s.sealValue(sealReturn, a, returnTTL)
	must.Do(err) // three strings can always be encoded
	http.SetCookie(w, &http.Cookie{Name: apiclient.ReturnCookie, Value: v, Path: "/", MaxAge: int(returnTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isSecure(r)})
}

// takeReturn reads the way back of the request and clears its cookie, so it is followed once.
func (s *Backend) takeReturn(w http.ResponseWriter, r *http.Request) (string, bool) {
	c, err := r.Cookie(apiclient.ReturnCookie)
	if err != nil {
		return "", false
	}
	http.SetCookie(w, &http.Cookie{Name: apiclient.ReturnCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isSecure(r)})
	var a apiclient.AppRequest
	if _, _, ok := s.openValue(sealReturn, c.Value, &a); !ok {
		return "", false
	}
	return returnPath(a)
}

func (s *Backend) internalAppRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix
	mux.HandleFunc("GET "+p+"/pages/app-authorize", s.internalAppConsent)
	mux.HandleFunc("POST "+p+"/app/authorize", s.internalUser(s.internalAppDecide))
	mux.HandleFunc("POST "+p+"/app/return", s.internalUser(func(w http.ResponseWriter, r *http.Request, _ models.User) {
		target, _ := s.takeReturn(w, r)
		internalJSON(w, http.StatusOK, map[string]string{"target": target})
	}))
}

// requestSessionHash is the hash of the session of a signed-in request, as the sessions are stored.
func requestSessionHash(r *http.Request) string {
	var token string
	if c, err := r.Cookie(sessionCookie); err == nil {
		token = c.Value
	}
	return hashToken(token)
}

// appConfirmation says what a signed-in person has to do to approve: nothing more after a recent
// sign-in; otherwise their password (and a code, with two-step verification), or, without a
// password, signing in again.
func (s *Backend) appConfirmation(r *http.Request, u models.User) (apiclient.AppConsent, error) {
	var out apiclient.AppConsent
	sess, err := s.sessions.GetSession(r.Context(), requestSessionHash(r))
	if err != nil {
		return out, err
	}
	if time.Since(sess.CreatedAt) <= reauthWindow {
		return out, nil
	}
	_, hasPassword, err := s.localPassword(r.Context(), u.ID)
	if err != nil {
		return out, err
	}
	if !hasPassword {
		out.SignInAgain = true
		return out, nil
	}
	out.NeedPassword = true
	out.NeedCode, err = s.hasTwoFactor(r.Context(), u.ID)
	return out, err
}

func (s *Backend) internalAppConsent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	a := apiclient.AppRequest{Challenge: q.Get("challenge"), State: q.Get("state"), Device: q.Get("device")}
	if !validAppRequest(a) {
		internalJSON(w, http.StatusOK, apiclient.AppConsent{Invalid: true})
		return
	}
	u := currentUser(r)
	if u == nil {
		s.keepReturn(w, r, a)
		internalJSON(w, http.StatusOK, apiclient.AppConsent{SignIn: true})
		return
	}
	s.takeReturn(w, r) // arrived: a way back that is still around would only surprise later
	out, err := s.appConfirmation(r, *u)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) internalAppDecide(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.AppDecision
	if !internalDecode(w, r, &in) {
		return
	}
	if !validAppRequest(in.AppRequest) {
		internalJSON(w, http.StatusOK, apiclient.AppConsent{Invalid: true})
		return
	}
	answer := func(v url.Values) {
		v.Set("state", in.State)
		internalJSON(w, http.StatusOK, apiclient.AppConsent{Callback: appCallback + v.Encode()})
	}
	switch in.Action {
	case apiclient.AppDeny:
		answer(url.Values{"error": {"access_denied"}})
		return
	case apiclient.AppSignInAgain:
		s.keepReturn(w, r, in.AppRequest)
		if err := s.sessions.DeleteSession(r.Context(), requestSessionHash(r)); err != nil {
			internalError(w, err)
			return
		}
		s.audit(r, u.ID, auditLogout, "")
		clearSessionCookie(w, r)
		internalJSON(w, http.StatusOK, apiclient.AppConsent{SignIn: true})
		return
	case apiclient.AppAllow:
	default:
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "unknown action")
		return
	}
	need, err := s.appConfirmation(r, u)
	if err != nil {
		internalError(w, err)
		return
	}
	refuse := func(status int, msg string) {
		need.Status, need.Error = status, msg
		internalJSON(w, http.StatusOK, need)
	}
	if need.SignInAgain {
		refuse(http.StatusForbidden, "Sign in again to make this change.")
		return
	}
	if need.NeedPassword {
		r.PostForm = url.Values{"current": {in.Password}} // checkReauth reads the password from the form field
		ok, status, msg, err := s.checkReauth(r, u, true)
		if err != nil {
			internalError(w, err)
			return
		}
		if !ok {
			refuse(status, msg)
			return
		}
	}
	if need.NeedCode {
		if s.secondFactorRefused(r, u.ID) {
			s.audit(r, u.ID, auditSecondFactorThrottled, models.ScopeApp)
			refuse(http.StatusTooManyRequests, "Too many wrong codes. Please wait a few minutes.")
			return
		}
		good, _, err := s.verifySecondFactor(r.Context(), u.ID, in.Code)
		if err != nil {
			internalError(w, err)
			return
		}
		if !good {
			s.limiter.Fail(r.Context(), ipKey(r))
			s.audit(r, u.ID, auditSecondFactorFailed, models.ScopeApp)
			refuse(http.StatusUnauthorized, secondFactorMessage)
			return
		}
		s.limiter.Reset(r.Context(), mfaKey(u.ID))
	}
	code, _, err := s.sealValue(sealAppCode, appCode{UID: u.ID, Challenge: in.Challenge, Device: in.Device, Session: requestSessionHash(r)}, appCodeTTL)
	must.Do(err) // a number and strings can always be encoded
	answer(url.Values{"code": {code}})
}
