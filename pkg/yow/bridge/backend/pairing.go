// Package bridgebackend is the bridge protocol on the api's side: the invitations and the exchange,
// the bridge's socket and the administrator's, the commands and events between them, and the
// revocation. Who may call what is decided by the mount file of the main backend; this package
// knows the protocol.
//
// One bridge is paired at a time, as with YOW. Sockets of one api instance talk through memory.
// Across instances the messages go through the relay table (sealed), which every instance polls only
// while it has a socket.
package bridgebackend

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowstore "github.com/trueforge-org/dexafix/pkg/yow/store"
)

// Store is the part of the YOW tables the bridge uses.
type Store interface {
	CreateInvitation(ctx context.Context, tokenHash string, expiresAt time.Time) error
	ConsumeInvitation(ctx context.Context, tokenHash string, now time.Time) error
	PurgeInvitations(ctx context.Context, now time.Time) (int64, error)
	CreateBridge(ctx context.Context, b yowstore.Bridge) error
	BridgeByCredential(ctx context.Context, credentialHash string, now time.Time) (yowstore.Bridge, error)
	ListBridges(ctx context.Context) ([]yowstore.Bridge, error)
	RevokeBridge(ctx context.Context, helperID string) error
	AcquireRun(ctx context.Context, helperID, runID string, now, until time.Time) error
	ReleaseRun(ctx context.Context, helperID, runID string, until time.Time) (bool, error)
}

// The refusals of the pairing.
var (
	ErrBadInvitation = errors.New(bridgeproto.MsgBadInvitation)
	ErrBusy          = errors.New(bridgeproto.MsgBridgeBusy)
)

// Invite makes a new invitation for the server at origin; earlier ones stop working.
//
// yow:mirror server/ts/bridge.ts#invitation
func (b *Broker) Invite(ctx context.Context, origin string) (bridgeproto.Invitation, error) {
	now := time.Now()
	// Past the longest life of one, so that this removes them all.
	if _, err := b.cfg.Store.PurgeInvitations(ctx, now.Add(2*bridgeproto.InvitationTTL)); err != nil {
		return bridgeproto.Invitation{}, err
	}
	token, expires := bridgeproto.NewToken(), now.Add(bridgeproto.InvitationTTL)
	if err := b.cfg.Store.CreateInvitation(ctx, bridgeproto.Hash(token), expires); err != nil {
		return bridgeproto.Invitation{}, err
	}
	return bridgeproto.Invitation{Version: bridgeproto.Version, Server: origin, Token: token, ExpiresAt: expires.Unix()}, nil
}

// Exchange trades an invitation for a credential. The same token and attempt may be repeated while
// the invitation would still be valid, so that a bridge whose reply was lost can try again.
//
// yow:mirror server/ts/bridge.ts#exchange
func (b *Broker) Exchange(ctx context.Context, req bridgeproto.ExchangeRequest) (bridgeproto.ExchangeResponse, error) {
	var none bridgeproto.ExchangeResponse
	now := time.Now()
	credential := bridgeproto.DeriveCredential(req.Token, req.AttemptID)
	hash := bridgeproto.Hash(credential)
	switch old, err := b.cfg.Store.BridgeByCredential(ctx, hash, now); {
	case err == nil:
		// The bridge was made when the invitation was used: this is the retry of that attempt.
		if old.ExpiresAt.Sub(now) < bridgeproto.CredentialTTL-bridgeproto.InvitationTTL {
			return none, ErrBadInvitation
		}
		return bridgeproto.ExchangeResponse{Credential: credential, HelperID: old.HelperID, ExpiresAt: old.ExpiresAt.Unix()}, nil
	case !errors.Is(err, yowstore.ErrNotFound):
		return none, err
	}
	switch err := b.cfg.Store.ConsumeInvitation(ctx, bridgeproto.Hash(req.Token), now); {
	case errors.Is(err, yowstore.ErrNotFound):
		return none, ErrBadInvitation
	case err != nil:
		return none, err
	}
	// Asked after the invitation, so that only somebody who holds one learns that a bridge is live.
	bridges, err := b.cfg.Store.ListBridges(ctx)
	if err != nil {
		return none, err
	}
	for _, br := range bridges {
		if connected(br, now) {
			return none, ErrBusy
		}
	}
	for _, br := range bridges { // one pairing at a time: the new one replaces the others
		if !br.Revoked {
			if err := b.cfg.Store.RevokeBridge(ctx, br.HelperID); err != nil {
				return none, err
			}
		}
	}
	br := yowstore.Bridge{HelperID: randomHex(16), CredentialHash: hash, ExpiresAt: now.Add(bridgeproto.CredentialTTL)}
	if err := b.cfg.Store.CreateBridge(ctx, br); err != nil {
		return none, err
	}
	return bridgeproto.ExchangeResponse{Credential: credential, HelperID: br.HelperID, ExpiresAt: br.ExpiresAt.Unix()}, nil
}

func connected(br yowstore.Bridge, now time.Time) bool {
	return !br.Revoked && br.ExpiresAt.After(now) && br.RunID != "" && br.RunLeaseUntil.After(now)
}

// Status is the state of the pairing, as every instance sees it.
type Status struct {
	Connected           bool
	HelperID, Run       string
	LastPing, ExpiresAt time.Time
}

// Status returns the current pairing; the zero value when there is none.
func (b *Broker) Status(ctx context.Context) (Status, error) {
	bridges, err := b.cfg.Store.ListBridges(ctx)
	if err != nil {
		return Status{}, err
	}
	now := time.Now()
	for _, br := range bridges {
		if br.Revoked || !br.ExpiresAt.After(now) {
			continue
		}
		st := Status{HelperID: br.HelperID, ExpiresAt: br.ExpiresAt, Connected: connected(br, now)}
		if st.Connected {
			st.Run, st.LastPing = br.RunID, br.RunLeaseUntil.Add(-b.t.Lease)
		}
		return st, nil
	}
	return Status{}, nil
}

// Authorize finds the bridge of a credential: yowstore.ErrNotFound when unknown, expired or revoked.
//
// yow:mirror server/ts/bridge.ts#helperAuthorized
func (b *Broker) Authorize(ctx context.Context, credential string) (yowstore.Bridge, error) {
	return b.cfg.Store.BridgeByCredential(ctx, bridgeproto.Hash(credential), time.Now())
}

func randomHex(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw) // cannot fail
	return hex.EncodeToString(raw)
}
