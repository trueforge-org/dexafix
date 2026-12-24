package mainbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	yowbackup "github.com/trueforge-org/dexafix/pkg/yow/backup"
)

// The import of a YourOwnWeigh backup, over the real internal api (a TCP split) and the pages.

// yowExport is a backup of two people: Alex with two weigh-ins (one with the impedance), a heart
// rate, and a reading of a wrong clock; Sam with one weigh-in; and one that YOW gave to nobody.
func yowExport(t *testing.T) []byte {
	t.Helper()
	n := 0
	row := func(user any, at int64, quality, measures string) map[string]any {
		n++
		return map[string]any{"id": n, "scale_id": 1, "user_id": user, "meastime": at, "time_quality": quality,
			"weight_value": nil, "weight_unit": nil, "measures_json": measures, "group_json": nil}
	}
	const day = 86400
	weigh := func(g int) string { return `[{"type":1,"value":` + strconv.Itoa(g) + `,"unit":-3}]` }
	first := devNow.Unix() - 10*day
	out, err := json.Marshal(map[string]any{"format": "YOW-backup-v1", "schemaVersion": 1, "sections": map[string]any{
		"users":  []any{map[string]any{"id": 1, "name": "Alex", "short_name": "ALX"}, map[string]any{"id": 2, "name": "Sam", "short_name": "SAM"}},
		"scales": []any{map[string]any{"id": 1, "model": "WBS13", "mac": devScaleMAC, "secret": "DEVICESECRET"}},
		"readings": []any{
			row(1, first, "trusted", `[{"type":1,"value":80000,"unit":-3},{"type":189,"value":500,"unit":0}]`),
			row(1, first+day, "trusted", weigh(80100)),
			row(1, first+day, "trusted", weigh(80200)), // the same identity: taken once
			row(1, first+day+1, "trusted", `[{"type":11,"value":61,"unit":0}]`),
			row(1, 100, "untrusted", weigh(79000)),
			row(2, first, "trusted", weigh(60000)),
			row(nil, first, "trusted", weigh(50000)),
		},
	}, "accessSettings": []any{map[string]any{"key": "accounts", "value": "owner@example.com:ACCOUNTHASH"},
		map[string]any{"key": "oidc_client_secret", "value": "OIDCCLIENTSECRET"}}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (r *devRig) preview(p person) apiclient.ImportPreview {
	r.t.Helper()
	out, err := r.api.HouseholdImportPreview(p.ctx, p.ID, r.house, yowExport(r.t))
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *devRig) importAs(p person, data string, people map[int64]int64) (apiclient.DeviceResult, error) {
	return r.api.HouseholdImport(p.ctx, p.ID, r.house, apiclient.ImportConfirm{Data: data, People: people, Current: testPassword})
}

func TestAYOWBackupIsPreviewedThenImportedOnceForTheChosenMembers(t *testing.T) {
	r, alex, sam, kim := home(t)
	p := r.preview(alex)
	answer, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"DEVICESECRET", "owner@example.com", "ACCOUNTHASH", "OIDCCLIENTSECRET"} {
		if strings.Contains(string(answer), secret) {
			t.Errorf("the preview holds %q", secret)
		}
	}
	if len(p.People) != 2 || p.Nobody != 1 || len(p.Targets) != 3 || p.Targets[0].Name != "alex" {
		t.Fatalf("%+v", p)
	}
	if a := p.People[0]; a.Weighins != 2 || a.Others != 1 || a.Left != 1 || a.From == nil || !a.To.After(*a.From) {
		t.Fatalf("%+v", a)
	}
	if len(r.readings(alex))+len(r.readings(sam)) != 0 {
		t.Fatal("a preview stored something")
	}

	res, err := r.importAs(alex, p.Data, map[int64]int64{1: sam.ID})
	want(t, "import", res, err, 0, false)
	if res.Message != "Imported. sam: 2 new, 0 already there." {
		t.Error(res.Message)
	}
	got := r.readings(sam)
	if len(got) != 2 || got[0].Source != models.SourceYOW || got[0].Device == nil || got[0].Device.Model != "WBS13" {
		t.Fatalf("%+v", got)
	}
	if len(r.readings(alex))+len(r.readings(kim)) != 0 {
		t.Error("readings went to someone who was not chosen")
	}
	u, _ := r.st.GetUser(context.Background(), sam.ID)
	ms, _, err := r.b.body.c.Measurements(context.Background(), r.b.body.subject(u), bodyapi.Page{Limit: 100})
	if err != nil || len(ms) != 3 {
		t.Fatal(len(ms), err)
	}
	impedance := false
	for _, m := range ms {
		impedance = impedance || m.Values["impedance_6k_ohm"] == 500
	}
	if !impedance {
		t.Error("the impedance was lost")
	}
	if n := r.notices(sam); len(n) != 1 || !strings.Contains(n[0], "alex imported readings") {
		t.Error(n)
	}
	if len(r.events(auditHouseholdImport)) != 1 {
		t.Error("not in the audit log")
	}

	// Again: nothing twice.
	res, err = r.importAs(alex, p.Data, map[int64]int64{1: sam.ID})
	want(t, "import again", res, err, 0, false)
	if !strings.Contains(res.Message, "0 new, 2 already there") || len(r.readings(sam)) != 2 || len(r.notices(sam)) != 1 {
		t.Error(res.Message, len(r.readings(sam)), r.notices(sam))
	}

	// What is stored is never changed by another file with the same external ids.
	changed, err := yowbackup.Decode(p.Data)
	if err != nil {
		t.Fatal(err)
	}
	for i := range changed.Readings {
		for j := range changed.Readings[i].Measures {
			changed.Readings[i].Measures[j].Value++
		}
	}
	before := r.readings(sam)
	res, err = r.importAs(alex, changed.Encode(), map[int64]int64{1: sam.ID})
	want(t, "a changed file", res, err, 0, false)
	if !strings.Contains(res.Message, "0 new, 2 already there") || !reflect.DeepEqual(before, r.readings(sam)) {
		t.Error(res.Message, r.readings(sam))
	}

	// A day that another source holds keeps what it has; into oneself there is no notice.
	// Noon of the day of the first weigh-in, whatever time of day the tests run at.
	at, weight := time.Unix(devNow.Unix()-10*86400, 0).UTC().Truncate(24*time.Hour).Add(12*time.Hour), 90.0
	if _, err := r.b.body.c.UpsertReadings(context.Background(), r.b.body.subject(kim.User),
		[]models.ScaleReading{{MeasuredAt: at, Source: "manual", Method: models.MethodScale, WeightKg: &weight}}); err != nil {
		t.Fatal(err)
	}
	res, err = r.importAs(alex, p.Data, map[int64]int64{2: kim.ID})
	want(t, "a day taken", res, err, 0, false)
	if !strings.Contains(res.Message, "1 days left out") || len(r.readings(kim)) != 1 || *r.readings(kim)[0].WeightKg != 90 {
		t.Error(res.Message, r.readings(kim))
	}
	res, err = r.importAs(alex, p.Data, map[int64]int64{2: alex.ID})
	want(t, "into oneself", res, err, 0, false)
	if len(r.notices(alex)) != 0 {
		t.Error(r.notices(alex))
	}
}

func TestAnImportIsRefusedUnlessEveryRuleHolds(t *testing.T) {
	r, alex, sam, kim := home(t)
	outsider := r.person("outsider")
	invited := r.person("invited")
	r.invite(alex, "invited")
	data := r.preview(alex).Data

	// Only an owner.
	if _, err := r.api.HouseholdImportPreview(sam.ctx, sam.ID, r.house, yowExport(t)); apiclient.StatusOf(err) != 403 {
		t.Error("a member previewed", err)
	}
	if _, err := r.importAs(sam, data, map[int64]int64{1: sam.ID}); apiclient.StatusOf(err) != 403 {
		t.Error("a member imported", err)
	}
	if _, err := r.api.HouseholdImportPreview(outsider.ctx, outsider.ID, r.house, yowExport(t)); apiclient.StatusOf(err) != 404 {
		t.Error("an outsider previewed", err)
	}

	for name, c := range map[string]struct {
		people map[int64]int64
		msg    string
	}{
		"an outsider":       {map[int64]int64{1: outsider.ID}, importMemberMsg},
		"someone invited":   {map[int64]int64{1: invited.ID}, importMemberMsg},
		"nobody":            {map[int64]int64{}, importNoneMsg},
		"one member twice":  {map[int64]int64{1: kim.ID, 2: kim.ID}, importTwiceMsg},
		"an unknown person": {map[int64]int64{7: kim.ID}, importUnknownMsg},
	} {
		res, err := r.importAs(alex, data, c.people)
		if err != nil || !res.Refused || res.Message != c.msg {
			t.Errorf("%s: %+v %v", name, res, err)
		}
	}
	res, err := r.api.HouseholdImport(alex.ctx, alex.ID, r.house, apiclient.ImportConfirm{Data: data, People: map[int64]int64{1: kim.ID}, Current: "wrong"})
	if !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Error("a wrong password", res, err)
	}
	if _, err := r.importAs(alex, "!!", nil); !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Error("broken data", err)
	}
	var out apiclient.DeviceResult
	path := "/users/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10) + "/import"
	if _, err := r.api.Do(alex.ctx, http.MethodPost, path, "text", &out); !apiclient.IsCode(err, apiclient.CodeInvalid) {
		t.Error("not an object", err)
	}
	for name, file := range map[string][]byte{"no backup": []byte("{}"), "just too large": make([]byte, apiclient.MaxImportFile+1), "far too large": make([]byte, apiclient.MaxImportFile+10)} {
		if _, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, file); !apiclient.IsCode(err, apiclient.CodeInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Only so many at once.
	importSlots <- struct{}{}
	importSlots <- struct{}{}
	_, err1 := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, yowExport(t))
	_, err2 := r.importAs(alex, data, map[int64]int64{1: kim.ID})
	<-importSlots
	<-importSlots
	if apiclient.StatusOf(err1) != 429 || apiclient.StatusOf(err2) != 429 {
		t.Error(err1, err2)
	}
	if len(r.readings(kim))+len(r.readings(sam)) != 0 {
		t.Fatal("a refused import stored something")
	}
}

func TestAnImportAsksSomeoneWithTwoStepVerificationForACode(t *testing.T) {
	r, alex, _, _ := home(t)
	data := r.preview(alex).Data
	ctx := context.Background()
	if err := r.st.PutPendingTOTP(ctx, alex.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, yowExport(t)); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Error("previewed without a code", err)
	}
	if _, err := r.importAs(alex, data, map[int64]int64{1: alex.ID}); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Error("imported without a code", err)
	}
}

// noUser is a store that cannot read one user.
type noUser struct {
	store.Store
	id int64
}

func (s noUser) GetUser(ctx context.Context, id int64) (models.User, error) {
	if id == s.id {
		return models.User{}, errFault
	}
	return s.Store.GetUser(ctx, id)
}

func TestAnImportFailsCleanly(t *testing.T) {
	for name, broken := range map[string]func(r *devRig, sam person){
		"the members cannot be listed": func(r *devRig, _ person) { r.faults.set("ListHouseholdMembers", 1) },
		"a member cannot be read":      func(r *devRig, sam person) { r.b.store = noUser{r.b.store, sam.ID} },
		"the body service is down":     func(r *devRig, _ person) { r.b.body = bodyService{c: bodyDown(r.t)} },
	} {
		t.Run(name, func(t *testing.T) {
			r, alex, sam, _ := home(t)
			data := r.preview(alex).Data
			broken(r, sam)
			if _, err := r.importAs(alex, data, map[int64]int64{1: sam.ID}); !errors.Is(err, apiclient.ErrUnavailable) {
				t.Error(err)
			}
			if name != "the body service is down" { // a preview does not need it
				if _, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, yowExport(t)); !errors.Is(err, apiclient.ErrUnavailable) {
					t.Error("preview", err)
				}
			}
		})
	}
	t.Run("a person with nothing to import", func(t *testing.T) {
		r, alex, sam, _ := home(t)
		r.b.body = bodyService{c: bodyDown(t)} // nothing to store: the service is not asked
		out, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house,
			[]byte(`{"format":"YOW-backup-v1","schemaVersion":1,"sections":{"users":[{"id":1,"name":"Alex"}],"readings":[]}}`))
		if err != nil {
			t.Fatal(err)
		}
		res, err := r.importAs(alex, out.Data, map[int64]int64{1: sam.ID})
		want(t, "nothing", res, err, 0, false)
	})
}

// uploadFile posts a file as the page's form does.
func uploadFile(t *testing.T, c *http.Client, u, field string, file []byte) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("note", "x"); err != nil {
		t.Fatal(err)
	}
	if field != "" {
		part, err := w.CreateFormFile(field, "backup.json")
		if err != nil {
			t.Fatal(err)
		}
		part.Write(file)
	}
	w.Close()
	resp, err := c.Post(u, w.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page bytes.Buffer
	page.ReadFrom(resp.Body)
	return resp, page.String()
}

func TestABackupIsImportedThroughThePages(t *testing.T) {
	r, alex, sam, _ := home(t)
	f, err := frontend.NewFrontend(r.api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	f.DisableLimits()
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	browser := func(name string) *http.Client {
		c := noRedirectClient()
		c.Transport = cookieTransport{&http.Cookie{Name: sessionCookie, Value: "session-of-" + name + "-0123456789abcdef"}}
		return c
	}
	owner, member := browser("alex"), browser("sam")
	base := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10)

	_, page := body(t, owner, ts.URL+base)
	shows(t, page, `href="`+base+`/import"`)
	_, page = body(t, owner, ts.URL+base+"/import")
	shows(t, page, `name="backup"`, "Scales, device secrets and passwords are not imported")
	samBase := "/u/" + strconv.FormatInt(sam.ID, 10) + "/households/" + strconv.FormatInt(r.house, 10) + "/import"
	if code, _ := body(t, member, ts.URL+samBase); code != http.StatusNotFound {
		t.Error("a member sees the import page", code)
	}
	if resp, _ := uploadFile(t, member, ts.URL+samBase, "backup", yowExport(t)); resp.StatusCode != http.StatusNotFound {
		t.Error("a member uploaded", resp.StatusCode)
	}
	mine := "/u/" + strconv.FormatInt(alex.ID, 10) + "/households/"
	for _, bad := range []string{mine + "x/import", mine + "99/import"} {
		if code, _ := body(t, owner, ts.URL+bad); code != http.StatusNotFound {
			t.Error(bad, code)
		}
	}

	resp, page := uploadFile(t, owner, ts.URL+base+"/import", "backup", yowExport(t))
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode, page)
	}
	shows(t, page, "Who gets what", "Alex", "ALX", "gave to nobody are not imported: 1.", `name="to_1"`, " to ")
	if strings.Contains(page, "DEVICESECRET") {
		t.Fatal("the secret is in the page")
	}
	data := regexp.MustCompile(`name="data" value="([^"]+)"`).FindStringSubmatch(page)[1]
	confirm := url.Values{"data": {html.UnescapeString(data)}, "to_1": {strconv.FormatInt(sam.ID, 10)}, "to_2": {""}, "current": {testPassword}}
	shows(t, visitor(t, owner, ts.URL, base+"/import/confirm", confirm), "Imported. sam: 2 new")
	if len(r.readings(sam)) != 2 {
		t.Fatal(r.readings(sam))
	}
	confirm.Set("current", "wrong")
	shows(t, visitor(t, owner, ts.URL, base+"/import/confirm", confirm), "password")

	// What cannot be read leads back with the reason.
	for name, c := range map[string]struct {
		field string
		file  []byte
		msg   string
	}{
		"no file":      {"", nil, "Choose a backup file"},
		"too large":    {"backup", make([]byte, apiclient.MaxImportFile+1), "Choose a backup file"},
		"not a backup": {"backup", []byte("x"), "not a YourOwnWeigh backup"},
	} {
		resp, _ := uploadFile(t, owner, ts.URL+base+"/import", c.field, c.file)
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatal(name, resp.StatusCode)
		}
		_, page := body(t, owner, ts.URL+resp.Header.Get("Location"))
		shows(t, page, c.msg)
	}
	if resp := post(t, owner, ts.URL+base+"/import", url.Values{"a": {"b"}}); resp.StatusCode != http.StatusSeeOther {
		t.Error("not an upload", resp.StatusCode)
	}
	big := url.Values{"data": {strings.Repeat("a", apiclient.MaxImportForm)}}
	shows(t, visitor(t, owner, ts.URL, base+"/import/confirm", big), "too large")
	if resp := post(t, owner, ts.URL+mine+"x/import/confirm", confirm); resp.StatusCode != http.StatusNotFound {
		t.Error("a bad household", resp.StatusCode)
	}

	// With two-step verification every step asks for the code first.
	ctx := context.Background()
	if err := r.st.PutPendingTOTP(ctx, alex.ID, "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, alex.ID, 1); err != nil {
		t.Fatal(err)
	}
	verify := base + "/verify?back=import"
	leadsToCode := func(what string, resp *http.Response) {
		t.Helper()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != verify {
			t.Error(what, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	got, err := owner.Get(ts.URL + base + "/import")
	if err != nil {
		t.Fatal(err)
	}
	got.Body.Close()
	leadsToCode("the page", got)
	up, _ := uploadFile(t, owner, ts.URL+base+"/import", "backup", yowExport(t))
	leadsToCode("the upload", up)
	leadsToCode("the confirmation", post(t, owner, ts.URL+base+"/import/confirm", confirm))
	_, page = body(t, owner, ts.URL+verify)
	shows(t, page, `action="`+verify+`"`)

	// A backend that cannot say whether a code is needed.
	breakTable(t, r.st, "user_totp")
	if code, _ := body(t, owner, ts.URL+base+"/import"); code < 500 {
		t.Error(code)
	}
}

func (s faultStore) ListHouseholdDevices(ctx context.Context, id int64) ([]models.SharedDevice, error) {
	if err := s.f.hit("ListHouseholdDevices"); err != nil {
		return nil, err
	}
	return s.Store.ListHouseholdDevices(ctx, id)
}

// A person of a backup can go to a guest or child profile, and their body type goes to that
// person's slot, unless one was already chosen there.
func TestABackupImportsIntoProfilesWithTheirBodyType(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS05", devScaleMAC, "Bathroom").ID}
	alex, sam, kim := r.household()
	kid := r.profile(alex, kidForm) // a profile gets a slot, a member who joined directly does not
	done, err := r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA", BodyType: "standard"})
	want(t, "a choice made here", done, err, 0, false)

	file := bytes.ReplaceAll(yowExport(t), []byte(`"short_name":`), []byte(`"body_type":"athlete","short_name":`))
	p, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, file)
	if err != nil || !slices.ContainsFunc(p.Targets, func(x apiclient.ImportTarget) bool { return x.UserID == kid.ID && x.Name == "Robin" }) {
		t.Fatal(p.Targets, err)
	}
	res, err := r.importAs(alex, p.Data, map[int64]int64{1: kid.ID, 2: sam.ID})
	want(t, "import", res, err, 0, false)
	if !strings.Contains(res.Message, "Robin: 2 new, 0 already there, body type athlete set on 1 scale(s)") || strings.Count(res.Message, "body type") != 1 {
		t.Error(res.Message)
	}
	if len(r.bodyReadings(kid)) != 2 || len(r.readings(sam)) != 1 {
		t.Error("the readings did not arrive")
	}
	if got := r.slotOf(person{User: kid}).BodyType; got != "athlete" {
		t.Error("the profile's body type", got)
	}
	if got := r.slotOf(sam).BodyType; got != "standard" {
		t.Error("the choice made here was replaced", got)
	}
	if len(r.notices(person{User: kid})) != 0 {
		t.Error("a profile got a notice")
	}
	// Somebody without a slot gets the readings only.
	res, err = r.importAs(alex, p.Data, map[int64]int64{2: kim.ID})
	want(t, "no slot", res, err, 0, false)
	if strings.Contains(res.Message, "body type") {
		t.Error(res.Message)
	}

	// Each step of setting it can fail.
	done, err = r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: kid.ID, ShortName: "RO"})
	want(t, "clear the choice", done, err, 0, false)
	for _, name := range []string{"ListHouseholdDevices", "ScaleByDevice", "ListSlots", "UpdateSlots"} {
		r.faults.set(name, 1)
		_, err := r.importAs(alex, p.Data, map[int64]int64{1: kid.ID})
		r.faults.set("none", 1)
		if err == nil {
			t.Error(name, "was not reported")
		}
	}
}

// A scale without the choice of body type is left alone.
func TestABackupsBodyTypeIsLeftOutForAScaleWithoutTheChoice(t *testing.T) {
	r := newDevRig(t) // a WBS13
	alex, _, _ := r.household()
	kid := r.profile(alex, kidForm)
	file := bytes.ReplaceAll(yowExport(t), []byte(`"short_name":`), []byte(`"body_type":"athlete","short_name":`))
	p, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, file)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.importAs(alex, p.Data, map[int64]int64{1: kid.ID})
	want(t, "import", res, err, 0, false)
	if strings.Contains(res.Message, "body type") || r.slotOf(person{User: kid}).BodyType != "" {
		t.Error(res.Message)
	}
}

// A body type that cannot be set does not hide the readings that were already stored.
func TestAnImportWhoseBodyTypeFailsIsStillAuditedAndTold(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS05", devScaleMAC, "Bathroom").ID} // a scale with body types
	alex, sam, _ := r.household()
	file := bytes.ReplaceAll(yowExport(t), []byte(`"short_name":`), []byte(`"body_type":"athlete","short_name":`))
	p, err := r.api.HouseholdImportPreview(alex.ctx, alex.ID, r.house, file)
	if err != nil {
		t.Fatal(err)
	}
	breakTable(t, r.st, "yow_slots")
	if _, err := r.importAs(alex, p.Data, map[int64]int64{1: sam.ID}); err == nil {
		t.Fatal("the broken slots were not noticed")
	}
	if len(r.readings(sam)) != 2 || len(r.notices(sam)) != 1 || len(r.events(auditHouseholdImport)) != 1 {
		t.Error(len(r.readings(sam)), r.notices(sam), len(r.events(auditHouseholdImport)))
	}
}
