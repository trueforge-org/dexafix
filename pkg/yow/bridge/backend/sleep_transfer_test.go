package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/imagesim"
)

const matGenerate = `{"model":"WSM02"}`

// newMatFlow is newFlow for the owner of a Sleep mat, whose bridge is connected to it.
func newMatFlow(t *testing.T, stored bool, states ...FirmwareState) *flow {
	t.Helper()
	f := newFlow(t, Timings{}, stored, states...)
	f.r.b.cfg.SleepOwner = func(_ context.Context, u, h int64) bool { return u == admin.UserID && h == admin.Household }
	f.r.b.mu.Lock()
	f.r.b.lineOf(admin.holder()).snapshot = json.RawMessage(
		`{"sleep":{"version":1},"state":"connected","deviceId":"mat","connectionGeneration":1,"mat":{"model":"WSM02"}}`)
	f.r.b.mu.Unlock()
	return f
}

func TestTheBridgeGetsTheStoredImageOfASleepMat(t *testing.T) {
	for name, c := range map[string]struct{ params, filename string }{
		"default": {matGenerate, "wsm02_yow_103.bin"},
		"chosen":  {`{"model":"WSM02","recipe":"6201/ot105"}`, "wsm02_6201-ot105_yow_103.bin"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMatFlow(t, true)
			if err := f.command("g", "firmware.generate", c.params); err != nil {
				t.Fatal(err)
			}
			f.stage("progress", stageSending)
			begin := f.take("sleep.artifact.begin")
			if p := begin["parameters"].(map[string]any); p["model"] != nil {
				t.Fatalf("the mat's upload names a model: %v", p)
			}
			finish := f.chunksOf(begin, c.filename)
			f.result(finish, map[string]any{"artifactId": "art", "model": "WSM02", "sha256": f.shelf.pin.SHA256, "size": len(testImage), "classification": "known_release"})
			if res := f.panel.next("result"); res["id"] != "g" || res["result"].(map[string]any)["artifactId"] != "art" {
				t.Fatalf("%v", res)
			}
			if sent := f.shelf.counts(); sent != 1 {
				t.Fatalf("sent %d", sent)
			}
		})
	}
}

// The other end is the bridge program itself, not a test's idea of it.
func TestTheRealBridgeTakesTheImageOfASleepMat(t *testing.T) {
	image := imagesim.NewSleep(129)
	f := newMatFlow(t, true)
	f.shelf.set(func() { f.shelf.image, f.shelf.pin = image.Release, pinOf(image.Release, 129) })
	agent, err := bridgeagent.New(bridgeagent.Config{StateDir: t.TempDir(), Inspect: func(data []byte, model string) (patch.Report, error) {
		if model != bridgeproto.SleepModel {
			t.Errorf("the bridge took the image for a %s", model)
		}
		return patch.NewChecker(image.Recipe).Inspect(data)
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(agent.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := f.command("g", "firmware.generate", matGenerate); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-f.bridge.msgs:
				if !ok {
					return
				}
				if m["kind"] != "command" {
					continue
				}
				raw, _ := json.Marshal(m)
				var fields map[string]json.RawMessage
				_ = json.Unmarshal(raw, &fields)
				agent.Accept(ctx, fields)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for {
			raw, err := agent.Next(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			f.bridge.send(m)
			agent.Sent()
		}
	}()
	end := f.end("g")
	res, _ := end["result"].(map[string]any)
	if res["model"] != "WSM02" || res["sha256"] != f.shelf.pin.SHA256 || res["classification"] != "known_release" {
		t.Fatalf("%v", end)
	}
	f.idle()
	cancel()
	wg.Wait()
}

func TestDisconnectingFromASleepMatEndsTheWaitForItsImage(t *testing.T) {
	f := newMatFlow(t, false, working)
	if err := f.command("g", "firmware.generate", matGenerate); err != nil {
		t.Fatal(err)
	}
	f.stage("accepted", stageStock)
	c := command(t, f.client, "d", "sleep.disconnect", `{}`)
	device, generation := "mat", int64(1)
	c.DeviceID, c.ConnectionGeneration = &device, &generation
	if err := f.r.b.Command(context.Background(), admin, c); err != nil {
		t.Fatal(err)
	}
	f.take("sleep.disconnect")
	f.failed("CANCELLED", "The operation was cancelled.", true)
}

func TestOnlyAnOwnerPreparesTheFirmwareOfASleepMat(t *testing.T) {
	for name, owner := range map[string]func(context.Context, int64, int64) bool{
		"not an owner":   func(context.Context, int64, int64) bool { return false },
		"nobody can say": nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newMatFlow(t, true)
			f.r.b.cfg.SleepOwner = owner
			if err := f.command("g", "firmware.generate", matGenerate); !errors.Is(err, ErrSleepDenied) {
				t.Fatalf("submission: %v", err)
			}
			// Asked again on the instance that holds the bridge: the right may be gone by then.
			c := command(t, f.client, "g2", "firmware.generate", matGenerate)
			if err := f.r.b.dispatch(f.r.line().helper, admin, c); !errors.Is(err, ErrSleepDenied) {
				t.Fatalf("dispatch: %v", err)
			}
			if f.shelf.counts() != 0 || len(f.shelf.refs) != 0 || len(f.r.audit) != 0 {
				t.Fatalf("refused, but %v %v", f.shelf.refs, f.r.audit)
			}
			f.generate() // a scale does not ask for that
			f.take("artifact.begin")
		})
	}
}
