package scaleproto

import "encoding/binary"

// The wire facts of the WBS08 ECG signal upload (design 22): a fixed shape, confirmed by firmware
// analysis, not a format the server may interpret more broadly. A request that does not match them
// cannot be parsed safely and is refused rather than guessed at.
const (
	// SignalTypeECG is the only "signaltype" the server accepts.
	SignalTypeECG = 8
	signalFormat  = 0  // "metaformat"
	signalSize    = 2  // "metasize": bytes per sample
	signalBits    = 16 // "metaresolution"
	// SignalChannels is the number of interleaved channels one WBS08 ECG recording carries
	// ("metachannel"). Which channel is which lead, and the gain to millivolts, are not confirmed:
	// the samples are kept as the raw signed 16-bit integers the device sent.
	SignalChannels = 4
	signalFrame    = SignalChannels * signalSize // bytes per interleaved sample frame
	// MaxSignalBytes bounds one recording's body.
	MaxSignalBytes = 120000
)

// SignalResult is one ECG recording sent by /v2/signal action=store.
type SignalResult struct {
	// GrpID is the "grpid" of the /measure action=store accept this recording belongs to.
	GrpID int64
	// SamplingHz is "metafreq".
	SamplingHz float64
	// Channels holds SignalChannels slices of the same length, one per interleaved channel, as raw
	// signed 16-bit samples cast to float64 and never converted to a physical unit.
	Channels [][]float64
}

// ParseSignal validates the query of /v2/signal action=store (f: parsed the normal way, like every
// other endpoint) and the raw body, which is never run through the form's pair decoder: it is a
// binary recording, not "key=value" pairs. body must be whole 8-byte frames (signalFrame), at most
// MaxSignalBytes, and consistent with "metatotalsize" when the scale sends it.
func ParseSignal(f Form, body []byte) (SignalResult, error) {
	var r SignalResult
	want := func(key string, v int64) error {
		n, err := formInteger(f, key, "")
		if err != nil || n != v {
			return refuse("invalid signal metadata")
		}
		return nil
	}
	for _, c := range []struct {
		key string
		v   int64
	}{
		{"signaltype", SignalTypeECG}, {"metaformat", signalFormat},
		{"metasize", signalSize}, {"metaresolution", signalBits}, {"metachannel", SignalChannels},
	} {
		if err := want(c.key, c.v); err != nil {
			return r, err
		}
	}
	freq, err := formInteger(f, "metafreq", "")
	if err != nil || freq <= 0 || freq > 10000 {
		return r, refuse("invalid signal metadata")
	}
	r.SamplingHz = float64(freq)
	grpid, err := formInteger(f, "grpid", "")
	if err != nil || grpid < 1 {
		return r, refuse("invalid group id")
	}
	r.GrpID = grpid
	if total, found := f.Lookup("metatotalsize"); found {
		n, ok := integer(total)
		if !ok || n != int64(len(body)) {
			return r, refuse("invalid signal size")
		}
	}
	if len(body) == 0 || len(body) > MaxSignalBytes || len(body)%signalFrame != 0 {
		return r, refuse("invalid signal size")
	}
	frames := len(body) / signalFrame
	r.Channels = make([][]float64, SignalChannels)
	for c := range r.Channels {
		r.Channels[c] = make([]float64, frames)
	}
	for i := 0; i < frames; i++ {
		base := i * signalFrame
		for c := 0; c < SignalChannels; c++ {
			v := int16(binary.LittleEndian.Uint16(body[base+c*signalSize:]))
			r.Channels[c][i] = float64(v)
		}
	}
	return r, nil
}
