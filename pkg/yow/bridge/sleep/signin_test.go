package sleep

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

const testMAC = "aa:bb:cc:dd:ee:ff"

var deviceChallenge = []byte("device-challenge")

func challengeValue() []byte {
	v := append([]byte{byte(len(testMAC))}, testMAC...)
	return append(append(v, byte(len(deviceChallenge))), deviceChallenge...)
}

// linked makes the fake ask for a sign-in; answer is what it does with the host's answer. proof is
// the mat's right proof for the host's challenge.
func linked(answer func(f *fake, proof []byte)) *fake {
	f := newFake()
	f.on(0x101, func([]byte) { f.reply(0x128, scale.EncodeTLV(0x122, challengeValue())) })
	f.on(0x128, func(payload []byte) {
		frame := scale.Frame{Command: 0x128, Payload: payload}
		got, err := frame.Value(0x123)
		if err != nil || !slices.Equal(got[1:], authHash(deviceChallenge, []byte(testMAC), testKey)) {
			f.push(errorFrame(0x128, -6))
			return
		}
		_, theirs, err := parseChallenge(frame)
		if err != nil {
			panic(err)
		}
		answer(f, scale.EncodeTLV(0x123, append([]byte{20}, authHash(theirs, []byte(testMAC), testKey)...)))
	})
	return f
}

func TestTheSignInProvesBothSides(t *testing.T) {
	for name, answer := range map[string]func(*fake, []byte){
		"together": func(f *fake, proof []byte) { f.reply(0x128, append(proof, goodProbe().payload()...)) },
		"identity follows": func(f *fake, proof []byte) {
			f.push(errorFrame(0x999, -1)) // of no concern
			f.reply(0x777, nil)
			f.reply(0x128, proof)
			f.reply(0x101, goodProbe().payload())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := linked(answer)
			id, asked, err := f.s.ProbeSignIn(bg, testKey)
			if err != nil || !asked || id.FirmwareVersion != 129 || !id.SecretAvailable {
				t.Fatalf("%+v %v %v", id, asked, err)
			}
			for _, line := range f.logs {
				if strings.Contains(line, testKey) {
					t.Fatal(line)
				}
			}
		})
	}
}

func TestASignedInMatNeedNotReportItsFactorySecret(t *testing.T) {
	p := goodProbe()
	p.secret = ""
	f := linked(func(f *fake, proof []byte) { f.reply(0x128, append(proof, p.payload()...)) })
	if id, _, err := f.s.ProbeSignIn(bg, testKey); err != nil || id.SecretAvailable {
		t.Fatalf("%+v %v", id, err)
	}
}

func TestASignInThatFails(t *testing.T) {
	bad := scale.EncodeTLV(0x123, append([]byte{20}, make([]byte, 20)...))
	boom := errors.New("boom")
	for name, tc := range map[string]struct {
		key    string
		answer func(*fake, []byte)
		want   error
	}{
		"no key":            {"", nil, ErrLinkedToWithings},
		"wrong key":         {strings.Repeat("0", 32), nil, ErrSignInRefused},
		"wrong proof":       {testKey, func(f *fake, _ []byte) { f.reply(0x128, bad) }, ErrSignInMismatch},
		"short proof":       {testKey, func(f *fake, _ []byte) { f.reply(0x128, scale.EncodeTLV(0x123, []byte{1})) }, ErrSignInMismatch},
		"no proof":          {testKey, func(f *fake, _ []byte) { f.reply(0x101, goodProbe().payload()) }, ErrTimeout},
		"refused otherwise": {testKey, func(f *fake, _ []byte) { f.push(errorFrame(0x128, -1)) }, &Error{Kind: ProtocolError}},
		"broken error":      {testKey, func(f *fake, _ []byte) { f.reply(0x100, []byte{1}) }, nil},
		"broken values":     {testKey, func(f *fake, _ []byte) { f.reply(0x128, []byte{1}) }, nil},
		"broken identity": {testKey, func(f *fake, proof []byte) {
			f.reply(0x128, append(proof, scale.EncodeTLV(0x101, []byte{1})...))
		}, &Error{Kind: ProtocolError}},
		"lost link": {testKey, func(f *fake, _ []byte) { f.s.Disconnected() }, ErrDisconnected},
	} {
		t.Run(name, func(t *testing.T) {
			f := linked(tc.answer)
			f.s.timings.Probe = 100 * time.Millisecond
			_, asked, err := f.s.ProbeSignIn(bg, tc.key)
			if !asked || err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("%v %v", asked, err)
			}
			if _, err := f.s.Identity(); !errors.Is(err, ErrNotProbed) {
				t.Fatal(err)
			}
		})
	}
	t.Run("the answer cannot be written", func(t *testing.T) {
		f := linked(nil)
		f.fail = map[int]error{2: boom}
		if _, _, err := f.s.ProbeSignIn(bg, testKey); !errors.Is(err, boom) {
			t.Fatal(err)
		}
	})
	t.Run("a mat that keeps talking", func(t *testing.T) {
		f := linked(func(f *fake, _ []byte) { f.reply(0x777, nil) })
		f.s.timings.Probe = time.Nanosecond
		if _, _, err := f.s.ProbeSignIn(bg, testKey); !errors.Is(err, ErrTimeout) {
			t.Fatal(err)
		}
	})
}

func TestAChallengeIsChecked(t *testing.T) {
	for name, value := range map[string][]byte{
		"empty": {}, "no MAC": {0}, "long MAC": {9, 1}, "no challenge": {1, 'a'},
		"empty challenge": {1, 'a', 0}, "long challenge": {1, 'a', 5, 1}, "trailing": {1, 'a', 1, 'b', 'c'},
	} {
		if _, _, err := parseChallenge(scale.Frame{Command: 0x128, Payload: scale.EncodeTLV(0x122, value)}); !IsProtocol(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f := newFake()
	f.on(0x101, func([]byte) { f.reply(0x128, nil) })
	if _, _, err := f.s.ProbeSignIn(bg, testKey); !IsProtocol(err) {
		t.Fatal(err)
	}
}

func TestTheStoredSettingsAreReadWithoutAScan(t *testing.T) {
	f := probed(t)
	f.owner(stored("dexafix.example", 1))
	f.says(0x104, 0x104, scale.EncodeTLV(0x104, []byte("\x04Home\x02pw")))
	got := f.s.ReadStored(bg)
	if got.SSID != "Home" || got.SSIDErr != nil || got.ServerErr != nil || *got.Server.Host != "dexafix.example" {
		t.Fatalf("%+v", got)
	}
	f.says(0x104, 0x104, nil)
	if ssid, err := f.s.SavedSSID(bg); err != nil || ssid != "" {
		t.Fatalf("%q %v", ssid, err)
	}
	f.says(0x104, 0x104, scale.EncodeTLV(0x999, nil))
	if _, err := f.s.SavedSSID(bg); !IsProtocol(err) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := f.s.SavedSSID(ctx); err == nil {
		t.Fatal("no error")
	}
	f.s.Disconnected()
	if got := f.s.ReadStored(bg); !errors.Is(got.ServerErr, ErrNotProbed) || !errors.Is(got.SSIDErr, ErrNotProbed) {
		t.Fatalf("%+v", got)
	}
	if _, err := f.s.SavedSSID(bg); !errors.Is(err, ErrNotProbed) {
		t.Fatal(err)
	}
}

func TestTheStoredSettingsAreLogLinesThatNameTheStage(t *testing.T) {
	host, state, unset := "dexafix.example", uint32(1), true
	boom := errors.New("boom")
	for want, s := range map[string]Stored{
		`server "dexafix.example" over https`:   {Server: Server{Host: &host, Transport: "https"}},
		"server not set":                        {Server: Server{Unset: &unset}},
		"this firmware cannot report it":        {ServerErr: ErrServerUnsupported},
		"server could not be read: boom":        {ServerErr: boom},
		`Wi-Fi network "Home"`:                  {SSID: "Home"},
		"Wi-Fi network not set":                 {},
		"Wi-Fi network could not be read: boom": {SSIDErr: boom},
		"factory state 1":                       {FactoryState: &state},
		"factory state not reported":            {},
	} {
		lines := s.Lines("after test")
		all := strings.Join(lines, "\n")
		if !strings.Contains(all, want) || strings.Count(all, "Stored on the mat (after test): ") != len(lines) {
			t.Errorf("%q: %s", want, all)
		}
	}
}

func TestChangeAuthenticatesTheChallengeAlreadyReadOnThisLink(t *testing.T) {
	f := linked(func(f *fake, proof []byte) { f.reply(0x128, append(proof, goodProbe().payload()...)) })
	if id, mac, err := f.s.ProbeChange(bg, "", ""); err != nil || mac != "AABBCCDDEEFF" || id.MAC != "" {
		t.Fatalf("challenge: %+v %s %v", id, mac, err)
	}
	if _, err := f.s.Identity(); !errors.Is(err, ErrNotProbed) {
		t.Fatalf("challenge unlocked the link: %v", err)
	}
	f.on(0x101, func([]byte) { t.Error("challenged again on the same connection") })
	if id, _, err := f.s.ProbeChange(bg, "AABBCCDDEEFF", testKey); err != nil || id.MAC != "AABBCCDDEEFF" {
		t.Fatalf("sign-in: %+v %v", id, err)
	}
}

func TestChangeRefusesAChallengeForADifferentMatBeforeAnswering(t *testing.T) {
	f := linked(func(*fake, []byte) { t.Error("answered another mat's challenge") })
	if _, _, err := f.s.ProbeChange(bg, "AABBCCDDEE00", testKey); !errors.Is(err, ErrSignInMismatch) {
		t.Fatalf("wrong challenge: %v", err)
	}
}
