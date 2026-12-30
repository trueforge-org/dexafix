package mainbackend

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// The internal endpoints of the shares: what an owner manages, what a recipient sees and answers,
// and the page of the e-mailed link, which is open to anybody who holds it.

func (s *Backend) internalShareRoutes(mux *http.ServeMux) {
	p := apiclient.Prefix + "/users/{id}"
	mux.HandleFunc("GET "+p+"/shares", s.internalUser(s.internalShares))
	mux.HandleFunc("POST "+p+"/shares", s.internalUser(s.internalShareCreate))
	mux.HandleFunc("POST "+p+"/shares/{share}", s.internalUser(s.internalShareUpdate))
	mux.HandleFunc("DELETE "+p+"/shares/{share}", s.internalUser(s.internalShareRevoke))
	mux.HandleFunc("POST "+p+"/shares/{share}/resend", s.internalUser(s.internalShareResend))
	mux.HandleFunc("GET "+p+"/friends", s.internalUser(s.internalFriends))
	mux.HandleFunc("POST "+p+"/friends/{share}/answer", s.internalUser(s.internalFriendAnswer))
	mux.HandleFunc("DELETE "+p+"/friends/{share}", s.internalUser(s.internalFriendLeave))
	mux.HandleFunc("GET "+p+"/friends/{share}", s.internalUser(s.internalFriend))
	mux.HandleFunc("GET "+p+"/friends/{share}/ecg/{ecg}", s.internalUser(s.internalFriendECG))
	mux.HandleFunc("GET "+apiclient.Prefix+"/pages/share", s.internalShareLink)
	mux.HandleFunc("POST "+apiclient.Prefix+"/share/decline", s.internalShareLinkDecline)
}

// ---- the owner ----

func (s *Backend) internalShares(w http.ResponseWriter, r *http.Request, u models.User) {
	shares, err := s.givenShares(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	_, canShare := s.shareSender()
	internalJSON(w, http.StatusOK, apiclient.SharesPage{Shares: shares, CanShare: canShare})
}

func (s *Backend) internalShareCreate(w http.ResponseWriter, r *http.Request, u models.User) {
	var f apiclient.ShareForm
	if !internalDecode(w, r, &f) {
		return
	}
	email, ok := parseEmail(f.Email)
	if !ok {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Enter an e-mail address.")
		return
	}
	if email == models.NormalizeEmail(u.Email) {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, shareOwnAddressMsg)
		return
	}
	sh, refusal := shareTerms(f, userLocation(u.Timezone), time.Now())
	if refusal != "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, refusal)
		return
	}
	if !s.recentCode(w, r, u) {
		return
	}
	from, canShare := s.shareSender()
	if !canShare {
		shareCannotMail(w, shareNoMailMsg)
		return
	}
	reservation, ok := s.reserveShareMail(w, r, u.ID, email)
	if !ok {
		return
	}
	token := randomHex(32)
	sh.OwnerID, sh.Email, sh.ExpiresAt = u.ID, email, time.Now().Add(shareLife)
	sh, err := s.store.CreateShare(r.Context(), sh, hashToken(token))
	if err != nil {
		s.unreserve(r.Context(), reservation)
		switch {
		case errors.Is(err, store.ErrExists):
			internalFail(w, http.StatusConflict, apiclient.CodeExists, shareExistsMsg)
		case errors.Is(err, store.ErrTooManyInvites):
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, shareTooManyMsg)
		default:
			internalError(w, err)
		}
		return
	}
	if err := s.sendShareMail(r, u, email, token, from); err != nil {
		if derr := s.store.DeleteShare(r.Context(), u.ID, sh.ID); derr != nil {
			log.Error().Err(derr).Msg("could not remove a share whose e-mail was not sent")
		}
		s.unreserve(r.Context(), reservation)
		shareMailFail(w, err)
		return
	}
	s.audit(r, 0, auditShareCreate, shareDetail(sh.ID))
	internalJSON(w, http.StatusNoContent, nil)
}

// ownedShare loads the share of the path for its owner; to anyone else it does not exist.
func (s *Backend) ownedShare(w http.ResponseWriter, r *http.Request, u models.User) (models.Share, bool) {
	id, ok := pathID(w, r, "share")
	if !ok {
		return models.Share{}, false
	}
	sh, err := s.store.GetShare(r.Context(), u.ID, id)
	if err != nil {
		internalError(w, err)
		return sh, false
	}
	return sh, true
}

func (s *Backend) internalShareUpdate(w http.ResponseWriter, r *http.Request, u models.User) {
	old, ok := s.ownedShare(w, r, u)
	if !ok {
		return
	}
	var f apiclient.ShareForm
	if !internalDecode(w, r, &f) {
		return
	}
	next, refusal := shareTerms(f, userLocation(u.Timezone), time.Now())
	if refusal != "" {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, refusal)
		return
	}
	if widens(old, next) && !s.recentCode(w, r, u) {
		return
	}
	if err := s.store.UpdateShare(r.Context(), u.ID, old.ID, next.Metrics, next.Since, next.EndsAt); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditShareUpdate, shareDetail(old.ID))
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalShareRevoke(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "share")
	if !ok {
		return
	}
	if err := s.store.DeleteShare(r.Context(), u.ID, id); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditShareRevoke, shareDetail(id))
	internalJSON(w, http.StatusNoContent, nil)
}

// internalShareResend sends a pending share again. The mail goes out before the new link is stored,
// so that a failure leaves the old one working.
func (s *Backend) internalShareResend(w http.ResponseWriter, r *http.Request, u models.User) {
	sh, ok := s.ownedShare(w, r, u)
	if !ok {
		return
	}
	now := time.Now()
	switch {
	case sh.State == models.ShareDeclined:
		internalError(w, store.ErrNotFound)
		return
	case sh.State != models.SharePending:
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "This share was accepted already.")
		return
	case sh.Ended(now):
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "The end date of this share has passed.")
		return
	}
	if sh.Expired(now) { // it counts as pending again
		all, err := s.store.ListShares(r.Context(), u.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		n := 0
		for _, x := range all {
			if x.State == models.SharePending && !x.Expired(now) {
				n++
			}
		}
		if n >= store.MaxPendingShares {
			internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, shareTooManyMsg)
			return
		}
	}
	from, canShare := s.shareSender()
	if !canShare {
		shareCannotMail(w, shareNoMailMsg)
		return
	}
	reservation, ok := s.reserveShareMail(w, r, u.ID, sh.Email)
	if !ok {
		return
	}
	token := randomHex(32)
	if err := s.sendShareMail(r, u, sh.Email, token, from); err != nil {
		s.unreserve(r.Context(), reservation)
		shareMailFail(w, err)
		return
	}
	if err := s.store.RenewShare(r.Context(), u.ID, sh.ID, hashToken(token), now.Add(shareLife)); err != nil {
		internalError(w, err)
		return
	}
	s.audit(r, 0, auditShareResend, shareDetail(sh.ID))
	internalJSON(w, http.StatusNoContent, nil)
}

// ---- the recipient ----

func (s *Backend) internalFriends(w http.ResponseWriter, r *http.Request, u models.User) {
	shares, err := s.receivedShares(r.Context(), u)
	if err != nil {
		internalError(w, err)
		return
	}
	proof, err := s.shareNeedsProof(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	out := apiclient.FriendsPage{
		Pending: []apiclient.ReceivedShare{}, Active: []apiclient.ReceivedShare{}, Unverified: proof && u.EmailVerifiedAt == nil,
	}
	for _, sh := range shares {
		if sh.State == models.SharePending {
			out.Pending = append(out.Pending, sh)
		} else {
			out.Active = append(out.Active, sh)
		}
	}
	internalJSON(w, http.StatusOK, out)
}

// pendingShare returns the share waiting for the user's answer; any other one does not exist.
func (s *Backend) pendingShare(w http.ResponseWriter, r *http.Request, u models.User, id int64) (models.Share, bool) {
	shares, err := s.store.ListReceivedShares(r.Context(), u.ID)
	if err == nil {
		for _, sh := range shares {
			if sh.ID == id && sh.State == models.SharePending {
				return sh, true
			}
		}
		err = store.ErrNotFound
	}
	internalError(w, err)
	return models.Share{}, false
}

func (s *Backend) internalFriendAnswer(w http.ResponseWriter, r *http.Request, u models.User) {
	var in struct {
		Answer string `json:"answer"`
	}
	if !internalDecode(w, r, &in) {
		return
	}
	if in.Answer != apiclient.ShareAccept && in.Answer != apiclient.ShareDecline {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "Accept or decline the share.")
		return
	}
	id, ok := pathID(w, r, "share")
	if !ok {
		return
	}
	sh, ok := s.pendingShare(w, r, u, id)
	if !ok {
		return
	}
	proof, err := s.shareNeedsProof(r.Context())
	if err != nil {
		internalError(w, err)
		return
	}
	if proof && u.EmailVerifiedAt == nil {
		internalFail(w, http.StatusForbidden, apiclient.CodeForbidden, "Confirm your e-mail address before you answer a share.")
		return
	}
	action := auditShareDecline
	if in.Answer == apiclient.ShareAccept {
		action = auditShareAccept
		err = s.store.AcceptShare(r.Context(), u.ID, id, proof)
	} else {
		err = s.store.DeclineShare(r.Context(), u.ID, id)
	}
	if err != nil {
		internalError(w, err)
		return
	}
	s.auditShare(r.Context(), u.ID, sh.OwnerID, action, id)
	internalJSON(w, http.StatusNoContent, nil)
}

func (s *Backend) internalFriendLeave(w http.ResponseWriter, r *http.Request, u models.User) {
	id, ok := pathID(w, r, "share")
	if !ok {
		return
	}
	// Read first for the owner's name in the record; an ended share can be removed too, so this is
	// not GetReceivedShare.
	shares, err := s.store.ListReceivedShares(r.Context(), u.ID)
	if err != nil {
		internalError(w, err)
		return
	}
	var owner int64
	for _, sh := range shares {
		if sh.ID == id {
			owner = sh.OwnerID
		}
	}
	if err := s.store.LeaveShare(r.Context(), u.ID, id); err != nil {
		internalError(w, err)
		return
	}
	if owner != 0 {
		s.auditShare(r.Context(), u.ID, owner, auditShareLeave, id)
	}
	internalJSON(w, http.StatusNoContent, nil)
}

// maxFriendDays bounds the window a request can name.
const maxFriendDays = 36500

// friendDays reads the days of the window; 0 is everything.
func friendDays(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("days")
	if raw == "" {
		return 0, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > maxFriendDays {
		internalFail(w, http.StatusBadRequest, apiclient.CodeInvalid, "invalid number of days")
		return 0, false
	}
	return n, true
}

// ---- the link ----

// linkedShare finds the share of the link's token. A wrong token counts against the client address,
// like a wrong reset token.
func (s *Backend) linkedShare(w http.ResponseWriter, r *http.Request) (models.Share, string, bool) {
	ctx := r.Context()
	if s.limiter.Blocked(ctx, ipKey(r), maxIPFail) {
		internalFail(w, http.StatusTooManyRequests, apiclient.CodeThrottled, "Too many attempts. Please wait a few minutes.")
		return models.Share{}, "", false
	}
	token := r.Header.Get(apiclient.HeaderShareToken)
	var sh models.Share
	err := error(store.ErrNotFound)
	hash := hashToken(token)
	if token != "" && len(token) <= 128 {
		sh, err = s.shareByHash(ctx, hash)
	}
	if errors.Is(err, store.ErrNotFound) {
		s.limiter.Fail(ctx, ipKey(r))
	}
	if err != nil {
		internalError(w, err)
		return sh, "", false
	}
	return sh, hash, true
}

func (s *Backend) internalShareLink(w http.ResponseWriter, r *http.Request) {
	sh, hash, ok := s.linkedShare(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	owner, err := s.store.GetUser(ctx, sh.OwnerID)
	if err != nil {
		internalError(w, err)
		return
	}
	out := apiclient.ShareInvite{Owner: owner.DisplayName(), Email: sh.Email, Metrics: sh.Metrics}
	_, err = s.store.GetUserByEmail(ctx, sh.Email)
	switch {
	case errors.Is(err, store.ErrNotFound) && sh.SignedUpAt == nil:
		if out.CanSignUp, err = s.shareSignupOpen(ctx); err != nil {
			internalError(w, err)
			return
		}
	case err != nil && !errors.Is(err, store.ErrNotFound):
		internalError(w, err)
		return
	}
	if u := currentUser(r); u != nil {
		out.SignedIn, out.UserID = true, u.ID
		out.Match = models.NormalizeEmail(u.Email) == sh.Email
		if out.Match { // the link reached this address, so it is theirs
			if err := s.store.SetEmailVerified(ctx, u.ID, sh.Email); err != nil {
				log.Warn().Err(err).Int64("user", u.ID).Msg("could not record a confirmed address")
			}
		}
	} else {
		s.rememberShare(w, r, hash)
	}
	internalJSON(w, http.StatusOK, out)
}

func (s *Backend) internalShareLinkDecline(w http.ResponseWriter, r *http.Request) {
	sh, hash, ok := s.linkedShare(w, r)
	if !ok {
		return
	}
	if err := s.store.DeclineShareByToken(r.Context(), hash); err != nil {
		internalError(w, err)
		return
	}
	var actor int64
	if u := currentUser(r); u != nil {
		actor = u.ID
	}
	s.auditShare(r.Context(), actor, sh.OwnerID, auditShareDecline, sh.ID)
	clearRememberedShare(w, r)
	internalJSON(w, http.StatusNoContent, nil)
}
