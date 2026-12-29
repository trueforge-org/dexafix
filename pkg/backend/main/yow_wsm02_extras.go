package mainbackend

import (
	"context"

	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/withings/wsm02/extrasbackend"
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
