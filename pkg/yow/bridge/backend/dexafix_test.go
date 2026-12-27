package bridgebackend

import (
	"context"
	"errors"
	"testing"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	bridgerecord "github.com/trueforge-org/dexafix/pkg/yow/bridge/record"
)

// newOwnFlow is newFlow with a DexaFix bridge. Without a stored image the store starts with nothing,
// and states says what follows.
func newOwnFlow(t *testing.T, tm Timings, stored bool, states ...FirmwareState) *flow {
	t.Helper()
	tm.Fast, tm.Medium, tm.Idle, tm.Sync = patient.Fast, patient.Medium, patient.Idle, patient.Sync
	if tm.Poll == 0 {
		tm.Poll = time.Millisecond
	}
	f := &flow{t: t, r: newRig(t, tm), shelf: &shelf{pin: pinOf(testImage, 103), on: true, states: states}}
	if stored {
		f.shelf.image = testImage
	}
	f.r.br.Kind = bridgerecord.KindDexaFix
	f.r.b.cfg.Firmware = f.shelf
	f.bridge = f.r.bridge("a")
	f.panel, f.client = f.r.panel()
	return f
}

// failed waits for the error of the generate.
func (f *flow) failed(code, message string, retryable bool) {
	f.t.Helper()
	e := f.panel.next("error")
	got := e["error"].(map[string]any)
	if e["id"] != "g" || got["code"] != code || got["message"] != message || got["retryable"] != retryable {
		f.t.Fatalf("%v", e)
	}
}

// untouched asserts that the next command the bridge gets is the one the test sends now: nothing of
// the generate reached it.
func (f *flow) untouched() {
	f.t.Helper()
	if err := f.command("s", "device.probe", `{}`); err != nil {
		f.t.Fatal(err)
	}
	f.take("device.probe")
}

func (f *flow) stage(kind, stage string) {
	f.t.Helper()
	m := f.panel.next(kind)
	if got := m["progress"].(map[string]any)["stage"]; got != stage {
		f.t.Fatalf("stage %v, want %s", got, stage)
	}
}

const finished = `{"model":"WBS13"}`

var working = FirmwareState{Working: true}

// upload answers the server's commands as the bridge does.
func (f *flow) upload() {
	f.t.Helper()
	finish := f.chunks()
	f.result(finish, map[string]any{"artifactId": "art", "model": "WBS13", "sha256": f.shelf.pin.SHA256, "size": len(testImage), "classification": "known_release"})
}

func TestADexaFixBridgeGetsTheStoredImage(t *testing.T) {
	f := newOwnFlow(t, Timings{}, true)
	f.generate()
	f.stage("progress", stageSending)
	f.upload()
	if res := f.panel.next("result"); res["id"] != "g" || res["result"].(map[string]any)["sha256"] != f.shelf.pin.SHA256 {
		t.Fatalf("%v", res)
	}
	if _, sent := f.shelf.counts(); sent != 1 {
		t.Fatalf("sent %d", sent)
	}
	f.untouched()
}

func TestADexaFixBridgeWaitsForTheWorkers(t *testing.T) {
	f := newOwnFlow(t, Timings{}, false, working, FirmwareState{Stock: true, Working: true})
	f.generate()
	f.stage("accepted", stageStock)
	f.stage("progress", stagePatch)
	f.shelf.set(func() { f.shelf.image, f.shelf.states = testImage, nil })
	f.upload()
	f.panel.next("result")
}

func TestADexaFixBridgeIsToldWhyThereIsNoImage(t *testing.T) {
	for name, c := range map[string]struct {
		change    func(*shelf)
		code      string
		message   string
		retryable bool
	}{
		"the store is off":      {func(s *shelf) { s.wantErr = ErrStoreOff }, "FIRMWARE_STORE_OFF", ErrStoreOff.Error(), false},
		"no pin":                {func(s *shelf) { s.wantErr = ErrNoFirmware }, "FIRMWARE_UNAVAILABLE", ErrNoFirmware.Error(), false},
		"turned off meanwhile":  {func(s *shelf) { s.stateErr = ErrStoreOff }, "FIRMWARE_STORE_OFF", ErrStoreOff.Error(), false},
		"the store fails":       {func(s *shelf) { s.wantErr = errors.New("boom") }, "FIRMWARE_NOT_READY", errStoreRead.Error(), true},
		"nobody gets the stock": {func(s *shelf) { s.states = []FirmwareState{{}} }, "FIRMWARE_NOT_READY", errNoStock.Error(), true},
		"nobody patches":        {func(s *shelf) { s.states = []FirmwareState{{Stock: true}} }, "FIRMWARE_NOT_READY", errNoPatch.Error(), true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOwnFlow(t, Timings{}, false)
			f.shelf.set(func() { c.change(f.shelf) })
			f.generate()
			f.failed(c.code, c.message, c.retryable)
			f.untouched()
		})
	}
	t.Run("there is no firmware store", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, false)
		f.r.b.cfg.Firmware = nil
		f.generate()
		f.failed("FIRMWARE_STORE_OFF", ErrStoreOff.Error(), false)
		f.untouched()
	})
	t.Run("the store does not answer in time", func(t *testing.T) {
		f := newOwnFlow(t, Timings{Prepare: 50 * time.Millisecond}, false)
		f.shelf.set(func() { f.shelf.stuck = true })
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errStoreRead.Error(), true)
		f.untouched()
	})
	t.Run("the wait is over", func(t *testing.T) {
		f := newOwnFlow(t, Timings{Prepare: 50 * time.Millisecond}, false, working)
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errNoStock.Error(), true)
		f.untouched()
	})
	t.Run("the wait is over between two looks", func(t *testing.T) {
		f := newOwnFlow(t, Timings{Prepare: 50 * time.Millisecond, Poll: time.Minute}, false, working)
		f.generate()
		f.failed("FIRMWARE_NOT_READY", errNoStock.Error(), true)
	})
}

func TestADexaFixBridgeNeverGetsTheCommandWhenTheImageCannotBeSent(t *testing.T) {
	t.Run("the image cannot be read", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, true)
		f.shelf.set(func() { f.shelf.unreadable = true })
		f.generate()
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
	t.Run("the bridge refuses it", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, true)
		f.generate()
		f.refuse(f.take("artifact.begin"), "no room")
		f.failed("FIRMWARE_SEND_FAILED", "The server could not send the image to the bridge; try again.", true)
		f.untouched()
	})
}

func TestTheWaitOfADexaFixBridgeCanBeStopped(t *testing.T) {
	cancelled := "The operation was cancelled."
	t.Run("cancel", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		if err := f.command("g", "firmware.generate", finished); err != nil {
			t.Fatal("the same command again:", err)
		}
		if err := f.command("x", "device.probe", `{}`); !errors.Is(err, ErrTransferring) {
			t.Fatal(err)
		}
		if err := f.command("c", "operation.cancel", `{"operationId":"o-g"}`); err != nil {
			t.Fatal(err)
		}
		f.failed("CANCELLED", cancelled, true)
		f.untouched()
	})
	t.Run("disconnect from the scale", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		if err := f.command("d", "device.disconnect", `{}`); err != nil {
			t.Fatal(err)
		}
		f.take("device.disconnect")
		f.failed("CANCELLED", cancelled, true)
	})
	t.Run("the bridge reconnects", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		f.r.bridge("a")
		f.failed("BRIDGE_DISCONNECTED", "The bridge was disconnected while the server prepared the image; try again.", true)
	})
	t.Run("the bridge goes while the image is sent", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, true)
		f.generate()
		f.take("artifact.begin")
		f.r.bridge("a")
		f.failed("BRIDGE_DISCONNECTED", "The bridge was disconnected while the image was sent; try again.", true)
	})
	t.Run("the server stops", func(t *testing.T) {
		f := newOwnFlow(t, Timings{}, false, working)
		f.generate()
		f.stage("accepted", stageStock)
		f.r.b.Close()
		if err := f.r.b.Command(context.Background(), admin, command(t, f.client, "n", "firmware.generate", finished)); !errors.Is(err, ErrDisconnected) {
			t.Fatal(err)
		}
	})
}

// A snapshot of a bridge reaches the panel while the server only waits.
func TestSnapshotsPassWhileADexaFixBridgeWaits(t *testing.T) {
	f := newOwnFlow(t, Timings{}, false, working)
	f.generate()
	f.stage("accepted", stageStock)
	f.bridge.send(map[string]any{"protocol": bridgeproto.Protocol, "version": 1, "kind": "snapshot", "snapshot": map[string]any{"state": "connected"}})
	for {
		m := f.panel.next("connection")
		if s, ok := m["snapshot"].(map[string]any); ok && s["state"] == "connected" {
			return
		}
	}
}
