package bridgebackend

import (
	"context"
	"encoding/json"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// ChangeTarget is the registered identity loaded by the server, not a Bluetooth address from a scan.
type ChangeTarget struct{ Model, MAC string }

type changeProbe struct {
	actor   Actor
	command bridgeproto.Command
	mac     string
	helper  *helperConn
}

const (
	wrongChangeDevice Refusal = "The connected device is not the selected device. Disconnect and try again."
	updateBridge      Refusal = "Update the DexaFix bridge and pair it again to change a Sleep mat's settings."
)

func (b *Broker) changeTarget(ctx context.Context, a Actor, c bridgeproto.Command) (ChangeTarget, error) {
	if b.cfg.ChangeTarget == nil || bridgeproto.ServerOnly(c.Name) || c.IsSleepChangeWrite() {
		return ChangeTarget{}, ErrSleepDenied
	}
	t, err := b.cfg.ChangeTarget(ctx, a, c)
	if err != nil {
		return ChangeTarget{}, err
	}
	switch c.Name {
	case bridgeproto.CmdDescribe, bridgeproto.CmdOperationCancel:
		return t, nil
	case bridgeproto.CmdSleepScanStart, bridgeproto.CmdSleepScanStop, bridgeproto.CmdSleepConnect,
		bridgeproto.CmdSleepDisconnect, bridgeproto.CmdSleepChangeProbe, bridgeproto.CmdSleepSetServer,
		bridgeproto.CmdSleepWifiJoin, bridgeproto.CmdSleepComplete:
		if t.Model == bridgeproto.SleepModel {
			return t, nil
		}
	case bridgeproto.CmdScanStart, bridgeproto.CmdScanStop, bridgeproto.CmdConnect, bridgeproto.CmdDisconnect,
		bridgeproto.CmdProbe, bridgeproto.CmdSetServer, bridgeproto.CmdConnectWifi, bridgeproto.CmdCompleteSetup, bridgeproto.CmdReadConfiguration:
		if t.Model != bridgeproto.SleepModel {
			return t, nil
		}
	}
	return ChangeTarget{}, ErrSleepDenied
}

func sameLink(dev *string, gen *int64, otherDev *string, otherGen *int64) bool {
	return dev != nil && otherDev != nil && *dev != "" && *dev == *otherDev &&
		gen != nil && otherGen != nil && *gen > 0 && *gen == *otherGen
}

// checkChange runs under the broker lock just before dispatch. The mat grant belongs to this
// socket and Bluetooth generation and is only set after the bridge reports mutual sign-in.
func (l *line) checkChange(h *helperConn, a Actor, cmd bridgeproto.Command, target ChangeTarget) error {
	var s struct {
		Sleep                bridgeproto.SleepCapability
		State, DeviceID      string
		ConnectionGeneration int64
		Device, Mat          *struct {
			MAC, Model   string
			Supported    bool
			Capabilities struct{ ServerWrite, WifiWrite, CompleteSetup, ServerTarget, Wifi, Reboot bool }
		}
	}
	_ = json.Unmarshal(l.snapshot, &s)
	if target.Model == bridgeproto.SleepModel && !s.Sleep.Change && cmd.Name != bridgeproto.CmdSleepDisconnect {
		return updateBridge
	}
	switch cmd.Name {
	case bridgeproto.CmdSleepChangeProbe:
		l.change = nil
	case bridgeproto.CmdSleepSetServer, bridgeproto.CmdSleepWifiJoin, bridgeproto.CmdSleepComplete:
		grant := l.change
		if grant == nil || grant.helper != h || grant.actor.ChangeID != a.ChangeID || grant.mac != target.MAC ||
			!sameLink(cmd.DeviceID, cmd.ConnectionGeneration, grant.command.DeviceID, grant.command.ConnectionGeneration) {
			return wrongChangeDevice
		}
		if s.Mat == nil || sleepMAC(s.Mat.MAC) != target.MAC || s.Mat.Model != target.Model {
			return wrongChangeDevice
		}
		caps := s.Mat.Capabilities
		if !s.Mat.Supported || cmd.Name == bridgeproto.CmdSleepSetServer && !caps.ServerTarget ||
			cmd.Name == bridgeproto.CmdSleepWifiJoin && !caps.Wifi || !caps.Reboot {
			return ErrSleepDenied
		}
	case bridgeproto.CmdSetServer, bridgeproto.CmdConnectWifi, bridgeproto.CmdCompleteSetup, bridgeproto.CmdReadConfiguration:
		if s.Device == nil || !sameLink(cmd.DeviceID, cmd.ConnectionGeneration, &s.DeviceID, &s.ConnectionGeneration) ||
			s.State != "connected" || s.Device.Model != target.Model || sleepMAC(s.Device.MAC) != target.MAC {
			return wrongChangeDevice
		}
		caps := s.Device.Capabilities
		if !s.Device.Supported || !caps.CompleteSetup || cmd.Name == bridgeproto.CmdSetServer && !caps.ServerWrite ||
			cmd.Name == bridgeproto.CmdConnectWifi && !caps.WifiWrite {
			return ErrSleepDenied
		}
	}
	return nil
}

func (b *Broker) startMatChange(w *changeProbe, e bridgeproto.Event, out bridgeproto.BrowserEvent) error {
	var challenge struct{ MAC string }
	cmd, h := w.command, w.helper
	if json.Unmarshal(e.RawResult(), &challenge) != nil || sleepMAC(challenge.MAC) != w.mac ||
		!sameLink(cmd.DeviceID, cmd.ConnectionGeneration, e.DeviceID, e.ConnectionGeneration) {
		return wrongChangeDevice
	}
	l := h.line
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || l.helper != h || l.sleepFlow != nil || l.transfer != nil || !sleepLink(l.snapshot, cmd) {
		return ErrDisconnected
	}
	ctx, cancel := context.WithTimeout(h.ctx, b.t.Transfer)
	f := &sleepFlow{b: b, h: h, l: l, ctx: ctx, cancel: cancel, replies: make(chan bridgeproto.Event, 1)}
	l.sleepFlow = f
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		result := b.signInMat(f, w, out)
		b.mu.Lock()
		if l.sleepFlow == f {
			l.sleepFlow = nil
			if result.Kind == bridgeproto.KindResult && l.helper == h {
				l.change = w
			}
		}
		b.mu.Unlock()
		b.send(l, cmd.ReplyTo, marshal(result))
	}()
	return nil
}

func (b *Broker) signInMat(f *sleepFlow, w *changeProbe, out bridgeproto.BrowserEvent) bridgeproto.BrowserEvent {
	failure := "The Sleep mat could not be signed in. Check that it is still set up with this server."
	if b.cfg.ChangeKey == nil {
		return sleepEnrolFailure(out, failure, false)
	}
	key, err := b.cfg.ChangeKey(f.ctx, w.actor, w.mac)
	if err != nil || bridgeproto.ValidateParameters(bridgeproto.CmdSleepSignIn, marshal(map[string]string{"mac": w.mac, "secret": key})) != nil {
		return sleepEnrolFailure(out, failure, false)
	}
	cmd := w.command
	got, err := b.sleepAsk(f, sleepWanted{deviceID: cmd.DeviceID, generation: cmd.ConnectionGeneration},
		bridgeproto.CmdSleepSignIn, marshal(map[string]string{"mac": w.mac, "secret": key}))
	if err != nil {
		return sleepEnrolFailure(out, failure, false)
	}
	var id struct{ MAC, Model string }
	if json.Unmarshal(got.RawResult(), &id) != nil || id.Model != bridgeproto.SleepModel || sleepMAC(id.MAC) != w.mac {
		return sleepEnrolFailure(out, failure, false)
	}
	view, _ := got.Browser()
	out.Result = view.Result
	return out
}
