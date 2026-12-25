package mainbackend

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
)

const newBridgeOwnerPassword = "another long password 42"

// passwordPaths are the ways a password is changed, each answering the status of the request.
var passwordPaths = map[string]func(r *bridgeRig, p *bridgePerson) int{
	"a change of one's own": func(r *bridgeRig, p *bridgePerson) int {
		code, _ := p.call(r.bridgeNode, "POST", "/users/"+strconv.FormatInt(p.u.ID, 10)+"/password",
			`{"Current":"`+testPassword+`","Password":"`+newBridgeOwnerPassword+`","Confirm":"`+newBridgeOwnerPassword+`"}`)
		return code
	},
	"an administrator setting one": func(r *bridgeRig, p *bridgePerson) int {
		code, _ := r.root().call(r.bridgeNode, "POST", "/admin/users/"+strconv.FormatInt(p.u.ID, 10)+"/password",
			`{"Password":"`+newBridgeOwnerPassword+`"}`)
		return code
	},
	"a reset": func(r *bridgeRig, p *bridgePerson) int {
		t := r.t
		t.Helper()
		token := "reset-token-0123456789abcdef"
		if err := r.st.CreatePasswordReset(context.Background(), hashToken(token), p.u.ID, nil, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest("POST", r.api.URL+apiclient.Prefix+"/auth/password/reset",
			strings.NewReader(`{"Password":"`+newBridgeOwnerPassword+`","Confirm":"`+newBridgeOwnerPassword+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(apiclient.HeaderService, bridgeSecret)
		req.Header.Set(apiclient.HeaderResetToken, token)
		req.Header.Set(apiclient.HeaderClientIP, "203.0.113.9")
		resp, err := noRedirectClient().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	},
}

func (r *bridgeRig) passwordIs(userID int64, password string) bool {
	r.t.Helper()
	id, err := r.st.GetIdentity(context.Background(), models.ProviderLocal, localSubject(userID))
	if err != nil {
		r.t.Fatal(err)
	}
	return bcrypt.CompareHashAndPassword([]byte(id.Secret), []byte(password)) == nil
}

// Somebody who had the old password may have paired a bridge, or hold an invitation for one. Both
// end with the password, in every household and for both kinds of bridge, and nobody else's.
func TestAChangedPasswordEndsTheBridgesAndInvitationsOfThatPerson(t *testing.T) {
	for name, change := range passwordPaths {
		t.Run(name, func(t *testing.T) {
			r := newOwnerRig(t, nil)
			ann, ben := r.person("ann", true), r.person("ben", true)
			home, other := r.household("Home", ann), r.household("Other", ann)
			r.join(home, ann, ben, true)
			public := publicAPI(t, r.b)
			setBaseURL(t, r.b, public)

			_, yows := r.quietBridge(ann, home.ID)
			own, _ := r.bridge()
			own.PingInterval = -1
			ann.pairOwn(r.bridgeNode, own, public, other.ID)
			ours := r.serve(own)
			ours.s.Ping()
			r.wait("a pong", func() bool { return own.Pongs() > 0 })
			r.quietBridge(ben, home.ID)
			pending, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: home.ID, Current: testPassword})
			if err != nil {
				t.Fatal(err)
			}

			if code := change(r, ann); code != 200 {
				t.Fatal("the change:", code)
			}

			for kind, s := range map[string]*served{"YOW's": yows, "ours": ours} {
				if got := r.ended(s); got != bridgeproto.CloseRevoked {
					t.Fatalf("%s bridge closed with %d", kind, got)
				}
			}
			if code, body := send(t, "POST", "http://"+r.gw+bridgeproto.PathExchange, `{"token":"`+pending.Token+`","attemptId":"a1"}`, nil); code != 401 {
				t.Fatal("the pending invitation:", code, body)
			}
			all, err := r.reg.ListBridges(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range all {
				if b.Revoked != (b.UserID == ann.u.ID) {
					t.Errorf("bridge of user %d revoked: %t", b.UserID, b.Revoked)
				}
			}
		})
	}
}

// The password stays as it was when the pairings cannot be ended.
func TestThePasswordStaysWhenTheBridgesCannotBeEnded(t *testing.T) {
	for name, change := range passwordPaths {
		t.Run(name, func(t *testing.T) {
			r := newOwnerRig(t, nil)
			ann := r.person("ann", true)
			breakTable(t, r.st, "yow_bridge_invitations")
			if code := change(r, ann); code != 500 {
				t.Fatal("the change:", code)
			}
			if !r.passwordIs(ann.u.ID, testPassword) {
				t.Error("the password changed")
			}
		})
	}
}

// Wrong invitations and credentials count for an address that others may share, so they never keep a
// right one out.
func TestAValidBridgeGetsInBehindAnAddressThatGuessed(t *testing.T) {
	wrong := strings.Repeat("0", 64)
	for name, door := range map[string]struct {
		exchange, socket func(r *bridgeRig, public string) string
		pair             func(r *bridgeRig, p *bridgePerson, b *bridgesim.Bridge, public string, household int64)
	}{
		"YOW's door": {
			exchange: func(r *bridgeRig, _ string) string { return "http://" + r.gw + bridgeproto.PathExchange },
			socket:   func(r *bridgeRig, _ string) string { return "http://" + r.gw + bridgeproto.PathSocket },
			pair: func(r *bridgeRig, p *bridgePerson, b *bridgesim.Bridge, _ string, household int64) {
				p.pair(r.bridgeNode, b, household)
			},
		},
		"our door": {
			exchange: func(_ *bridgeRig, public string) string { return public + sharedbridge.PathExchange },
			socket:   func(_ *bridgeRig, public string) string { return public + sharedbridge.PathSocket },
			pair: func(r *bridgeRig, p *bridgePerson, b *bridgesim.Bridge, public string, household int64) {
				p.pairOwn(r.bridgeNode, b, public, household)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOwnerRig(t, nil)
			ann := r.person("ann", true)
			home := r.household("Home", ann)
			public := publicAPI(t, r.b)
			setBaseURL(t, r.b, public)
			guess := func() (exchange, socket int) {
				exchange, _ = send(t, "POST", door.exchange(r, public), `{"token":"`+wrong+`","attemptId":"a1"}`, nil)
				socket, _ = send(t, "GET", door.socket(r, public), "", upgrade(wrong))
				return exchange, socket
			}
			for range maxBridgeFailures {
				guess()
			}
			if e, s := guess(); e != 429 || s != 429 {
				t.Fatal("guesses after many:", e, s)
			}
			sim, _ := r.bridge()
			door.pair(r, ann, sim, public, home.ID) // fails the test when refused
			s := r.serve(sim)
			r.wait("the bridge", func() bool { return ann.connected(r.bridgeNode, home.ID) })
			if e, c := guess(); e != 429 || c != 429 {
				t.Fatal("guesses after a right one:", e, c)
			}
			s.s.Close()
			if err := <-s.done; errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}
