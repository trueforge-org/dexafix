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
// end with the password, in every household, and nobody else's.
func TestAChangedPasswordEndsTheBridgesAndInvitationsOfThatPerson(t *testing.T) {
	for name, change := range passwordPaths {
		t.Run(name, func(t *testing.T) {
			r := newOwnerRig(t, nil)
			ann, ben := r.person("ann", true), r.person("ben", true)
			home, other := r.household("Home", ann), r.household("Other", ann)
			r.join(home, ann, ben, true)
			public := publicAPI(t, r.b)
			setBaseURL(t, r.b, public)

			r.quietBridge(ann, home.ID)
			own, _ := r.bridge()
			own.PingInterval = -1
			ann.pairOwn(r.bridgeNode, own, public, other.ID)
			ours := r.serve(own)
			ours.s.Ping()
			r.wait("a pong", func() bool { return own.Pongs() > 0 })
			r.quietBridge(ben, home.ID)
			pending, err := r.client.BridgeInvite(ann.ctx(), apiclient.BridgeInviteForm{HouseholdID: home.ID})
			if err != nil {
				t.Fatal(err)
			}

			if code := change(r, ann); code != 200 {
				t.Fatal("the change:", code)
			}

			if got := r.ended(ours); got != bridgeproto.CloseRevoked {
				t.Fatalf("the bridge closed with %d", got)
			}
			if code, body := send(t, "POST", public+sharedbridge.PathExchange, `{"token":"`+pending.Token+`","attemptId":"a1"}`, nil); code != 401 {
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
	r := newOwnerRig(t, nil)
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	public := publicAPI(t, r.b)
	setBaseURL(t, r.b, public)
	wrong := strings.Repeat("0", 64)
	guess := func() (exchange, socket int) {
		exchange, _ = send(t, "POST", public+sharedbridge.PathExchange, `{"token":"`+wrong+`","attemptId":"a1"}`, nil)
		socket, _ = send(t, "GET", public+sharedbridge.PathSocket, "", upgrade(wrong))
		return exchange, socket
	}
	for range maxBridgeFailures {
		guess()
	}
	if e, s := guess(); e != 429 || s != 429 {
		t.Fatal("guesses after many:", e, s)
	}
	sim, _ := r.bridge()
	ann.pairOwn(r.bridgeNode, sim, public, home.ID) // fails the test when refused
	s := r.serve(sim)
	r.wait("the bridge", func() bool { return ann.connected(r.bridgeNode, home.ID) })
	if e, c := guess(); e != 429 || c != 429 {
		t.Fatal("guesses after a right one:", e, c)
	}
	s.s.Close()
	if err := <-s.done; errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
