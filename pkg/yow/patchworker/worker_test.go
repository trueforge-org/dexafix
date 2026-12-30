package patchworker

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

func testSet(t *testing.T) (imagesim.Image, recipe.Set) {
	t.Helper()
	img := imagesim.New("WBS06")
	own, err := patch.Seal(img.Stock, img.Recipe, recipe.Recipe{Format: recipe.FormatRecipeV2, ID: "mine", Label: "Mine", Model: "WBS06",
		Base: recipe.BaseStock, Writes: []recipe.Write{{Offset: 0x84 + 40, Length: 4, Hex: "deadbeef"}}})
	if err != nil {
		t.Fatal(err)
	}
	tree := imagesim.Tree(img)
	path, data := img.Derived(own)
	tree[path] = &fstest.MapFile{Data: data}
	set, err := recipe.Load(tree, []yowprofile.Firmware{img.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	return img, set
}

func run(ctx context.Context, w *Worker, payload []byte) (bridgeapi.PatchResult, error) {
	out, err := w.Handlers()[bridgeapi.KindPatch](ctx, &runner.Job{Payload: payload})
	res, _ := out.(bridgeapi.PatchResult)
	return res, err
}

func payload(t *testing.T, p bridgeapi.PatchPayload) []byte {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTheWorkerBuildsAndChecksImages(t *testing.T) {
	img, set := testSet(t)
	w := New(set)
	ctx := context.Background()
	res, err := run(ctx, w, payload(t, bridgeapi.PatchPayload{Mode: bridgeapi.PatchBuild, Model: "WBS06", Stock: img.Stock}))
	if err != nil || !bytes.Equal(res.Image, img.Release) || res.Report != nil {
		t.Fatal(err)
	}
	mine, err := set.Get("WBS06", "1000/mine")
	if err != nil {
		t.Fatal(err)
	}
	res, err = run(ctx, w, payload(t, bridgeapi.PatchPayload{Mode: bridgeapi.PatchBuild, Model: "WBS06", Recipe: mine.Ref, Stock: img.Stock}))
	if err != nil || imagesim.Hash(res.Image) != mine.SHA256 {
		t.Fatal(err)
	}
	res, err = run(ctx, w, payload(t, bridgeapi.PatchPayload{Mode: bridgeapi.PatchInspect, Model: "WBS06", Image: img.Release}))
	if r := res.Report; err != nil || res.Image != nil || r == nil || r.Classification != bridgeapi.PatchKnownRelease || r.SHA256 != imagesim.Hash(img.Release) ||
		r.Model != "WBS06" || r.Version != imagesim.ReleaseVersion || r.Size != len(img.Release) || r.Bootloader != imagesim.Bootloader || r.ReleaseStatus != recipe.StatusReleased {
		t.Fatalf("%+v %v", res.Report, err)
	}
}

func TestWhatTheWorkerRefusesFailsForGood(t *testing.T) {
	img, set := testSet(t)
	w := New(set)
	ctx := context.Background()
	for name, p := range map[string]bridgeapi.PatchPayload{
		"no recipe of the model": {Mode: bridgeapi.PatchBuild, Model: "WBS13", Stock: img.Stock},
		"no such recipe":         {Mode: bridgeapi.PatchBuild, Model: "WBS06", Recipe: "1000/none", Stock: img.Stock},
		"no recipe to check":     {Mode: bridgeapi.PatchInspect, Model: "WBS13", Image: img.Stock},
		"not the stock image":    {Mode: bridgeapi.PatchBuild, Model: "WBS06", Stock: img.Release},
		"not an image":           {Mode: bridgeapi.PatchInspect, Model: "WBS06", Image: []byte("no")},
		"no mode":                {Mode: "magic", Model: "WBS06"},
	} {
		if _, err := run(ctx, w, payload(t, p)); err == nil || !runner.IsPermanent(err) {
			t.Error(name, err)
		}
	}
	if _, err := run(ctx, w, []byte("[")); !runner.IsPermanent(err) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := run(cancelled, w, payload(t, bridgeapi.PatchPayload{Mode: "magic", Model: "WBS06"})); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestTheWorkerBuildsAndChecksTheSleepMatsBuilds(t *testing.T) {
	target, fallback := imagesim.NewSleep(129), imagesim.NewSleep(105)
	set, err := recipe.Load(imagesim.Tree(target, fallback), []yowprofile.Firmware{target.Pin()})
	if err != nil {
		t.Fatal(err)
	}
	w := New(set)
	ctx := context.Background()
	for ref, im := range map[string]imagesim.Image{"": target, "1000/ot129": target, "1000/ot105": fallback} {
		res, err := run(ctx, w, payload(t, bridgeapi.PatchPayload{Mode: bridgeapi.PatchBuild, Model: "WSM02", Recipe: ref, Stock: target.Stock}))
		if err != nil || !bytes.Equal(res.Image, im.Release) {
			t.Fatal(ref, err)
		}
		res, err = run(ctx, w, payload(t, bridgeapi.PatchPayload{Mode: bridgeapi.PatchInspect, Model: "WSM02", Image: im.Release}))
		if r := res.Report; err != nil || r == nil || r.Classification != bridgeapi.PatchKnownRelease || r.Model != "WSM02" ||
			r.SHA256 != im.Recipe.OutputSHA256 || r.Version != uint32(im.Recipe.Version) || r.Bootloader != 6 {
			t.Fatalf("%s: %+v %v", ref, res.Report, err)
		}
	}
	for name, p := range map[string]bridgeapi.PatchPayload{
		"an unpinned build":      {Mode: bridgeapi.PatchBuild, Model: "WSM02", Recipe: "1000/ot999", Stock: target.Stock},
		"an own recipe":          {Mode: bridgeapi.PatchBuild, Model: "WSM02", Recipe: "mine", Stock: target.Stock},
		"a build of a scale":     {Mode: bridgeapi.PatchBuild, Model: "WBS06", Recipe: "1000/ot105", Stock: target.Stock},
		"a mat image as a scale": {Mode: bridgeapi.PatchInspect, Model: "WBS06", Image: target.Release},
	} {
		if _, err := run(ctx, w, payload(t, p)); err == nil || !runner.IsPermanent(err) {
			t.Error(name, err)
		}
	}
}
