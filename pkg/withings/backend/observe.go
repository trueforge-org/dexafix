package scalebackend

import (
	"context"
	"errors"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// ObservedSession is the server-known identity of a scale with a valid active session.
type ObservedSession struct {
	Model    string
	Firmware int
}

// VerifySession checks an opaque scale session id for the diagnostic observer. It is read-only and
// accepts the same conditions as a normal follow-up scale call: an active, unexpired session for an
// enabled scale, bound to the address when that setting is on. The token is only hashed, never stored.
func (s *Service) VerifySession(ctx context.Context, token, clientAddr string) (ObservedSession, bool, error) {
	if token == "" || len(token) > 256 {
		return ObservedSession{}, false, nil
	}
	now := s.c.Clock()
	sess, err := s.c.Store.Session(ctx, s.c.HashToken(token), now)
	if errors.Is(err, yowstore.ErrNotFound) {
		return ObservedSession{}, false, nil
	}
	if err != nil {
		return ObservedSession{}, false, err
	}
	if sess.AddrKey == closedSession {
		return ObservedSession{}, false, nil
	}
	if sess.AddrKey != "" && sess.AddrKey != AddrKey(clientAddr) {
		return ObservedSession{}, false, nil
	}
	sc, err := s.c.Store.ScaleByDevice(ctx, sess.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return ObservedSession{}, false, nil
	}
	if err != nil {
		return ObservedSession{}, false, err
	}
	dev, err := s.c.Members.Device(ctx, sc.DeviceID)
	if errors.Is(err, yowstore.ErrNotFound) {
		return ObservedSession{}, false, nil
	}
	if err != nil {
		return ObservedSession{}, false, err
	}
	if _, ok := devicemodel.Lookup(sc.Model); !ok || !dev.Enabled {
		return ObservedSession{}, false, nil
	}
	return ObservedSession{Model: sc.Model, Firmware: sc.FirmwareVersion}, true, nil
}
