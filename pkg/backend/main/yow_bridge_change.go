package mainbackend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/store"
	matbackend "github.com/trueforge-org/dexafix/pkg/withings/wsm02/backend"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
	bridgebackend "github.com/trueforge-org/dexafix/pkg/yow/bridge/backend"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// The device ID is selected by the signed-in owner or administrator for their own pairing.
// A challenged MAC must match that device; a MAC alone never authorizes reading a key.
func (s *Backend) yowChangeDevice(ctx context.Context, a bridgebackend.Actor) (apiclient.YOWBridgeDevice, error) {
	var target apiclient.YOWBridgeDevice
	allowed, err := s.yowBridgeAllowed(ctx, a.UserID, a.Household)
	if err != nil {
		return target, err
	}
	if !allowed {
		return target, store.ErrNotFound
	}
	dev, err := s.store.GetSharedDevice(ctx, a.ChangeID)
	if err != nil {
		return target, err
	}
	if dev.HouseholdID != a.Household {
		return target, store.ErrNotFound
	}
	target.Label = dev.Label
	switch dev.Kind {
	case yowDeviceKind:
		scale, err := s.yow.stores.ScaleByDevice(ctx, dev.ID)
		if err != nil {
			return target, yowNotFound(err)
		}
		p, ok := yowprofile.Lookup(scale.Model)
		if !ok {
			return target, store.ErrNotFound
		}
		target.Model, target.MAC, target.Transport = p.YOWKey, scale.MAC, string(p.Transport)
	case matbackend.DeviceKind:
		if s.yow.mats == nil || s.yowSleepHost(ctx) == "" {
			return target, store.ErrNotFound
		}
		mat, err := s.yow.mats.DeviceByID(ctx, dev.ID)
		if errors.Is(err, matstore.ErrNotFound) || (err == nil && mat.State != matstore.StateActive) {
			return target, store.ErrNotFound
		}
		if err != nil {
			return target, err
		}
		target.Model, target.MAC, target.Transport = bridgeproto.SleepModel, mat.MAC, "ble"
	default:
		return target, store.ErrNotFound
	}
	return target, nil
}

func (s *Backend) yowChangeTarget(ctx context.Context, a bridgebackend.Actor, c bridgeproto.Command) (bridgebackend.ChangeTarget, error) {
	t, err := s.yowChangeDevice(ctx, a)
	if errors.Is(err, store.ErrNotFound) {
		return bridgebackend.ChangeTarget{}, bridgebackend.ErrSleepDenied
	}
	if err != nil {
		return bridgebackend.ChangeTarget{}, err
	}
	if c.Name == bridgeproto.CmdSetServer || c.Name == bridgeproto.CmdSleepSetServer {
		u, err := s.store.GetUser(ctx, a.UserID)
		if err != nil {
			return bridgebackend.ChangeTarget{}, err
		}
		var p struct{ Host, Transport string }
		_ = json.Unmarshal(c.Parameters, &p) // validated
		if c.Name == bridgeproto.CmdSleepSetServer {
			if p.Transport != "https" || !u.IsAdmin() && !strings.EqualFold(p.Host, s.yowSleepHost(ctx)) {
				return bridgebackend.ChangeTarget{}, bridgebackend.ErrSleepDenied
			}
		} else if !u.IsAdmin() {
			y := s.cfg().yow
			if !yowOriginServer(y.origin, p.Host, p.Transport) &&
				!yowDeviceServer(map[string]string{t.Model: y.deviceHosts[t.Model]}, y.origin, p.Host, p.Transport) {
				return bridgebackend.ChangeTarget{}, bridgebackend.Refusal(bridgeServerHostMsg)
			}
		}
	}
	return bridgebackend.ChangeTarget{Model: t.Model, MAC: t.MAC}, nil
}

func (s *Backend) yowChangeKey(ctx context.Context, a bridgebackend.Actor, challengeMAC string) (string, error) {
	target, err := s.yowChangeDevice(ctx, a)
	if err != nil {
		return "", err
	}
	if target.Model != bridgeproto.SleepModel || target.MAC != challengeMAC {
		return "", store.ErrNotFound
	}
	// Use the last confirmed BLE key, including a confirmed rotation. Never create a key here.
	mat, err := s.yow.mats.DeviceByID(ctx, a.ChangeID)
	if err != nil {
		return "", err
	}
	if mat.MAC != target.MAC || mat.State != matstore.StateActive {
		return "", store.ErrNotFound
	}
	return s.yow.mats.BluetoothAccountKey(ctx, mat)
}
