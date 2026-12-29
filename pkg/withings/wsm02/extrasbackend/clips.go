package extrasbackend

import (
	"time"

	matextras "github.com/trueforge-org/dexafix/pkg/withings/wsm02/extras"
)

// ClipUpload is one validated snoring clip ready for encrypted storage and playback. Its contents
// are bedroom audio: never log its samples or WAV bytes.
type ClipUpload struct {
	Clip       matextras.Clip
	Start      time.Time
	ReceivedAt time.Time
	ExpiresAt  time.Time
}

// ValidateClip checks a type 9 YSNC upload: size, magic, version, codec, bounds and block count
// (matextras.ParseClip), and that its start time is plausible against now. The decoded clip is
// bounded by extras (at most 64 blocks of 4096 samples) and expires after ClipRetention.
func ValidateClip(body []byte, now time.Time) (ClipUpload, error) {
	clip, err := matextras.ParseClip(body)
	if err != nil {
		return ClipUpload{}, err
	}
	if !clip.PlausibleStart(now) {
		return ClipUpload{}, ErrClipStart
	}
	now = now.UTC()
	return ClipUpload{
		Clip:       clip,
		Start:      time.Unix(int64(clip.StartEpoch), 0).UTC(),
		ReceivedAt: now,
		ExpiresAt:  now.Add(matextras.ClipRetention),
	}, nil
}

// Duration is the length of the decoded audio.
func (c ClipUpload) Duration() time.Duration { return c.Clip.Duration() }

// WAV is the clip as 16-bit mono PCM at the rate the mat recorded.
func (c ClipUpload) WAV() []byte { return c.Clip.WAV() }

// PlaybackWAV is WAV at a rate a browser can play (below 8000 Hz is raised to about 8152 Hz).
func (c ClipUpload) PlaybackWAV() []byte { return c.Clip.PlaybackWAV() }
