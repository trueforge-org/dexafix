package mainbackend

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/store"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	"github.com/trueforge-org/dexafix/pkg/workers/builtin"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
	"github.com/trueforge-org/dexafix/pkg/yow/recipe"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/bridgesim"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

var testStock = []byte("the stock image of a test scale")

const fwSource = "https://cdnfw.withings.net/test/image.bin"

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func testImageOf(version int, data []byte) yowprofile.Image {
	return yowprofile.Image{Version: version, Size: len(data), SHA256: hashOf(data)}
}

// testPins pins testStock and the image the simulated bridge makes, for the WBS13. It is called
// before the rig, so that the pins are restored after the servers stopped.
func testPins(t *testing.T) (patched []byte) {
	t.Helper()
	scale, err := scalesim.New(scalesim.WBS13, flowMAC, flowSecret)
	if err != nil {
		t.Fatal(err)
	}
	patched = bridgesim.Image("WBS13", scale.Firmware)
	pins := []yowprofile.Firmware{{Model: "WBS13", StockURL: "http://cdnfw.withings.net/test/stock.bin",
		Stock: testImageOf(1311, testStock), Patched: testImageOf(scale.Firmware, patched)}}
	old, oldRecipes := yowFirmwarePins, yowRecipes
	t.Cleanup(func() { yowFirmwarePins, yowRecipes = old, oldRecipes })
	yowFirmwarePins = func() []yowprofile.Firmware { return pins }
	// The recipe of the model gives just these images, so that the store and the bridge agree.
	img := imagesim.NewVersions("WBS13", imagesim.StockVersion, uint32(scale.Firmware))
	img.Recipe.SourceSize, img.Recipe.SourceSHA256 = len(testStock), hashOf(testStock)
	img.Recipe.OutputSize, img.Recipe.OutputSHA256 = len(patched), hashOf(patched)
	set, err := recipe.Load(imagesim.Tree(img), pins)
	if err != nil {
		t.Fatal(err)
	}
	yowRecipes = func() recipe.Set { return set }
	return patched
}

// storeOn turns YOW scales on and keeps firmware images for days (0: without end).
func storeOn(t *testing.T, b *Backend, days string) {
	t.Helper()
	ctx := context.Background()
	for name, value := range map[string]string{settingYowEnabled: valueEnabled, settingFirmwareDays: days} {
		if err := b.store.PutSetting(ctx, name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
}

// storeImages puts the pinned stock and patched images of the WBS13's set-up into the store.
func storeImages(t *testing.T, reg *yowstore.SQL, patched []byte) {
	t.Helper()
	var pin yowprofile.Firmware
	for _, f := range yowFirmwarePins() {
		if f.Model == "WBS13" {
			pin = f
		}
	}
	for _, f := range []yowstore.Firmware{
		{SHA256: pin.Stock.SHA256, Model: pin.Model, Version: pin.Stock.Version, Kind: yowstore.FirmwareStock,
			Origin: yowstore.OriginRecipe, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: testStock},
		{SHA256: pin.Patched.SHA256, Model: pin.Model, Version: pin.Patched.Version, Kind: yowstore.FirmwarePatched,
			Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: patched},
	} {
		if err := reg.PutFirmware(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func listFirmware(t *testing.T, reg *yowstore.SQL) map[string]yowstore.Firmware {
	t.Helper()
	all, err := reg.ListFirmware(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]yowstore.Firmware{}
	for _, f := range all {
		out[f.SHA256] = f
	}
	return out
}

func auditText(t *testing.T, b *Backend) string {
	t.Helper()
	events, err := b.store.ListAuditEvents(context.Background(), store.AuditFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, e := range events {
		out.WriteString(e.Action + " " + e.Detail + "\n")
	}
	return out.String()
}

// The server sends the stored image to the bridge, also when the bridge is at another instance than
// the panel; the bridge never makes an image.
func TestTheSetUpGetsTheImageFromTheServer(t *testing.T) {
	patched := testPins(t)
	r := newOwnerRig(t, nil)
	storeOn(t, r.b, "90")
	storeImages(t, r.reg, patched)
	other := r.node()
	ann := r.person("ann", true)
	home := r.household("Home", ann)
	sim, _ := r.bridge()
	panel := ann.panel(r.bridgeNode, home.ID)
	ann.pair(other, sim, home.ID) // the bridge on another instance than the panel
	s := r.serve(sim)
	panel.connected()
	generate := func() map[string]any {
		t.Helper()
		m := panel.run("firmware.generate", map[string]any{"model": "WBS13"})
		if m["kind"] != "result" {
			t.Fatalf("%v", m)
		}
		res, _ := m["result"].(map[string]any)
		if res["sha256"] != hashOf(patched) || res["classification"] != "known_release" {
			t.Fatalf("%v", res)
		}
		return res
	}
	generate()
	if !strings.Contains(panel.all(), "Sending the stored image") {
		t.Fatal("the server did not send the stored image")
	}
	if strings.Contains(panel.all(), "srv-") {
		t.Fatal("the panel heard of the server's commands")
	}
	log := auditText(t, r.b)
	if want := auditYowFirmwareSend + " sha256=" + hashOf(patched); !strings.Contains(log, want) {
		t.Fatalf("no %q in %s", want, log)
	}
	if strings.Contains(log, "name=artifact.") {
		t.Fatal("the server's commands are not the owner's")
	}

	// The owner installs what the server sent, as a known release.
	found := panel.run("device.scan.start", map[string]any{"model": "WBS06"})["result"].(map[string]any)["candidates"].([]any)
	panel.device = found[0].(map[string]any)["deviceId"].(string)
	panel.gen = panel.run("device.connect", nil)["result"].(map[string]any)["connectionGeneration"]
	panel.run("device.probe", nil)
	image := generate()
	if m := panel.run("firmware.install", map[string]any{"artifactId": image["artifactId"], "sha256": image["sha256"], "confirmation": "FLASH"}, nil); m["kind"] != "result" {
		t.Fatalf("%v", m)
	}
	s.s.Close()
}

func TestTheSetUpSurvivesABridgeThatFails(t *testing.T) {
	patched := testPins(t)
	slowly := func(tm *bridgebackend.Timings) { tm.Busy = time.Millisecond }
	setup := func(t *testing.T, edit func(*bridgebackend.Timings)) (*bridgeRig, *bridgesim.Bridge, *panel, *served) {
		r := newOwnerRig(t, func(tm *bridgebackend.Timings) {
			slowly(tm)
			if edit != nil {
				edit(tm)
			}
		})
		storeOn(t, r.b, "90")
		storeImages(t, r.reg, patched)
		ann := r.person("ann", true)
		home := r.household("Home", ann)
		sim, _ := r.bridge()
		p := ann.panel(r.bridgeNode, home.ID)
		ann.pair(r.bridgeNode, sim, home.ID)
		s := r.serve(sim)
		p.connected()
		return r, sim, p, s
	}
	generate := map[string]any{"model": "WBS13"}
	sent := func(t *testing.T, m map[string]any) bool {
		t.Helper()
		e, _ := m["error"].(map[string]any)
		return m["kind"] == "error" && e["code"] == "FIRMWARE_SEND_FAILED"
	}
	t.Run("the bridge refuses the upload", func(t *testing.T) {
		r, sim, p, _ := setup(t, nil)
		sim.Inject("artifact.begin", bridgesim.Fault{Kind: bridgesim.Fail})
		if m := p.run("firmware.generate", generate); !sent(t, m) {
			t.Fatalf("%v", m)
		}
		if _, ok := listFirmware(t, r.reg)[hashOf(patched)]; !ok {
			t.Fatal("the image went")
		}
	})
	t.Run("the upload never ends", func(t *testing.T) {
		_, sim, p, _ := setup(t, func(tm *bridgebackend.Timings) { tm.Transfer = 200 * time.Millisecond })
		sim.Inject("artifact.chunk", bridgesim.Fault{Kind: bridgesim.Silent})
		if m := p.run("firmware.generate", generate); !sent(t, m) {
			t.Fatalf("%v", m)
		}
	})
	t.Run("the bridge is busy", func(t *testing.T) {
		r, sim, p, _ := setup(t, nil)
		release := make(chan struct{})
		defer close(release)
		sim.Inject("device.scan.start", bridgesim.Fault{Kind: bridgesim.Slow, Release: release})
		p.command("device.scan.start", map[string]any{"model": "WBS06"}, nil)
		if m := p.run("firmware.generate", generate); !sent(t, m) {
			t.Fatalf("%v", m)
		}
		if _, ok := listFirmware(t, r.reg)[hashOf(patched)]; !ok {
			t.Fatal("the image went")
		}
	})
	t.Run("the bridge drops half-way and comes back", func(t *testing.T) {
		r, sim, p, s := setup(t, nil)
		sim.Inject("artifact.chunk", bridgesim.Fault{Kind: bridgesim.Drop})
		m := p.run("firmware.generate", generate)
		if m["kind"] != "error" || m["error"].(map[string]any)["code"] != "BRIDGE_DISCONNECTED" {
			t.Fatalf("%v", m)
		}
		r.ended(s)
		r.serve(sim)
		p.connected()
		if m := p.run("firmware.generate", generate); m["kind"] != "result" {
			t.Fatalf("%v", m)
		}
	})
}

// firmwareFaults lets chosen calls of the firmware tables fail.
func (y faultYow) Firmware(ctx context.Context, sha string) (yowstore.Firmware, error) {
	if err := y.f.hit("Firmware"); err != nil {
		return yowstore.Firmware{}, err
	}
	return y.YOWStore.Firmware(ctx, sha)
}

func (y faultYow) PutFirmware(ctx context.Context, f yowstore.Firmware) error {
	if err := y.f.hit("PutFirmware"); err != nil {
		return err
	}
	return y.YOWStore.PutFirmware(ctx, f)
}

func (y faultYow) DeleteFirmware(ctx context.Context, sha string) error {
	if err := y.f.hit("DeleteFirmware"); err != nil {
		return err
	}
	return y.YOWStore.DeleteFirmware(ctx, sha)
}

func (y faultYow) PurgeFirmware(ctx context.Context, before time.Time) (int64, error) {
	if err := y.f.hit("PurgeFirmware"); err != nil {
		return 0, err
	}
	return y.YOWStore.PurgeFirmware(ctx, before)
}

func putImage(t *testing.T, reg *yowstore.SQL, data []byte, at time.Time) yowstore.Firmware {
	t.Helper()
	f := yowstore.Firmware{SHA256: hashOf(data), Model: "WBS13", Version: 1, Kind: yowstore.FirmwareStock, Origin: yowstore.OriginURL,
		Verified: yowstore.VerifiedNone, SourceURL: fwSource, StoredAt: at, Data: data}
	if err := reg.PutFirmware(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheStoreInTheSetUpFlow(t *testing.T) {
	patched := testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	y := yowFirmware{r.b}
	actor := bridgebackend.Actor{UserID: r.admin.ID, IP: "203.0.113.7"}
	storeOn(t, r.b, "90")
	for _, model := range []string{"nothing", "WBS06"} {
		if _, err := y.Want(ctx, actor, model, ""); !errors.Is(err, bridgebackend.ErrNoFirmware) {
			t.Fatal(model, err)
		}
	}
	if st, err := y.State(ctx, "WBS13", ""); err != nil || st != (bridgebackend.FirmwareState{}) {
		t.Fatal(st, err)
	}
	putImage(t, r.reg, testStock, time.Now())
	if st, err := y.State(ctx, "WBS13", ""); err != nil || !st.Stock || st.Stored {
		t.Fatal(st, err)
	}
	if err := r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(patched), Model: "WBS13", Version: yowFirmwarePins()[0].Patched.Version,
		Kind: yowstore.FirmwarePatched, Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: patched}); err != nil {
		t.Fatal(err)
	}
	if plan, err := y.Want(ctx, actor, "WBS13", ""); err != nil || !plan.Stored {
		t.Fatal(plan, err)
	}
	if got, err := y.Load(ctx, "WBS13", ""); err != nil || string(got) != string(patched) {
		t.Fatal(len(got), err)
	}
	if jobs, _ := r.st.ListJobs(ctx, models.JobFilter{}); len(jobs) != 0 {
		t.Fatal("the stock image is there", jobs)
	}
	r.faults.set("Firmware", 1)
	if _, err := y.Load(ctx, "WBS13", ""); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	r.faults.set("", 0)

	// A damaged image is removed, so that the next build replaces it. One of another size than the
	// pin is not sent either.
	if err := r.st.ExecForTests(ctx, "UPDATE yow_firmware SET data = X'00' WHERE kind = 'patched'"); err != nil {
		t.Fatal(err)
	}
	r.faults.set("DeleteFirmware", 1)
	if _, err := y.Load(ctx, "WBS13", ""); !errors.Is(err, yowstore.ErrFirmwareHash) {
		t.Fatal("damaged", err)
	}
	r.faults.set("", 0)
	if _, err := y.Load(ctx, "WBS13", ""); err == nil {
		t.Fatal("damaged")
	}
	if _, ok := listFirmware(t, r.reg)[hashOf(patched)]; ok {
		t.Fatal("kept")
	}
	if err := r.reg.PutFirmware(ctx, yowstore.Firmware{SHA256: hashOf(patched), Model: "WBS13", Version: yowFirmwarePins()[0].Patched.Version,
		Kind: yowstore.FirmwarePatched, Origin: yowstore.OriginPatch, Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), Data: patched}); err != nil {
		t.Fatal(err)
	}
	// One of another size than the recipe is not sent either.
	pins := yowFirmwarePins()
	bigger := imagesim.NewVersions("WBS13", imagesim.StockVersion, uint32(pins[0].Patched.Version))
	bigger.Recipe.SourceSize, bigger.Recipe.SourceSHA256 = len(testStock), hashOf(testStock)
	bigger.Recipe.OutputSize, bigger.Recipe.OutputSHA256 = len(patched)+1, hashOf(patched)
	bigSet, err := recipe.Load(imagesim.Tree(bigger), pins)
	if err != nil {
		t.Fatal(err)
	}
	useRecipes(t, bigSet, pins)
	if _, err := y.Load(ctx, "WBS13", ""); err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatal(err)
	}

	// A queue that cannot take the job does not stop the set-up.
	if err := r.reg.DeleteFirmware(ctx, hashOf(testStock)); err != nil {
		t.Fatal(err)
	}
	clear := func(table string) {
		t.Helper()
		if err := r.st.ExecForTests(ctx, "DELETE FROM "+table); err != nil {
			t.Fatal(err)
		}
	}
	clear("audit_log")
	breakTable(t, r.st, "worker_jobs")
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
	breakTable(t, r.st, "audit_log") // the count of the downloads
	if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
		t.Fatal(err)
	}
	breakTable(t, r.st, "yow_firmware")
	if _, err := y.Want(ctx, actor, "WBS13", ""); err == nil || !strings.Contains(err.Error(), "firmware store") {
		t.Fatal(err)
	}
}

// A set-up makes a worker call Withings only so often, however the earlier downloads ended, and
// not for an image there is no room for.
func TestSetUpsCannotMakeTheWorkerFetchInALoop(t *testing.T) {
	testPins(t)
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
	queued := func() int {
		t.Helper()
		if _, err := y.Want(ctx, actor, "WBS13", ""); err != nil {
			t.Fatal(err)
		}
		jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware}})
		if err != nil {
			t.Fatal(err)
		}
		return len(jobs)
	}
	later := func(d time.Duration) { // the job ended, and the count of it is older
		t.Helper()
		exec("DELETE FROM worker_jobs")
		exec("UPDATE audit_log SET created_at = ? WHERE action = ?", time.Now().Add(-d).UTC(), auditYowFirmwareFetch)
	}
	if queued() != 1 || queued() != 1 {
		t.Fatal("one download")
	}
	later(time.Minute)
	if n := queued(); n != 0 {
		t.Fatal("asked again within the hour", n)
	}
	// Four times a day at most.
	for i := range maxStockDownloadsPerDay - 1 {
		later(2 * time.Hour)
		if n := queued(); n != 1 {
			t.Fatal(i, n)
		}
	}
	later(2 * time.Hour)
	if n := queued(); n != 0 {
		t.Fatal("more than a day allows", n)
	}

	// A download that was already waiting, or could not be queued, is not counted.
	exec("DELETE FROM audit_log")
	queued()
	exec("DELETE FROM audit_log")
	queued()
	if strings.Contains(auditText(t, r.b), auditYowFirmwareFetch) {
		t.Fatal("counted a download that was not made")
	}

	// A full store would refuse the image.
	exec("DELETE FROM worker_jobs")
	for i := range yowstore.MaxFirmwareImages {
		putImage(t, r.reg, []byte("image "+strconv.Itoa(i)), time.Now())
	}
	if n := queued(); n != 0 {
		t.Fatal("no room", n)
	}
	exec("DELETE FROM yow_firmware")
	exec("INSERT INTO yow_firmware (sha256, model, version, kind, origin, verified, size, source_url, stored_at, stored_by, data) "+
		"VALUES ('x', 'WBS13', 1, 'stock', 'url', 'none', ?, '', ?, 0, X'00')", yowstore.MaxFirmwareTotal, time.Now().UTC())
	if n := queued(); n != 0 {
		t.Fatal("no room by size", n)
	}
}

func TestOldImagesAreRemovedByMaintenance(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	old, fresh := putImage(t, r.reg, []byte("old"), time.Now().AddDate(0, 0, -8)), putImage(t, r.reg, []byte("new"), time.Now())
	storeOn(t, r.b, "0")
	r.b.purgeFirmware(ctx)
	if len(listFirmware(t, r.reg)) != 2 {
		t.Fatal("0 keeps them")
	}
	storeOn(t, r.b, "7")
	r.faults.set("PurgeFirmware", 1)
	r.b.purgeFirmware(ctx)
	r.faults.set("", 0)
	r.b.StartMaintenance()
	deadline := time.Now().Add(5 * time.Second)
	for listFirmware(t, r.reg)[old.SHA256].SHA256 != "" {
		if time.Now().After(deadline) {
			t.Fatal("not purged")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if listFirmware(t, r.reg)[fresh.SHA256].SHA256 == "" {
		t.Fatal("the fresh one went")
	}
	(&Backend{}).purgeFirmware(ctx) // without YOW there is nothing
}

func TestTheFirmwareRoutesAreForAdministratorsWithStepUp(t *testing.T) {
	testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	f := putImage(t, r.reg, testStock, time.Now())
	kept := yowstore.Firmware{SHA256: hashOf([]byte("kept by a person")), Model: "WBS13", Kind: yowstore.FirmwarePatched, Origin: yowstore.OriginBridge,
		Verified: yowstore.VerifiedPinned, StoredAt: time.Now(), StoredBy: r.admin.ID, Data: []byte("kept by a person")}
	if err := r.reg.PutFirmware(ctx, kept); err != nil {
		t.Fatal(err)
	}
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	fetch := apiclient.YOWFirmwareFetch{Mode: "pinned", Model: "WBS13"}

	list, err := r.api.AdminYOWFirmware(r.ctx())
	// By model and version: the one a person keeps has version 0.
	if err != nil || list.Days != 90 || len(list.Images) != 2 || list.Images[0].User == "" || list.Images[1].SHA256 != f.SHA256 || list.Images[1].Size != int64(len(testStock)) ||
		len(list.Models) != 1 || !list.Models[0].StockStored || list.Models[0].PatchedStored || !list.Models[0].Lookup || len(list.Jobs) != 0 {
		t.Fatalf("%+v %v", list, err)
	}
	resp, err := r.api.AdminYOWFirmwareDownload(r.ctx(), f.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != string(testStock) || !strings.Contains(resp.Header.Get("Content-Disposition"), "wbs13_1_stock_"+f.SHA256[:8]+".bin") {
		t.Fatal(resp.Header)
	}
	for _, sha := range []string{"nothing", strings.Repeat("0", 64)} {
		if _, err := r.api.AdminYOWFirmwareDownload(r.ctx(), sha); !apiclient.IsCode(err, apiclient.CodeNotFound) {
			t.Fatal(sha, err)
		}
	}
	queued, err := r.api.AdminYOWFirmwareFetch(r.ctx(), fetch)
	if err != nil || queued.JobID == "" || queued.Message != "The download was queued." {
		t.Fatal(queued, err)
	}
	if again, err := r.api.AdminYOWFirmwareFetch(r.ctx(), fetch); err != nil || again.JobID != queued.JobID || !strings.Contains(again.Message, "already") {
		t.Fatal(again, err)
	}
	if list, err = r.api.AdminYOWFirmware(r.ctx()); err != nil || len(list.Jobs) != 1 || list.Jobs[0].Mode != "pinned" || list.Jobs[0].What != "WBS13" || list.Jobs[0].State != models.JobQueued {
		t.Fatalf("%+v %v", list.Jobs, err)
	}
	if res, err := r.api.AdminYOWFirmwareDelete(r.ctx(), f.SHA256); err != nil || res.Message == "" {
		t.Fatal(res, err)
	}
	if _, err := r.api.AdminYOWFirmwareDelete(r.ctx(), f.SHA256); !apiclient.IsCode(err, apiclient.CodeNotFound) {
		t.Fatal(err)
	}
	log := auditText(t, r.b)
	for _, want := range []string{auditYowFirmwareDownload + " sha256=" + f.SHA256, auditYowFirmwareFetch + ` mode=pinned what="WBS13"`, auditYowFirmwareDelete + " sha256=" + f.SHA256} {
		if !strings.Contains(log, want) {
			t.Fatalf("no %q in %s", want, log)
		}
	}

	t.Run("who may", func(t *testing.T) {
		person := &bridgeRig{t: t, st: r.st}
		ann := person.person("ann", true)
		client := r.api
		calls := map[string]func(context.Context) error{
			"list": func(c context.Context) error { _, err := client.AdminYOWFirmware(c); return err },
			"download": func(c context.Context) error {
				_, err := client.AdminYOWFirmwareDownload(c, f.SHA256)
				return err
			},
			"fetch": func(c context.Context) error { _, err := client.AdminYOWFirmwareFetch(c, fetch); return err },
			"delete": func(c context.Context) error {
				_, err := client.AdminYOWFirmwareDelete(c, f.SHA256)
				return err
			},
			"set certificate": func(c context.Context) error {
				_, err := client.AdminYOWFirmwareSetClientCert(c, apiclient.YOWFirmwareClientCert{Model: "WBS13"})
				return err
			},
			"clear certificate": func(c context.Context) error {
				_, err := client.AdminYOWFirmwareClearClientCert(c, "WBS13")
				return err
			},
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
	})
}

func TestWhatAFetchRefuses(t *testing.T) {
	testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	sc := r.enroll("WBS06", "02:00:00:00:00:01", "Bathroom")
	typed := apiclient.YOWFirmwareFetch{Mode: "lookup", MAC: "02:00:00:00:00:02", Secret: flowSecret, ModelCode: "wbs06", CurrentFirmware: 1181}
	try := func(f apiclient.YOWFirmwareFetch) error {
		_, err := r.api.AdminYOWFirmwareFetch(r.ctx(), f)
		return err
	}
	refused := func(f apiclient.YOWFirmwareFetch, say string) {
		t.Helper()
		err := try(f)
		var e *apiclient.Error
		if !errors.As(err, &e) || !strings.Contains(e.Message, say) {
			t.Fatalf("%+v: %v, want %q", f, err, say)
		}
	}
	bad := typed
	bad.Secret = "short"
	noCode := typed
	noCode.ModelCode = "WBS05S"
	refused(apiclient.YOWFirmwareFetch{Mode: "magic"}, "Choose how")
	refused(apiclient.YOWFirmwareFetch{Mode: "pinned", Model: "WBS06"}, "with a recipe")
	refused(apiclient.YOWFirmwareFetch{Mode: "url", Model: "../x", URL: fwSource}, "name of at most")
	refused(apiclient.YOWFirmwareFetch{Mode: "url", Model: "New scale", URL: "https://example.com/x.bin"}, "cdnfw.withings.net")
	refused(apiclient.YOWFirmwareFetch{Mode: "lookup", ScaleID: 999}, "does not exist")
	refused(bad, "16 hexadecimal")
	refused(noCode, "cannot be asked")
	if strings.Contains(auditText(t, r.b), flowSecret) {
		t.Fatal("a secret in the audit log")
	}
	// Nobody to do it, paused, and a store that cannot say.
	refused(typed, "No yow-firmware worker")
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	r.faults.set("ScaleByDevice", 1)
	if err := try(apiclient.YOWFirmwareFetch{Mode: "lookup", ScaleID: sc.ID}); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
	r.faults.set("", 0)
	if err := try(typed); err != nil {
		t.Fatal(err)
	}
	if err := try(apiclient.YOWFirmwareFetch{Mode: "lookup", ScaleID: sc.ID, CurrentFirmware: 100}); err != nil {
		t.Fatal(err)
	}
	for i := range maxQueuedAnonymousJobs {
		if _, _, err := r.b.enqueueJob(ctx, enqueueSpec{Kind: bridgeapi.KindFirmware, Origin: models.JobOriginAdmin, Dedupe: "x" + strconv.Itoa(i)}); err != nil {
			if !errors.Is(err, errTooManyJobs) {
				t.Fatal(err)
			}
			break
		}
	}
	other := typed
	other.MAC = "02:00:00:00:00:03"
	other.ModelCode = "ABC12"
	refused(other, "Too many downloads")
	if err := r.st.PutSetting(ctx, kindSettingName(bridgeapi.KindFirmware, fieldEnabled), "false"); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	refused(other, "paused")
	if err := r.st.PutSetting(ctx, settingYowEnabled, valueDisabled); err != nil {
		t.Fatal(err)
	}
	if err := r.b.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	refused(typed, "Turn YOW scales on")
}

func TestTheFirmwareRoutesAnswerCleanlyWhenTheStoreFails(t *testing.T) {
	testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	f := putImage(t, r.reg, testStock, time.Now())
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	unavailable := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, apiclient.ErrUnavailable) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	r.faults.set("ListUsers", 1)
	_, err := r.api.AdminYOWFirmware(r.ctx())
	unavailable("names", err)
	r.faults.set("Firmware", 1)
	_, err = r.api.AdminYOWFirmwareDownload(r.ctx(), f.SHA256)
	unavailable("download", err)
	r.faults.set("DeleteFirmware", 1)
	_, err = r.api.AdminYOWFirmwareDelete(r.ctx(), f.SHA256)
	unavailable("delete", err)
	r.faults.set("", 0)
	breakTable(t, r.st, "worker_jobs")
	_, err = r.api.AdminYOWFirmware(r.ctx())
	unavailable("jobs", err)
	_, err = r.api.AdminYOWFirmwareFetch(r.ctx(), apiclient.YOWFirmwareFetch{Mode: "pinned", Model: "WBS13"})
	unavailable("queue", err)
	breakTable(t, r.st, "yow_firmware")
	_, err = r.api.AdminYOWFirmware(r.ctx())
	unavailable("list", err)
}

func firmwarePayload(t *testing.T, p firmwareJob) models.Job {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return models.Job{Kind: bridgeapi.KindFirmware, Payload: string(raw)}
}

func TestTheFirmwareLeaseHoldsTheSecretOfALookupOnly(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	sc := r.enroll("WBS13", "02:00:00:00:00:01", "Bathroom")
	lease := func(p firmwareJob) (bridgeapi.FirmwarePayload, error) {
		out, err := leaseYowFirmware(ctx, r.b, firmwarePayload(t, p))
		x, _ := out.(bridgeapi.FirmwarePayload)
		return x, err
	}
	if p, err := lease(firmwareJob{Mode: "pinned", Model: "WBS13"}); err != nil || p.Model != "WBS13" || p.Identity != nil {
		t.Fatal(p, err)
	}
	p, err := lease(firmwareJob{Mode: "lookup", ScaleID: sc.ID, ManufacturerID: 3})
	if err != nil || p.Identity == nil || p.Identity.Secret != flowSecret || p.Identity.ModelCode != "WBS13" || p.Identity.CurrentFirmware != sc.Firmware || p.Identity.ManufacturerID != 3 {
		t.Fatalf("%+v %v", p.Identity, err)
	}
	if p, err = lease(firmwareJob{Mode: "lookup", ScaleID: sc.ID, CurrentFirmware: 7}); err != nil || p.Identity.CurrentFirmware != 7 {
		t.Fatal(p, err)
	}
	typed := &bridgeapi.FirmwareIdentity{MAC: "020000000002", Secret: flowSecret, ModelCode: "WBS06"}
	if p, err = lease(firmwareJob{Mode: "lookup", Identity: typed}); err != nil || *p.Identity != *typed {
		t.Fatal(p, err)
	}
	var gone permanentError
	for name, j := range map[string]firmwareJob{"no scale": {Mode: "lookup", ScaleID: 999}, "no identity": {Mode: "lookup"}} {
		if _, err := lease(j); !errors.As(err, &gone) {
			t.Error(name, err)
		}
	}
	if _, err := leaseYowFirmware(ctx, r.b, models.Job{Payload: "["}); !errors.As(err, &gone) {
		t.Fatal(err)
	}
	r.faults.set("ScaleByDevice", 1)
	if _, err := lease(firmwareJob{Mode: "lookup", ScaleID: sc.ID}); !errors.Is(err, errFault) || errors.As(err, &gone) {
		t.Fatal(err)
	}
}

func resultOf(t *testing.T, data []byte, edit func(*bridgeapi.FirmwareResult)) json.RawMessage {
	t.Helper()
	res := bridgeapi.FirmwareResult{Offered: true, SourceURL: fwSource, SHA256: hashOf(data), Size: len(data), Image: data}
	if edit != nil {
		edit(&res)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAFirmwareResultIsCheckedBeforeItIsStored(t *testing.T) {
	patched := testPins(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	url := firmwarePayload(t, firmwareJob{Mode: "url", Model: "New scale", URL: fwSource, By: r.admin.ID})
	pinned := firmwarePayload(t, firmwareJob{Mode: "pinned", Model: "WBS13"})
	apply := func(j models.Job, result json.RawMessage) (string, error) {
		return applyYowFirmware(ctx, r.b, j, result)
	}
	image := []byte("an image of its own")
	for name, c := range map[string]struct {
		job    models.Job
		result json.RawMessage
	}{
		"unreadable":      {url, json.RawMessage(`[`)},
		"no payload":      {models.Job{}, resultOf(t, image, nil)},
		"nothing offered": {url, json.RawMessage(`{"offered":false}`)},
		"empty":           {url, resultOf(t, nil, nil)},
		"size":            {url, resultOf(t, image, func(x *bridgeapi.FirmwareResult) { x.Size++ })},
		"hash":            {url, resultOf(t, image, func(x *bridgeapi.FirmwareResult) { x.SHA256 = hashOf(nil) })},
		"source":          {url, resultOf(t, image, func(x *bridgeapi.FirmwareResult) { x.SourceURL = "https://example.com/a" })},
		"not the pinned":  {pinned, resultOf(t, image, nil)},
		"the patched one": {pinned, resultOf(t, patched, nil)},
		"no pin":          {firmwarePayload(t, firmwareJob{Mode: "pinned", Model: "WBS06"}), resultOf(t, testStock, nil)},
		"mode":            {firmwarePayload(t, firmwareJob{Mode: "magic", Model: "x"}), resultOf(t, image, nil)},
		"no model":        {firmwarePayload(t, firmwareJob{Mode: "url"}), resultOf(t, image, nil)},
	} {
		if _, err := apply(c.job, c.result); !errors.Is(err, errBadResult) {
			t.Error(name, err)
		}
	}
	var refused refusedResult
	lookup := firmwarePayload(t, firmwareJob{Mode: "lookup", Model: "WBS06"})
	if _, err := apply(lookup, json.RawMessage(`{"offered":false}`)); !errors.As(err, &refused) {
		t.Fatal(err)
	}
	if len(listFirmware(t, r.reg)) != 0 {
		t.Fatal("stored")
	}
	stored, err := apply(url, resultOf(t, image, nil))
	if err != nil || strings.Contains(stored, "image") || !strings.Contains(stored, hashOf(image)) {
		t.Fatal(stored, err)
	}
	if _, err := apply(lookup, resultOf(t, []byte("offered"), nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := apply(pinned, resultOf(t, testStock, nil)); err != nil {
		t.Fatal(err)
	}
	// A pasted address that gives a known image is stored as what it is.
	if _, err := apply(url, resultOf(t, patched, nil)); err != nil {
		t.Fatal(err)
	}
	all := listFirmware(t, r.reg)
	for _, c := range []struct {
		data                          []byte
		model, kind, origin, verified string
	}{
		{image, "New scale", "stock", "url", "none"},
		{[]byte("offered"), "WBS06", "stock", "lookup", "sha1"},
		{testStock, "WBS13", "stock", "recipe", "pinned"},
		{patched, "WBS13", "patched", "url", "pinned"},
	} {
		f := all[hashOf(c.data)]
		if f.Model != c.model || f.Kind != c.kind || f.Origin != c.origin || f.Verified != c.verified || f.SourceURL != fwSource {
			t.Errorf("%+v", f)
		}
	}
	r.faults.set("PutFirmware", 1)
	if _, err := apply(url, resultOf(t, image, nil)); !errors.Is(err, errFault) {
		t.Fatal(err)
	}
	r.faults.set("", 0)
	for i := len(all); i < yowstore.MaxFirmwareImages; i++ {
		putImage(t, r.reg, []byte("filler "+strconv.Itoa(i)), time.Now())
	}
	if _, err := apply(url, resultOf(t, []byte("one too many"), nil)); !errors.As(err, &refused) || !strings.Contains(err.Error(), "full") {
		t.Fatal(err)
	}
	if strings.Count(auditText(t, r.b), auditYowFirmwareStore) != 4 {
		t.Fatal(auditText(t, r.b))
	}
}

// The real worker, over the worker API, against a server that stands for Withings.
func TestAFetchByAddressAndALookupGoThroughTheWorker(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	image := []byte("what withings offers this scale")
	sum := sha1.Sum(image)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		_ = q.ParseForm()
		switch {
		case q.URL.Path == "/once":
			io.WriteString(w, `{"status":0,"body":{"once":"challenge"}}`)
		case q.URL.Path == "/session" && q.PostForm.Get("action") == "new":
			offer := `,"syp":{"blc":"https://cdnfw.withings.net/offer.bin","sha1":"` + hex.EncodeToString(sum[:]) + `"}`
			if q.PostForm.Get("auth") == "02:00:00:00:00:03" {
				offer = ""
			}
			io.WriteString(w, `{"status":0,"body":{"sessionid":"s1"`+offer+`}}`)
		case q.URL.Path == "/session":
			io.WriteString(w, `{"status":0}`)
		default:
			_, _ = w.Write(image)
		}
	}))
	t.Cleanup(fake.Close)
	const secret = "firmware-worker-secret-0123456789"
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{bridgeapi.ProviderFirmware}, Secrets: []string{secret}}); err != nil {
		t.Fatal(err)
	}
	wc, err := workerapi.New(r.url, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.New(wc, runner.Options{ID: "firmware-test", Concurrency: 1})
	client := &http.Client{Transport: elsewhere{strings.TrimPrefix(fake.URL, "http://")}}
	if err := builtin.Register(run, []string{bridgeapi.ProviderFirmware}, builtin.Options{HTTPClient: client}); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- run.Run(wctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(10 * time.Second)
	wait := func(ok func() bool) {
		t.Helper()
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait(func() bool { ok, _ := r.b.workerOnline(ctx, bridgeapi.KindFirmware); return ok })
	finish := func(f apiclient.YOWFirmwareFetch) models.Job {
		t.Helper()
		out, err := r.api.AdminYOWFirmwareFetch(r.ctx(), f)
		if err != nil {
			t.Fatal(err)
		}
		var j models.Job
		wait(func() bool { j, err = r.st.GetJob(ctx, out.JobID); return err == nil && !models.JobActive(j.State) })
		return j
	}
	j := finish(apiclient.YOWFirmwareFetch{Mode: "url", Model: "New scale", URL: "https://cdnfw.withings.net/new.bin"})
	if j.State != models.JobSucceeded || j.Payload != "" || strings.Contains(j.Result, "image") {
		t.Fatalf("%+v", j)
	}
	if f := listFirmware(t, r.reg)[hashOf(image)]; f.Model != "New scale" || f.Verified != "none" || f.StoredBy != r.admin.ID {
		t.Fatalf("%+v", f)
	}
	j = finish(apiclient.YOWFirmwareFetch{Mode: "lookup", MAC: "02:00:00:00:00:02", Secret: flowSecret, ModelCode: "WBS06", CurrentFirmware: 1181})
	if j.State != models.JobSucceeded || j.Payload != "" || strings.Contains(j.Result+j.Error, flowSecret) {
		t.Fatalf("%+v", j)
	}
	j = finish(apiclient.YOWFirmwareFetch{Mode: "lookup", MAC: "02:00:00:00:00:03", Secret: flowSecret, ModelCode: "WBS06", CurrentFirmware: 1181})
	if j.State != models.JobFailed || !strings.Contains(j.Error, "offered no firmware") {
		t.Fatalf("%+v", j)
	}
}

// testCatalogue replaces the list of known images: one with a hash, over 4 MiB, and one without.
func testCatalogue(t *testing.T) (big, loose []byte) {
	t.Helper()
	big, loose = bytes.Repeat([]byte("fw"), 3<<20), []byte("an image nobody published a hash of")
	list := []devicemodel.FirmwareImage{
		{Device: "WSD01", Label: "Dock", Version: 1008, URL: "http://cdnfw.withings.net/wsd01/big.bin", Size: len(big), SHA256: hashOf(big)},
		{Device: "WS50", Label: "WS-50", Version: 1701, URL: "https://cdnfw.withings.net/wbs02/loose.bin"},
	}
	old := yowFirmwareCatalogue
	t.Cleanup(func() { yowFirmwareCatalogue = old })
	yowFirmwareCatalogue = func() []devicemodel.FirmwareImage { return list }
	return big, loose
}

func TestKnownImagesAreFetchedOneByOneOrAllAtOnce(t *testing.T) {
	big, loose := testCatalogue(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasSuffix(q.URL.Path, "big.bin") {
			_, _ = w.Write(big)
			return
		}
		_, _ = w.Write(loose)
	}))
	t.Cleanup(fake.Close)
	fetch := func(f apiclient.YOWFirmwareFetch) (apiclient.YOWFirmwareFetched, error) {
		return r.api.AdminYOWFirmwareFetch(r.ctx(), f)
	}
	says := func(f apiclient.YOWFirmwareFetch, say string) {
		t.Helper()
		out, err := fetch(f)
		var e *apiclient.Error
		if errors.As(err, &e) {
			out.Message = e.Message
		}
		if !strings.Contains(out.Message, say) {
			t.Fatalf("%+v: %q %v, want %q", f, out.Message, err, say)
		}
	}
	all := apiclient.YOWFirmwareFetch{Mode: "known-all"}
	says(apiclient.YOWFirmwareFetch{Mode: "known", Model: "WSD01", Version: 1}, "Choose a device")
	says(all, "No yow-firmware worker")

	const secret = "firmware-worker-secret-0123456789"
	if err := r.b.SetWorkerSecrets(WorkerSecrets{Providers: []string{bridgeapi.ProviderFirmware}, Secrets: []string{secret}}); err != nil {
		t.Fatal(err)
	}
	// The worker is seen, but has not started: the jobs wait.
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	says(all, "2 downloads were queued.")
	says(all, "already waiting")
	says(apiclient.YOWFirmwareFetch{Mode: "known", Model: "WSD01", Version: 1008}, "already waiting")

	wc, err := workerapi.New(r.url, nil, secret)
	if err != nil {
		t.Fatal(err)
	}
	run := runner.New(wc, runner.Options{ID: "firmware-test", Concurrency: 1})
	client := &http.Client{Transport: elsewhere{strings.TrimPrefix(fake.URL, "http://")}}
	if err := builtin.Register(run, []string{bridgeapi.ProviderFirmware}, builtin.Options{HTTPClient: client}); err != nil {
		t.Fatal(err)
	}
	wctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- run.Run(wctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(30 * time.Second)
	for len(listFirmware(t, r.reg)) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := listFirmware(t, r.reg)
	if f := got[hashOf(big)]; f.Model != "WSD01" || f.Version != 1008 || f.Origin != yowstore.OriginCatalogue || f.Verified != "pinned" || f.StoredBy != r.admin.ID {
		t.Fatalf("%s %d %s %s", f.Model, f.Version, f.Origin, f.Verified)
	}
	if f := got[hashOf(loose)]; f.Model != "WS50" || f.Version != 1701 || f.Verified != "none" {
		t.Fatalf("%s %d %s", f.Model, f.Version, f.Verified)
	}
	says(all, "Every known image is stored.")
	page, err := r.api.AdminYOWFirmware(r.ctx())
	if err != nil || len(page.Known) != 2 || !page.Known[0].Stored || !page.Known[0].Verified || !page.Known[1].Stored || page.Known[1].Verified {
		t.Fatalf("%+v %v", page.Known, err)
	}
	if !strings.Contains(auditText(t, r.b), `mode=known what="WSD01 1008"`) {
		t.Error("the fetch is not in the audit log")
	}
	breakTable(t, r.st, "yow_firmware")
	if _, err := fetch(all); !errors.Is(err, apiclient.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAKnownImageThatLeftTheListIsRefused(t *testing.T) {
	big, _ := testCatalogue(t)
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	gone := firmwareJob{Mode: "known", Model: "WSD01", Version: 1}
	if _, err := leaseYowFirmware(ctx, r.b, firmwarePayload(t, gone)); err == nil || !strings.Contains(err.Error(), "no longer") {
		t.Fatal(err)
	}
	there := firmwareJob{Mode: "known", Model: "WSD01", Version: 1008}
	for _, job := range []firmwareJob{gone, there} {
		data := []byte("not the known image")
		if job == gone {
			data = big
		}
		raw := resultOf(t, data, func(x *bridgeapi.FirmwareResult) { x.SourceURL = fwSource })
		if _, err := applyYowFirmware(ctx, r.b, firmwarePayload(t, job), raw); !errors.Is(err, errBadResult) {
			t.Fatalf("%+v: %v", job, err)
		}
	}
}

// The Body Scan has a recipe but no pinned release. Its lookup settings can still be saved and its
// stock image can be uploaded by hand, because Withings' download for it cannot be pinned yet.
func TestAnAdministratorGivesTheBodyScanItsLookupSettingsAndStockImage(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	if err := r.st.TouchWorker(ctx, "w", []string{bridgeapi.KindFirmware}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	model := func() apiclient.YOWFirmwareModel {
		t.Helper()
		list, err := r.api.AdminYOWFirmware(r.ctx())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range list.Models {
			if m.Model == "WBS08" {
				return m
			}
		}
		t.Fatalf("no WBS08 in %+v", list.Models)
		return apiclient.YOWFirmwareModel{}
	}
	if m := model(); !m.Lookup || !m.RequiresClientCert || m.ClientCertSet || m.DeviceSet || m.Label != "Body Scan (WBS08)" || m.StockVersion != 0 || m.PatchedVersion != 0 {
		t.Fatalf("%+v", m)
	}
	certPEM, keyPEM := scaleClientCert(t)
	lookup := apiclient.YOWFirmwareFetch{Mode: "lookup", Model: "WBS08"}
	if _, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS08", MAC: "02:00:00:00:00:08", Secret: flowSecret}); err != nil {
		t.Fatal(err)
	}
	var refused *apiclient.Error
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), lookup); !errors.As(err, &refused) || !strings.Contains(refused.Message, "certificate that only the scale has") {
		t.Fatalf("without a certificate: %v", err)
	}
	if res, err := r.api.AdminYOWFirmwareSetClientCert(r.ctx(), apiclient.YOWFirmwareClientCert{Model: "WBS08", CertPEM: certPEM, KeyPEM: keyPEM}); err != nil || res.Message != "The lookup settings were saved." {
		t.Fatal(res, err)
	}
	if m := model(); !m.ClientCertSet || !m.DeviceSet || m.MAC != "020000000008" {
		t.Fatalf("%+v", m)
	}
	if _, err := r.api.AdminYOWFirmwareFetch(r.ctx(), lookup); err != nil {
		t.Fatal(err)
	}
	jobs, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindFirmware}})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("%+v %v", jobs, err)
	}

	data := []byte("the Body Scan stock image, uploaded by hand")
	sum := hashOf(data)
	res, err := r.api.AdminYOWFirmwareUpload(r.ctx(), "WBS08", 3201, data)
	if err != nil || res.Message != "The firmware image was stored." {
		t.Fatal(res, err)
	}
	f, err := r.reg.Firmware(ctx, sum)
	if err != nil || f.Model != "WBS08" || f.Version != 3201 || f.Kind != yowstore.FirmwareStock || f.Origin != yowstore.OriginUpload ||
		f.Verified != yowstore.VerifiedNone || f.StoredBy != r.admin.ID || string(f.Data) != string(data) {
		t.Fatalf("%+v %v", f, err)
	}
	if log := auditText(t, r.b); !strings.Contains(log, auditYowFirmwareStore+" sha256="+sum) {
		t.Fatalf("no upload in %s", log)
	}
	// No default recipe of the Body Scan exists, so nothing was queued to patch it on arrival.
	all, err := r.st.ListJobs(ctx, models.JobFilter{Kinds: []string{bridgeapi.KindPatch}})
	if err != nil || len(all) != 0 {
		t.Fatalf("%+v %v", all, err)
	}

	// The same image again renews it and answers the same way.
	if res, err := r.api.AdminYOWFirmwareUpload(r.ctx(), "WBS08", 3201, data); err != nil || res.Message != "The firmware image was stored." {
		t.Fatal(res, err)
	}

	other := []byte("a second Body Scan image, sent over a real TCP split")
	c := splitClient(t, r.srv)
	sctx := apiclient.WithRequest(ctx, apiclient.Request{Cookie: r.cookie, ClientIP: "203.0.113.7", Host: "dexa.example.com", Secure: true})
	if res, err := c.AdminYOWFirmwareUpload(sctx, "WBS08", 3202, other); err != nil || res.Message != "The firmware image was stored." {
		t.Fatal(res, err)
	}
	if f := listFirmware(t, r.reg)[hashOf(other)]; f.Version != 3202 || f.Origin != yowstore.OriginUpload {
		t.Fatalf("%+v", f)
	}

	for name, c := range map[string]struct {
		model   string
		version int
		data    []byte
		want    string
	}{
		"unknown model": {"NOPE", 1, data, "Choose a scale."},
		"zero version":  {"WBS08", 0, data, "Enter the stock firmware version as a positive whole number."},
		"bad version":   {"WBS08", -1, data, "Enter the stock firmware version as a positive whole number."},
		"empty file":    {"WBS08", 3201, nil, "Choose a firmware file."},
		"too large":     {"WBS08", 3201, make([]byte, bridgeapi.MaxFirmwareBytes+1), "The firmware file is too large: an image is at most 40 MiB."},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := r.api.AdminYOWFirmwareUpload(r.ctx(), c.model, c.version, c.data)
			if err != nil || out.Message != c.want {
				t.Fatalf("%+v %v", out, err)
			}
		})
	}
	t.Run("a body that cannot be read", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/upload?model=WBS08&version=3201", iotest.ErrReader(errors.New("boom")))
		rec := httptest.NewRecorder()
		r.b.yowFirmwareUpload(rec, req, r.admin)
		if !strings.Contains(rec.Body.String(), "The firmware file could not be read.") {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	})
	t.Run("the store fails", func(t *testing.T) {
		r.faults.set("PutFirmware", 1)
		defer r.faults.set("", 0)
		if _, err := r.api.AdminYOWFirmwareUpload(r.ctx(), "WBS08", 3203, []byte("another image")); !errors.Is(err, apiclient.ErrUnavailable) {
			t.Fatal(err)
		}
	})
	t.Run("the store is full", func(t *testing.T) {
		full := newAdminRig(t)
		storeOn(t, full.b, "90")
		for i := range yowstore.MaxFirmwareImages {
			image := yowstore.Firmware{SHA256: hashOf([]byte{byte(i), 1}), Model: "WBS13", Version: 1, Kind: yowstore.FirmwareStock,
				Origin: yowstore.OriginURL, Verified: yowstore.VerifiedNone, StoredAt: time.Now(), Data: []byte{byte(i), 1}}
			if err := full.reg.PutFirmware(ctx, image); err != nil {
				t.Fatal(err)
			}
		}
		out, err := full.api.AdminYOWFirmwareUpload(full.ctx(), "WBS08", 3201, []byte("one image too many"))
		if err != nil || out.Message != "The firmware store is full; delete an image first." {
			t.Fatalf("%+v %v", out, err)
		}
	})
	t.Run("YOW is off", func(t *testing.T) {
		off := newAdminRig(t)
		if _, err := off.api.AdminYOWFirmwareUpload(off.ctx(), "WBS08", 3201, []byte("no scales on")); !apiclient.IsCode(err, apiclient.CodeInvalid) {
			t.Fatal(err)
		}
	})
}

func TestTheFirmwareUploadIsForAdministratorsWithStepUp(t *testing.T) {
	r := newAdminRig(t)
	ctx := context.Background()
	storeOn(t, r.b, "90")
	person := &bridgeRig{t: t, st: r.st}
	ann := person.person("ann", true)
	if _, err := r.api.AdminYOWFirmwareUpload(ann.ctx(), "WBS08", 3201, []byte("x")); !apiclient.IsCode(err, apiclient.CodeForbidden) {
		t.Fatalf("as a user: %v", err)
	}
	if _, err := r.api.AdminYOWFirmwareUpload(context.Background(), "WBS08", 3201, []byte("x")); !apiclient.IsCode(err, apiclient.CodeUnauthorized) {
		t.Fatalf("signed out: %v", err)
	}
	if err := r.st.PutPendingTOTP(ctx, r.admin.ID, "JBSWY3DPEHPK3PXP"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ConfirmTOTP(ctx, r.admin.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.api.AdminYOWFirmwareUpload(r.ctx(), "WBS08", 3201, []byte("x")); !apiclient.IsCode(err, apiclient.CodeStepUp) {
		t.Fatalf("without a code: %v", err)
	}
}
