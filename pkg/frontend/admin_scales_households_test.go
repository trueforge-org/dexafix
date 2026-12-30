package frontend

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func TestAnUnboundScaleIsPutInAHouseholdAndBridgesAreRevoked(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", itoa(nowUnix()-5), 1))))
	contains(t, fs.get("/admin/scales").body, `<span class="badge">None</span>`, "No bridge is paired")
	page := fs.get("/admin/scales/1")
	contains(t, page.body, "This scale is in no household", "There is no household yet", `<span class="badge">None</span>`)
	if strings.Contains(page.body, "Save people") {
		t.Error("an unbound scale offers slots")
	}

	fs.followed(fs.post("/admin/households", v("name", "Home")))
	contains(t, fs.get("/admin/scales/1").body, `<option value="1">Home</option>`)
	if res := fs.post("/admin/scales/1/household", nil); res.code != http.StatusNotFound {
		t.Errorf("no household chosen: %d", res.code)
	}
	page = fs.followed(fs.post("/admin/scales/1/household", v("household", "1")))
	contains(t, page.body, `href="/admin/households/1">Home</a>`, "A scale never changes household", "Save people")
	contains(t, fs.get("/admin/households/1").body, `href="/admin/scales/1">`)

	reg := yowstore.NewSQL(fs.store.DB(), fs.store.Sealer())
	if err := reg.CreateBridge(context.Background(), yowstore.Bridge{HelperID: "helper-1", CredentialHash: "h", UserID: 1, HouseholdID: 1,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	contains(t, fs.get("/admin/scales").body, "<td>root</td><td>Home</td>", "Not connected", `action="/admin/scales/bridges/helper-1/revoke"`)
	contains(t, fs.followed(fs.post("/admin/scales/bridges/helper-1/revoke", nil)).body, "The pairing was ended.", "No bridge is paired")
	if res := fs.post("/admin/scales/bridges/nope/revoke", nil); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
	if res := fs.post("/admin/scales/x/household", nil); res.code != http.StatusNotFound {
		t.Errorf("%d", res.code)
	}
}

func TestTheScalesPageShowsABridgeWithoutAHouseholdAndFailsWithItsLists(t *testing.T) {
	fs := newScalesStack(t)
	fs.fail(answering(200, `{"bridges":[{"helperId":"h","userId":1,"user":"root","connected":true,"lastPing":100,"createdAt":1,"expiresAt":2}]}`), "GET", "/admin/yow/bridges")
	contains(t, fs.get("/admin/scales").body, "<td>none</td>", "<td>Connected</td>", "1970-01-01")
	for _, path := range []string{"/admin/yow/bridges", "/admin/sleep"} {
		fs.heal()
		fs.fail(serverError, "GET", path)
		if res := fs.get("/admin/scales"); res.code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", path, res.code)
		}
	}
	// An unbound scale asks where it can go.
	fs.heal()
	fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", itoa(nowUnix()-5), 1))))
	for _, path := range []string{"/admin/households", "/admin/yow/scales"} {
		fs.heal()
		fs.fail(serverError, "GET", path)
		if res := fs.get("/admin/scales/1"); res.code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d", path, res.code)
		}
	}
	// A number that is no scale is looked for among the mats.
	fs.heal()
	fs.fail(serverError, "GET", "/admin/sleep")
	if res := fs.get("/admin/scales/99"); res.code != http.StatusServiceUnavailable {
		t.Errorf("%d", res.code)
	}
	fs.heal()
	for _, p := range []string{"/admin/scales/99", "/admin/scales/x"} {
		if res := fs.get(p); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}
