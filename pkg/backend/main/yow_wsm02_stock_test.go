package mainbackend

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

// matPins pins testStock and the image the simulated bridge knows as the mat's build 129. It is
// called before the rig, so that the pins are restored after the servers stopped.
func matPins(t *testing.T) (patched []byte) {
	t.Helper()
	patched = bridgesim.Image("WSM02", 129)
	img := imagesim.NewSleep(129)
	img.Recipe.SourceSize, img.Recipe.SourceSHA256 = len(testStock), hashOf(testStock)
	img.Recipe.OutputSize, img.Recipe.OutputSHA256 = len(patched), hashOf(patched)
	stock, build := testImageOf(imagesim.StockVersion, testStock), testImageOf(129, patched)
	set, err := recipe.Load(imagesim.Tree(img), []yowprofile.Firmware{{Model: "WSM02", Stock: stock, Patched: build}})
	if err != nil {
		t.Fatal(err)
	}
	oldRecipes, oldPins := yowRecipes, yowSleepPins
	t.Cleanup(func() { yowRecipes, yowSleepPins = oldRecipes, oldPins })
	yowRecipes = func() recipe.Set { return set }
	yowSleepPins = func() []yowprofile.SleepFirmware {
		return []yowprofile.SleepFirmware{{Model: "WSM02", Stock: stock, Builds: []yowprofile.SleepBuild{{Image: build, Target: true}}}}
	}
	return patched
}

// matRig is a person with a household, whose bridge has a stock Sleep mat in range, at the point
// where the wizard has probed it.
type matRig struct {
	*bridgeRig
	sim   *bridgesim.Bridge
	panel *panel
}

func newMatRig(t *testing.T, who func(*bridgeRig) *bridgePerson) *matRig {
	t.Helper()
	r := newOwnerRig(t, nil)
	for k, v := range map[string]string{"wsm02_enabled": valueEnabled, "wsm02_host": "mat.example"} {
		if err := r.st.PutSetting(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	person := who(r)
	home := r.household("Home", person)
	sim, _ := r.bridge()
	sim.AddMat(bridgesim.Mat{MAC: "24E42F5A0001", Secret: "0123456789abcdef"}) // on its stock firmware
	m := &matRig{bridgeRig: r, sim: sim, panel: person.panel(r.bridgeNode, home.ID)}
	person.pair(r.bridgeNode, sim, home.ID)
	r.serve(sim)
	m.panel.connected()
	if v := m.probe()["firmwareVersion"]; v != float64(6201) {
		t.Fatalf("the mat runs %v, not its stock firmware", v)
	}
	return m
}

func (m *matRig) run(name string, params map[string]any) map[string]any {
	m.t.Helper()
	got := m.panel.run(name, params)
	res, ok := got["result"].(map[string]any)
	if got["kind"] != "result" || !ok {
		m.t.Fatalf("%s: %v", name, got)
	}
	return res
}

// probe finds the mat, connects to it and asks what it is.
func (m *matRig) probe() map[string]any {
	m.t.Helper()
	found := m.run("sleep.scan.start", map[string]any{"durationSeconds": 15})["candidates"].([]any)
	if len(found) != 1 {
		m.t.Fatalf("candidates: %v", found)
	}
	m.panel.device = found[0].(map[string]any)["deviceId"].(string)
	m.panel.gen = m.run("sleep.connect", nil)["connectionGeneration"]
	return m.run("sleep.probe", nil)
}

// finish goes on from the prepared image, as the wizard does.
func (m *matRig) finish(image map[string]any, patched []byte) {
	t := m.t
	t.Helper()
	if image["model"] != "WSM02" || image["sha256"] != hashOf(patched) || image["classification"] != "known_release" {
		t.Fatalf("the prepared image: %v", image)
	}
	m.run("sleep.install", map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"})
	if got := m.sim.Mat().ImageSHA256; got != hashOf(patched) {
		t.Fatalf("the mat was given the image %s", got)
	}
	if v := m.probe()["firmwareVersion"]; v != float64(129) {
		t.Fatalf("the mat runs %v after the update", v)
	}
	m.run("sleep.set_server", map[string]any{"host": "mat.example", "transport": "https"})
	m.run("sleep.wifi.join", map[string]any{"ssid": "HomeNet", "password": "wifi-password-123"})
	m.run("sleep.enroll", map[string]any{"approved": true, "label": "Bedroom", "timeZone": "Europe/Amsterdam"})
	m.run("sleep.complete", nil)
	d, err := m.mats.DeviceByMAC(context.Background(), m.sim.Mat().MAC)
	if err != nil || d.State != matstore.StatePending || !m.sim.Mat().SetupComplete {
		t.Fatalf("after the set-up: %+v %v", d, err)
	}
}

func (m *matRig) firmwareJobs() []models.Job {
	m.t.Helper()
	jobs, err := m.st.ListJobs(context.Background(), models.JobFilter{Kinds: []string{bridgeapi.KindFirmware, bridgeapi.KindPatch}})
	if err != nil {
		m.t.Fatal(err)
	}
	return jobs
}

// The images are on the server already and no worker runs: the stored one is sent at once.
func TestAStockSleepMatIsSetUpWithTheStoredFirmware(t *testing.T) {
	for name, who := range map[string]func(*bridgeRig) *bridgePerson{
		"by an owner":                            func(r *bridgeRig) *bridgePerson { return r.person("ann", true) },
		"by an administrator with the household": (*bridgeRig).root,
	} {
		t.Run(name, func(t *testing.T) {
			patched := matPins(t)
			m := newMatRig(t, who)
			for _, f := range []yowstore.Firmware{
				{Version: imagesim.StockVersion, Kind: yowstore.FirmwareStock, Origin: yowstore.OriginRecipe, Data: testStock},
				{Version: 129, Kind: yowstore.FirmwarePatched, Origin: yowstore.OriginPatch, Data: patched},
			} {
				f.SHA256, f.Model, f.Verified, f.StoredAt = hashOf(f.Data), "WSM02", yowstore.VerifiedPinned, time.Now()
				if err := m.reg.PutFirmware(context.Background(), f); err != nil {
					t.Fatal(err)
				}
			}
			m.finish(m.run("firmware.generate", map[string]any{"model": "WSM02"}), patched)
			if jobs := m.firmwareJobs(); len(jobs) != 0 {
				t.Fatalf("work was queued for stored images: %+v", jobs)
			}
		})
	}
}

// Nothing is stored yet: the set-up waits for the download and the patch, which the test delivers as
// the workers do.
func TestAStockSleepMatIsSetUpWhileTheWorkersMakeItsFirmware(t *testing.T) {
	patched := matPins(t)
	m := newMatRig(t, func(r *bridgeRig) *bridgePerson { return r.person("ann", true) })
	ctx := context.Background()
	id, code, out := m.panel.command("firmware.generate", map[string]any{"model": "WSM02"}, nil)
	if code != 202 {
		t.Fatalf("generate: %d %v", code, out)
	}
	stage := func(kind, want string) {
		t.Helper()
		m.panel.next(kind, func(e map[string]any) bool {
			p, _ := e["progress"].(map[string]any)
			return e["id"] == id && p["stage"] == want
		})
	}
	stage("accepted", "Waiting for the server to download the stock firmware")
	if jobs := m.firmwareJobs(); len(jobs) != 1 || jobs[0].Kind != bridgeapi.KindFirmware {
		t.Fatalf("%+v", jobs)
	}
	if _, err := applyYowFirmware(ctx, m.b, firmwarePayload(t, firmwareJob{Mode: bridgeapi.FirmwarePinned, Model: "WSM02"}), resultOf(t, testStock, nil)); err != nil {
		t.Fatal(err)
	}
	stage("progress", "Waiting for the server to patch the firmware")
	raw, _ := json.Marshal(bridgeapi.PatchResult{Image: patched})
	if _, err := applyYowPatch(ctx, m.b, patchPayloadJob(t, patchJob{Mode: bridgeapi.PatchBuild, Model: "WSM02"}), raw); err != nil {
		t.Fatal(err)
	}
	end := m.panel.reply(id)
	image, _ := end["result"].(map[string]any)
	if end["kind"] != "result" {
		t.Fatalf("%v", end)
	}
	m.finish(image, patched)
}
