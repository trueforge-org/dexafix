package mainbackend

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/mailer"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// Shares give the account with an e-mail address read access to another person's health metrics
// (docs/developer/42-sharing-design.md). This file holds what the routes share: the limits, the
// e-mail, the dates and the small views.

const (
	// shareLife is how long a pending share waits for an answer after it was last sent.
	shareLife = 30 * 24 * time.Hour
	// sharePurgeAge is how long an expired, ended or declined share is still listed.
	sharePurgeAge = 30 * 24 * time.Hour
	// maxShareMails is how many invitations and resends one owner sends in a day.
	maxShareMails = 10
	// maxShareAddrMails is how many of them one address gets in a day, over all owners.
	maxShareAddrMails = 3
	// maxSharePairMails is how many of those one owner sends it, so that one cannot use them all up.
	maxSharePairMails = 2
	// shareMailWait bounds handing a message to the mailer.
	shareMailWait = 40 * time.Second

	sharePagePath = "/share"
	// shareCookie remembers the link that somebody who is not signed in opened.
	shareCookie    = "dexafix_share"
	shareCookieTTL = time.Hour
	sealShareLink  = "share-link"

	maxShareNameRunes = 80
)

// Audit actions of the shares. The detail holds the number of the share, never an address. The
// action share.mail counts the e-mails against the daily limits; its detail is a keyed hash of the
// address.
const (
	auditShareCreate  = "share.create"
	auditShareUpdate  = "share.update"
	auditShareRevoke  = "share.revoke"
	auditShareResend  = "share.resend"
	auditShareAccept  = "share.accept"
	auditShareDecline = "share.decline"
	auditShareLeave   = "share.leave"
	auditShareView    = "share.view"
	auditShareMail    = "share.mail"
)

func init() {
	for k, v := range map[string]string{
		auditShareCreate: "Health metrics shared", auditShareUpdate: "Share changed", auditShareRevoke: "Share revoked",
		auditShareResend: "Share invitation sent again", auditShareAccept: "Share accepted", auditShareDecline: "Share declined",
		auditShareLeave: "Share removed by its recipient", auditShareView: "Shared metrics viewed", auditShareMail: "Share e-mail sent",
	} {
		auditLabels[k] = v
	}
}

const (
	shareOwnAddressMsg = "That is your own address."
	shareNoMailMsg     = "This server cannot send e-mail now, so nothing new can be shared. Ask an administrator."
	shareNoWorkerMsg   = "No mail worker is running, so the invitation cannot be sent. Ask an administrator."
	shareMailFailedMsg = "The invitation could not be sent. Try again later."
	shareExistsMsg     = "You already share with that address, or it declined not long ago."
	shareTooManyMsg    = "You have too many unanswered shares. Revoke one, or wait for an answer."
	shareLimitMsg      = "You cannot send more invitations to that address, or today. Try again tomorrow."
)

func shareDetail(id int64) string { return "share=" + strconv.FormatInt(id, 10) }

// auditShare records what a recipient, or somebody with a link, did to the share of another person.
// The owner reads this in their own activity, so the visitor's address is left out.
func (s *Backend) auditShare(ctx context.Context, actor, owner int64, action string, id int64) {
	e := models.AuditEvent{TargetID: &owner, Action: action, Detail: shareDetail(id)}
	if actor != 0 {
		e.ActorID = &actor
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.AddAuditEvent(ctx, &e); err != nil {
		log.Error().Err(err).Str("action", action).Msg("audit log write failed")
	}
}

// settingShareSignup lets the invitation of a share open an account while new accounts are closed.
const settingShareSignup = "auth.share_signup"

// shareSignupOpen says whether the recipient of a share can make an account now.
func (s *Backend) shareSignupOpen(ctx context.Context) (bool, error) {
	if open, err := s.signupOpen(ctx); err != nil || open {
		return open, err
	}
	v, err := s.settingOrEmpty(ctx, settingShareSignup)
	return v == valueEnabled, err
}

// signupAllowed says whether an account can be made for the address now: accounts are open, or the
// visitor opened the link of a share for exactly this address and the administrator lets those in.
func (s *Backend) signupAllowed(r *http.Request, email string) (bool, error) {
	ctx := r.Context()
	if open, err := s.signupOpen(ctx); err != nil || open {
		return open, err
	}
	sh, ok := s.rememberedShare(r)
	if !ok || sh.SignedUpAt != nil || email == "" || models.NormalizeEmail(email) != sh.Email {
		return false, nil
	}
	return s.shareSignupOpen(ctx)
}

// noteShareSignup records that the remembered link made an account for the address.
func (s *Backend) noteShareSignup(r *http.Request, email string) {
	sh, ok := s.rememberedShare(r)
	if !ok || models.NormalizeEmail(email) != sh.Email {
		return
	}
	if err := s.store.MarkShareSignedUp(r.Context(), sh.ID); err != nil {
		log.Warn().Err(err).Msg("could not note that a share's link made an account")
	}
}

// arriveFromShare ends the memory of a link at a sign-in. When the account has the address the link
// was sent to, the address is theirs, and the answer is true: they go on to the share.
func (s *Backend) arriveFromShare(w http.ResponseWriter, r *http.Request, u *models.User) bool {
	if _, err := r.Cookie(shareCookie); err != nil {
		return false
	}
	sh, ok := s.rememberedShare(r)
	clearRememberedShare(w, r)
	if !ok || models.NormalizeEmail(u.Email) != sh.Email {
		return false
	}
	if u.EmailVerifiedAt == nil {
		if err := s.store.SetEmailVerified(r.Context(), u.ID, sh.Email); err != nil {
			log.Warn().Err(err).Int64("user", u.ID).Msg("could not record a confirmed address")
			return true
		}
		now := time.Now()
		u.EmailVerifiedAt = &now
	}
	return true
}

// shareNeedsProof says whether accepting a share needs a confirmed e-mail address.
func (s *Backend) shareNeedsProof(ctx context.Context) (bool, error) {
	return s.emailVerificationRequired(ctx)
}

// ---- the e-mail ----

// linkLike matches what a mail program may turn into a link.
var linkLike = regexp.MustCompile(`(?i)://|www[.。．｡]|[\p{L}\p{N}-][.。．｡]\p{L}`)

// cleanName removes what could change the layout or the direction of a mail's text, and shortens it.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, name)
	if runes := []rune(name); len(runes) > maxShareNameRunes {
		name = string(runes[:maxShareNameRunes])
	}
	return strings.TrimSpace(name)
}

// shareSenderName is how a mail names the person who shares: never anything that looks like a link.
func shareSenderName(u models.User) string {
	for _, n := range []string{cleanName(u.DisplayName()), cleanName(u.Username)} {
		if n != "" && !linkLike.MatchString(n) {
			return n
		}
	}
	return "A DexaFix user"
}

// shareMail is the e-mail of a share: the name of the sender and the link, and no metric, value or
// text of the sender.
func shareMail(sender, link string, hasAccount, canSignUp bool) (subject, body string) {
	var how string
	switch {
	case hasAccount:
		how = "Sign in and open this link to see the invitation:"
	case canSignUp:
		how = "To see it, make a DexaFix account with this e-mail address. Open this link to start:"
	default:
		how = "To see it, you need an account with this e-mail address: ask the administrator of this server for an account with this address. " +
			"Then open this link:"
	}
	return sender + " wants to share health data with you on DexaFix",
		"Hello,\n\n" + sender + " wants to share health data with you on DexaFix.\n\n" + how + "\n\n" + link + "\n\n" +
			"The invitation lapses in 30 days. If you do not want it, ignore this e-mail or open the link and decline.\n"
}

// sendShareMail hands the mail of a share to the mailer.
func (s *Backend) sendShareMail(r *http.Request, u models.User, email, token string, from shareFrom) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), shareMailWait)
	defer cancel()
	// Which text is used depends on the address. A failure to find out must not show: the answer
	// would tell whether the address has an account.
	_, err := s.store.GetUserByEmail(ctx, email)
	hasAccount := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Warn().Err(err).Msg("could not look up the recipient of a share")
	}
	canSignUp, err := s.shareSignupOpen(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("could not see whether sign-up is open")
	}
	subject, body := shareMail(shareSenderName(u), from.base.Scheme+"://"+from.base.Host+sharePagePath+"?t="+url.QueryEscape(token), hasAccount, canSignUp)
	return from.mailer.Send(ctx, email, subject, body)
}

// shareFrom is what an invitation is sent with, read at once so that a change of the settings
// halfway cannot take it away. base is the configured base URL: the link is never built from what
// the request says.
type shareFrom struct {
	base   *url.URL
	mailer mailer.Sender
}

// shareSender returns what invitations are sent with, and false when mail cannot be sent.
func (s *Backend) shareSender() (shareFrom, bool) {
	c := s.cfg()
	return shareFrom{base: c.baseURL, mailer: c.mailer}, c.mailer != nil && c.baseURL != nil
}

// shareCannotMail says that nothing can be sent. The status is not a 5xx, so that the message
// reaches the person.
func shareCannotMail(w http.ResponseWriter, msg string) {
	internalFail(w, http.StatusConflict, apiclient.CodeUnavailable, msg)
}

func shareMailFail(w http.ResponseWriter, err error) {
	log.Warn().Err(err).Msg("could not send the e-mail of a share")
	msg := shareMailFailedMsg
	if errors.Is(err, errNoWorker) {
		msg = shareNoWorkerMsg
	}
	shareCannotMail(w, msg)
}

// reserveShareMail counts an e-mail against the daily limits of the owner and of the address, in one
// record, and returns its id so that it can be taken back when nothing was sent. The limits are kept
// in the audit log, which lasts a day; the counter of failed attempts is emptied after minutes.
func (s *Backend) reserveShareMail(w http.ResponseWriter, r *http.Request, userID int64, email string) (int64, bool) {
	since := time.Now().Add(-deviceDay)
	e := models.AuditEvent{ActorID: &userID, Action: auditShareMail, Detail: "to=" + s.sealMAC("share-address", email), IP: clientIP(r)}
	added, err := s.store.AddAuditEventCapped(r.Context(), &e, store.AuditCap{Since: since, Max: maxShareMails,
		Also: []store.AuditCap{
			{Since: since, Max: maxShareAddrMails, SameDetail: true, AnyActor: true},
			{Since: since, Max: maxSharePairMails, SameDetail: true},
		}})
	switch {
	case err != nil:
		internalError(w, err)
	case !added:
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, shareLimitMsg)
	default:
		return e.ID, true
	}
	return 0, false
}

// ---- dates ----

// startOfDay is the first moment of the date (a UTC midnight) in loc.
func startOfDay(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.Date()
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	// Where the clocks skip midnight, Date may answer a moment of the day before.
	for calendarDate(t, loc).Before(date) {
		t = t.Add(time.Hour)
	}
	return t
}

// shareTerms reads what an owner chose: the metrics, the first day that is shared and the moment the
// share ends. A refusal is a message for the person.
func shareTerms(f apiclient.ShareForm, loc *time.Location, now time.Time) (sh models.Share, refusal string) {
	var ok bool
	if sh.Metrics, ok = models.NormalizeShareMetrics(f.Metrics); !ok {
		return sh, "Choose at least one thing to share."
	}
	today := calendarDate(now, loc)
	if f.Since != "" {
		d, err := time.Parse(dateLayout, f.Since)
		switch {
		case err != nil || d.Year() < 1900:
			return sh, "The start date is not a date."
		case d.After(today):
			return sh, "The start date cannot be in the future."
		}
		sh.Since = &d
	}
	if f.EndsOn != "" {
		d, err := time.Parse(dateLayout, f.EndsOn)
		switch {
		case err != nil || d.Year() > 9000:
			return sh, "The end date is not a date."
		case d.Before(today):
			return sh, "The end date cannot be in the past."
		}
		end := startOfDay(d.AddDate(0, 0, 1), loc).UTC()
		sh.EndsAt = &end
	}
	return sh, ""
}

// widens says whether next shows more than old: another metric, more history or a later end.
func widens(old, next models.Share) bool {
	for _, m := range next.Metrics {
		if !old.Has(m) {
			return true
		}
	}
	if old.Since != nil && (next.Since == nil || next.Since.Before(*old.Since)) {
		return true
	}
	return old.EndsAt != nil && (next.EndsAt == nil || next.EndsAt.After(*old.EndsAt))
}

// ---- views ----

// ownShare is a share as its owner sees it.
func (s *Backend) ownShare(ctx context.Context, sh models.Share, now time.Time) (apiclient.Share, error) {
	out := apiclient.Share{
		ID: sh.ID, Email: sh.Email, State: sh.State, Metrics: sh.Metrics, Since: sh.Since, EndsAt: sh.EndsAt,
		CreatedAt: sh.CreatedAt, ExpiresAt: sh.ExpiresAt, ViewedAt: sh.ViewedAt,
	}
	switch {
	case sh.Expired(now):
		out.State = apiclient.ShareExpired
	case sh.State == models.ShareActive && sh.Ended(now):
		out.State = apiclient.ShareEnded
	}
	if sh.RecipientID != 0 {
		u, err := s.store.GetUser(ctx, sh.RecipientID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return out, err
		}
		out.Recipient = u.DisplayName()
	}
	return out, nil
}

// givenShares lists what the user shares.
func (s *Backend) givenShares(ctx context.Context, userID int64) ([]apiclient.Share, error) {
	shares, err := s.store.ListShares(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]apiclient.Share, 0, len(shares))
	for _, sh := range shares {
		v, err := s.ownShare(ctx, sh, now)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func receivedShare(sh models.Share, owner models.User) apiclient.ReceivedShare {
	return apiclient.ReceivedShare{
		ID: sh.ID, Owner: owner.DisplayName(), State: sh.State, Metrics: sh.Metrics, Since: sh.Since, EndsAt: sh.EndsAt, ExpiresAt: sh.ExpiresAt,
	}
}

// receivedShares lists what others share with the user and what waits for their answer.
func (s *Backend) receivedShares(ctx context.Context, u models.User) ([]apiclient.ReceivedShare, error) {
	shares, err := s.store.ListReceivedShares(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	// While confirmed addresses are required, what waits for an address is nobody's to see or decline
	// until they proved it is theirs.
	proof, err := s.shareNeedsProof(ctx)
	if err != nil {
		return nil, err
	}
	hidden := proof && u.EmailVerifiedAt == nil
	now := time.Now()
	out := make([]apiclient.ReceivedShare, 0, len(shares))
	for _, sh := range shares {
		if sh.State == models.SharePending && hidden {
			continue
		}
		if sh.Ended(now) { // a pending one that could not be accepted any more
			continue
		}
		owner, err := s.store.GetUser(ctx, sh.OwnerID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, receivedShare(sh, owner))
	}
	return out, nil
}

// purgeShares drops the shares that lapsed, ended or were declined a while ago.
func (s *Backend) purgeShares(ctx context.Context) {
	if _, err := s.store.PurgeShares(ctx, time.Now().Add(-sharePurgeAge)); err != nil && ctx.Err() == nil {
		log.Error().Err(err).Msg("purge shares")
	}
}

// ---- the remembered link ----

// shareByHash is the pending share of a link that can still be answered.
func (s *Backend) shareByHash(ctx context.Context, hash string) (models.Share, error) {
	sh, err := s.store.ShareByToken(ctx, hash)
	if err == nil && sh.Ended(time.Now()) {
		err = store.ErrNotFound
	}
	return sh, err
}

func (s *Backend) rememberShare(w http.ResponseWriter, r *http.Request, hash string) {
	sealed, _ := must.Value2(s.sealValue(sealShareLink, hash, shareCookieTTL)) // cannot fail: a string
	http.SetCookie(w, &http.Cookie{
		Name: shareCookie, Value: sealed, Path: "/", MaxAge: int(shareCookieTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isSecure(r),
	})
}

// rememberedShare returns the still pending share of the link the visitor opened before signing in.
func (s *Backend) rememberedShare(r *http.Request) (models.Share, bool) {
	c, err := r.Cookie(shareCookie)
	if err != nil {
		return models.Share{}, false
	}
	var hash string
	if _, _, ok := s.openValue(sealShareLink, c.Value, &hash); !ok {
		return models.Share{}, false
	}
	sh, err := s.shareByHash(r.Context(), hash)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Warn().Err(err).Msg("could not look up the remembered share")
		}
		return models.Share{}, false
	}
	return sh, true
}

func clearRememberedShare(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: shareCookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isSecure(r)})
}
