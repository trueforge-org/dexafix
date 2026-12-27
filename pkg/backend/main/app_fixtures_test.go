package mainbackend

// ios/fixtures holds an example of each answer the phone app reads. The app's tests decode them, and
// this test keeps them true to what the server sends.

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/estimate"
)

// fixture decodes a file of ios/fixtures into v, refusing what v does not have.
func fixture(t *testing.T, name string, v any) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../ios/fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	strictly(t, name, raw, v)
	return raw
}

func strictly(t *testing.T, what string, raw []byte, v any) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		t.Fatalf("%s: %v\n%s", what, err, raw)
	}
}

// shape is the names in a JSON value, without the values.
func shape(t *testing.T, raw []byte) []string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var names []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		if m, ok := v.(map[string]any); ok {
			for k, inner := range m {
				walk(prefix+"."+k, inner)
			}
			return
		}
		names = append(names, prefix+" "+reflect.TypeOf(v).String())
	}
	walk("", v)
	slices.Sort(names)
	return names
}

func TestTheFixturesOfThePhoneAppAreTrue(t *testing.T) {
	var info appInfoJSON
	var me meJSON
	var token appTokenJSON
	var estimates estimate.Result
	var refusal apiErrorJSON
	rawInfo := fixture(t, "info.json", &info)
	rawMe := fixture(t, "me.json", &me)
	rawToken := fixture(t, "token.json", &token)
	fixture(t, "estimates.json", &estimates)
	fixture(t, "error.json", &refusal)

	g := newRig(t)
	uid, ck := g.signUp("alex")
	if err := g.st.UpdateUserProfile(t.Context(), uid, "alex", "Alex", "Example", "alex@example.com", nil); err != nil {
		t.Fatal(err)
	}
	h := g.b.APIHandler()

	got := apiDo(h, "192.0.2.1", "GET", "/api/v1/info", "", "")
	var live appInfoJSON
	strictly(t, "info", got.Body.Bytes(), &live)
	if !reflect.DeepEqual(live, info) || !reflect.DeepEqual(shape(t, got.Body.Bytes()), shape(t, rawInfo)) {
		t.Fatalf("info is %s", got.Body)
	}

	got = exchangeOn(h, "192.0.2.1", g.code(uid, ck, time.Minute), appVerifier)
	var liveToken appTokenJSON
	strictly(t, "token", got.Body.Bytes(), &liveToken)
	if !reflect.DeepEqual(shape(t, got.Body.Bytes()), shape(t, rawToken)) || len(liveToken.Token) != len(token.Token) || !reflect.DeepEqual(token.User, me) {
		t.Fatalf("token is %s", got.Body)
	}

	got = apiDo(h, "192.0.2.1", "GET", "/api/v1/me", "", liveToken.Token)
	if !reflect.DeepEqual(shape(t, got.Body.Bytes()), shape(t, rawMe)) {
		t.Fatalf("me is %s", got.Body)
	}
	var liveMe meJSON
	strictly(t, "me", got.Body.Bytes(), &liveMe)
	liveMe.ID, liveMe.Timezone = me.ID, me.Timezone // the example is a person in a time zone of their own
	if liveMe != me {
		t.Fatalf("me is %+v, the fixture %+v", liveMe, me)
	}

	got = apiDo(h, "192.0.2.1", "GET", "/api/v1/users/0/scale-readings", "", liveToken.Token)
	var liveRefusal apiErrorJSON
	strictly(t, "error", got.Body.Bytes(), &liveRefusal)
	if liveRefusal != refusal {
		t.Fatalf("the refusal is %s", got.Body)
	}
}
