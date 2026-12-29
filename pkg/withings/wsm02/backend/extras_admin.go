package matbackend

import (
	"context"
	"crypto/rand"
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// QueueWifiChange queues credentials only for builds with durable rollback and a recently empty bed.
func (s *Service) QueueWifiChange(ctx context.Context, mat matstore.Device, ssid, password string) error {
	if !matextras.AtLeast(mat.Firmware, matextras.BuildWifiChange) {
		return extrasbackend.ErrUnsupportedBuild
	}
	return s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, store matstore.Extras, ex *extrasbackend.Service) error {
		if _, _, err := ex.SettleKeyRotation(ctx, mat.DeviceID); err != nil {
			return err
		}
		key, _, err := store.KeyState(ctx, mat.DeviceID)
		if err != nil {
			return err
		}
		if key.Pending != nil {
			return extrasbackend.ErrPending
		}
		admin, err := matlive.AdminKey(mat.MAC, mat.Secret)
		if err != nil {
			return err
		}
		_, err = ex.StartWifiOffer(ctx, mat.DeviceID, extrasbackend.WifiOfferRequest{
			Build: mat.Firmware, Network: extrasbackend.Network{SSID: ssid, Password: matextras.Password(password)}, AdminKey: admin,
			BedEmpty: s.extrasBedEmpty(ctx, store, mat.DeviceID),
		})
		return err
	})
}

// QueueBluetoothRotation generates a key in the backend. The old account key stays current until
// a signed report confirms the new one.
func (s *Service) QueueBluetoothRotation(ctx context.Context, mat matstore.Device) error {
	var key matextras.BluetoothKey
	rand.Read(key[:])
	return s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, store matstore.Extras, ex *extrasbackend.Service) error {
		if _, _, err := ex.SettleWifiOffer(ctx, mat.DeviceID); err != nil {
			return err
		}
		wifi, _, err := store.WifiState(ctx, mat.DeviceID)
		if err != nil {
			return err
		}
		if wifi.Pending != nil {
			return extrasbackend.ErrPending
		}
		_, err = ex.StartKeyRotation(ctx, mat.DeviceID, mat.Firmware, key)
		return err
	})
}

// QueueBedCommand queues a disruptive action only when the bed is known to be empty.
func (s *Service) QueueBedCommand(ctx context.Context, id int64, kind matlive.Command) error {
	return s.withExtras(ctx, id, func(ctx context.Context, store matstore.Extras, ex *extrasbackend.Service) error {
		if !s.extrasBedEmpty(ctx, store, id) {
			return extrasbackend.ErrBedNotEmpty
		}
		wifi, _, err := store.WifiState(ctx, id)
		if err != nil {
			return err
		}
		if wifi.Pending != nil && time.Now().Before(wifi.Pending.ExpiresAt) {
			return extrasbackend.ErrPending
		}
		_, err = ex.QueueCommand(ctx, id, kind)
		return err
	})
}

// ExtrasStatus is the non-secret status of the remote changes.
type ExtrasStatus struct {
	Wifi, Bluetooth         string
	WifiCode, BluetoothCode int
}

func (s *Service) ExtrasStatus(ctx context.Context, id int64) (out ExtrasStatus, err error) {
	err = s.withExtras(ctx, id, func(ctx context.Context, store matstore.Extras, ex *extrasbackend.Service) error {
		if _, _, err := ex.SettleWifiOffer(ctx, id); err != nil {
			return err
		}
		if _, _, err := ex.SettleKeyRotation(ctx, id); err != nil {
			return err
		}
		wifi, _, err := store.WifiState(ctx, id)
		if err != nil {
			return err
		}
		key, _, err := store.KeyState(ctx, id)
		if err != nil {
			return err
		}
		if wifi.Pending != nil {
			out.Wifi = "queued"
			if len(wifi.Pending.Stamps.Sent) > 0 {
				out.Wifi = "pending"
			}
		} else if wifi.Last != nil {
			out.Wifi, out.WifiCode = string(wifi.Last.Kind), int(wifi.Last.Status)
		}
		if key.Pending != nil {
			out.Bluetooth = "pending"
		} else if key.Last != nil {
			out.Bluetooth, out.BluetoothCode = string(key.Last.Kind), int(key.Last.Status)
		}
		return nil
	})
	return out, err
}

// BluetoothAccountKey returns the confirmed rotation, or the key installed during setup.
func (s *Service) BluetoothAccountKey(ctx context.Context, mat matstore.Device) (string, error) {
	if s.extras == nil {
		return mat.AccountSecret, nil
	}
	key, _, err := s.extras.store.KeyState(ctx, mat.DeviceID)
	if err != nil {
		return "", err
	}
	if key.Current != (matextras.BluetoothKey{}) {
		return key.Current.Hex(), nil
	}
	return mat.AccountSecret, nil
}

func (s *Service) ResolvedSleepState(ctx context.Context, id int64) (matstore.SleepState, bool, error) {
	if s.extras == nil {
		return matstore.SleepState{}, false, nil
	}
	return s.extras.store.SleepState(ctx, id)
}

// A check-in can contain many requests. Leave time for the firmware to run a trial and report
// before trying again, and keep every sent timestamp within the proof history for the offer TTL.
func maySendOffer(sent []uint32) bool {
	if len(sent) == 0 {
		return true
	}
	last := sent[len(sent)-1]
	for _, ts := range sent {
		if ts > last {
			last = ts
		}
	}
	return time.Since(time.Unix(int64(last), 0)) >= 5*time.Minute
}

func (s *Service) extrasChangePending(ctx context.Context, id int64, now time.Time) bool {
	if s.extras == nil {
		return false
	}
	wifi, _, err := s.extras.store.WifiState(ctx, id)
	if err != nil || wifi.Pending != nil && now.Before(wifi.Pending.ExpiresAt) {
		return true
	}
	key, _, err := s.extras.store.KeyState(ctx, id)
	return err != nil || key.Pending != nil && now.Before(key.Pending.ExpiresAt)
}
