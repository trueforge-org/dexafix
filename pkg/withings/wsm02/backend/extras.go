package matbackend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	matapi "github.com/trueforge-org/dexafix/pkg/withings/wsm02/api"
	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasstore"
	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
	p "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// ClipBody is the interface of the body-service side of snoring clips. It is separate from the
// main store: the audio is encrypted there under the same clip id, while the metadata lives in
// wsm02_clips. target is the user consenting to the clip's window, or 0 when nobody owns it yet.
// A nil ClipBody acknowledges clips and records their metadata without storing their audio.
type ClipBody interface {
	// PutClip stores the clip's audio under clipID for deviceID, for target when it is not 0.
	PutClip(ctx context.Context, clipID string, deviceID, target int64, upload extrasbackend.ClipUpload) error
	// DeleteClip removes the audio of clipID of deviceID, when storing it failed afterwards.
	DeleteClip(ctx context.Context, deviceID int64, clipID string) error
}

type extrasIntegration struct {
	mu      sync.Mutex
	service *extrasbackend.Service
	store   matstore.Extras
	clips   ClipBody
}

// ConfigureExtras connects the persistent extras repository and the optional body clip storage.
// With store nil the extras paths do nothing and the mat still syncs normally.
func (s *Service) ConfigureExtras(store matstore.Extras, clips ClipBody) {
	if store == nil {
		s.extras = nil
		return
	}
	s.extras = &extrasIntegration{
		service: extrasbackend.New(extrasbackend.Options{Repo: extrasstore.NewRepo(store)}),
		store:   store,
		clips:   clips,
	}
}

// withExtras keeps decisions and the resulting writes in a single per-mat transaction.
func (s *Service) withExtras(ctx context.Context, id int64, f func(context.Context, matstore.Extras, *extrasbackend.Service) error) error {
	if s.extras == nil {
		return extrasbackend.ErrExtrasMissing
	}
	if db, ok := s.extras.store.(interface {
		WithDeviceExtras(context.Context, int64, func(context.Context, matstore.Extras) error) error
	}); ok {
		return db.WithDeviceExtras(ctx, id, func(ctx context.Context, store matstore.Extras) error {
			return f(ctx, store, extrasbackend.New(extrasbackend.Options{Repo: extrasstore.NewRepo(store)}))
		})
	}
	s.extras.mu.Lock()
	defer s.extras.mu.Unlock()
	return f(ctx, s.extras.store, s.extras.service)
}

// PurgeExtras applies bounded cleanup to the extras tables; with no extras configured it does
// nothing.
func (s *Service) PurgeExtras(ctx context.Context, now time.Time, batch int) (int64, error) {
	if s.extras == nil {
		return 0, nil
	}
	return s.extras.store.PurgeExtras(ctx, now, batch)
}

// QueueExtrasCommand queues one X-Yow-Cmd in the extras command repository. The calibration
// workflow uses CommandLive so the mat streams its live data on the next authenticated TLS reply.
func (s *Service) QueueExtrasCommand(ctx context.Context, deviceID int64, kind matlive.Command) error {
	if s.extras == nil {
		return extrasbackend.ErrExtrasMissing
	}
	return s.withExtras(ctx, deviceID, func(ctx context.Context, _ matstore.Extras, ex *extrasbackend.Service) error {
		_, err := ex.QueueCommand(ctx, deviceID, kind)
		return err
	})
}

// ExtrasCalibration reads the confirmed calibration limits stored for a mat.
func (s *Service) ExtrasCalibration(ctx context.Context, deviceID int64) (extrasbackend.Calibration, bool, error) {
	if s.extras == nil {
		return extrasbackend.Calibration{}, false, extrasbackend.ErrExtrasMissing
	}
	return s.extras.service.Calibration(ctx, deviceID)
}

// SaveExtrasCalibration clamps the calibration for the build and stores it as the mat's limits.
func (s *Service) SaveExtrasCalibration(ctx context.Context, deviceID int64, build int, c extrasbackend.Calibration) (extrasbackend.Calibration, error) {
	if s.extras == nil {
		return extrasbackend.Calibration{}, extrasbackend.ErrExtrasMissing
	}
	return s.extras.service.SaveCalibration(ctx, deviceID, build, c)
}

// handleExtrasEvent applies a sleep-state push (75/76/77) when the extras are configured. Storage
// failures are returned so the caller answers 503 and the mat tries again. Unknown event types are
// ignored by the extras service.
func (s *Service) handleExtrasEvent(ctx context.Context, mat matstore.Device, event p.Event) error {
	if s.extras == nil {
		return nil
	}
	return s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, _ matstore.Extras, ex *extrasbackend.Service) error {
		_, err := ex.HandleSleepEvent(ctx, mat.DeviceID, event)
		return err
	})
}

// handleExtrasUpload routes binary /maint type 9 uploads: signed key and Wi-Fi reports are checked
// against the pending offer, and a clip is validated and its metadata recorded. Bad or unknown
// uploads are dropped (the mat is always answered status 0); storage failures are returned so the
// mat retries.
func (s *Service) handleExtrasUpload(ctx context.Context, mat matstore.Device, r matapi.Request, now time.Time) error {
	if s.extras == nil || r.Source != 1 || r.Type != 9 || len(r.Binary) == 0 {
		return nil
	}
	switch matextras.ClassifyUpload(r.Binary) {
	case matextras.UploadKeyReport:
		return s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, _ matstore.Extras, ex *extrasbackend.Service) error {
			_, err := ex.HandleKeyReport(ctx, mat.DeviceID, mat.Firmware, mat.MAC, mat.Secret, r.Binary, r.TLS)
			return err
		})
	case matextras.UploadWifiReport:
		admin, err := matlive.AdminKey(mat.MAC, mat.Secret)
		if err != nil {
			return nil // the mat's key is not known yet: no signed report can prove anything
		}
		return s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, _ matstore.Extras, ex *extrasbackend.Service) error {
			_, err := ex.HandleWifiReport(ctx, mat.DeviceID, admin, r.Binary, r.TLS)
			return err
		})
	case matextras.UploadClip:
		return s.storeClip(ctx, mat, r.Binary, now)
	default:
		return nil
	}
}

// ClipsAllowed reports whether snoring clips are opted in for the mat: its microphone setting is
// explicitly unmuted ("mm": false). A missing or unreadable setting is not consent to record
// bedroom audio.
func ClipsAllowed(settings string) bool {
	var ind p.Ind
	if json.Unmarshal([]byte(settings), &ind) != nil {
		return false
	}
	return ind.MuteMic != nil && !*ind.MuteMic
}

// clipTarget picks the single sleeper whose consent covers the clip, or 0 (unassigned) when no
// sleeper or more than one covers it. It never guesses between people.
func clipTarget(sleepers consent, start, end time.Time) int64 {
	var target int64
	for _, sl := range sleepers {
		if !covers(sl, start, end) {
			continue
		}
		if target != 0 && target != sl.UserID {
			return 0
		}
		target = sl.UserID
	}
	return target
}

func (s *Service) storeClip(ctx context.Context, mat matstore.Device, body []byte, now time.Time) error {
	if !ClipsAllowed(mat.Settings) {
		return nil // not opted in: acknowledge and drop, never store bedroom audio
	}
	upload, err := extrasbackend.ValidateClip(body, now)
	if err != nil {
		return nil // malformed or implausible clip: acknowledge and drop
	}
	sleepers, err := s.consent(ctx, mat.DeviceID)
	if err != nil {
		return err
	}
	target := clipTarget(sleepers, upload.Start, upload.Start.Add(upload.Duration()))
	// One id per mat and start time, so that a resend is the same clip in both stores.
	id := fmt.Sprintf("c%d-%d", mat.DeviceID, upload.Start.Unix())
	meta := matstore.Clip{
		ID: id, DeviceID: mat.DeviceID, Start: upload.Start, ReceivedAt: upload.ReceivedAt, ExpiresAt: upload.ExpiresAt,
		Duration: upload.Duration(), SampleRate: upload.Clip.SampleRate, Samples: len(upload.Clip.Samples),
		Shift: upload.Clip.Shift, Aborted: upload.Clip.Aborted,
	}
	err = s.extras.store.AddClip(ctx, meta)
	resent := errors.Is(err, matstore.ErrDuplicate)
	switch {
	case errors.Is(err, matstore.ErrTooManyClips):
		return nil // bounded per mat: drop the clip and acknowledge it
	case err != nil && !resent:
		return err
	}
	if s.extras.clips == nil {
		return nil
	}
	if err := s.extras.clips.PutClip(ctx, id, mat.DeviceID, target, upload); err != nil {
		if !resent { // an earlier upload of this clip stays
			_ = s.extras.store.DeleteClip(ctx, mat.DeviceID, id)
			_ = s.extras.clips.DeleteClip(ctx, mat.DeviceID, id)
		}
		return err
	}
	return nil
}

// queueClipCommand queues the snoring-clip recorder setting for the mat's next TLS reply. Clips
// are on only for a build that supports them, on a mat that is opted in and has an active sleeper
// consenting now. The mat keeps the setting, so repeating it is harmless.
func (s *Service) queueClipCommand(ctx context.Context, mat matstore.Device, fw int, sleepers consent, now time.Time) {
	if s.extras == nil {
		return
	}
	cmd, other := matlive.CommandClipsOff, matlive.CommandClipsOn
	if ClipsAllowed(mat.Settings) {
		for _, sl := range sleepers {
			if !now.Before(sl.ValidFrom) && (sl.ValidUntil.IsZero() || now.Before(sl.ValidUntil)) {
				cmd, other = matlive.CommandClipsOn, matlive.CommandClipsOff
				break
			}
		}
	}
	if !extrasbackend.CommandSupported(fw, cmd) {
		return
	}
	_ = s.extras.store.DeleteCommand(ctx, mat.DeviceID, other)
	_, _ = s.extras.service.QueueCommand(ctx, mat.DeviceID, cmd)
}

// extrasHeaders builds the TLS-only X-Yow-* headers for a permitted reply: the queued command,
// a pending Wi-Fi or Bluetooth key offer, and the live key/target when a live command is sent.
// Header failures are ignored so a store hiccup cannot lose an upload that was already stored.
func (s *Service) extrasHeaders(ctx context.Context, mat matstore.Device, tls bool) []p.Header {
	if s.extras == nil || !tls || mat.MAC == "" || mat.Secret == "" {
		return nil
	}
	hs := map[string]string{}
	target := ""
	if s.LiveTarget != nil {
		target = s.LiveTarget(ctx)
	}
	err := s.withExtras(ctx, mat.DeviceID, func(ctx context.Context, store matstore.Extras, ex *extrasbackend.Service) error {
		if matextras.AtLeast(mat.Firmware, matextras.BuildWifiChange) {
			if _, _, err := ex.SettleWifiOffer(ctx, mat.DeviceID); err != nil {
				return err
			}
		}
		if matextras.AtLeast(mat.Firmware, matextras.BuildKeyChange) {
			if _, _, err := ex.SettleKeyRotation(ctx, mat.DeviceID); err != nil {
				return err
			}
		}
		wifi, _, err := store.WifiState(ctx, mat.DeviceID)
		if err != nil {
			return err
		}
		key, _, err := store.KeyState(ctx, mat.DeviceID)
		if err != nil {
			return err
		}
		changing := wifi.Pending != nil || key.Pending != nil
		cmd, queued, err := ex.NextCommand(ctx, mat.DeviceID, mat.Firmware, !changing)
		if err != nil {
			return err
		}
		if queued {
			hs[matlive.HeaderCommand] = string(cmd)
			if cmd == matlive.CommandLive && target != "" {
				if liveKey, err := matlive.LiveKey(mat.MAC, mat.Secret); err == nil {
					hs[matlive.HeaderLiveKey] = liveKey.Hex()
					hs[matlive.HeaderLiveTarget] = target
				}
			}
		}
		if queued {
			return nil
		}
		if matextras.AtLeast(mat.Firmware, matextras.BuildWifiChange) && wifi.Pending != nil &&
			maySendOffer(wifi.Pending.Stamps.Sent) && s.extrasBedEmpty(ctx, store, mat.DeviceID) {
			admin, err := matlive.AdminKey(mat.MAC, mat.Secret)
			if err != nil {
				return nil
			}
			offer, ok, err := ex.WifiHeader(ctx, mat.DeviceID, admin, true)
			if err == nil && ok {
				hs[matextras.HeaderWifi] = offer
			}
		}
		if matextras.AtLeast(mat.Firmware, matextras.BuildKeyChange) && key.Pending != nil && maySendOffer(key.Pending.Stamps.Sent) {
			proof, err := matextras.ProofKey(mat.Firmware, mat.MAC, mat.Secret)
			if err != nil {
				return nil
			}
			offer, ok, err := ex.KeyHeader(ctx, mat.DeviceID, proof, true)
			if err == nil && ok {
				hs[matextras.HeaderBluetoothKey] = offer
				if mat.Firmware == matextras.BuildKeyChange {
					hs[matlive.HeaderLiveKey] = proof.Hex()
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil
	}
	if len(hs) == 0 {
		return nil
	}
	names := make([]string, 0, len(hs))
	for name := range hs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]p.Header, len(names))
	for i, name := range names {
		out[i] = p.Header{Name: name, Value: hs[name]}
	}
	return out
}
