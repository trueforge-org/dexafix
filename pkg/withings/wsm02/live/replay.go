package matlive

import "time"

const (
	// ReorderSeqWindow and ReorderMaxAgeMS bound a frame that arrived out of order: both
	// counters slightly behind the newest frame is a late packet, not a restart
	// (UDP_REORDER_SEQ and UDP_REORDER_MS in hub.py).
	ReorderSeqWindow uint32 = 64
	ReorderMaxAgeMS  uint32 = 5000

	// UptimeSlack is how far the mat's uptime may run ahead of the receiver's clock before a
	// frame is refused: network delay and jitter. One percent of the elapsed time is added for
	// clock drift.
	UptimeSlack = 5 * time.Second
)

// Verdict is what the replay check decides for a frame. Only Accept and Restart are to be used.
type Verdict uint8

const (
	// VerdictAccept is a newer frame, or the first one.
	VerdictAccept Verdict = iota
	// VerdictDuplicate is a repeat of a frame already handled: same or older sequence number,
	// with uptime not going backwards.
	VerdictDuplicate
	// VerdictReordered is slightly older in both counters than the newest frame: a late packet
	// from the same boot. The newer frame already carried the state.
	VerdictReordered
	// VerdictRestart is a frame whose counters fell back and whose uptime fits a boot since the
	// last accepted frame. It starts a new stream.
	VerdictRestart
	// VerdictStale is a frame whose uptime does not fit the time that passed: more uptime than
	// elapsed since the last accepted frame, forwards or after a boot. It is what a replayed
	// capture looks like.
	VerdictStale
)

// ReplayTracker keeps the live-stream ordering state of one mat. The zero value is ready to use;
// it is not safe for concurrent use.
//
// The rules follow hub.py _on_udp_datagram, with one addition. The reference takes any large
// fall back of both counters as a restart, and any higher sequence number as new, so an old
// captured frame passes. Here the frame's uptime must also fit the receiver's clock: it may not
// advance by more than the time since the last accepted frame (plus slack), and after a restart
// the uptime itself may not exceed that time (plus slack).
//
// The first frame a tracker sees cannot be checked, because a frame carries no time of day and
// no boot identity. Keep one tracker per mat for as long as possible. A tracker that was started
// with a replayed frame refuses the real stream until it is replaced.
//
// Like the reference, it does not handle the wrap-around of the sequence number at 2^32. The
// uptime may wrap (after 49.7 days).
type ReplayTracker struct {
	seen       bool
	lastSeq    uint32
	lastUptime uint32
	lastAt     time.Time
	dropped    uint64
	reordered  uint64
}

// Observe applies the replay rules to an authenticated frame's sequence number and uptime in
// milliseconds, received at now (use time.Now, which carries a monotonic reading). It returns
// the verdict and, for an accepted frame, the number of sequence numbers missing before it.
// State moves only on Accept and Restart.
func (t *ReplayTracker) Observe(txSeq, uptimeMS uint32, now time.Time) (Verdict, uint32) {
	if !t.seen {
		t.take(txSeq, uptimeMS, now)
		return VerdictAccept, 0
	}
	elapsed := max(now.Sub(t.lastAt), 0)
	limit := (elapsed + elapsed/100 + UptimeSlack).Milliseconds()
	advance := int32(uptimeMS - t.lastUptime) // negative when the uptime went back

	switch {
	case advance >= 0 && txSeq <= t.lastSeq:
		return VerdictDuplicate, 0
	case advance >= 0:
		if int64(advance) > limit {
			return VerdictStale, 0
		}
		gap := txSeq - t.lastSeq - 1
		t.dropped += uint64(gap)
		t.take(txSeq, uptimeMS, now)
		return VerdictAccept, gap
	case txSeq <= t.lastSeq && t.lastSeq-txSeq <= ReorderSeqWindow && t.lastUptime-uptimeMS <= ReorderMaxAgeMS:
		t.reordered++
		return VerdictReordered, 0
	case int64(uptimeMS) <= limit:
		t.take(txSeq, uptimeMS, now)
		return VerdictRestart, 0
	}
	return VerdictStale, 0
}

// ObserveFrame applies Observe to a decoded frame's TxSeq and UptimeMS.
func (t *ReplayTracker) ObserveFrame(frame Frame, now time.Time) (Verdict, uint32) {
	return t.Observe(frame.TxSeq, frame.UptimeMS, now)
}

// Dropped returns the number of missing sequence numbers counted so far.
func (t *ReplayTracker) Dropped() uint64 {
	return t.dropped
}

// Reordered returns the number of late frames counted so far.
func (t *ReplayTracker) Reordered() uint64 {
	return t.reordered
}

func (t *ReplayTracker) take(txSeq, uptimeMS uint32, now time.Time) {
	t.seen = true
	t.lastSeq = txSeq
	t.lastUptime = uptimeMS
	t.lastAt = now
}
