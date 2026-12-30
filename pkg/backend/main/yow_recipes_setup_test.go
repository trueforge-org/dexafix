package mainbackend

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

func TestWizardRecipesCanBePrepared(t *testing.T) {
	r := newAdminRig(t)
	y := yowFirmware{r.b}
	ctx := context.Background()
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	defaults := map[string]bool{}
	for _, e := range yowRecipes().All() {
		if e.Model == "WBS08" {
			// The bridge identifies Body Scan by its service pair, but does not support its set-up.
			continue
		}
		defaults[e.Model] = defaults[e.Model] || e.Default
		t.Run(e.Model+"/"+e.Ref, func(t *testing.T) {
			want := yowprofile.Image{Version: int(e.Version), Size: e.Size, SHA256: e.SHA256}
			model := e.Model // The sleep probe reports WSM02; device-setup.js forwards the probe's model.
			if mat, ok := yowprofile.SleepFirmwareFor(e.Model); ok {
				if !sleepBuild(e.SHA256) || !slices.ContainsFunc(mat.Builds, func(b yowprofile.SleepBuild) bool { return b.Image == want }) {
					t.Errorf("sleep install does not pin %+v", want)
				}
			} else if p, ok := yowprofile.Lookup(e.Model); ok {
				model = p.YOWKey
				if pin, image, kind, ok := firmwarePinned(e.SHA256); !ok || pin.Model != e.Model || image != want || kind != yowstore.FirmwarePatched {
					t.Errorf("scale install does not pin %+v as a patched image for %s", want, e.Model)
				}
			} else {
				t.Fatalf("no wizard profile for recipe model %s", e.Model)
			}
			refs := []string{e.Ref}
			if e.Default {
				refs = append(refs, "")
			}
			for _, ref := range refs {
				plan, err := y.Want(ctx, actor, model, ref)
				if err != nil || plan.Pin != want {
					t.Errorf("Want(%q, %q): %+v, %v; want %+v", model, ref, plan, err, want)
				}
				params := map[string]string{"model": model}
				if ref != "" {
					params["recipe"] = ref
				}
				raw, err := json.Marshal(params)
				if err != nil {
					t.Fatal(err)
				}
				if err := bridgeproto.ValidateParameters(bridgeproto.CmdFirmwareGenerate, raw); err != nil {
					t.Errorf("firmware.generate %s: %v", raw, err)
				}
			}
		})
	}
	if len(defaults) == 0 {
		t.Fatal("no embedded recipes for wizard models")
	}
	for model, hasDefault := range defaults {
		if !hasDefault {
			t.Errorf("%s has no default recipe", model)
		}
	}
}
