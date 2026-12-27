// Package bridgebackend is the bridge protocol on the api's side: the invitations and the exchange,
// the bridge's socket and the administrator's, the commands and events between them, and the
// revocation. Who may call what is decided by the mount file of the main backend; this package
// knows the protocol.
//
// A user pairs at most one bridge for each household, and several bridges can be live at once; a
// bridge's messages reach only the panels of that user for that household. Sockets of one api instance talk through memory. Across instances the messages
// go through the relay table (sealed), one channel per bridge, which an instance polls only while it
// has a socket of it.
package bridgebackend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

// Store is the part of the YOW tables the bridge uses.
type Store interface {
	CreateInvitation(ctx context.Context, inv bridgerecord.Invitation) error
	ConsumeInvitation(ctx context.Context, tokenHash, kind, challenge string, now time.Time) (bridgerecord.Invitation, error)
	PurgeInvitations(ctx context.Context, now time.Time) (int64, error)
	PairBridge(ctx context.Context, b bridgerecord.Bridge, now time.Time) error
	BridgeByCredential(ctx context.Context, credentialHash string, now time.Time) (bridgerecord.Bridge, error)
	BridgeOfUser(ctx context.Context, userID, householdID int64, now time.Time) (bridgerecord.Bridge, error)
	RevokeBridge(ctx context.Context, helperID string) error
	AcquireRun(ctx context.Context, helperID, runID string, now, until time.Time) error
	ReleaseRun(ctx context.Context, helperID, runID string, until time.Time) (bool, error)
}

// The refusals of the pairing.
var (
	ErrBadInvitation = errors.New(bridgeproto.MsgBadInvitation)
	ErrBusy          = errors.New(bridgeproto.MsgBridgeBusy)
)

// Invite makes a new invitation of a user, for a household (0: none), to the server at origin; the
// user's earlier ones for that household stop working. sessionHash is that of the session that asks, kept with the
// pairing. kind is that of the bridge it is for (bridgerecord.KindYOW or KindDexaFix); it works on the door of that kind only.
// challenge, when not empty, is one that the exchange must answer with its verifier.
func (b *Broker) Invite(ctx context.Context, userID, householdID int64, sessionHash, origin, kind, challenge string) (bridgeproto.Invitation, error) {
	now := time.Now()
	if _, err := b.cfg.Store.PurgeInvitations(ctx, now); err != nil {
		return bridgeproto.Invitation{}, err
	}
	token, expires := bridgeproto.NewToken(), now.Add(bridgeproto.InvitationTTL)
	if err := b.cfg.Store.CreateInvitation(ctx, bridgerecord.Invitation{TokenHash: bridgeproto.Hash(token),
		UserID: userID, HouseholdID: householdID, Kind: kind, SessionHash: sessionHash, Challenge: challenge, ExpiresAt: expires}); err != nil {
		return bridgeproto.Invitation{}, err
	}
	return bridgeproto.Invitation{Version: bridgeproto.Version, Server: origin, Token: token, ExpiresAt: expires.Unix()}, nil
}

// Exchange trades an invitation for a credential. The same token and attempt may be repeated while
// the invitation would still be valid, so that a bridge whose reply was lost can try again; with the
// same verifier, when it showed one. kind is
// that of the door the bridge came to: an invitation of another kind is as unknown as a wrong one.
//
// yow:mirror server/ts/bridge.ts#exchange
func (b *Broker) Exchange(ctx context.Context, req bridgeproto.ExchangeRequest, kind string) (bridgeproto.ExchangeResponse, error) {
	var none bridgeproto.ExchangeResponse
	now := time.Now()
	credential, challenge := bridgeproto.DeriveCredential(req.Token, req.AttemptID), ""
	// Only our own door knows of verifiers. The credential of a bound exchange depends on it, so a
	// repeat with another verifier, or none, finds nothing and the used invitation refuses it.
	if kind == bridgerecord.KindDexaFix && req.Verifier != "" {
		challenge = bridgeapi.Challenge(req.Verifier)
		credential = bridgeproto.DeriveBoundCredential(req.Token, req.AttemptID, challenge)
	}
	hash := bridgeproto.Hash(credential)
	switch old, err := b.cfg.Store.BridgeByCredential(ctx, hash, now); {
	case err == nil:
		// The bridge was made when the invitation was used: this is the retry of that attempt.
		if old.Kind != kind || old.ExpiresAt.Sub(now) < bridgeproto.CredentialTTL-bridgeproto.InvitationTTL {
			return none, ErrBadInvitation
		}
		return bridgeproto.ExchangeResponse{Credential: credential, HelperID: old.HelperID, ExpiresAt: old.ExpiresAt.Unix()}, nil
	case !errors.Is(err, bridgerecord.ErrNotFound):
		return none, err
	}
	inv, err := b.cfg.Store.ConsumeInvitation(ctx, bridgeproto.Hash(req.Token), kind, challenge, now)
	switch {
	case errors.Is(err, bridgerecord.ErrNotFound):
		return none, ErrBadInvitation
	case err != nil:
		return none, err
	}
	// The new pairing replaces the user's earlier one for the household, unless that is connected. That is asked after
	// the invitation, so that only somebody who holds one learns that a bridge is live.
	br := bridgerecord.Bridge{HelperID: randomHex(16), CredentialHash: hash, UserID: inv.UserID, HouseholdID: inv.HouseholdID, Kind: inv.Kind, SessionHash: inv.SessionHash,
		CreatedAt: now, ExpiresAt: now.Add(bridgeproto.CredentialTTL)}
	switch err := b.cfg.Store.PairBridge(ctx, br, now); {
	case errors.Is(err, bridgerecord.ErrLive):
		return none, ErrBusy
	case err != nil:
		return none, err
	}
	if b.cfg.Paired != nil {
		b.cfg.Paired(ctx, br.UserID, br.HouseholdID)
	}
	return bridgeproto.ExchangeResponse{Credential: credential, HelperID: br.HelperID, ExpiresAt: br.ExpiresAt.Unix()}, nil
}

// Status is the state of a user's pairing, as every instance sees it.
type Status struct {
	Connected           bool
	HelperID, Run       string
	UserID, HouseholdID int64
	SessionHash         string // of the session that paired
	LastPing, ExpiresAt time.Time
}

// Status returns the user's pairing for a household (0: none); the zero value when there is none.
func (b *Broker) Status(ctx context.Context, userID, householdID int64) (Status, error) {
	now := time.Now()
	br, err := b.cfg.Store.BridgeOfUser(ctx, userID, householdID, now)
	if errors.Is(err, bridgerecord.ErrNotFound) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	st := Status{HelperID: br.HelperID, UserID: br.UserID, HouseholdID: br.HouseholdID, SessionHash: br.SessionHash, ExpiresAt: br.ExpiresAt, Connected: br.Connected(now)}
	if st.Connected {
		st.Run, st.LastPing = br.RunID, br.RunLeaseUntil.Add(-b.t.Lease)
	}
	return st, nil
}

// Authorize finds the bridge of a credential: bridgerecord.ErrNotFound when unknown, expired or revoked.
func (b *Broker) Authorize(ctx context.Context, credential string) (bridgerecord.Bridge, error) {
	return b.cfg.Store.BridgeByCredential(ctx, bridgeproto.Hash(credential), time.Now())
}

func randomHex(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw) // cannot fail
	return hex.EncodeToString(raw)
}
