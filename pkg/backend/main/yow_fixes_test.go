package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/shared/edge"
	"github.com/trueforge-org/dexafix/pkg/store"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scalebackend "github.com/trueforge-org/dexafix/pkg/yow/scale/backend"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/scalesim"
)

func kgPtr(v float64) *float64 { return &v }

func manualReading(t *testing.T, b *Backend, u models.User, kg float64, at time.Time) {
	t.Helper()
	ext := "manual-" + at.Format(time.RFC3339)
	if _, err := b.body.UpsertReadings(context.Background(), u, []models.ScaleReading{{MeasuredAt: at, WeightKg: &kg, Source: "withings", Method: models.MethodScale, ExternalID: &ext}}); err != nil {
		t.Fatal(err)
	}
}

func TestSavedSlotsStartWithTheLatestOrTheTypedWeightAndWarnAboutAnEmptyProfile(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	ana, ben, cat := r.user("ana", false), r.user("ben", false), r.user("cat", false)
	ctx := context.Background()
	manualReading(t, r.b, ana, 63.5, time.Now().Add(-time.Hour))
	h := 180.0
	if err := r.st.UpdateUserProfile(ctx, ben.ID, "ben", "Ben", "", "", &h); err != nil {
		t.Fatal(err)
	}
	birth := time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := r.st.UpdateUserBirthDate(ctx, cat.ID, &birth); err != nil {
		t.Fatal(err)
	}
	dan := r.user("dan", false)
	if err := r.st.UpdateUserProfile(ctx, dan.ID, "dan", "Dan", "", "", &h); err != nil {
		t.Fatal(err)
	}
	if err := r.st.UpdateUserBirthDate(ctx, dan.ID, &birth); err != nil {
		t.Fatal(err)
	}
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{
		{Username: "dan", ShortName: "DAN"}, {Username: "ana", ShortName: "ANA"}, {Username: "ben", ShortName: "BEN", ReferenceKg: 88}, {Username: "cat", ShortName: "CAT"},
	})
	if err != nil || res.Scale == nil {
		t.Fatal(res, err)
	}
	for _, want := range []string{"ana has no height and birth date", "Ben has no birth date", "cat has no height"} {
		if !strings.Contains(res.Message, want) {
			t.Errorf("message without %q: %s", want, res.Message)
		}
	}
	if strings.Contains(res.Message, "Dan has no") {
		t.Error("a complete profile was warned about:", res.Message)
	}
	for _, s := range res.Scale.Slots {
		if s.ReferenceKg != 0 {
			t.Error("a weight was returned", s)
		}
	}
	slots, _ := r.reg.ListSlots(ctx, sc.ID)
	refs := map[int64]string{}
	for _, s := range slots {
		refs[s.UserID] = s.Reference
	}
	if !strings.Contains(refs[ana.ID], `"kg":63.5`) || refs[ben.ID] != `{"kg":88,"at":0}` || refs[cat.ID] != "" {
		t.Fatal(refs)
	}
	// Each person added by the administrator is told.
	ns, err := r.st.ListDeviceNotices(ctx, ben.ID, true, 0)
	if err != nil || len(ns) != 1 || !strings.Contains(ns[0].Text, `the scale "Bathroom"`) {
		t.Fatal(ns, err)
	}
	// A typed weight out of range is refused.
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{{Username: "ana", ShortName: "ANA", ReferenceKg: 900}})
	if err != nil || res.Scale != nil || !strings.Contains(res.Message, "between 2 and 500") {
		t.Fatal(res, err)
	}
	// Without the body service the slots are saved all the same, and the next login looks again.
	good := r.b.body
	r.b.body = bodyService{c: bodyDown(t)}
	defer func() { r.b.body = good }()
	res, err = r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{{Username: "cat", YOWUserID: 9, ShortName: "CAT"}})
	if err != nil || res.Scale == nil {
		t.Fatal(res, err)
	}
}

func TestANoticeThatCannotBeStoredFailsTheSave(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	ctx := context.Background()
	admin, _ := r.st.CreateUser(ctx, "root")
	if _, err := r.st.CreateUser(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ExecForTests(ctx, "ALTER TABLE device_notices RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`[{"username":"ana","short_name":"AN"}]`))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", yitoa(r.dev.ID))
	w := httptest.NewRecorder()
	r.b.yowAdminSlots(w, req, admin)
	if w.Code != 500 {
		t.Fatal(w.Code, w.Body)
	}
}

func TestRemovingAScaleRemovesItsUnassignedWeighInsAndPointers(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	ctx := context.Background()
	port := yowReadings{r.b}
	ref := scalebackend.DeviceRef(sc.ID)
	park := func(ext string) {
		now := time.Now().UTC()
		if err := port.Unattributed(ctx, sc.ID, bodyapi.UnattributedInput{MeasuredAt: now, Group: models.UnattributedGroup{
			Reading: &models.ScaleReading{MeasuredAt: now, WeightKg: kgPtr(70), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: &ext}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	park("a")
	park("a") // a resend: neither a second group nor a second pointer
	park("b")
	items, _, err := r.b.body.c.Unattributed(ctx, ref, bodyapi.Page{})
	refs, err2 := r.st.ListUnattributedRefs(ctx, sc.ID)
	if err != nil || err2 != nil || len(items) != 2 || len(refs) != 2 {
		t.Fatal(items, refs, err, err2)
	}
	// With the body service away nothing is removed.
	good := r.b.body
	r.b.body = bodyService{c: bodyDown(t)}
	if _, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword}); err == nil {
		t.Fatal("removed with the body service away")
	}
	r.b.body = good
	if _, err := r.st.GetSharedDevice(ctx, sc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword}); err != nil {
		t.Fatal(err)
	}
	items, _, err = r.b.body.c.Unattributed(ctx, ref, bodyapi.Page{})
	refs, err2 = r.st.ListUnattributedRefs(ctx, sc.ID)
	if err != nil || err2 != nil || len(items) != 0 || len(refs) != 0 {
		t.Fatal(items, refs, err, err2)
	}
}

// A body service that lists a group and then cannot delete it.
func TestAGroupThatCannotBeDeletedKeepsTheScale(t *testing.T) {
	r := newAdminRig(t)
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[{"id":1}]}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	_, _, priv := bodyapi.GenerateKey()
	c, err := bodyapi.New(srv.URL, bodyapi.HTTPClient(nil), "a-body-secret-of-this-test-0123456789", bodyapi.NewSigner(priv))
	if err != nil {
		t.Fatal(err)
	}
	r.b.body = bodyService{c: c}
	if _, err := r.api.AdminYOWDeleteScale(r.ctx(), sc.ID, apiclient.YOWDeleteForm{Current: testPassword}); err == nil {
		t.Fatal("removed although a group stayed")
	}
	if _, err := r.st.GetSharedDevice(context.Background(), sc.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPointersBeyondTheCapGoWithTheirGroups(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	d := e.device(t)
	for i := int64(1000); i < 1000+store.MaxUnattributedPerScale; i++ {
		if err := e.st.AddUnattributedRef(ctx, models.UnattributedRef{ID: -i, DeviceID: d.ID, MeasuredAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	ext := "new"
	in := bodyapi.UnattributedInput{MeasuredAt: now, Group: models.UnattributedGroup{
		Reading: &models.ScaleReading{MeasuredAt: now, WeightKg: kgPtr(70), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: &ext}}}
	if err := (yowReadings{e.b}).Unattributed(ctx, d.ID, in, nil); err != nil {
		t.Fatal(err)
	}
	refs, err := e.st.ListUnattributedRefs(ctx, d.ID)
	if err != nil || len(refs) != store.MaxUnattributedPerScale {
		t.Fatal(len(refs), err)
	}
}

func TestContentTheBodyServiceRefusesIsMarkedForTheScaleModule(t *testing.T) {
	e := newYowEnv(t)
	ctx := context.Background()
	d := e.device(t)
	u := e.member(t, d, "alex", models.DeviceMemberActive)
	r := yowReadings{e.b}
	now := time.Now().UTC()
	ext := "x"
	bad := models.ScaleReading{MeasuredAt: now, WeightKg: kgPtr(5000), Source: models.SourceYOW, Method: models.MethodScale, ExternalID: &ext}
	_, err := r.Reconcile(ctx, u.ID, bodyapi.ReconcileRequest{Source: models.SourceYOW, DeviceRef: scalebackend.DeviceRef(d.ID), Fetched: []models.ScaleReading{bad}})
	if !errors.Is(err, scalebackend.ErrRejected) {
		t.Fatal("reconcile:", err)
	}
	err = r.Unattributed(ctx, d.ID, bodyapi.UnattributedInput{MeasuredAt: now, Group: models.UnattributedGroup{Reading: &bad}}, nil)
	if !errors.Is(err, scalebackend.ErrRejected) {
		t.Fatal("unattributed:", err)
	}
}

func TestAWeighInOfATakenDayCanBeClaimed(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	alex := r.member("alex", 17, "ALX")
	manualReading(t, r.b, alex, 80, time.Now().Add(-time.Minute))
	res := r.run(scalesim.WBS13, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}, {Kind: scalesim.StepUpload, User: 17}}})
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	us := r.unassigned()
	if len(us) != 1 {
		t.Fatal(us)
	}
	_, err := r.b.body.c.ClaimUnattributed(context.Background(), scalebackend.DeviceRef(r.dev.ID), flowMACRaw, us[0].ID, r.b.body.subject(alex))
	if err != nil {
		t.Fatal(err)
	}
	if rs := r.readings(alex); len(rs) != 2 {
		t.Fatal(rs)
	}
}

func TestAScaleIsAdmittedAsOutsideTrafficByItsOwnAddress(t *testing.T) {
	r := newYowRig(t, scalesim.WBS13)
	call := func(addr string) (int, string) {
		res := r.b.yowHandle(context.Background(), scaleapi.ScaleCallRequest{Path: "/once", Form: []byte("action=probe"), ClientAddr: addr})
		return res.Status, strings.TrimSpace(string(res.Body))
	}
	r.b.yow.rate = &edge.Limiter{Rate: 0.001, Burst: 1}
	if status, _ := call("192.0.2.1"); status != 200 {
		t.Fatal(status)
	}
	if status, body := call("192.0.2.1"); status != 429 || body != `{"error":"too many requests"}` {
		t.Fatal(status, body)
	}
	if status, _ := call("192.0.2.2"); status != 200 { // another scale behind the same gateway
		t.Fatal(status)
	}
	// The slots are those of the public API: with all of them busy, a scale is shed.
	gate := r.b.publicGate()
	gate.MaxQueue = 0
	var releases []func()
	for range gate.MaxInFlight {
		release, ok := gate.Acquire(context.Background())
		if !ok {
			t.Fatal("no slot")
		}
		releases = append(releases, release)
	}
	status, body := call("192.0.2.3")
	for _, release := range releases {
		release()
	}
	var rep map[string]any
	if status != 503 || json.Unmarshal([]byte(body), &rep) != nil || rep["error"] == nil {
		t.Fatal(status, body)
	}
}
