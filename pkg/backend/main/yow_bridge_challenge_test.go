package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

const appVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func exchangeBody(token, attempt, verifier string) string {
	raw, _ := json.Marshal(bridgeproto.ExchangeRequest{Token: token, AttemptID: attempt, Verifier: verifier})
	return string(raw)
}

// An invitation made for the phone app works only with the verifier of its challenge, is not used up
// by a wrong one, and counts a wrong one like a wrong token.
func TestAnInvitationWithAChallengeNeedsItsVerifier(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)
	challenge := sharedbridge.Challenge(appVerifier)
	form := apiclient.BridgeInviteForm{HouseholdID: home.ID, Current: testPassword, Kind: "dexafix", Challenge: challenge}

	for name, change := range map[string]func(f *apiclient.BridgeInviteForm){
		"too short":   func(f *apiclient.BridgeInviteForm) { f.Challenge = challenge[1:] },
		"not base64":  func(f *apiclient.BridgeInviteForm) { f.Challenge = "+" + challenge[1:] },
		"YOW's kind":  func(f *apiclient.BridgeInviteForm) { f.Kind = "yow" },
		"no kind set": func(f *apiclient.BridgeInviteForm) { f.Kind = "" },
	} {
		bad := form
		change(&bad)
		var apiErr *apiclient.Error
		if _, err := r.client.BridgeInvite(ann.ctx(), bad); !errors.As(err, &apiErr) || apiErr.Status != 400 || apiErr.Message != msgBridgeChallenge {
			t.Error(name, err)
		}
	}

	inv, err := r.client.BridgeInvite(ann.ctx(), form)
	if err != nil {
		t.Fatal(err)
	}
	exchange := func(attempt, verifier string) (int, string) {
		return send(t, "POST", public+sharedbridge.PathExchange, exchangeBody(inv.Token, attempt, verifier), nil)
	}
	refused := func(attempt, verifier string) {
		t.Helper()
		if code, body := exchange(attempt, verifier); code != 401 {
			t.Fatal(verifier, code, body)
		}
	}
	refused("a1", "")
	refused("a1", appVerifier+"x")
	code, first := exchange("a1", appVerifier)
	if code != 200 {
		t.Fatal(code, first)
	}
	// The same attempt again, as after a lost reply, needs the verifier too.
	if code, again := exchange("a1", appVerifier); code != 200 || again != first {
		t.Fatal(code, again)
	}
	refused("a1", "")
	refused("a1", appVerifier+"x")
	refused("a2", appVerifier) // used up
	for range maxBridgeFailures {
		exchange("a1", "wrong")
	}
	if code, body := exchange("a1", "wrong"); code != 429 {
		t.Fatal("wrong verifiers are not counted:", code, body)
	}
}

// The other invitations do not look at a verifier, and the client sends one only when asked to.
func TestAnInvitationWithoutAChallengeIgnoresAVerifier(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home, other := r.household("Home", ann), r.household("Other", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)

	yows, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: home.ID, Current: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := send(t, "POST", "http://"+r.gw+bridgeproto.PathExchange, exchangeBody(yows.Token, "a1", appVerifier), nil); code != 200 ||
		!strings.Contains(body, bridgeproto.DeriveCredential(yows.Token, "a1")) {
		t.Fatal(code, body)
	}

	for household, c := range map[int64]struct {
		verifier string
		options  []bridgeclient.ExchangeOption
	}{
		home.ID:  {},
		other.ID: {options: []bridgeclient.ExchangeOption{bridgeclient.WithVerifier(appVerifier)}},
	} {
		inv, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: household, Current: testPassword, Kind: "dexafix"})
		if err != nil {
			t.Fatal(err)
		}
		p, err := bridgeclient.Exchange(context.Background(), nil,
			bridgeclient.Invitation{Version: 1, Server: inv.Server, Token: inv.Token, Type: inv.Type}, "test", c.options...)
		if err != nil || p.Credential == "" {
			t.Fatal(err)
		}
	}
}
