package mainbackend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// yowOn turns YOW scales on, which the administrator's firmware routes need.
func yowOn(t *testing.T, b *Backend) {
	t.Helper()
	ctx := context.Background()
	if err := b.store.PutSetting(ctx, settingYowEnabled, valueEnabled); err != nil {
		t.Fatal(err)
	}
	if err := b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
}

// sleepSet gives the server synthetic images of the sleep mat's two builds. It is called before the
// rig, so that the pins are restored after the servers stopped.
func sleepSet(t *testing.T) (imagesim.Image, imagesim.Image, recipe.Set) {
	t.Helper()
	target, fallback := imagesim.NewSleep(129), imagesim.NewSleep(105)
	set, err := recipe.Load(imagesim.Tree(target, fallback), []yowprofile.Firmware{target.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	oldRecipes, oldPins := yowRecipes, yowSleepPins
	t.Cleanup(func() { yowRecipes, yowSleepPins = oldRecipes, oldPins })
	yowRecipes = func() recipe.Set { return set }
	pin := yowprofile.SleepFirmware{Model: "WSM02", Stock: testImageOf(imagesim.StockVersion, target.Stock),
		Builds: []yowprofile.SleepBuild{
			{Image: testImageOf(129, target.Release), Target: true},
			{Image: testImageOf(105, fallback.Release)},
		}}
	yowSleepPins = func() []yowprofile.SleepFirmware { return []yowprofile.SleepFirmware{pin} }
	return target, fallback, set
}

func TestTheSleepMatsFirmwareIsFetchedPatchedAndChecked(t *testing.T) {
	target, fallback, set := sleepSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	yowOn(t, r.b)
	startPatchWorker(t, r, set)

	// The stock image that arrives is patched with the target build only.
	job := firmwarePayload(t, firmwareJob{Mode: "pinned", Model: "WSM02"})
	if _, err := applyYowFirmware(ctx, r.b, job, resultOf(t, target.Stock, nil)); err != nil {
		t.Fatal(err)
	}
	jobs := patchJobs(t, r)
	if len(jobs) != 1 || jobs[0].DedupeKey != "yow.patch:patch:WSM02" {
		t.Fatalf("%+v", jobs)
	}
	idle(t, r)
	stored := listFirmware(t, r.reg)
	if f := stored[hashOf(target.Stock)]; f.Model != "WSM02" || f.Kind != yowstore.FirmwareStock || f.Origin != yowstore.OriginRecipe || f.Verified != yowstore.VerifiedPinned {
		t.Fatalf("%+v", f)
	}
	if f := stored[hashOf(target.Release)]; f.Model != "WSM02" || f.Version != 129 || f.Kind != yowstore.FirmwarePatched ||
		f.Origin != yowstore.OriginPatch || f.Verified != yowstore.VerifiedPinned {
		t.Fatalf("%+v", f)
	}
	if _, ok := stored[hashOf(fallback.Release)]; ok {
		t.Fatal("the fallback was built without being asked")
	}

	page := func() apiclient.AdminYOWFirmware {
		t.Helper()
		out, err := r.api.AdminYOWFirmware(r.ctx())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	list := page()
	if len(list.Sleep) != 1 || list.Sleep[0].Model != "WSM02" || list.Sleep[0].Patcher != "OpenThings" || !list.Sleep[0].StockStored ||
		len(list.Sleep[0].Builds) != 2 || list.Sleep[0].Builds[0] != (apiclient.YOWFirmwareBuild{Version: 129, Recipe: "1000/ot129", Target: true, Stored: true, ReleaseStatus: "released"}) ||
		list.Sleep[0].Builds[1] != (apiclient.YOWFirmwareBuild{Version: 105, Recipe: "1000/ot105", ReleaseStatus: "released"}) {
		t.Fatalf("%+v", list.Sleep)
	}
	for _, m := range list.Models {
		if m.Model == "WSM02" {
			t.Error("the sleep mat is listed with the scales")
		}
	}
	for _, x := range list.Images {
		if x.Patcher != "OpenThings" || !x.Checkable {
			t.Errorf("%+v", x)
		}
	}

	try := func(p apiclient.YOWFirmwarePatch) (apiclient.YOWFirmwareFetched, error) {
		return r.api.AdminYOWFirmwarePatch(r.ctx(), p)
	}
	one := func(ref string) apiclient.YOWFirmwarePatch {
		return apiclient.YOWFirmwarePatch{Mode: "one", Model: "WSM02", Recipe: ref}
	}
	for _, ref := range []string{"", "1000/ot129"} {
		if out, err := try(one(ref)); err != nil || !strings.Contains(out.Message, "already stored") {
			t.Fatal(ref, out, err)
		}
	}
	for _, p := range []apiclient.YOWFirmwarePatch{one("1000/ot999"), one("mine"), {Mode: "one", Model: "WBS06", Recipe: "1000/ot105"}} {
		if _, err := try(p); !apiclient.IsCode(err, apiclient.CodeInvalid) {
			t.Error(p, err)
		}
	}
	if out, err := try(one("1000/ot105")); err != nil || out.Message != "The patch was queued." {
		t.Fatal(out, err)
	}
	idle(t, r)
	if f := listFirmware(t, r.reg)[hashOf(fallback.Release)]; f.Version != 105 || f.Origin != yowstore.OriginPatch || f.Model != "WSM02" {
		t.Fatalf("%+v", f)
	}

	// A check knows the fallback build as a release too.
	if _, err := r.api.AdminYOWFirmwareVerify(r.ctx(), hashOf(fallback.Release)); err != nil {
		t.Fatal(err)
	}
	idle(t, r)
	var checked bool
	for _, x := range page().Images {
		if x.SHA256 == hashOf(fallback.Release) {
			checked = x.Check != nil && x.Check.Classification == bridgeapi.PatchKnownRelease && x.Check.ReleaseStatus == "released" && x.Check.Version == 105
		}
	}
	if !checked {
		t.Fatalf("%+v", page().Images)
	}

	// "Patch all" builds the target, never the fallback.
	for _, sha := range []string{hashOf(target.Release), hashOf(fallback.Release)} {
		if err := r.reg.DeleteFirmware(ctx, sha); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := try(apiclient.YOWFirmwarePatch{Mode: "all"}); err != nil || out.Message != "1 patch jobs were queued." {
		t.Fatal(out, err)
	}
	idle(t, r)
	stored = listFirmware(t, r.reg)
	if _, ok := stored[hashOf(target.Release)]; !ok || len(stored) != 2 {
		t.Fatalf("%+v", stored)
	}
}

func TestOnlyThePinnedBytesOfTheSleepMatAreAccepted(t *testing.T) {
	target, fallback, _ := sleepSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	yowOn(t, r.b)

	for name, c := range map[string]struct {
		job  firmwareJob
		data []byte
	}{
		"not the stock image": {firmwareJob{Mode: "pinned", Model: "WSM02"}, target.Release},
		"not a model":         {firmwareJob{Mode: "pinned", Model: "WBS99"}, target.Stock},
	} {
		if _, err := applyYowFirmware(ctx, r.b, firmwarePayload(t, c.job), resultOf(t, c.data, nil)); !errors.Is(err, errBadResult) {
			t.Error(name, err)
		}
	}
	// A pasted address that gives a pinned image of the mat is stored as what it is.
	url := firmwarePayload(t, firmwareJob{Mode: "url", Model: "Something", URL: fwSource})
	for _, data := range [][]byte{target.Stock, fallback.Release, []byte("unknown")} {
		if _, err := applyYowFirmware(ctx, r.b, url, resultOf(t, data, nil)); err != nil {
			t.Fatal(err)
		}
	}
	stored := listFirmware(t, r.reg)
	if f := stored[hashOf(fallback.Release)]; f.Model != "WSM02" || f.Version != 105 || f.Kind != yowstore.FirmwarePatched || f.Verified != yowstore.VerifiedPinned {
		t.Errorf("%+v", f)
	}
	if f := stored[hashOf(target.Stock)]; f.Model != "WSM02" || f.Kind != yowstore.FirmwareStock {
		t.Errorf("%+v", f)
	}
	if f := stored[hashOf([]byte("unknown"))]; f.Model != "Something" || f.Verified != yowstore.VerifiedNone {
		t.Errorf("%+v", f)
	}
	if _, _, _, ok := storedPin("nothing"); ok {
		t.Error("an unknown hash is pinned")
	}

	// The worker's bytes must be the build the job asked for.
	build := func(p patchJob, image []byte) error {
		raw, err := json.Marshal(bridgeapi.PatchResult{Image: image})
		if err != nil {
			t.Fatal(err)
		}
		_, err = applyYowPatch(ctx, r.b, patchPayloadJob(t, p), raw)
		return err
	}
	for name, p := range map[string]patchJob{
		"the other build":   {Mode: "patch", Model: "WSM02"},
		"an unpinned build": {Mode: "patch", Model: "WSM02", Recipe: "1000/ot999"},
		"an own recipe":     {Mode: "patch", Model: "WSM02", Recipe: "mine"},
	} {
		if err := build(p, fallback.Release); !errors.Is(err, errBadResult) {
			t.Error(name, err)
		}
	}
	if err := build(patchJob{Mode: "patch", Model: "WSM02", Recipe: "1000/ot105"}, fallback.Release); err != nil {
		t.Fatal(err)
	}
	// A check that claims a release of bytes no build gives is refused.
	raw, err := json.Marshal(bridgeapi.PatchResult{Report: &bridgeapi.PatchReport{Model: "WSM02", SHA256: hashOf([]byte("unknown")),
		Classification: bridgeapi.PatchKnownRelease}})
	if err != nil {
		t.Fatal(err)
	}
	check := patchPayloadJob(t, patchJob{Mode: "inspect", Model: "WSM02", SHA256: hashOf([]byte("unknown"))})
	if _, err := applyYowPatch(ctx, r.b, check, raw); !errors.Is(err, errBadResult) {
		t.Error(err)
	}

	lease := func(p patchJob) (bridgeapi.PatchPayload, error) {
		out, err := leaseYowPatch(ctx, r.b, patchPayloadJob(t, p))
		x, _ := out.(bridgeapi.PatchPayload)
		return x, err
	}
	if err := r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(target.Stock), Model: "WSM02", Kind: yowstore.FirmwareStock,
		Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: target.Stock}); err != nil {
		t.Fatal(err)
	}
	if p, err := lease(patchJob{Mode: "patch", Model: "WSM02", Recipe: "1000/ot105"}); err != nil || p.Recipe != "1000/ot105" || string(p.Stock) != string(target.Stock) {
		t.Fatal(p.Recipe, len(p.Stock), err)
	}
	var gone permanentError
	for name, p := range map[string]patchJob{
		"an unpinned build": {Mode: "patch", Model: "WSM02", Recipe: "1000/ot999"},
		"an own recipe":     {Mode: "patch", Model: "WSM02", Recipe: "mine"},
	} {
		if _, err := lease(p); !errors.As(err, &gone) {
			t.Error(name, err)
		}
	}
}

func TestScaleInstallRejectsTheSleepMat(t *testing.T) {
	target, _, _ := sleepSet(t)
	r := newAdminRig(t)
	ctx := context.Background()
	yowOn(t, r.b)
	if _, err := applyYowFirmware(ctx, r.b, firmwarePayload(t, firmwareJob{Mode: "pinned", Model: "WSM02"}), resultOf(t, target.Stock, nil)); err != nil {
		t.Fatal(err)
	}
	y := yowFirmware{r.b}
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	if plan, err := y.Want(ctx, actor, "WSM02", ""); err != nil || plan.Pin != testImageOf(129, target.Release) {
		t.Errorf("Want: %+v, %v", plan, err)
	}
	if _, ok := firmwarePin("WSM02"); ok {
		t.Error("the scale pins hold the sleep mat")
	}
	for _, sha := range []string{hashOf(target.Stock), hashOf(target.Release)} {
		if _, _, _, ok := firmwarePinned(sha); ok {
			t.Error("the scale pins hold an image of the sleep mat")
		}
		params, err := json.Marshal(map[string]any{"artifactId": "a", "sha256": sha, "confirmation": bridgeproto.Flash})
		if err != nil {
			t.Fatal(err)
		}
		if why := yowOwnerRefusal(bridgeproto.Command{Name: bridgeproto.CmdFirmwareInstall, Parameters: params}, "https://yow.example", nil); why != bridgeUnpinnedMsg {
			t.Errorf("an owner may install it: %q", why)
		}
	}
	// The administrator fetches the mat's stock image as any other: by its model, or from the list.
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []apiclient.YOWFirmwareFetch{{Mode: "pinned", Model: "WSM02"}, {Mode: "known", Model: "WSM02", Version: 6201}} {
		if out, err := r.api.AdminYOWFirmwareFetch(r.ctx(), f); err != nil || out.JobID == "" {
			t.Fatal(f.Mode, out, err)
		}
	}
	jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware}})
	if err != nil || len(jobs) != 2 {
		t.Fatalf("%+v %v", jobs, err)
	}
}

func TestSleepFirmwarePreparationUsesTheStore(t *testing.T) {
	target, fallback, _ := sleepSet(t)
	for _, build := range []struct {
		name, ref       string
		version         int
		image           imagesim.Image
		download, patch string
	}{
		{"default", "", 129, target, "yow.firmware:pinned:WSM02", "yow.patch:patch:WSM02"},
		{"fallback", "1000/ot105", 105, fallback, "yow.firmware:known:WSM02 1000", "yow.patch:patch:WSM02 1000/ot105"},
	} {
		t.Run(build.name, func(t *testing.T) {
			for _, stage := range []struct {
				name, kind, key string
				stock, patched  bool
			}{
				{"empty", bridgeapi.KindFirmware, build.download, false, false},
				{"stock only", bridgeapi.KindPatch, build.patch, true, false},
				{"both stored", "", "", true, true},
			} {
				t.Run(stage.name, func(t *testing.T) {
					r := newAdminRig(t) // no workers
					ctx := context.Background()
					y := yowFirmware{r.b}
					actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
					put := func(kind, origin string, version int, data []byte) {
						t.Helper()
						if err := r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(data), Model: "WSM02", Version: version,
							Kind: kind, Origin: origin, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: data}); err != nil {
							t.Fatal(err)
						}
					}
					if stage.stock {
						put(yowstore.FirmwareStock, yowstore.OriginRecipe, imagesim.StockVersion, build.image.Stock)
					}
					if stage.patched {
						put(yowstore.FirmwarePatched, yowstore.OriginPatch, build.version, build.image.Release)
					}
					if _, err := y.Want(ctx, actor, "WSM02", "1000/ot999"); !errors.Is(err, bridgebackend.ErrNoFirmware) {
						t.Fatalf("unknown recipe: %v", err)
					}
					plan, err := y.Want(ctx, actor, "WSM02", build.ref)
					if want := testImageOf(build.version, build.image.Release); err != nil || plan.Pin != want || plan.Stored != stage.patched {
						t.Fatalf("Want: %+v, %v; want pin %+v, stored %t", plan, err, want, stage.patched)
					}
					state, err := y.State(ctx, "WSM02", build.ref)
					if want := (bridgebackend.FirmwareState{Stock: stage.stock, Stored: stage.patched, Working: stage.kind != ""}); err != nil || state != want {
						t.Fatalf("State: %+v, %v; want %+v", state, err, want)
					}
					jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware, bridgeapi.KindPatch}})
					if err != nil {
						t.Fatal(err)
					}
					if stage.kind != "" {
						if len(jobs) != 1 || jobs[0].Kind != stage.kind || jobs[0].DedupeKey != stage.key || jobs[0].State != models.JobQueued {
							t.Fatalf("want queued %s job %q, got %+v", stage.kind, stage.key, jobs)
						}
						return
					}
					if len(jobs) != 0 {
						t.Fatalf("already stored, but jobs were queued: %+v", jobs)
					}
					data, err := y.Load(ctx, "WSM02", build.ref)
					if err != nil || !bytes.Equal(data, build.image.Release) {
						t.Fatalf("Load: %d bytes, %v; want build %d", len(data), err, build.version)
					}
					y.Sent(ctx, actor, "WSM02", build.ref, plan.Pin)
					want := fmt.Sprintf("%s sha256=%s model=\"WSM02\" version=%d kind=patched", auditYowFirmwareSend, plan.Pin.SHA256, build.version)
					if build.ref != "" {
						want += " recipe=" + build.ref
					}
					if !strings.Contains(auditText(t, r.b), want+"\n") {
						t.Errorf("missing audit event %q", want)
					}
				})
			}
		})
	}
}
