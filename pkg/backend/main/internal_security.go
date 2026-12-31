package mainbackend

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/timezones"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Internal endpoints for the account section of the settings page: profile, password, access
// tokens, linked accounts, and signing out.

func (s *Backend) internalSecurityRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}"
	mux.HandleFunc("POST "+p+"/profile", s.internalUser(s.internalProfileSave))
	mux.HandleFunc("POST "+p+"/password", s.internalUser(s.internalPasswordChange))
	mux.HandleFunc("POST "+p+"/tokens", s.internalUser(s.internalTokenCreate))
	mux.HandleFunc("DELETE "+p+"/tokens/{item}", s.internalUser(s.internalTokenDelete))
	mux.HandleFunc("DELETE "+p+"/identities/{provider}", s.internalUser(s.internalIdentityUnlink))
	mux.HandleFunc("DELETE "+apiclient.Prefix+"/session", s.internalLogout)
}

// internalConfirmPassword is confirmPassword for the internal API. It reports whether to go on; if
// not, the answer has been written.
func (s *Backend) internalConfirmPassword(w http.ResponseWriter, r *http.Request, u models.User, current string) bool {
	if r.PostForm == nil {
		r.PostForm = map[string][]string{}
	}
	r.PostForm.Set("current", current)                // checkReauth reads the password from the form field
	ok, status, msg, err := s.checkReauth(r, u, true) // no password: the session must be recent
	switch {
	case err != nil:
		internalError(w, err)
		return false
	case !ok:
		code := apiclient.CodeInvalid
		if status == http.StatusTooManyRequests {
			code = apiclient.CodeThrottled
		}
		internalFail(w, status, code, msg)
		return false
	}
	return true
}

// profileInvalid says which part of the profile was refused: the username or the names.
func profileInvalid(err error) string {
	if strings.Contains(err.Error(), "username") {
		return usernameRule
	}
	if strings.Contains(err.Error(), "height") {
		return "Height must be between 50 and 280 cm."
	}
	return "First and last name can have at most 64 characters, without control characters."
}

const birthDateInvalid = "Birth date must be a real date (YYYY-MM-DD), not in the future and at most 120 years ago."

// parseBirthDate reads a birth date as typed. Empty means none (nil). It reports false for anything
// that is not a date, is in the future or gives an age outside minAge (minAgeYears for an account,
// minProfileAge for a profile) to maxAgeYears.
func parseBirthDate(raw string, minAge int, now time.Time) (*time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	now = now.Truncate(24 * time.Hour) // whole days, so the day of the 120th birthday still counts
	t, err := time.Parse("2006-01-02", raw)
	if err != nil || t.After(now) {
		return nil, false
	}
	if t.AddDate(minAge, 0, 0).After(now) || t.AddDate(maxAgeYears, 0, 0).Before(now) {
		return nil, false
	}
	return &t, true
}

// sameBirthDate compares two optional birth dates by day.
func sameBirthDate(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

const sexInvalid = "Sex must be male, female or intersex."

func (s *Backend) internalProfileSave(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.Profile
	if !internalDecode(w, r, &in) {
		return
	}
	invalid := func(msg string) { internalFail(w, http.StatusUnprocessableEntity, apiclient.CodeInvalid, msg) }
	email, ok := parseEmail(in.Email)
	if !ok {
		invalid("Please enter a valid e-mail address.")
		return
	}
	if email != u.Email && !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	timezone := u.Timezone
	if raw := strings.TrimSpace(in.Timezone); raw != "" {
		var err error
		if timezone, err = timezones.Parse(raw); err != nil {
			invalid(err.Error())
			return
		}
	}
	var height *float64
	if raw := strings.TrimSpace(in.HeightCm); raw != "" {
		v, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", "."), 64)
		if err != nil || !(v >= minHeightCm && v <= maxHeightCm) { // written so that NaN fails too
			internalJSON(w, http.StatusUnprocessableEntity, apiclient.Error{Status: http.StatusUnprocessableEntity, Code: apiclient.CodeInvalid,
				Message: "Height must be between 50 and 280 cm.", MessageID: apiclient.MessageHeightRange,
				Args: []string{strconv.Itoa(minHeightCm), strconv.Itoa(maxHeightCm)}})
			return
		}
		height = &v
	}
	birth, ok := parseBirthDate(in.BirthDate, minAgeYears, time.Now().UTC())
	if !ok {
		invalid(birthDateInvalid)
		return
	}
	if !models.ValidSex(in.Sex) {
		invalid(sexInvalid)
		return
	}
	// Read before anything is stored: a new address has to be confirmed while the setting is on.
	confirm := false
	if email != u.Email {
		var err error
		if confirm, err = s.emailVerificationRequired(r.Context()); err != nil {
			internalError(w, err)
			return
		}
	}
	switch err := s.store.UpdateUserProfile(r.Context(), u.ID, in.Username, in.FirstName, in.LastName, email, height); {
	case errors.Is(err, store.ErrUsernameTaken):
		invalid(usernameTaken)
	case errors.Is(err, store.ErrExists):
		invalid("Another account already uses that e-mail address.")
	case errors.Is(err, store.ErrInvalid):
		invalid(profileInvalid(err))
	case err != nil:
		internalError(w, err)
	default:
		if email != u.Email {
			s.forgetResets(r.Context(), u.ID) // links made for the old address must not work
		}
		if !sameBirthDate(birth, u.BirthDate) {
			if err := s.store.UpdateUserBirthDate(r.Context(), u.ID, birth); err != nil {
				internalError(w, err)
				return
			}
		}
		if in.Sex != u.Sex {
			if err := s.store.UpdateUserSex(r.Context(), u.ID, in.Sex); err != nil {
				internalError(w, err)
				return
			}
		}
		if timezone != u.Timezone {
			if err := s.store.UpdateUserTimezone(r.Context(), u.ID, timezone); err != nil {
				internalError(w, err)
				return
			}
		}
		s.audit(r, u.ID, auditProfile, "")
		if !confirm {
			internalJSON(w, http.StatusNoContent, nil)
			return
		}
		u.Email = email
		msg := "Profile saved. We sent a link to your new e-mail address to confirm it."
		if err := s.sendEmailConfirmation(r, u); err != nil {
			msg = "Profile saved. We could not send a confirmation e-mail now; you get one at your next sign-in."
			if u.IsAdmin() { // no sign-in of an administrator waits for it
				msg = "Profile saved. We could not send a confirmation e-mail to your new address."
			}
		}
		internalJSON(w, http.StatusOK, apiclient.ProfileResult{Message: msg})
	}
}

func (s *Backend) internalPasswordChange(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.PasswordChange
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if !s.passwordEnabled(ctx) {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "Signing in with a password is turned off.")
		return
	}
	if !s.internalConfirmPassword(w, r, u, in.Current) { // changing a password needs the current one
		return
	}
	if msg := validatePassword(in.Password, in.Confirm); msg != "" {
		internalFail(w, http.StatusUnprocessableEntity, apiclient.CodeInvalid, msg)
		return
	}
	// A changed password signs out everywhere else and revokes API tokens, which would otherwise
	// keep working for whoever stole the old session. The sessions go first: if that fails the
	// password stays as it was, and it is never changed while the old sessions could be used.
	if err := s.endUserAccess(ctx, u.ID); err != nil {
		internalError(w, err)
		return
	}
	if err := s.setPassword(ctx, u.ID, in.Password); err != nil {
		internalError(w, err)
		return
	}
	// Somebody who signed in with the old password between the first delete and the write has a
	// session that would outlive the change: end those too, before the new session is made.
	if err := s.endUserAccess(ctx, u.ID); err != nil {
		internalError(w, err)
		return
	}
	if err := s.store.DeleteUserAccessTokens(ctx, u.ID); err != nil {
		internalError(w, err)
		return
	}
	if err := s.startSession(w, r, u.ID, models.ProviderLocal); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditPasswordChanged, "")
	// The old session is gone, so the page cannot be fetched again with the visitor's cookie.
	pg, err := s.settingsPageData(r, u)
	if err != nil {
		internalError(w, err)
		return
	}
	internalJSON(w, http.StatusOK, pg)
}

func (s *Backend) internalTokenCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	var in apiclient.NewTokenRequest
	if !internalDecode(w, r, &in) {
		return
	}
	if !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	invalid := func(msg string) { internalFail(w, http.StatusUnprocessableEntity, apiclient.CodeInvalid, msg) }
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > maxTokenNameLen {
		invalid("Please give the token a name of 1-64 characters.")
		return
	}
	t := models.AccessToken{UserID: u.ID, Name: name}
	if days := in.Expires; days != "" && days != "never" {
		n, err := strconv.Atoi(days)
		if err != nil || n < 1 || n > 3650 {
			invalid("Please choose a valid expiry.")
			return
		}
		exp := time.Now().UTC().AddDate(0, 0, n)
		t.ExpiresAt = &exp
	}
	token := tokenPrefix + randomHex(32)
	t.Prefix, t.Hash = token[:tokenPrefixShown], hashToken(token)
	if err := s.store.CreateAccessToken(r.Context(), &t); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditTokenCreated, t.Prefix)
	internalJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Backend) internalTokenDelete(w http.ResponseWriter, r *http.Request, u models.User) {
	id, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	if err := s.store.DeleteAccessToken(r.Context(), u.ID, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditTokenRevoked, "")
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalIdentityUnlink(w http.ResponseWriter, r *http.Request, u models.User) {
	var in struct{ Current string }
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	provider := r.PathValue("provider")
	answer := func(msg string) { internalJSON(w, http.StatusOK, map[string]string{"message": msg}) }
	// Removing the password with a stolen session would let the session stand in for it afterwards
	// (checkReauth), so unlinking asks for the password, like removing a passkey.
	if !s.internalConfirmPassword(w, r, u, in.Current) {
		return
	}
	if provider == models.ProviderPasskey {
		answer("Remove passkeys in the Passkeys section.")
		return
	}
	mine, err := s.store.UserProviders(ctx, u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	if !s.keepsSignIn(ctx, mine, provider) {
		answer("Add another way to sign in before unlinking this account.")
		return
	}
	if err := s.store.DeleteIdentity(ctx, u.ID, provider); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, u.ID, auditIdentityUnlinked, provider)
	answer("Account unlinked.")
}

// internalLogout ends the visitor's session and clears the cookie.
func (s *Backend) internalLogout(w http.ResponseWriter, r *http.Request) {
	if u := currentUser(r); u != nil {
		s.audit(r, u.ID, auditLogout, "")
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.sessions.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			internalError(w, err)
			return
		}
	}
	clearSessionCookie(w, r)
	internalJSON(w, http.StatusNoContent, nil)
}
