package matextras

import (
	"errors"
	"math"
	"slices"
)

// MaxSentStamps is how many proof times of one pending change are remembered.
const MaxSentStamps = 32

// ErrStamp is returned when no newer proof time can be made.
var ErrStamp = errors.New("matextras: no newer proof time")

// Stamps are the proof times of the offers to one mat. The server stores them with the mat: Last
// for good (the mat only takes a time newer than the last one it took), Sent while the change is
// pending, to tell which reports answer it.
type Stamps struct {
	Last uint32
	Sent []uint32
}

// Next returns the proof time for a new offer at now (Unix seconds) and the stamps to store before
// it is sent. The time is now, or one more than Last when now is not newer. The mat refuses a time
// more than 900 seconds from its clock. s is not changed.
func (s Stamps) Next(now int64) (Stamps, uint32, error) {
	if now <= 0 || now > math.MaxUint32 || s.Last == math.MaxUint32 {
		return s, 0, ErrStamp
	}
	ts := max(uint32(now), s.Last+1)
	sent := append(slices.Clone(s.Sent), ts)
	if len(sent) > MaxSentStamps {
		sent = sent[len(sent)-MaxSentStamps:]
	}
	return Stamps{Last: ts, Sent: sent}, ts, nil
}

// Answers reports whether a report's proof time is one that was offered. A report that is not may
// be an old one, and must not confirm or end a change.
func (s Stamps) Answers(ts uint32) bool { return slices.Contains(s.Sent, ts) }
