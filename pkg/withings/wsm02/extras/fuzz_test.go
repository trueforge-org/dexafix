package matextras

import (
	"bytes"
	"testing"
)

func FuzzParseClip(f *testing.F) {
	f.Add(clip(4076, 2, block(0, 0, 0)))
	f.Add(clip(1019, 16, block(-100, 88, 0xff, 1, 2, 3, 4, 5, 6, 7)))
	f.Fuzz(func(t *testing.T, body []byte) {
		c, err := ParseClip(body)
		if err != nil {
			return
		}
		if len(c.Samples) == 0 || len(c.Samples) > maxBlocks*maxBlockSamples || len(c.WAV()) != wavHeader+2*len(c.Samples) {
			t.Fatal(len(c.Samples))
		}
		if len(c.Samples) < 4096 && !bytes.HasPrefix(c.PlaybackWAV(), []byte("RIFF")) {
			t.Fatal("no playback")
		}
	})
}

func FuzzParseReports(f *testing.F) {
	admin, live := keys(f)
	f.Add(unhex(f, "59524b530101000000f15365434ecb284030070e"))
	f.Add(unhex(f, "595746530106020502f1536558f75b39c9e27364"))
	f.Fuzz(func(t *testing.T, body []byte) {
		ClassifyUpload(body)
		_, errKey := ParseKeyReport(body, admin, live)
		_, errWifi := ParseWifiReport(body, admin)
		if errKey == nil && errWifi == nil {
			t.Fatal("one body is both reports")
		}
	})
}

func FuzzParseRange(f *testing.F) {
	for _, s := range []string{"", "bytes=0-", "bytes=1-2,4-5", "bytes=-5", "bytes=99999999999999999999-1"} {
		f.Add(s, 10)
	}
	f.Fuzz(func(t *testing.T, header string, size int) {
		first, last, partial, err := ParseRange(header, size)
		if err == nil && partial && (first < 0 || last < first || last >= size) {
			t.Fatal(first, last, size)
		}
	})
}

func FuzzParseEvidence(f *testing.F) {
	f.Add(`{"a":1,"w":"2","sc":0}`)
	f.Fuzz(func(t *testing.T, data string) {
		if e := ParseEvidence(data); e.StillAwake != nil && *e.StillAwake < 0 {
			t.Fatal(*e.StillAwake)
		}
	})
}

func FuzzParseBluetoothKey(f *testing.F) {
	f.Add("000102030405060708090a0b0c0d0e0f")
	f.Fuzz(func(t *testing.T, s string) {
		if k, err := ParseBluetoothKey(s); err == nil && len(k.Hex()) != 32 {
			t.Fatal("length")
		}
	})
}
