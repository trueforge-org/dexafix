package frontend

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	bodybackend "github.com/trueforge-org/dexafix/pkg/backend/body"
	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

const scaleRecord = `{"format":"YOW-BLE-device-v1","model":"WBS13","name":"Body Smart","mac":"02:00:00:00:00:21","session_secret":"0123456789abcdef",
 "hardware_version":16777215,"bootloader_version":2,"firmware_version":103,"rescue_version":16777215,"captured_at":%d}`

// household puts the scale in a household that the first user owns.
func (f *faultStack) household(scaleID int64) {
	f.t.Helper()
	ctx := context.Background()
	h, err := f.store.CreateHousehold(ctx, models.Household{Name: "Home", CreatedBy: 1}, 1)
	if err == nil {
		err = f.store.BindSharedDevice(ctx, scaleID, h.ID)
	}
	if err != nil {
		f.t.Fatal(err)
	}
}

// newScalesStack is newFaultStack with a backend that has the YOW tables.
func newScalesStack(t *testing.T) *faultStack {
	t.Helper()
	st, err := sqlstore.Open(context.Background(), sqlstore.DriverSQLite, "file:scales-"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)", append(yowstore.Options(), matstore.Options()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bodyClient, _, err := bodybackend.NewInProcess(st)
	if err != nil {
		t.Fatal(err)
	}
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	b, err := mainbackend.NewBackend(st, mainbackend.WithBody(bodyClient), mainbackend.WithYOW(reg, reg), mainbackend.WithWSM02(mats, mats))
	if err != nil {
		t.Fatal(err)
	}
	b.DisableInternalBudget() // the frontend tests drive the backend hard from one address
	t.Cleanup(b.Close)
	b.SetServiceSecrets(testSecret, "previous-secret-0123456789abcdef")
	bs := httptest.NewServer(b.InternalHandler())
	t.Cleanup(bs.Close)
	target, _ := url.Parse(bs.URL)
	fs := &faultStack{t: t, store: st, faults: map[string]faultFn{}, except: map[string]bool{}}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, apiclient.Prefix)
		fs.mu.Lock()
		fn := fs.faults[key]
		if fn == nil && fs.all != nil && !fs.except[key] {
			fn = fs.all
		}
		fs.mu.Unlock()
		if fn != nil {
			fn(w, r)
			return
		}
		httputil.NewSingleHostReverseProxy(target).ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	client, err := apiclient.New(proxy.URL, nil, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	f, err := NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	fs.f = f
	fs.web = httptest.NewServer(f.Handler())
	t.Cleanup(fs.web.Close)
	jar, _ := cookiejar.New(nil)
	fs.c = &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if res := fs.post("/signup", url.Values{"username": {"root"}, "email": {"root@example.com"}, "password": {testPassword}, "confirm": {testPassword}}); res.code != http.StatusSeeOther {
		t.Fatalf("signup: %d %s", res.code, res.body)
	}
	return fs
}

// followed is the page a redirect leads to.
func (fs *faultStack) followed(res result) result {
	fs.t.Helper()
	if res.code != http.StatusSeeOther {
		fs.t.Fatalf("not a redirect: %d %s", res.code, res.body)
	}
	return fs.get(res.header.Get("Location"))
}

func TestTheScalesPageSaysSoWhenTheServerHasNoYowSupport(t *testing.T) {
	fs := newFaultStack(t)
	if res := fs.get("/admin/scales"); res.code != 200 || !strings.Contains(res.body, "without support for scales") {
		t.Fatalf("%d %s", res.code, res.body)
	}
	if res := fs.get("/admin"); !strings.Contains(res.body, `href="/admin/scales"`) {
		t.Fatal("the Admin page does not link to the scales")
	}
	if res := fs.anonymous("GET", "/admin/scales", nil); res.code == 200 {
		t.Fatal("an anonymous visitor saw the scales page")
	}
}

func enrolForm(record string) url.Values {
	return v("record", record, "label", "Bathroom", "time_zone", "Europe/Amsterdam")
}

func TestAnAdministratorEnrolsAScaleAndManagesIt(t *testing.T) {
	fs := newScalesStack(t)
	page := fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", "0", 1))))
	if !strings.Contains(page.body, "Unsupported") && !strings.Contains(page.body, "capture time") {
		t.Fatalf("a stale record was accepted: %s", page.body)
	}
	rec := strings.Replace(scaleRecord, "%d", itoa(nowUnix()-5), 1)
	page = fs.followed(fs.post("/admin/scales/enroll", enrolForm(rec)))
	contains(t, page.body, "The scale was added", `href="/admin/scales/1">Bathroom</a>`)
	detail := fs.get("/admin/scales/1").body
	for _, want := range []string{"Bathroom", "Body Smart (WBS13)", "020000000021", "Bluetooth", "Europe/Amsterdam", "not needed"} {
		if !strings.Contains(detail, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(page.body+detail, "0123456789abcdef") {
		t.Fatal("the secret is on the page")
	}
	// The slot editor takes members of the scale's household; a blank row is skipped.
	fs.household(1)
	page = fs.followed(fs.post("/admin/scales/1/slots", url.Values{
		"slot_user": {"root", "", "root2"}, "slot_id": {"3", "", ""}, "slot_short": {"rt", "x"}, "slot_screens": {""},
	}))
	if !strings.Contains(page.body, "no user named") {
		t.Fatalf("a missing user was not reported: %s", page.body)
	}
	page = fs.followed(fs.post("/admin/scales/1/slots", url.Values{"slot_user": {"root", ""}, "slot_id": {"3"}, "slot_short": {"rt"}}))
	if !strings.Contains(page.body, "were saved") || !strings.Contains(page.body, `value="RT"`) || !strings.Contains(page.body, `value="3"`) {
		t.Fatalf("%s", page.body)
	}
	// A typed reference weight goes along, with a comma or a point; nonsense is refused here.
	page = fs.followed(fs.post("/admin/scales/1/slots", url.Values{"slot_user": {"root"}, "slot_id": {"3"}, "slot_short": {"rt"}, "slot_weight": {"72,5"}}))
	if !strings.Contains(page.body, "were saved") || !strings.Contains(page.body, "has no height, birth date and sex") {
		t.Fatal(page.body)
	}
	for _, v := range []string{"heavy", "1"} {
		if page = fs.followed(fs.post("/admin/scales/1/slots", url.Values{"slot_user": {"root"}, "slot_short": {"rt"}, "slot_weight": {v}})); !strings.Contains(page.body, "between 2 and 500") {
			t.Fatal(v, page.body)
		}
	}
	if page = fs.followed(fs.post("/admin/scales/1/slots", url.Values{"slot_user": {"root"}, "slot_id": {"x"}, "slot_short": {"rt"}})); !strings.Contains(page.body, "whole number") {
		t.Fatal("a bad slot number was not reported")
	}
	page = fs.followed(fs.post("/admin/scales/1", v("label", "Kitchen", "time_zone", "Europe/Berlin")))
	if !strings.Contains(page.body, "saved") || !strings.Contains(page.body, "Kitchen") || !strings.Contains(page.body, "<dt>State</dt><dd>Off</dd>") {
		t.Fatalf("%s", page.body)
	}
	// The model keeps its own list of people: it has no capture button, and asking says so.
	if strings.Contains(page.body, "Recapture settings") {
		t.Fatal("a capture button on a model without one")
	}
	if page = fs.followed(fs.post("/admin/scales/1/capture", nil)); !strings.Contains(page.body, "nothing to capture") {
		t.Fatal("capture", page.body)
	}
	contains(t, fs.get("/admin/scales/1").body, `data-confirm="Remove Kitchen? This cannot be undone."`)
	page = fs.followed(fs.post("/admin/scales/1/delete", nil))
	if !strings.Contains(page.body, "removed") || strings.Contains(page.body, "Kitchen") {
		t.Fatalf("%s", page.body)
	}
}

func TestEnrolmentFormsAreCheckedBeforeTheBackendIsAsked(t *testing.T) {
	fs := newScalesStack(t)
	for name, rec := range map[string]string{"empty": "", "not json": "{nope", "too big": `"` + strings.Repeat("x", 4100) + `"`} {
		page := fs.followed(fs.post("/admin/scales/enroll", enrolForm(rec)))
		if !strings.Contains(page.body, "Paste the whole enrolment record") {
			t.Errorf("%s: %s", name, page.body)
		}
	}
	for _, p := range []string{"/admin/scales/abc", "/admin/scales/abc/delete", "/admin/scales/abc/slots", "/admin/scales/abc/capture"} {
		if res := fs.post(p, nil); res.code != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.code)
		}
	}
}

func TestEveryScalesCallSaysTheBackendIsUnavailableWhenItFails(t *testing.T) {
	calls := []pageCall{
		{"the page", "GET", "/admin/scales", nil},
		{"a scale", "GET", "/admin/scales/1", nil},
		{"enrolling", "POST", "/admin/scales/enroll", enrolForm(`{"a":1}`)},
		{"saving", "POST", "/admin/scales/1", v("label", "x")},
		{"deleting", "POST", "/admin/scales/1/delete", nil},
		{"slots", "POST", "/admin/scales/1/slots", nil},
		{"capture", "POST", "/admin/scales/1/capture", nil},
	}
	for name, fault := range map[string]faultFn{"answers 500": serverError, "cuts the connection": cutOff} {
		t.Run("a backend that "+name, func(t *testing.T) {
			fs := newScalesStack(t)
			fs.failAll(fault, guards...)
			for _, c := range calls {
				var res result
				if c.method == "GET" {
					res = fs.get(c.path)
				} else {
					res = fs.post(c.path, c.form)
				}
				if res.code != http.StatusServiceUnavailable || !strings.Contains(res.body, "temporarily unavailable") {
					t.Errorf("%s: %d %q", c.name, res.code, res.body)
				}
			}
		})
	}
}

func nowUnix() int64 { return time.Now().Unix() }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestALongMessageOfTheBackendIsCutOnTheScalesPage(t *testing.T) {
	fs := newScalesStack(t)
	fs.followed(fs.post("/admin/scales/enroll", enrolForm(strings.Replace(scaleRecord, "%d", itoa(nowUnix()-5), 1))))
	res := fs.post("/admin/scales/1/slots", url.Values{"slot_user": {strings.Repeat("x", 2*maxFlashLen)}, "slot_short": {"x"}})
	if !strings.HasPrefix(res.header.Get("Location"), "/admin/scales/1?") {
		t.Errorf("%q", res.header.Get("Location"))
	}
	if res.code != http.StatusSeeOther || len(res.header.Get("Location")) > 4*maxFlashLen {
		t.Fatalf("%d %d", res.code, len(res.header.Get("Location")))
	}
}
