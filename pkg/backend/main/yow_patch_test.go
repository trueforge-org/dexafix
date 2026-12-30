package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trueforge-org/dexafix/pkg/frontend"
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/patchworker"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

func (s faultStore) ListJobs(ctx context.Context, f models.JobFilter) ([]models.Job, error) {
	if err := s.f.hit("ListJobs"); err != nil {
		return nil, err
	}
	return s.Store.ListJobs(ctx, f)
}

func (s faultStore) GetJob(ctx context.Context, id string) (models.Job, error) {
	if err := s.f.hit("GetJob"); err != nil {
		return models.Job{}, err
	}
	return s.Store.GetJob(ctx, id)
}

func (y faultYow) ListFirmware(ctx context.Context) ([]yowstore.Firmware, error) {
	if err := y.f.hit("ListFirmware"); err != nil {
		return nil, err
	}
	return y.YOWStore.ListFirmware(ctx)
}

// patchSet gives the server synthetic images of two models, with a derived recipe on each base for
// the WBS13. It is called before the rig, so that the recipes are restored after the servers
// stopped.
func patchSet(t *testing.T) (wbs13, wbs06 imagesim.Image, set recipe.Set) {
	t.Helper()
	wbs13, wbs06 = imagesim.New("WBS13"), imagesim.New("WBS06")
	tree := imagesim.Tree(wbs13, wbs06)
	for id, base := range map[string]string{"on-stock": recipe.BaseStock, "on-yow": wbs13.Recipe.ID} {
		c, err := patch.Seal(wbs13.Stock, wbs13.Recipe, recipe.Recipe{Format: recipe.FormatRecipeV2, ID: id, Label: "On " + base,
			Model: "WBS13", Base: base, Writes: []recipe.Write{{Offset: 88 + 40, Length: 4, Hex: "deadbeef"}}})
		if err != nil {
			t.Fatal(err)
		}
		path, data := wbs13.Derived(c)
		tree[path] = &fstest.MapFile{Data: data}
	}
	pins := []yowprofile.Firmware{wbs13.Pin(), wbs06.Pin()}
	set = loadRecipes(t, tree, pins)
	old := yowRecipes
	t.Cleanup(func() { yowRecipes = old })
	yowRecipes = func() recipe.Set { return set }
	oldPins := yowFirmwarePins
	t.Cleanup(func() { yowFirmwarePins = oldPins })
	yowFirmwarePins = func() []yowprofile.Firmware { return pins }
	return wbs13, wbs06, set
}

func loadRecipes(t *testing.T, tree fstest.MapFS, pins []yowprofile.Firmware) recipe.Set {
	t.Helper()
	set, err := recipe.Load(tree, pins)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func recipeOfTest(t *testing.T, set recipe.Set, model, ref string) recipe.Entry {
	t.Helper()
	e, err := set.Get(model, ref)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func putStock(t *testing.T, r *adminRig, model string, data []byte) string {
	t.Helper()
	f := yowstore.Firmware{SHA256: hashOf(data), Model: model, Version: imagesim.StockVersion, Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: data}
	if err := r.reg.PutFirmware(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	return f.SHA256
}

func patchWorkerSeen(t *testing.T, r *adminRig) {
	t.Helper()
	if err := r.st.TouchWorker(context.Background(), "p", []string{bridgeapi.KindPatch}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func patchJobs(t *testing.T, r *adminRig) []models.Job {
	t.Helper()
	jobs, err := r.st.ListJobs(context.Background(), models.JobFilter{Kinds: []string{bridgeapi.KindPatch}})
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

// startPatchWorker runs the real worker with a set of recipes until the test ends.
func startPatchWorker(t *testing.T, r *adminRig, set recipe.Set) {
	t.Helper()
	const secret = "patch-worker-secret-0123456789abc"
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{bridgeapi.ProviderPatch}, Secrets: []string{secret}}); err != nil {
		t.Fatal(err)
	}
	wc, err := workerapi.New(r.url, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.New(wc, runner.Options{ID: "patch-test", Concurrency: 1})
	for kind, h := range patchworker.New(set).Handlers() {
		run.Handle(kind, h)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(10 * time.Second)
	for ok := false; !ok; ok, _ = r.b.workerOnline(ctx, bridgeapi.KindPatch) {
		if time.Now().After(deadline) {
			t.Fatal("no worker")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func idle(t *testing.T, r *adminRig) []models.Job {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		jobs := patchJobs(t, r)
		busy := false
		for _, j := range jobs {
			busy = busy || models.JobActive(j.State)
		}
		if !busy {
			return jobs
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %+v", jobs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Both new routes, over TCP, with the real worker.
func TestStoredFirmwareIsPatchedAndCheckedByTheWorker(t *testing.T) {
	wbs13, wbs06, set := patchSet(t)
	r := newAdminRig(t)
	storeOn(t, r.b, "90")
	startPatchWorker(t, r, set)
	stock := putStock(t, r, "WBS13", wbs13.Stock)
	putStock(t, r, "WBS06", wbs06.Stock)

	one, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13"})
	if err != nil || one.JobID == "" || one.Message != "The patch was queued." {
		t.Fatal(one, err)
	}
	idle(t, r)
	got := listFirmware(t, r.reg)[hashOf(wbs13.Release)]
	if got.Kind != yowstore.FirmwarePatched || got.Origin != yowstore.OriginPatch || got.Verified != yowstore.VerifiedPinned ||
		got.Model != "WBS13" || got.Version != imagesim.ReleaseVersion || got.StoredBy != r.admin.ID {
		t.Fatalf("%+v", got)
	}
	if again, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13"}); err != nil || again.JobID != "" || !strings.Contains(again.Message, "already stored") {
		t.Fatal(again, err)
	}

	all, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "all"})
	if err != nil || all.JobID == "" || all.Message != "3 patch jobs were queued." {
		t.Fatal(all, err)
	}
	for _, j := range idle(t, r) {
		if j.State != models.JobSucceeded || strings.Contains(j.Result, "image") || j.Payload != "" {
			t.Fatalf("%+v", j)
		}
	}
	stored := listFirmware(t, r.reg)
	for ref, version := range map[string]int{"1000/on-stock": imagesim.StockVersion, "1000/on-yow": imagesim.ReleaseVersion} {
		f := stored[recipeOfTest(t, set, "WBS13", ref).SHA256]
		if f.Origin != yowstore.OriginCustom || f.Verified != yowstore.VerifiedNone || f.Version != version {
			t.Fatalf("%s: %+v", ref, f)
		}
	}
	if done, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "all"}); err != nil || done.JobID != "" || done.Message != "Every patched image is stored." {
		t.Fatal(done, err)
	}

	checked, err := r.api.AdminYOWFirmwareVerify(r.ctx(), stock)
	if err != nil || checked.Message != "The check was queued." {
		t.Fatal(checked, err)
	}
	idle(t, r)
	list, err := r.api.AdminYOWFirmware(r.ctx())
	byRef := map[string]apiclient.YOWFirmwareRecipe{}
	for _, x := range list.Recipes {
		byRef[x.Reference] = x
	}
	own, def := byRef["1000/on-stock"], byRef["1000/yow100"]
	if err != nil || len(list.Recipes) != 4 || !own.Stored || !own.StockStored || own.Model != "WBS13" || own.Default ||
		!def.Default || !def.StockStored || !def.Stored || def.ModelLabel == "" ||
		len(list.Models) != 2 || list.Models[0].ReleaseStatus != "released" {
		t.Fatalf("%+v %v", list, err)
	}
	found := false
	for _, x := range list.Images {
		if !x.Checkable {
			t.Error("not checkable", x)
		}
		if x.SHA256 == stock {
			c := x.Check
			found = c != nil && c.State == models.JobSucceeded && c.Classification == bridgeapi.PatchKnownStock && c.Version == imagesim.StockVersion &&
				c.Bootloader == imagesim.Bootloader && c.At > 0
		} else if x.Check != nil {
			t.Error("a check of another image", x)
		}
	}
	modes := map[string]bool{}
	for _, j := range list.Jobs {
		modes[j.Mode+" "+j.What] = true
	}
	if !found || !modes["inspect "+stock] || !modes["patch WBS13"] || !modes["patch WBS13 1000/on-yow"] || !modes["patch WBS06"] {
		t.Fatalf("%v %+v %v", found, list.Images, modes)
	}
	log := auditText(t, r.b)
	for _, want := range []string{auditYowFirmwarePatch + " sha256=" + hashOf(wbs13.Release), "recipe=1000/on-stock",
		auditYowFirmwarePatchAsk + ` what="WBS13 1000/on-yow"`, auditYowFirmwareVerify + ` what="` + stock} {
		if !strings.Contains(log, want) {
			t.Fatalf("no %q in %s", want, log)
		}
	}
	// The checks are read from the job history; a store that cannot say is not an empty one.
	for name, from := range map[string]int{"ListJobs": 2, "GetJob": 1} {
		r.faults.set(name, from)
		if _, err := r.api.AdminYOWFirmware(r.ctx()); !errors.Is(err, apiclient.ErrUnavailable) {
			t.Fatal(name, err)
		}
		r.faults.set("", 0)
	}
}

func TestWhatAPatchOrACheckRefuses(t *testing.T) {
	wbs13, _, _ := patchSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	try := func(p apiclient.YOWFirmwarePatch) (apiclient.YOWFirmwareFetched, error) {
		return r.api.AdminYOWFirmwarePatch(r.ctx(), p)
	}
	says := func(err error, want string) {
		t.Helper()
		var e *apiclient.Error
		if !errors.As(err, &e) || !strings.Contains(e.Message, want) {
			t.Fatalf("%v, want %q", err, want)
		}
	}
	refused := func(p apiclient.YOWFirmwarePatch, want string) {
		t.Helper()
		_, err := try(p)
		says(err, want)
	}
	one := apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13"}
	all := apiclient.YOWFirmwarePatch{Mode: "all"}
	refused(apiclient.YOWFirmwarePatch{Mode: "magic"}, "Choose what to patch")
	refused(apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS05"}, "Choose a model and one of its recipes")
	refused(apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13", Recipe: "none"}, "Choose a model and one of its recipes")
	refused(one, "Fetch the stock image first")
	refused(all, "Fetch the stock image first")
	stock := putStock(t, r, "WBS13", wbs13.Stock)
	other := putImage(t, r.reg, []byte("of another model"), time.Now())
	if err := r.st.ExecForTests(ctx, "UPDATE yow_firmware SET model = 'New scale' WHERE sha256 = ?", other.SHA256); err != nil {
		t.Fatal(err)
	}
	refused(one, "No yow-patch worker")
	refused(all, "No yow-patch worker")
	_, err := r.api.AdminYOWFirmwareVerify(r.ctx(), stock)
	says(err, "No yow-patch worker")
	_, err = r.api.AdminYOWFirmwareVerify(r.ctx(), other.SHA256)
	says(err, "no check for this model")
	for _, sha := range []string{"nothing", strings.Repeat("0", 64)} {
		if _, err := r.api.AdminYOWFirmwareVerify(r.ctx(), sha); !apiclient.IsCode(err, apiclient.CodeNotFound) {
			t.Fatal(sha, err)
		}
	}

	patchWorkerSeen(t, r)
	first, err := try(one)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := try(one); err != nil || again.JobID != first.JobID || !strings.Contains(again.Message, "already waiting") {
		t.Fatal(again, err)
	}
	if out, err := try(all); err != nil || out.Message != "2 patch jobs were queued." {
		t.Fatal(out, err)
	}
	if out, err := try(all); err != nil || out.Message != "The missing images are already waiting." || out.JobID == "" {
		t.Fatal(out, err)
	}
	if _, err := r.api.AdminYOWFirmwareVerify(r.ctx(), stock); err != nil {
		t.Fatal(err)
	}
	if out, err := r.api.AdminYOWFirmwareVerify(r.ctx(), stock); err != nil || !strings.Contains(out.Message, "already waiting") {
		t.Fatal(out, err)
	}

	r.faults.set("ListJobs", 1)
	if _, err := try(one); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
	r.faults.set("", 0)
	r.faults.set("ListFirmware", 1)
	if _, err := try(one); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := r.api.AdminYOWFirmwareVerify(r.ctx(), stock); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
	r.faults.set("", 0)

	if err := r.st.ExecForTests(ctx, "DELETE FROM worker_jobs"); err != nil {
		t.Fatal(err)
	}
	for i := range maxQueuedAnonymousJobs {
		if _, _, err := r.b.enqueueJob(ctx, enqueueSpec{Kind: bridgeapi.KindPatch, Origin: models.JobOriginAdmin, Dedupe: "x" + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	refused(one, "Too many patch jobs")
	if err := r.st.PutSetting(ctx, kindSettingName(bridgeapi.KindPatch, fieldEnabled), "false"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	refused(one, "paused")

	t.Run("who may", func(t *testing.T) {
		ann := (&bridgeRig{t: t, st: r.st}).person("ann", true)
		calls := map[string]func(context.Context) error{
			"patch": func(c context.Context) error {
				_, err := r.api.AdminYOWFirmwarePatch(c, apiclient.YOWFirmwarePatch{Mode: "all"})
				return err
			},
			"verify": func(c context.Context) error { _, err := r.api.AdminYOWFirmwareVerify(c, stock); return err },
		}
		for name, call := range calls {
			if err := call(ann.ctx()); !apiclient.IsCode(err, apiclient.CodeForbidden) {
				t.Errorf("%s as a user: %v", name, err)
			}
			if err := call(context.Background()); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
				t.Errorf("%s signed out: %v", name, err)
			}
		}
		if err := r.st.PutPendingTOTP(ctx, r.admin.ID, "JBSWY3DPEHPK3PXP"); err != nil {
			t.Fatal(err)
		}
		if err := r.st.ConfirmTOTP(ctx, r.admin.ID, 1); err != nil {
			t.Fatal(err)
		}
		for name, call := range calls {
			if err := call(r.ctx()); !apiclient.IsCode(err, apiclient.CodeStepUp) {
				t.Errorf("%s without a code: %v", name, err)
			}
		}
		if err := r.st.ExecForTests(ctx, "DELETE FROM user_totp"); err != nil {
			t.Fatal(err)
		}
	})

	if err := r.st.PutSetting(ctx, settingYowEnabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	refused(one, "Turn YOW scales on")
}

func patchPayloadJob(t *testing.T, p patchJob) models.Job {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return models.Job{Kind: bridgeapi.KindPatch, Payload: string(raw)}
}

func TestThePatchLeaseReadsTheImageTheJobNames(t *testing.T) {
	wbs13, wbs06, _ := patchSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	stock := putStock(t, r, "WBS13", wbs13.Stock)
	lease := func(p patchJob) (bridgeapi.PatchPayload, error) {
		out, err := leaseYowPatch(ctx, r.b, patchPayloadJob(t, p))
		x, _ := out.(bridgeapi.PatchPayload)
		return x, err
	}
	if p, err := lease(patchJob{Mode: "patch", Model: "WBS13", Recipe: "1000/on-yow"}); err != nil || string(p.Stock) != string(wbs13.Stock) || p.Image != nil || p.Recipe != "1000/on-yow" {
		t.Fatal(err)
	}
	if p, err := lease(patchJob{Mode: "inspect", Model: "WBS13", SHA256: stock}); err != nil || string(p.Image) != string(wbs13.Stock) || p.Stock != nil {
		t.Fatal(err)
	}
	var gone permanentError
	for name, j := range map[string]patchJob{
		"no model":  {Mode: "patch", Model: "WBS05"},
		"no recipe": {Mode: "patch", Model: "WBS13", Recipe: "none"},
		"no stock":  {Mode: "patch", Model: "WBS06"},
		"no image":  {Mode: "inspect", Model: "WBS13", SHA256: hashOf(wbs06.Stock)},
		"no mode":   {Mode: "magic", Model: "WBS13"},
	} {
		if _, err := lease(j); !errors.As(err, &gone) {
			t.Error(name, err)
		}
	}
	if _, err := leaseYowPatch(ctx, r.b, models.Job{Payload: "["}); !errors.As(err, &gone) {
		t.Fatal(err)
	}
	r.faults.set("Firmware", 1)
	if _, err := lease(patchJob{Mode: "patch", Model: "WBS13"}); !errors.Is(err, errFault) || errors.As(err, &gone) {
		t.Fatal(err)
	}
	r.faults.set("", 0)
	if err := r.st.ExecForTests(ctx, "UPDATE yow_firmware SET data = X'00'"); err != nil {
		t.Fatal(err)
	}
	if _, err := lease(patchJob{Mode: "patch", Model: "WBS13"}); !errors.As(err, &gone) || !strings.Contains(err.Error(), "damaged") {
		t.Fatal(err)
	}
}

// Only the bytes of the recipe are stored, whatever the worker says.
func TestAPatchResultIsCheckedBeforeItIsStored(t *testing.T) {
	wbs13, _, set := patchSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	build := patchPayloadJob(t, patchJob{Mode: "patch", Model: "WBS13"})
	check := patchPayloadJob(t, patchJob{Mode: "inspect", Model: "WBS13", SHA256: hashOf(wbs13.Stock)})
	apply := func(j models.Job, res bridgeapi.PatchResult) (string, error) {
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		return applyYowPatch(ctx, r.b, j, raw)
	}
	report := func(edit func(*bridgeapi.PatchReport)) bridgeapi.PatchResult {
		x := bridgeapi.PatchReport{Model: "WBS13", SHA256: hashOf(wbs13.Stock), Classification: bridgeapi.PatchKnownStock}
		if edit != nil {
			edit(&x)
		}
		return bridgeapi.PatchResult{Report: &x}
	}
	changed := append([]byte(nil), wbs13.Release...)
	changed[len(changed)-1]++
	image := bridgeapi.PatchResult{Image: wbs13.Release}
	for name, c := range map[string]struct {
		job models.Job
		res bridgeapi.PatchResult
	}{
		"no payload":      {models.Job{}, image},
		"no mode":         {patchPayloadJob(t, patchJob{Mode: "magic"}), image},
		"other bytes":     {build, bridgeapi.PatchResult{Image: changed}},
		"nothing":         {build, bridgeapi.PatchResult{}},
		"unknown model":   {patchPayloadJob(t, patchJob{Mode: "patch", Model: "WBS05"}), image},
		"no report":       {check, image},
		"other image":     {check, report(func(x *bridgeapi.PatchReport) { x.SHA256 = hashOf(nil) })},
		"other model":     {check, report(func(x *bridgeapi.PatchReport) { x.Model = "WBS06" })},
		"other class":     {check, report(func(x *bridgeapi.PatchReport) { x.Classification = "fine" })},
		"claimed release": {check, report(func(x *bridgeapi.PatchReport) { x.Classification = bridgeapi.PatchKnownRelease })},
	} {
		if _, err := apply(c.job, c.res); !errors.Is(err, errBadResult) {
			t.Error(name, err)
		}
	}
	// The release status kept is the recipe's, whatever the worker says.
	release := patchPayloadJob(t, patchJob{Mode: "inspect", Model: "WBS13", SHA256: hashOf(wbs13.Release)})
	for class, want := range map[string]string{bridgeapi.PatchKnownRelease: wbs13.Recipe.Status(), bridgeapi.PatchCustom: ""} {
		out, err := apply(release, report(func(x *bridgeapi.PatchReport) {
			x.SHA256, x.Classification, x.ReleaseStatus = hashOf(wbs13.Release), class, "made up"
		}))
		var got bridgeapi.PatchReport
		if err != nil || json.Unmarshal([]byte(out), &got) != nil || got.ReleaseStatus != want {
			t.Fatal(class, out, err)
		}
	}
	addOn := recipeOfTest(t, set, "WBS13", "1000/on-yow")
	out, err := apply(patchPayloadJob(t, patchJob{Mode: "inspect", Model: "WBS13", SHA256: addOn.SHA256}), report(func(x *bridgeapi.PatchReport) {
		x.SHA256, x.Classification = addOn.SHA256, bridgeapi.PatchKnownRelease
	}))
	if err != nil || !strings.Contains(out, `"custom"`) {
		t.Fatal(out, err)
	}
	elsewhere := patchPayloadJob(t, patchJob{Mode: "inspect", Model: "WBS06", SHA256: addOn.SHA256})
	if _, err := apply(elsewhere, report(func(x *bridgeapi.PatchReport) {
		x.Model, x.SHA256, x.Classification = "WBS06", addOn.SHA256, bridgeapi.PatchKnownRelease
	})); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
	if _, err := applyYowPatch(ctx, r.b, build, json.RawMessage(`[`)); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
	if len(listFirmware(t, r.reg)) != 0 {
		t.Fatal("stored")
	}
	if stored, err := apply(check, report(nil)); err != nil || !strings.Contains(stored, `"known_stock"`) {
		t.Fatal(stored, err)
	}
	r.faults.set("PutFirmware", 1)
	if _, err := apply(build, image); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	r.faults.set("", 0)
	for i := range yowstore.MaxFirmwareImages {
		putImage(t, r.reg, []byte("filler "+strconv.Itoa(i)), time.Now())
	}
	var refused refusedResult
	if _, err := apply(build, image); !errors.As(err, &refused) || !strings.Contains(err.Error(), "full") {
		t.Fatal(err)
	}
	// A recipe whose output the store cannot take (here: more than an image may be) is a bad result.
	huge := make([]byte, yowstore.MaxFirmwareBytes+1)
	x := imagesim.New("WBS13")
	x.Release = huge
	x.Recipe.OutputSize, x.Recipe.OutputSHA256 = len(huge), hashOf(huge)
	big := loadRecipes(t, imagesim.Tree(x), []yowprofile.Firmware{x.Pin()})
	yowRecipes = func() recipe.Set { return big }
	if _, err := apply(build, bridgeapi.PatchResult{Image: huge}); !errors.Is(err, errBadResult) {
		t.Fatal(err)
	}
}

// Every recipe of a model is listed, the default and a complete recipe beside it.
func TestEveryRecipeOfAModelIsListed(t *testing.T) {
	def, newer := imagesim.New("WBS13"), imagesim.NewVersions("WBS13", imagesim.StockVersion, 101)
	set := loadRecipes(t, imagesim.Tree(def, newer), []yowprofile.Firmware{def.Pin()})
	got := allRecipes(set, map[string]bool{hashOf(newer.Stock): true})
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	want := apiclient.YOWFirmwareRecipe{Model: "WBS13", ModelLabel: "Body Smart (WBS13)", Reference: "1000/yow101", Label: "YOW release 101",
		StockVersion: imagesim.StockVersion, Version: 101, ReleaseStatus: "released", Base: "stock", StockStored: true}
	if got[0].Reference != "1000/yow100" || !got[0].Default {
		t.Errorf("the default: %+v", got[0])
	}
	if got[1] != want {
		t.Errorf("got %+v, want %+v", got[1], want)
	}
}

// A pinned stock image that arrives is patched; a set-up that misses the release asks for it, only
// so often, and waits for neither.
func TestTheReleaseIsBuiltAutomatically(t *testing.T) {
	wbs13, wbs06, _ := patchSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	exec := func(query string, args ...any) {
		t.Helper()
		if err := r.st.ExecForTests(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	arrive := func(model string, data []byte) {
		t.Helper()
		job := firmwarePayload(t, firmwareJob{Mode: "pinned", Model: model})
		if _, err := applyYowFirmware(ctx, r.b, job, resultOf(t, data, nil)); err != nil {
			t.Fatal(err)
		}
	}
	arrive("WBS13", wbs13.Stock)
	jobs := patchJobs(t, r)
	if len(jobs) != 1 || jobs[0].DedupeKey != "yow.patch:patch:WBS13" || jobs[0].UserID != 0 || jobs[0].Interactive || jobs[0].ExpiresAt == nil {
		t.Fatalf("%+v", jobs)
	}
	exec("DELETE FROM worker_jobs")
	r.faults.set("ListFirmware", 1)
	arrive("WBS06", wbs06.Stock) // stored all the same
	r.faults.set("", 0)
	if len(patchJobs(t, r)) != 0 {
		t.Fatal("asked without knowing")
	}

	y := yowFirmware{r.b}
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	queued := func() int {
		t.Helper()
		if plan, err := y.Want(ctx, actor, "WBS13", ""); err != nil || plan.Stored {
			t.Fatal(plan, err)
		}
		return len(patchJobs(t, r))
	}
	later := func(d time.Duration) {
		t.Helper()
		exec("DELETE FROM worker_jobs")
		exec("UPDATE audit_log SET created_at = ? WHERE action = ?", time.Now().Add(-d).UTC(), auditYowFirmwarePatchAsk)
	}
	if queued() != 1 || queued() != 1 {
		t.Fatal("one patch")
	}
	later(time.Minute)
	if n := queued(); n != 0 {
		t.Fatal("asked again within the hour", n)
	}
	for i := range maxAutoPatchesPerDay - 1 {
		later(2 * time.Hour)
		if n := queued(); n != 1 {
			t.Fatal(i, n)
		}
	}
	later(2 * time.Hour)
	if n := queued(); n != 0 {
		t.Fatal("more than a day allows", n)
	}
	// One that was already waiting is not counted.
	exec("DELETE FROM audit_log")
	queued()
	exec("DELETE FROM audit_log")
	queued()
	if strings.Contains(auditText(t, r.b), auditYowFirmwarePatchAsk) {
		t.Fatal("counted a patch that was not asked")
	}
	// A full store would refuse the image, by number or by size.
	exec("DELETE FROM worker_jobs")
	for i := len(listFirmware(t, r.reg)); i < yowstore.MaxFirmwareImages; i++ {
		putImage(t, r.reg, []byte("filler "+strconv.Itoa(i)), time.Now())
	}
	if n := queued(); n != 0 {
		t.Fatal("no room", n)
	}
	// A queue or a count that fails does not stop the set-up.
	exec("DELETE FROM yow_firmware WHERE sha256 <> ?", hashOf(wbs13.Stock))
	exec("DELETE FROM audit_log")
	breakTable(t, r.st, "worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
	breakTable(t, r.st, "audit_log")
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
}

// The patch and check buttons of the firmware page, from a browser to the worker, with the frontend
// over TCP.
func TestStoredFirmwareIsPatchedAndCheckedFromThePage(t *testing.T) {
	wbs13, _, set := patchSet(t)
	r := newAdminRig(t)
	storeOn(t, r.b, "90")
	startPatchWorker(t, r, set)
	stock := putStock(t, r, "WBS13", wbs13.Stock)
	client, err := apiclient.New(r.url, nil, "current-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	f, err := frontend.NewFrontend(client)
	if err != nil {
		t.Fatal(err)
	}
	f.DisableLimits()
	t.Cleanup(f.Close)
	if err := f.RefreshConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(f.Handler())
	t.Cleanup(ts.Close)
	root := noRedirectClient() // signed in with the rig's session
	at, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	name, token, _ := strings.Cut(r.cookie, "=")
	if root.Jar, err = cookiejar.New(nil); err != nil {
		t.Fatal(err)
	}
	root.Jar.SetCookies(at, []*http.Cookie{{Name: name, Value: token, Path: "/"}})

	shows(t, visitor(t, root, ts.URL, "/admin/firmware/patch", url.Values{"mode": {"one"}, "model": {"WBS13"}, "current": {testPassword}}), "The patch was queued.")
	idle(t, r)
	shows(t, visitor(t, root, ts.URL, "/admin/firmware/patch", url.Values{"mode": {"all"}, "current": {testPassword}}), "2 patch jobs were queued.")
	idle(t, r)
	shows(t, visitor(t, root, ts.URL, "/admin/firmware/"+stock+"/verify", nil), "The check was queued.")
	idle(t, r)
	_, page := body(t, root, ts.URL+"/admin/firmware")
	shows(t, html.UnescapeString(page), "patched by this server", "DexaFix recipe", "Firmware recipes", "On stock", "Known stock firmware", "image "+stock[:8])
}

// useRecipes gives the server a set of recipes of synthetic images and its pins for one test.
func useRecipes(t *testing.T, set recipe.Set, pins []yowprofile.Firmware) {
	t.Helper()
	old, oldPins := yowRecipes, yowFirmwarePins
	t.Cleanup(func() { yowRecipes, yowFirmwarePins = old, oldPins })
	yowRecipes = func() recipe.Set { return set }
	yowFirmwarePins = func() []yowprofile.Firmware { return pins }
}

func putStockAt(t *testing.T, r *adminRig, model string, version int, data []byte) {
	t.Helper()
	f := yowstore.Firmware{SHA256: hashOf(data), Model: model, Version: version, Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: data}
	if err := r.reg.PutFirmware(context.Background(), f); err != nil {
		t.Fatal(err)
	}
}

// Two stock versions and three complete recipes of one model, from the loader to the stored images.
// Every YOW recipe's image is a verified patched image, also when it is not the default.
func TestShippedRecipesOfTwoStockVersionsBuildTheirImages(t *testing.T) {
	def := imagesim.NewVersions("WBS13", 1000, 100)
	newer := imagesim.NewVersions("WBS13", 1000, 101)
	other := imagesim.NewVersions("WBS13", 1001, 102)
	set := loadRecipes(t, imagesim.Tree(def, newer, other), []yowprofile.Firmware{def.Pin()})
	useRecipes(t, set, []yowprofile.Firmware{def.Pin()})
	r := newAdminRig(t)
	storeOn(t, r.b, "90")
	startPatchWorker(t, r, set)
	putStockAt(t, r, "WBS13", 1000, def.Stock)
	putStockAt(t, r, "WBS13", 1001, other.Stock)

	for _, tc := range []struct {
		ref     string
		version int
		sha     string
	}{
		{"1000/yow101", 101, newer.Recipe.OutputSHA256},
		{"1001/yow102", 102, other.Recipe.OutputSHA256},
	} {
		out, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13", Recipe: tc.ref})
		if err != nil || out.JobID == "" {
			t.Fatalf("%s: %+v %v", tc.ref, out, err)
		}
		idle(t, r)
		f := listFirmware(t, r.reg)[tc.sha]
		if f.Origin != yowstore.OriginPatch || f.Verified != yowstore.VerifiedPinned || f.Version != tc.version || f.Model != "WBS13" {
			t.Fatalf("%s: %+v", tc.ref, f)
		}
	}
	all, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "all"})
	if err != nil || all.Message != "1 patch jobs were queued." {
		t.Fatal(all, err)
	}
	idle(t, r)
	got := listFirmware(t, r.reg)[def.Recipe.OutputSHA256]
	if got.Origin != yowstore.OriginPatch || got.Verified != yowstore.VerifiedPinned {
		t.Fatalf("the default: %+v", got)
	}
	log := auditText(t, r.b)
	for _, ref := range []string{"1000/yow101", "1001/yow102"} {
		if !strings.Contains(log, auditYowFirmwarePatch+" sha256="+recipeOfTest(t, set, "WBS13", ref).SHA256) ||
			!strings.Contains(log, "recipe="+ref) {
			t.Errorf("no audit of %s in %s", ref, log)
		}
	}
	if strings.Contains(log, "recipe=1000/yow100") {
		t.Error("the default is named as another recipe")
	}
}

// DexaFix's own complete recipe gives an image of its own, not verified against YOW's pins.
func TestOurOwnCompleteRecipeGivesACustomImage(t *testing.T) {
	own := imagesim.NewVersions("WBS13", 1000, 103)
	own.Recipe.Format, own.Recipe.ID, own.Recipe.Label, own.Recipe.Description = recipe.FormatRecipeV2, "mine", "Mine", "Our own image"
	set := loadRecipes(t, imagesim.Tree(own), nil)
	useRecipes(t, set, nil)
	r := newAdminRig(t)
	storeOn(t, r.b, "90")
	startPatchWorker(t, r, set)
	putStockAt(t, r, "WBS13", 1000, own.Stock)
	if out, err := r.api.AdminYOWFirmwarePatch(r.ctx(), apiclient.YOWFirmwarePatch{Mode: "one", Model: "WBS13", Recipe: "1000/mine"}); err != nil || out.JobID == "" {
		t.Fatal(out, err)
	}
	idle(t, r)
	f := listFirmware(t, r.reg)[own.Recipe.OutputSHA256]
	if f.Origin != yowstore.OriginCustom || f.Verified != yowstore.VerifiedNone || f.Version != 103 {
		t.Fatalf("%+v", f)
	}
}

func jobsOfKind(t *testing.T, r *adminRig, kind string) []models.Job {
	t.Helper()
	jobs, err := r.st.ListJobs(context.Background(), models.JobFilter{Kinds: []string{kind}})
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

// A set-up asks for the stock image and the image of the recipe it chose: the default as before,
// any other through the known images, counted for each model and recipe on its own.
func TestASetUpAsksForTheRecipeItChose(t *testing.T) {
	def := imagesim.NewVersions("WBS13", 1000, 100)
	newer := imagesim.NewVersions("WBS13", 1000, 101)
	other := imagesim.NewVersions("WBS13", 1001, 102)
	set := loadRecipes(t, imagesim.Tree(def, newer, other), []yowprofile.Firmware{def.Pin()})
	useRecipes(t, set, []yowprofile.Firmware{def.Pin()})
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	y := yowFirmware{r.b}
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := r.st.ExecForTests(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := y.Want(ctx, actor, "WBS13", "1000/nope"); !errors.Is(err, bridgebackend.ErrNoFirmware) {
		t.Fatal(err)
	}
	if jobs := jobsOfKind(t, r, bridgeapi.KindFirmware); len(jobs) != 0 {
		t.Fatalf("asked before refusing: %+v", jobs)
	}
	// The default asks for its pinned stock image, as before.
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
	if jobs := jobsOfKind(t, r, bridgeapi.KindFirmware); len(jobs) != 1 || jobs[0].DedupeKey != "yow.firmware:pinned:WBS13" {
		t.Fatalf("%+v", jobs)
	}
	exec("DELETE FROM worker_jobs")
	// Another recipe asks for the stock image of its version through the known images.
	entry := recipeOfTest(t, set, "WBS13", "1000/yow101")
	if plan, err := y.Want(ctx, actor, "WBS13", entry.Ref); err != nil || plan.Pin != imageOf(entry) || plan.Stored {
		t.Fatalf("%+v %v", plan, err)
	}
	jobs := jobsOfKind(t, r, bridgeapi.KindFirmware)
	if len(jobs) != 1 || jobs[0].DedupeKey != "yow.firmware:known:WBS13 1000" {
		t.Fatalf("%+v", jobs)
	}
	full, err := r.st.GetJob(ctx, jobs[0].PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := firmwareJobOf(full); err != nil || p.Mode != bridgeapi.FirmwareKnown || p.Model != "WBS13" || p.Version != 1000 {
		t.Fatalf("%+v %v", p, err)
	}
	if st, err := y.State(ctx, "WBS13", entry.Ref); err != nil || !st.Working || st.Stock || st.Stored {
		t.Fatalf("state: %+v %v", st, err)
	}
	if st, err := y.State(ctx, "WBS13", ""); err != nil || st.Working {
		t.Fatalf("the default's state: %+v %v", st, err)
	}
	if !strings.Contains(auditText(t, r.b), auditYowFirmwareFetch+` mode=known model="WBS13" recipe="1000/yow101" for a set-up`) {
		t.Fatalf("audit: %s", auditText(t, r.b))
	}
	// Another stock version is counted for its own recipe too.
	exec("DELETE FROM worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", "1001/yow102"); err != nil {
		t.Fatal(err)
	}
	if jobs = jobsOfKind(t, r, bridgeapi.KindFirmware); len(jobs) != 1 || jobs[0].DedupeKey != "yow.firmware:known:WBS13 1001" {
		t.Fatalf("%+v", jobs)
	}

	// With the stock image stored, the selected recipe is patched, not the default.
	r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(def.Stock), Model: "WBS13", Version: 1000, Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: def.Stock})
	exec("DELETE FROM worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", entry.Ref); err != nil {
		t.Fatal(err)
	}
	pjobs := patchJobs(t, r)
	if len(pjobs) != 1 || pjobs[0].DedupeKey != "yow.patch:patch:WBS13 1000/yow101" {
		t.Fatalf("%+v", pjobs)
	}
	pfull, err := r.st.GetJob(ctx, pjobs[0].PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := patchJobOf(pfull); err != nil || p.Mode != bridgeapi.PatchBuild || p.Recipe != "1000/yow101" {
		t.Fatalf("%+v %v", p, err)
	}
	if st, err := y.State(ctx, "WBS13", entry.Ref); err != nil || !st.Working || !st.Stock || st.Stored {
		t.Fatalf("state: %+v %v", st, err)
	}
	if st, err := y.State(ctx, "WBS13", ""); err != nil || st.Working || !st.Stock || st.Stored {
		t.Fatalf("the default's state: %+v %v", st, err)
	}
	if !strings.Contains(auditText(t, r.b), auditYowFirmwarePatchAsk+` mode=patch model="WBS13" recipe="1000/yow101" for a set-up`) {
		t.Fatalf("audit: %s", auditText(t, r.b))
	}
	// Each recipe has its own hour: another recipe may still be asked, the same one waits.
	exec("DELETE FROM worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
	if pjobs = patchJobs(t, r); len(pjobs) != 1 || pjobs[0].DedupeKey != "yow.patch:patch:WBS13" {
		t.Fatalf("%+v", pjobs)
	}
	exec("DELETE FROM worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", entry.Ref); err != nil {
		t.Fatal(err)
	}
	if pjobs = patchJobs(t, r); len(pjobs) != 0 {
		t.Fatalf("asked again within the hour: %+v", pjobs)
	}

	// The stored image of the chosen recipe is read and its sending recorded with the recipe.
	r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: entry.SHA256, Model: "WBS13", Version: int(entry.Version), Kind: yowstore.FirmwarePatched,
		Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: newer.Release})
	if st, err := y.State(ctx, "WBS13", entry.Ref); err != nil || st.Working || !st.Stock || !st.Stored {
		t.Fatalf("state: %+v %v", st, err)
	}
	if got, err := y.Load(ctx, "WBS13", entry.Ref); err != nil || string(got) != string(newer.Release) {
		t.Fatal(len(got), err)
	}
	y.Sent(ctx, actor, "WBS13", entry.Ref, imageOf(entry))
	if !strings.Contains(auditText(t, r.b), auditYowFirmwareSend+" sha256="+entry.SHA256) ||
		!strings.Contains(auditText(t, r.b), " recipe="+entry.Ref) {
		t.Fatalf("audit: %s", auditText(t, r.b))
	}
}
