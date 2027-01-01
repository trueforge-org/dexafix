package sleep

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"slices"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// signInRefusal is the error value of a wrong account key: command 0x0128 and -6.
var signInRefusal = []byte{0x01, 0x28, 0xff, 0xff, 0xff, 0xfa}

// authHash is the proof of one side: SHA-1 over the challenge, the MAC as the mat sent it and the
// account key.
//
// Translated from compute_wpp_auth_hash of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func authHash(challenge, mac []byte, secret string) []byte {
	h := sha1.New()
	h.Write(challenge)
	h.Write(mac)
	h.Write([]byte(secret))
	return h.Sum(nil)
}

// parseChallenge reads TLV 0x0122: a length and the MAC, then a length and the challenge.
func parseChallenge(f scale.Frame) (mac, challenge []byte, err error) {
	raw, err := f.Value(0x122)
	if err != nil {
		return nil, nil, err
	}
	field := func() []byte {
		if len(raw) == 0 || raw[0] == 0 || int(raw[0]) >= len(raw) {
			return nil
		}
		value := raw[1 : 1+int(raw[0])]
		raw = raw[1+len(value):]
		return value
	}
	if mac = field(); mac != nil {
		challenge = field()
	}
	if challenge == nil || len(raw) != 0 {
		return nil, nil, protocolError("Invalid sign-in challenge")
	}
	return mac, challenge, nil
}

// signIn answers the mat's challenge, challenges it back, and returns the frame with the identity.
// The identity may come with the mat's proof or in a later frame; it counts only after the proof.
// Neither the key nor a challenge or answer is ever logged or put in an error.
//
// Translated from the WPP sign-in of OpenThings, custom_components/openthings/ble_ota.py at commit
// 8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114 (MIT).
func (s *Session) signIn(ctx context.Context, asked scale.Frame, secret string) (scale.Frame, error) {
	mac, challenge, err := parseChallenge(asked)
	if err != nil {
		return scale.Frame{}, err
	}
	ours := make([]byte, 16)
	_, _ = rand.Read(ours) // it never fails
	expected := authHash(ours, mac, secret)
	payload := scale.EncodeTLV(0x123, append([]byte{20}, authHash(challenge, mac, secret)...))
	back := slices.Concat([]byte{byte(len(mac))}, mac, []byte{byte(len(ours))}, ours)
	payload = append(payload, scale.EncodeTLV(0x122, back)...)
	// Both lengths came from one TLV of a frame, so the payload is far below the limit.
	packet, _ := scale.Encode(0x128, payload)
	s.purge()
	if err := s.send(ctx, packet); err != nil {
		return scale.Frame{}, err
	}
	wctx, cancel := context.WithTimeout(ctx, s.timings.Probe)
	defer cancel()
	var identity *scale.Frame
	proved := false
	for identity == nil || !proved {
		f, err := s.next(ctx, wctx)
		if err != nil {
			return scale.Frame{}, err
		}
		if f.Command == 0x100 {
			value, err := f.Value(0x110)
			if err == nil && slices.Equal(value, signInRefusal) {
				return scale.Frame{}, ErrSignInRefused
			}
			if of, err := rejected(f); of == 0x128 || of == 0 {
				return scale.Frame{}, err
			}
			continue
		}
		if f.Command == 0x128 || f.Command == 0x101 {
			tlvs, err := f.TLVs()
			if err != nil {
				return scale.Frame{}, err
			}
			for _, tlv := range tlvs {
				switch tlv.Kind {
				case 0x123:
					if len(tlv.Value) != 21 || tlv.Value[0] != 20 || subtle.ConstantTimeCompare(tlv.Value[1:], expected) != 1 {
						return scale.Frame{}, ErrSignInMismatch
					}
					proved = true
				case 0x101:
					identity = &f
				}
			}
		}
		// A mat that keeps talking must not keep the wait alive.
		if wctx.Err() != nil && (identity == nil || !proved) {
			return scale.Frame{}, expired(ctx)
		}
	}
	return *identity, nil
}
