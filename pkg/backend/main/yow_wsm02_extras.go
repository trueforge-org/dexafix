package mainbackend

import (
	"context"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"

	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/sleepnight"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// matClipBody stores the audio of a Sleep mat snoring clip in the body service, encrypted under
// the body key as a playback WAV. The clip metadata stays in wsm02_clips in the main store.
type matClipBody struct{ b *Backend }

func (m matClipBody) PutClip(ctx context.Context, clipID string, deviceID, target int64, upload extrasbackend.ClipUpload) error {
	ms := upload.Duration().Milliseconds()
	if ms < 1 {
		ms = 1
	}
	_, err := m.b.body.c.PutSleepClip(ctx, bodyapi.DeviceRef(deviceID), target, bodyapi.SleepClipPutRequest{
		ClipID: clipID, Start: upload.Start.UTC(), DurationMs: ms,
		SampleRate: int(upload.Clip.SampleRate), Shift: int(upload.Clip.Shift), Aborted: upload.Clip.Aborted,
		Audio: upload.PlaybackWAV(),
	})
	return err
}

func (m matClipBody) DeleteClip(ctx context.Context, deviceID int64, clipID string) error {
	return m.b.body.c.DeleteSleepClipRef(ctx, bodyapi.DeviceRef(deviceID), clipID)
}

// initWSM02Extras connects the persistent extras repository and the body service's encrypted clip
// storage to the Sleep mat service when the registry is the SQL store that implements
// matstore.Extras. A registry without extras (as in a test fake) leaves the extras paths off.
func (s *Backend) initWSM02Extras() {
	if s.yow == nil || s.yow.mats == nil {
		return
	}
	store, ok := s.yow.mats.Service.Registry.(matstore.Extras)
	if !ok {
		return
	}
	s.yow.mats.Service.ConfigureExtras(store, matClipBody{s})
}

const auditSleepMaintenance = "sleep.maintenance"

func init() { auditLabels[auditSleepMaintenance] = "Sleep mat maintenance queued" }

func (s *Backend) sleepMaintenanceView(ctx context.Context, d models.SharedDevice, mat matstore.Device) (*apiclient.SleepMaintenance, error) {
	status, err := s.yow.mats.ExtrasStatus(ctx, d.ID)
	if errors.Is(err, extrasbackend.ErrExtrasMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		return nil, err
	}
	ready := d.Enabled && d.HouseholdID > 0 && mat.State == matstore.StateActive && mat.LastSecure && cfg.Enabled
	return &apiclient.SleepMaintenance{
		Wifi: status.Wifi, WifiCode: status.WifiCode, Bluetooth: status.Bluetooth, BluetoothCode: status.BluetoothCode,
		CanWifi:    ready && matextras.AtLeast(mat.Firmware, matextras.BuildWifiChange) && status.Wifi != "pending" && status.Wifi != "queued",
		CanRekey:   ready && matextras.AtLeast(mat.Firmware, matextras.BuildKeyChange) && status.Bluetooth != "pending",
		CanCommand: ready && matextras.AtLeast(mat.Firmware, matextras.BuildReboot),
	}, nil
}

func (s *Backend) internalHouseholdSleepMaintenance(w http.ResponseWriter, r *http.Request, u models.User) {
	d, ok := s.ownedSleepDevice(w, r, u)
	if ok && s.recentCode(w, r, u) {
		s.sleepMaintenance(w, r, d)
	}
}

func (s *Backend) internalAdminSleepMaintenance(w http.ResponseWriter, r *http.Request, _ models.User) {
	if d, ok := s.adminSleepDevice(w, r); ok {
		s.sleepMaintenance(w, r, d)
	}
}

func (s *Backend) sleepMaintenance(w http.ResponseWriter, r *http.Request, d models.SharedDevice) {
	var in apiclient.SleepMaintenanceForm
	if !internalDecode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if s.yow == nil || s.yow.mats == nil {
		internalFail(w, http.StatusNotFound, apiclient.CodeNotFound, "not found")
		return
	}
	m := s.yow.mats
	mat, err := m.DeviceByID(ctx, d.ID)
	if err != nil {
		internalError(w, s.yowSleepErr(err))
		return
	}
	cfg, err := s.wsm02Config(ctx)
	if err != nil {
		internalError(w, err)
		return
	}
	if !cfg.Enabled || !d.Enabled || d.HouseholdID == 0 || mat.State != matstore.StateActive || !mat.LastSecure {
		deviceRefused(w, "The Sleep mat must be active, enabled and checking in over TLS.")
		return
	}
	var msg string
	switch in.Action {
	case "wifi":
		if !utf8.ValidString(in.SSID) || strings.ContainsAny(in.SSID+in.Password, "\x00\r\n") {
			deviceRefused(w, "The network name or password contains unsupported characters.")
			return
		}
		err = m.QueueWifiChange(ctx, mat, in.SSID, in.Password)
		msg = "Wi-Fi change queued. Keep the bed empty until the mat reports the result."
	case "rekey":
		err = m.QueueBluetoothRotation(ctx, mat)
		msg = "Bluetooth key rotation queued. Wait for confirmation before trying Bluetooth again."
	case "ble", "reboot":
		kind := matlive.Command(in.Action)
		if !extrasbackend.CommandSupported(mat.Firmware, kind) {
			err = extrasbackend.ErrUnsupportedBuild
		} else {
			err = m.QueueBedCommand(ctx, d.ID, kind)
		}
		msg = "Command queued for the mat's next secure check-in. Keep the bed empty."
	default:
		deviceRefused(w, "Unknown Sleep mat action.")
		return
	}
	switch {
	case err == nil:
		s.audit(r, 0, auditSleepMaintenance, sleepDeviceDetail(d.ID)+" action="+in.Action)
		deviceDone(w, msg)
	case errors.Is(err, extrasbackend.ErrUnsupportedBuild):
		deviceRefused(w, "This firmware build does not support the requested action.")
	case errors.Is(err, extrasbackend.ErrBedNotEmpty):
		deviceRefused(w, "A recent empty bed observation is required. Leave the bed empty and wait for the next sync.")
	case errors.Is(err, extrasbackend.ErrPending), errors.Is(err, extrasbackend.ErrCommandWaiting):
		deviceRefused(w, "Another Sleep mat change or command is already waiting.")
	case errors.Is(err, extrasbackend.ErrExtrasMissing):
		deviceRefused(w, "Sleep mat extras storage is unavailable.")
	case errors.Is(err, matextras.ErrSSID):
		deviceRefused(w, "Enter a network name of 1 to 32 bytes.")
	case errors.Is(err, matextras.ErrPassword):
		deviceRefused(w, "Enter a password of 8 to 64 bytes, or leave it empty for an open network.")
	default:
		internalError(w, err)
	}
}

// sleepDashboardPush exposes a recent authenticated push only to the current consenting sleeper.
// A synced stage at the same or newer minute supersedes it.
func (s *Backend) sleepDashboardPush(ctx context.Context, sources []sleepSource, userID int64, now, newest time.Time) (out sleepnight.BedState, outAt time.Time, err error) {
	for _, src := range sources {
		d := src.device
		if !d.Enabled || d.HouseholdID == 0 {
			continue
		}
		st, ok, err := s.yow.mats.ResolvedSleepState(ctx, d.ID)
		if err != nil {
			return out, outAt, err
		}
		if !ok || st.LastEventAt.IsZero() || !st.LastEventAt.Equal(st.ObservedAt) ||
			st.ObservedAt.Before(newest) || st.ObservedAt.After(now.Add(5*time.Minute)) {
			continue
		}
		limit := 45 * time.Minute
		if st.State == sleepnight.StateAway {
			limit = 20 * time.Minute
		}
		if now.Sub(st.ObservedAt) > limit {
			continue
		}
		for _, row := range src.own {
			if !row.ValidUntil.IsZero() || row.ValidFrom.After(now) || row.ValidFrom.After(st.Since) ||
				st.LastEventWire != 0 && st.LastEventWire != int64(row.WireID) {
				continue
			}
			members, err := s.activeHouseholdMembers(ctx, d.HouseholdID)
			if err != nil {
				return out, outAt, err
			}
			if _, ok := members[userID]; ok {
				out = sleepnight.BedState{State: st.State, Since: st.Since}
				outAt = st.ObservedAt
			}
			break
		}
	}
	return out, outAt, nil
}
