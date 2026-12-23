package mainbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	scaleapi "github.com/trueforge-org/dexafix/pkg/withings/api"
	scalegateway "github.com/trueforge-org/dexafix/pkg/withings/gateway"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
)

// Two people Withings has on the scale: Zed, whom a member replaces, and Old, whom nobody does.
const capturedUsers = `[{"id":17,"sn":"ZED","fn":"Zed","ht":1.7,"agt":30,"sx":0,"wt":70,"cr":1700000000,"fm":3,"att":0,"cs":"2,1,3"},` +
	`{"id":18,"sn":"OLD","fn":"Oldé","ht":1.6,"agt":50,"sx":1,"wt":60,"cr":1700000001,"fm":3,"att":0,"cs":"2,1,3"}]`

// captureResultJSON is what a worker reports for those people.
func captureResultJSON(users string) json.RawMessage {
	return json.RawMessage(`{"ctp":{"goff":3600,"dst":1,"ngoff":7200},"ind":{"fm":3,"ws":0,"tmp":11,"w":1},"users":` + users +
		`,"screen":{"status":0,"body":{"user":[]}},"summary":{"status":0,"body":[]}}`)
}

// scalewsFake is Withings as the capture worker sees it.
func scalewsFake(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case r.URL.Path == "/once":
			io.WriteString(w, `{"status":0,"body":{"once":"challenge"}}`)
		case r.URL.Path == "/session" && r.PostForm.Get("action") == "new":
			sum := sha256.Sum256([]byte(r.PostForm.Get("auth") + ":" + flowSecret + ":challenge"))
			if r.PostForm.Get("hash") != hex.EncodeToString(sum[:]) {
				io.WriteString(w, `{"status":100}`)
				return
			}
			io.WriteString(w, `{"status":0,"body":{"sessionid":"s1","ctp":{"goff":3600,"dst":1,"ngoff":7200},"ind":{"fm":3,"ws":0,"tmp":11,"w":1},"sp":{"users":`+capturedUsers+`}}}`)
		case r.URL.Path == "/v2/screen":
			io.WriteString(w, `{"status":0,"body":{"user":[]}}`)
		case r.URL.Path == "/v2/summary":
			io.WriteString(w, `{"status":0,"body":[]}`)
		default:
			io.WriteString(w, `{"status":0}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// elsewhere sends the requests for Withings to the fake: the only way to do so is a test's client.
type elsewhere struct{ host string }

func (e elsewhere) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = "http", e.host
	return http.DefaultTransport.RoundTrip(r)
}

// startCaptureWorker runs the real yow-capture worker against the backend until the test ends.
func startCaptureWorker(t *testing.T, r *adminRig) {
	t.Helper()
	const secret = "capture-worker-secret-0123456789"
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{scaleapi.ProviderCapture}, Secrets: []string{secret}}); err != nil {
		t.Fatal(err)
	}
	wc, err := workerapi.New(r.url, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.New(wc, runner.Options{ID: "capture-test", Concurrency: 1})
	fake := scalewsFake(t)
	client := &http.Client{Transport: elsewhere{strings.TrimPrefix(fake.URL, "http://")}}
	if err := builtin.Register(run, []string{scaleapi.ProviderCapture}, builtin.Options{HTTPClient: client}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// gateway starts a real YOW gateway in front of the rig's backend and returns its address.
func (r *adminRig) gateway() string {
	r.t.Helper()
	const secret = "yow-secret-0123456789abcdef012345"
	r.b.SetYowSecrets(secret)
	if err := r.st.PutSetting(context.Background(), settingYowEnabled, valueEnabled); err != nil {
		r.t.Fatal(err)
	}
	if err := r.b.ReloadSettings(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	c, err := scaleapi.New(r.url, nil, secret)
	if err != nil {
		r.t.Fatal(err)
	}
	gw, err := scalegateway.Start(context.Background(), c, scalegateway.StartOptions{Listen: "127.0.0.1:0", Version: "test"})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(gw.Close)
	deadline := time.Now().Add(5 * time.Second)
	for gw.G.Ready(context.Background()) != nil {
		if time.Now().After(deadline) {
			r.t.Fatal("the gateway never got its settings")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return gw.Addrs()[0].String()
}

func (r *adminRig) scaleRow(id int64) yowstore.Scale {
	r.t.Helper()
	sc, err := r.reg.ScaleByDevice(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return sc
}

// profile gives a user the height, birth date and sex a scale needs.
func (r *adminRig) profile(u models.User) {
	r.t.Helper()
	ctx := context.Background()
	h := 180.0
	birth := time.Date(1985, 5, 17, 0, 0, 0, 0, time.UTC)
	if err := r.st.UpdateUserProfile(ctx, u.ID, u.Username, u.Username, "Test", "", &h); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.UpdateUserBirthDate(ctx, u.ID, &birth); err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.UpdateUserSex(ctx, u.ID, models.SexMale); err != nil {
		r.t.Fatal(err)
	}
}

func scaleLogin(t *testing.T, addr string, model scalesim.Model) *scalesim.Result {
	t.Helper()
	s, err := scalesim.New(model, flowMAC, flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.NewClient(addr, scalesim.ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	res, err := s.Run(context.Background(), c, scalesim.Scenario{Steps: []scalesim.Step{{Kind: scalesim.StepLogin}}})
	if err != nil {
		t.Fatalf("%v (%+v)", err, res)
	}
	// The simulator also asks a WBS04 and WBS06 the two queries that YOW answers to a WBS13 only.
	for _, p := range res.Problems {
		if !strings.HasSuffix(p, "HTTP 403, wanted 200") || !(strings.HasPrefix(p, "/v2/measure ") || strings.HasPrefix(p, "/v2/feature ")) {
			t.Fatalf("%q (%+v)", res.Problems, res)
		}
	}
	return res
}

func rosterNames(res *scalesim.Result) []string {
	var out []string
	for _, u := range res.Roster {
		out = append(out, strconv.Itoa(u.ID)+":"+u.SN+":"+u.FN)
	}
	return out
}

func TestAnEnrolledScaleIsCapturedByTheWorkerAndThenLogsInWithTheOverlaidRoster(t *testing.T) {
	for _, model := range []scalesim.Model{"WBS06", "WBS04"} {
		t.Run(string(model), func(t *testing.T) {
			r := newAdminRig(t)
			addr := r.gateway()
			sc := r.enroll(string(model), flowMAC, "Bathroom")
			if sc.Capture.State != capturePending || !sc.CanCapture {
				t.Fatalf("%+v", sc)
			}
			startCaptureWorker(t, r)
			deadline := time.Now().Add(10 * time.Second)
			for r.scaleRow(sc.ID).CaptureState != "captured" {
				if time.Now().After(deadline) {
					t.Fatalf("not captured: %+v", r.scaleRow(sc.ID))
				}
				time.Sleep(10 * time.Millisecond)
			}
			list, err := r.api.AdminYOWScales(r.ctx())
			if err != nil || len(list[0].Captured) != 2 || list[0].Captured[1].Name != "Oldé" || list[0].Captured[0].YOWUserID != 17 {
				t.Fatalf("%+v %v", list, err)
			}
			ana, bob := r.user("ana", false), r.user("bob", false)
			r.profile(ana)
			r.profile(bob)
			r.home(sc.ID, ana, bob)
			res, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{
				{YOWUserID: 17, UserID: ana.ID, ShortName: "ANA", ReferenceKg: 75}, {UserID: bob.ID, ShortName: "BOB", ReferenceKg: 85},
			})
			if err != nil || res.Scale == nil {
				t.Fatal(res, err)
			}
			got := scaleLogin(t, addr, model)
			want := []string{"17:ANA:ana Test", "18:OLD:Oldé", "1:BOB:bob Test"}
			if names := rosterNames(got); !slices.Equal(names, want) {
				t.Fatalf("roster %q, want %q", names, want)
			}
			if got.Roster[0].Wt != 75 || got.Roster[1].Wt != 60 {
				t.Fatalf("weights: %+v", got.Roster)
			}

			// Taking a captured person's place away leaves that person out from then on.
			if _, err := r.api.AdminYOWSaveSlots(r.ctx(), sc.ID, []apiclient.YOWSlot{{UserID: bob.ID, YOWUserID: 1, ShortName: "BOB"}}); err != nil {
				t.Fatal(err)
			}
			if names := rosterNames(scaleLogin(t, addr, model)); !slices.Equal(names, want[1:]) {
				t.Fatalf("after removal: %q", names)
			}
			if r.scaleRow(sc.ID).CaptureState != "captured" {
				t.Fatalf("%+v", r.scaleRow(sc.ID))
			}
		})
	}
}

// captureJob is a job of a scale's capture, as the store hands it out.
func captureJob(deviceID int64) models.Job {
	return models.Job{Kind: scaleapi.KindCapture, DedupeKey: captureKeyPrefix + strconv.FormatInt(deviceID, 10), State: models.JobFailed}
}

func TestTheCaptureLeaseGivesTheSecretOfAnExistingScaleOnly(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	sc := r.enroll("WBS04", flowMAC, "Bathroom")
	got, err := leaseYowCapture(ctx, r.b, captureJob(sc.ID))
	p, _ := got.(scaleapi.CapturePayload)
	if err != nil || p.Secret != flowSecret || p.MAC != flowMACRaw || p.Model != "WBS04" || p.CurrentFW != 2231 || p.ScaleID != sc.ID {
		t.Fatalf("%+v %v", got, err)
	}
	var gone permanentError
	for name, j := range map[string]models.Job{"no such scale": captureJob(999), "no key": {DedupeKey: "x"}} {
		if _, err := leaseYowCapture(ctx, r.b, j); !errors.As(err, &gone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.faults.set("ScaleByDevice", 1)
	if _, err := leaseYowCapture(ctx, r.b, captureJob(sc.ID)); !errors.Is(err, errFault) || errors.As(err, &gone) {
		t.Fatalf("a failing store is temporary: %v", err)
	}
}

func TestACaptureResultIsCheckedBeforeItIsStored(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	sc := r.enroll("WBS06", flowMAC, "Bathroom")
	j := captureJob(sc.ID)
	good := captureResultJSON(capturedUsers)
	if _, err := applyYowCapture(ctx, r.b, j, json.RawMessage(`[`)); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
	if _, err := applyYowCapture(ctx, r.b, captureJob(999), good); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
	if _, err := applyYowCapture(ctx, r.b, j, captureResultJSON(`[]`)); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
	if row := r.scaleRow(sc.ID); row.CaptureState != captureFailed || row.CaptureError != "the capture has no valid roster" || row.Captured != "" {
		t.Fatalf("%+v", row)
	}
	for _, c := range []struct {
		fault  string
		result json.RawMessage
	}{{"ScaleByDevice", good}, {"SetCaptureState", captureResultJSON(`[]`)}, {"SetCaptured", good}} {
		r.faults.set(c.fault, 1)
		if _, err := applyYowCapture(ctx, r.b, j, c.result); !errors.Is(err, errFault) || errors.Is(err, errBadResult) {
			t.Fatalf("%s: %v", c.fault, err)
		}
	}
	r.faults.set("", 0)
	if _, err := applyYowCapture(ctx, r.b, j, good); err != nil {
		t.Fatal(err)
	}
	row := r.scaleRow(sc.ID)
	if row.CaptureState != "captured" || row.CaptureError != "" || !strings.Contains(row.Captured, `"goff":3600`) {
		t.Fatalf("%+v", row)
	}
}

func TestAJobThatEndsWithoutACaptureIsShownOnTheScale(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	sc := r.enroll("WBS06", flowMAC, "Bathroom")
	ok := captureJob(sc.ID)
	ok.State = models.JobSucceeded
	r.b.afterJob(ctx, ok)
	r.b.afterJob(ctx, captureJob(999))
	if r.scaleRow(sc.ID).CaptureState != capturePending {
		t.Fatalf("%+v", r.scaleRow(sc.ID))
	}
	r.faults.set("SetCaptureState", 1)
	r.b.afterJob(ctx, captureJob(sc.ID))
	r.faults.set("", 0)
	r.b.afterJob(ctx, captureJob(sc.ID))
	if row := r.scaleRow(sc.ID); row.CaptureState != captureFailed || row.CaptureError != "the capture was canceled" {
		t.Fatalf("%+v", row)
	}
	failed := captureJob(sc.ID)
	failed.Error = "Withings is busy"
	r.b.afterJob(ctx, failed) // the reason that is there stays
	if row := r.scaleRow(sc.ID); row.CaptureError != "the capture was canceled" {
		t.Fatalf("%+v", row)
	}

	// An administrator who cancels the queued job ends it too.
	if _, err := r.api.AdminYOWCapture(r.ctx(), sc.ID); err != nil {
		t.Fatal(err)
	}
	jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{scaleapi.KindCapture}, States: []string{models.JobQueued}})
	if err != nil || len(jobs) != 1 {
		t.Fatal(jobs, err)
	}
	if err := r.api.Post(r.ctx(), "/admin/workers/jobs/"+jobs[0].PublicID+"/cancel", nil, nil); err != nil {
		t.Fatal(err)
	}
	if row := r.scaleRow(sc.ID); row.CaptureState != captureFailed {
		t.Fatalf("after cancel: %+v", row)
	}
}

func TestACaptureThatCannotBeQueuedSaysWhy(t *testing.T) {
	ctx := context.Background()
	t.Run("the kind is paused", func(t *testing.T) {
		r := newAdminRig(t)
		sc := r.enroll("WS30", flowMAC, "Bathroom")
		if err := r.st.PutSetting(ctx, kindSettingName(scaleapi.KindCapture, fieldEnabled), "false"); err != nil {
			t.Fatal(err)
		}
		if err := r.b.ReloadSettings(ctx); err != nil {
			t.Fatal(err)
		}
		res, err := r.api.AdminYOWCapture(r.ctx(), sc.ID)
		if err != nil || !strings.Contains(res.Message, "captures are paused") {
			t.Fatal(res, err)
		}
		if row := r.scaleRow(sc.ID); row.CaptureState != captureFailed || !strings.Contains(row.CaptureError, "paused") {
			t.Fatalf("%+v", row)
		}
	})
	t.Run("too many are waiting", func(t *testing.T) {
		r := newAdminRig(t)
		sc := r.enroll("WS30", flowMAC, "Bathroom")
		for i := range maxQueuedAnonymousJobs {
			if _, _, err := r.b.enqueueJob(ctx, enqueueSpec{Kind: scaleapi.KindCapture, Origin: models.JobOriginAdmin, Dedupe: "x" + strconv.Itoa(i)}); err != nil {
				t.Fatal(err)
			}
		}
		q, err := r.b.yowQueueCapture(ctx, sc.ID, models.JobOriginAdmin)
		if err != nil || q.refused != "too many captures are waiting" {
			t.Fatal(q, err)
		}
	})
	t.Run("the queue cannot be written", func(t *testing.T) {
		r := newAdminRig(t)
		sc := r.enroll("WS30", flowMAC, "Bathroom")
		breakTable(t, r.st, "worker_jobs")
		if _, err := r.api.AdminYOWCapture(r.ctx(), sc.ID); err == nil {
			t.Fatal("no error")
		}
	})
}

func TestScalesThatArePendingWithoutAJobAreQueuedAgain(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	sc := r.enroll("WS30", flowMAC, "Bathroom")
	r.enroll("WBS13", "02:00:00:00:00:13", "Other")
	if err := r.reg.SetCaptureState(ctx, sc.ID, capturePending, ""); err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"ListScales", "SetCaptureState"} {
		r.faults.set(fault, 1)
		r.b.yowRequeueCaptures(ctx)
	}
	r.faults.set("", 0)
	jobs := func() []models.Job {
		js, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{scaleapi.KindCapture}})
		if err != nil {
			t.Fatal(err)
		}
		return js
	}
	if len(jobs()) != 0 {
		t.Fatal(jobs())
	}
	r.b.purgeYow(ctx, time.Now())
	r.b.purgeYow(ctx, time.Now())
	if js := jobs(); len(js) != 1 || js[0].Origin != models.JobOriginSystem {
		t.Fatalf("%+v", js)
	}
}

func TestCapturedPeopleKeepTheirPlaces(t *testing.T) {
	ctx := context.Background()
	captured := func(t *testing.T, users string) (*adminRig, int64) {
		t.Helper()
		r := newAdminRig(t)
		sc := r.enroll("WBS06", flowMAC, "Bathroom")
		if _, err := applyYowCapture(ctx, r.b, captureJob(sc.ID), captureResultJSON(users)); err != nil {
			t.Fatal(err)
		}
		return r, sc.ID
	}
	person := func(id int) string {
		return `{"id":` + strconv.Itoa(id) + `,"sn":"P","ht":1.7,"agt":30,"sx":0,"wt":70}`
	}
	people := func(ids ...int) string {
		var out []string
		for _, id := range ids {
			out = append(out, person(id))
		}
		return "[" + strings.Join(out, ",") + "]"
	}

	t.Run("a new slot does not take their number", func(t *testing.T) {
		r, id := captured(t, people(1, 2))
		ana, bob, cid := r.user("ana", false), r.user("bob", false), r.user("cid", false)
		r.home(id, ana, bob, cid)
		res, err := r.api.AdminYOWSaveSlots(r.ctx(), id, []apiclient.YOWSlot{{UserID: ana.ID, ShortName: "A"}})
		if err != nil || res.Scale == nil || res.Scale.Slots[0].YOWUserID != 3 {
			t.Fatal(res, err)
		}
		if err := (yowDevices{r.b}).AddMember(ctx, id, bob); err != nil {
			t.Fatal(err)
		}
		if msg, err := (yowDevices{r.b}).SetSlot(ctx, id, cid, deviceSlot{ShortName: "C"}); err != nil || msg != "" {
			t.Fatal(msg, err)
		}
		slots, _ := r.reg.ListSlots(ctx, id)
		if n := slotNumbers(slots); !slices.Equal(n, []int{3, 4, 5}) {
			t.Fatalf("%v", n)
		}
	})
	t.Run("they count towards the eight", func(t *testing.T) {
		r, id := captured(t, people(1, 2, 3, 4, 5, 6, 7, 8))
		ana, bob := r.user("ana", false), r.user("bob", false)
		r.home(id, ana, bob)
		res, err := r.api.AdminYOWSaveSlots(r.ctx(), id, []apiclient.YOWSlot{{UserID: ana.ID, ShortName: "A"}})
		if err != nil || res.Scale != nil || !strings.Contains(res.Message, "keeps 8 people") {
			t.Fatal(res, err)
		}
		if err := (yowDevices{r.b}).AddMember(ctx, id, bob); err != nil {
			t.Fatal(err)
		}
		if msg, err := (yowDevices{r.b}).SetSlot(ctx, id, bob, deviceSlot{ShortName: "B"}); err != nil || !strings.Contains(msg, "at most 8") {
			t.Fatal(msg, err)
		}
		if slots, _ := r.reg.ListSlots(ctx, id); len(slots) != 0 {
			t.Fatalf("%+v", slots)
		}
	})
	t.Run("removing a member leaves their captured person out", func(t *testing.T) {
		r, id := captured(t, people(17, 18))
		ana, bob := r.user("ana", false), r.user("bob", false)
		r.home(id, ana, bob)
		slots := []apiclient.YOWSlot{{YOWUserID: 17, UserID: ana.ID, ShortName: "A"}, {YOWUserID: 18, UserID: bob.ID, ShortName: "B"}}
		if res, err := r.api.AdminYOWSaveSlots(r.ctx(), id, slots); err != nil || res.Scale == nil {
			t.Fatal(res, err)
		}
		if err := (yowDevices{r.b}).RemoveMember(ctx, id, ana.ID); err != nil {
			t.Fatal(err)
		}
		if row := r.scaleRow(id); !strings.Contains(row.Captured, `"left":[17]`) || row.CaptureState != "captured" {
			t.Fatalf("%+v", row)
		}
		if err := r.b.yowForgetCaptured(ctx, id, []int{17}); err != nil { // once is enough
			t.Fatal(err)
		}
		for _, fault := range []string{"ScaleByDevice", "SetCaptured", "SetCaptureState"} {
			r.faults.set(fault, 1)
			if err := r.b.yowForgetCaptured(ctx, id, []int{18}); !errors.Is(err, errFault) {
				t.Fatalf("%s: %v", fault, err)
			}
			r.faults.set("", 0)
			if err := r.reg.SetCaptured(ctx, id, strings.Replace(r.scaleRow(id).Captured, `"left":[17,18]`, `"left":[17]`, 1), time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		r.faults.set("SetCaptured", 1)
		if _, err := r.api.AdminYOWSaveSlots(r.ctx(), id, nil); err == nil {
			t.Fatal("no error")
		}
		r.faults.set("UpdateSlots", 1)
		if err := (yowDevices{r.b}).RemoveMember(ctx, id, bob.ID); !errors.Is(err, errFault) {
			t.Fatal(err)
		}
		r.faults.set("ScaleByDevice", 1)
		if err := (yowDevices{r.b}).AddMember(ctx, id, ana); !errors.Is(err, errFault) {
			t.Fatal(err)
		}
		r.faults.set("ScaleByDevice", 1)
		if _, err := r.api.AdminYOWScales(r.ctx()); err == nil {
			t.Fatal("the list hid a failure")
		}
	})
}

func TestAKindBelongsToTheProviderThatDescribesIt(t *testing.T) {
	r := newAdminRig(t)
	for kind, want := range map[string]string{scaleapi.KindCapture: scaleapi.ProviderCapture, "withings.import": "withings", "yow.other": ""} {
		if got := r.b.kindProvider(kind); got != want {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
}
