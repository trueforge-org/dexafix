package scaleproto

import (
	"encoding/binary"
	"testing"
)

func signalFrames(n int) []byte {
	b := make([]byte, n*signalFrame)
	for i := 0; i < n; i++ {
		for ch := 0; ch < SignalChannels; ch++ {
			binary.LittleEndian.PutUint16(b[i*signalFrame+ch*signalSize:], uint16(i*SignalChannels+ch+1))
		}
	}
	return b
}

// goodSignalForm is a valid /v2/signal action=store query, with overrides replacing (never
// duplicating) a key: ParseForm keeps only the first value of a repeated key, so appending a
// changed one would be silently ignored.
func goodSignalForm(overrides ...string) Form {
	kv := []string{"action", "store", "sessionid", "s", "userid", "17", "timestamp", "1766000000",
		"signaltype", "8", "metafreq", "500", "metaformat", "0", "metasize", "2", "metaresolution", "16",
		"metachannel", "4", "grpid", "42"}
	for i := 0; i+1 < len(overrides); i += 2 {
		key, val, found := overrides[i], overrides[i+1], false
		for j := 0; j < len(kv); j += 2 {
			if kv[j] == key {
				kv[j+1] = val
				found = true
			}
		}
		if !found {
			kv = append(kv, key, val)
		}
	}
	return formOf(kv...)
}

func TestParseSignalReadsTheFramesAndKeepsThemRaw(t *testing.T) {
	r, err := ParseSignal(goodSignalForm(), signalFrames(3))
	if err != nil {
		t.Fatal(err)
	}
	if r.GrpID != 42 || r.SamplingHz != 500 || len(r.Channels) != SignalChannels {
		t.Fatalf("%+v", r)
	}
	for ch, samples := range r.Channels {
		if len(samples) != 3 {
			t.Fatalf("channel %d: %d samples", ch, len(samples))
		}
		for i, v := range samples {
			if v != float64(i*SignalChannels+ch+1) {
				t.Fatalf("channel %d sample %d: got %v", ch, i, v)
			}
		}
	}
}

func TestParseSignalRejectsWhatItCannotParseSafely(t *testing.T) {
	for name, f := range map[string]Form{
		"no grpid":           goodSignalForm("grpid", ""),
		"zero grpid":         goodSignalForm("grpid", "0"),
		"bad grpid":          goodSignalForm("grpid", "x"),
		"wrong signaltype":   goodSignalForm("signaltype", "1"),
		"wrong metaformat":   goodSignalForm("metaformat", "1"),
		"wrong metasize":     goodSignalForm("metasize", "4"),
		"wrong resolution":   goodSignalForm("metaresolution", "8"),
		"wrong channels":     goodSignalForm("metachannel", "2"),
		"zero metafreq":      goodSignalForm("metafreq", "0"),
		"huge metafreq":      goodSignalForm("metafreq", "100000"),
		"missing metafreq":   goodSignalForm("metafreq", ""),
		"mismatched total":   goodSignalForm("metatotalsize", "999"),
		"bad total":          goodSignalForm("metatotalsize", "x"),
		"missing signaltype": goodSignalForm("signaltype", ""),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSignal(f, signalFrames(3)); err == nil {
				t.Fatal("accepted")
			} else if Reason(err) == "" {
				t.Fatal("error without a reason")
			}
		})
	}
	for name, body := range map[string][]byte{
		"empty":                        nil,
		"too short":                    {1, 2, 3},
		"not a multiple of frame size": signalFrames(3)[:17],
		"over the limit":               make([]byte, MaxSignalBytes+8),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSignal(goodSignalForm(), body); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestParseSignalAcceptsAMatchingMetaTotalSize(t *testing.T) {
	body := signalFrames(2)
	f := goodSignalForm("metatotalsize", "16")
	if _, err := ParseSignal(f, body); err != nil {
		t.Fatal(err)
	}
}
