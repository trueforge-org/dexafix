package bridgebackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

var ErrSleepDenied = errors.New("Sleep mat command not allowed")

// sleepOwner reports whether the actor may use the mats of the household; nobody may when that
// cannot be asked.
func (b *Broker) sleepOwner(ctx context.Context, a Actor) bool {
	return b.cfg.SleepOwner != nil && b.cfg.SleepOwner(ctx, a.UserID, a.Household)
}

// mayPrepare refuses a firmware.generate for a mat to anybody but an owner. The command is no sleep
// command, because the server answers it, so sleepRun does not see it.
func (b *Broker) mayPrepare(ctx context.Context, a Actor, c bridgeproto.Command) error {
	var p struct{ Model string }
	_ = json.Unmarshal(c.Parameters, &p) // validated
	if c.Name == bridgeproto.CmdFirmwareGenerate && p.Model == bridgeproto.SleepModel && !b.sleepOwner(ctx, a) {
		return ErrSleepDenied
	}
	return nil
}

// Check at submission and again on the instance with the socket. A lease, ownership or
// destination may have changed while the command was in the relay.
func (b *Broker) sleepRun(ctx context.Context, a Actor, c bridgeproto.Command, helper string) (string, error) {
	if !b.sleepOwner(ctx, a) || bridgeproto.ValidateParameters(c.Name, c.Parameters) != nil {
		return "", ErrSleepDenied
	}
	var p struct{ Host, Transport, ArtifactID, SHA256 string }
	_ = json.Unmarshal(c.Parameters, &p)
	switch c.Name {
	case bridgeproto.CmdSleepScanStart, bridgeproto.CmdSleepScanStop, bridgeproto.CmdSleepConnect,
		bridgeproto.CmdSleepDisconnect, bridgeproto.CmdSleepProbe, bridgeproto.CmdSleepWifiScan,
		bridgeproto.CmdSleepWifiJoin, bridgeproto.CmdSleepComplete, bridgeproto.CmdSleepEnroll:
	case bridgeproto.CmdSleepInstall:
		pin, _ := yowprofile.SleepFirmwareFor(bridgeproto.SleepModel)
		pinned := false
		for _, build := range pin.Builds {
			if build.SHA256 == p.SHA256 {
				pinned = true
			}
		}
		if !pinned || p.ArtifactID == "" {
			return "", ErrSleepDenied
		}
	case bridgeproto.CmdSleepSetServer:
		if p.Transport != "https" || b.cfg.SleepHost == nil || !strings.EqualFold(p.Host, b.cfg.SleepHost(ctx)) {
			return "", ErrSleepDenied
		}
	default: // Account secrets and uploads are sent by the server only.
		return "", ErrSleepDenied
	}
	st, err := b.Status(ctx, a.UserID, a.Household)
	if err != nil || !st.Connected || st.HelperID != helper || st.UserID != a.UserID || st.HouseholdID != a.Household {
		return "", ErrDisconnected
	}
	return st.Run, nil
}

// sleepLink checks the last snapshot under the same lock as queueing. Before probe there
// is no mat identity; the bridge also checks the kind of its open Bluetooth session.
func sleepLink(raw json.RawMessage, c bridgeproto.Command) bool {
	var s struct {
		Sleep                bridgeproto.SleepCapability
		State, DeviceID      string
		ConnectionGeneration int64
		Mat                  *struct{ Model string }
		Device               json.RawMessage
		Candidates           []struct{ DeviceID, ModelCandidate string }
	}
	if (len(raw) == 0 && c.Name != bridgeproto.CmdSleepScanStart && c.Name != bridgeproto.CmdSleepScanStop) || (len(raw) != 0 && json.Unmarshal(raw, &s) != nil) || s.Sleep.Version != bridgeproto.SleepVersion {
		if len(raw) == 0 && (c.Name == bridgeproto.CmdSleepScanStart || c.Name == bridgeproto.CmdSleepScanStop) {
			return true
		}
		return false
	}
	switch c.Name {
	case bridgeproto.CmdSleepScanStart, bridgeproto.CmdSleepScanStop:
		return true
	case bridgeproto.CmdSleepConnect:
		for _, candidate := range s.Candidates {
			if c.DeviceID != nil && *c.DeviceID != "" && *c.DeviceID == candidate.DeviceID && candidate.ModelCandidate == bridgeproto.SleepModel {
				return s.State == "disconnected"
			}
		}
		return false
	}
	return s.State == "connected" && s.DeviceID != "" && c.DeviceID != nil && *c.DeviceID == s.DeviceID &&
		s.ConnectionGeneration > 0 && c.ConnectionGeneration != nil && *c.ConnectionGeneration == s.ConnectionGeneration &&
		(len(s.Device) == 0 || string(s.Device) == "null") &&
		(c.Name == bridgeproto.CmdSleepProbe || c.Name == bridgeproto.CmdSleepDisconnect || s.Mat != nil && s.Mat.Model == bridgeproto.SleepModel)
}

// Scale administrators can manage raw scale artifacts. Never expose that path for a mat.
func matArtifact(raw json.RawMessage) bool {
	var s struct {
		Mat       *struct{}
		Artifacts []struct{ Model string }
	}
	_ = json.Unmarshal(raw, &s)
	for _, a := range s.Artifacts {
		if a.Model == bridgeproto.SleepModel {
			return true
		}
	}
	return s.Mat != nil
}

var sleepFailure = json.RawMessage(`{"code":"sleep_failed","message":"Sleep mat operation failed"}`)

// The protocol allow-list removes secret fields, but free-form bridge errors can
// echo parameters. Cover cached operations and operation.get as well as live events.
func safeSleepFields(raw json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	var name string
	_ = json.Unmarshal(m["name"], &name)
	if bridgeproto.IsSleepCommand(name) && len(m["error"]) != 0 {
		m["error"] = sleepFailure
	}
	for _, key := range []string{"activeOperation", "progress", "result"} {
		if sub := m[key]; len(sub) != 0 {
			m[key] = safeSleepFields(sub)
		}
	}
	if name == bridgeproto.CmdDescribe {
		m["result"] = safeSleepFields(m["result"])
	}
	// The scale identity allow-list includes a secret. It never belongs to a mat.
	if len(m["mat"]) != 0 && string(m["mat"]) != "null" {
		delete(m, "device")
	}
	return marshal(m)
}
