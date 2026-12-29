package matbackend

import (
	"context"
	"testing"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

func TestLiveHeadersAreSentOnlyOnTlsWithAKeyAndTarget(t *testing.T) {
	key, err := matlive.LiveKey("001122AABBCC", "secret")
	if err != nil {
		t.Fatal(err)
	}
	target := "192.0.2.10:8446"
	called := 0
	s := &Service{LiveTarget: func(context.Context) string { called++; return target }}
	mat := matstore.Device{MAC: "001122AABBCC", Secret: "secret"}
	hs := s.liveHeaders(context.Background(), mat, true)
	want := map[string]string{
		matlive.HeaderCommand:    string(matlive.CommandLive),
		matlive.HeaderLiveKey:    key.Hex(),
		matlive.HeaderLiveTarget: target,
	}
	if len(hs) != len(want) {
		t.Fatalf("headers %+v", hs)
	}
	for _, h := range hs {
		if want[h.Name] != h.Value {
			t.Errorf("%s=%q, want %q", h.Name, h.Value, want[h.Name])
		}
	}
	if called != 1 {
		t.Fatalf("the target was read %d times", called)
	}
	for name, tc := range map[string]struct {
		tls  bool
		hook func(context.Context) string
		mat  matstore.Device
	}{
		"plain HTTP": {false, s.LiveTarget, mat},
		"no hook":    {true, nil, mat},
		"no MAC":     {true, s.LiveTarget, matstore.Device{Secret: "secret"}},
		"no secret":  {true, s.LiveTarget, matstore.Device{MAC: "001122AABBCC"}},
		"no target":  {true, func(context.Context) string { return "" }, mat},
		"bad secret": {true, s.LiveTarget, matstore.Device{MAC: "001122AABBCC", Secret: " "}},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &Service{LiveTarget: tc.hook}
			if got := svc.liveHeaders(context.Background(), tc.mat, tc.tls); got != nil {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestLiveHeadersUseTheMatsOwnKey(t *testing.T) {
	s := &Service{LiveTarget: func(context.Context) string { return "192.0.2.10:8446" }}
	hs := s.liveHeaders(context.Background(), matstore.Device{MAC: "00:11:22:AA:BB:CC", Secret: "s3cret"}, true)
	key, _ := matlive.LiveKey("001122AABBCC", "s3cret")
	var got string
	for _, h := range hs {
		if h.Name == matlive.HeaderLiveKey {
			got = h.Value
		}
	}
	if got != key.Hex() {
		t.Fatalf("key %q, want %q", got, key.Hex())
	}
}
