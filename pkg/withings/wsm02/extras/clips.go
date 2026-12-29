package matextras

import (
	"encoding/binary"
	"errors"
	"time"
)

// A snoring clip is bedroom audio and can contain speech: never log its contents.

const (
	// MaxClipBody is the largest upload that is read; the mat sends at most 33,840 bytes.
	MaxClipBody = 64 * 1024
	// ClipRetention and MaxClipsPerMat bound what is kept, as in OpenThings.
	ClipRetention  = 7 * 24 * time.Hour
	MaxClipsPerMat = 60

	clipMagic       = "YSNC"
	clipHeader      = 16
	clipVersion     = 1
	clipCodecADPCM  = 1
	clipAborted     = 0x01
	maxShift        = 24
	minSampleRate   = 1000
	maxSampleRate   = 16000
	maxBlockSamples = 4096
	maxBlocks       = 64
	blockHeader     = 4
	maxStepIndex    = 88
	minStartEpoch   = 1_000_000_000
	maxFuture       = 24 * time.Hour
	playbackRate    = 8152
	lowestPlayable  = 8000
	wavHeader       = 44
)

var (
	// ErrClipSize is returned for a body shorter than the header, over MaxClipBody, with no
	// complete block or with more than 64 blocks.
	ErrClipSize = errors.New("matextras: not the size of a clip")
	// ErrClipFormat is returned for a wrong magic, version or codec.
	ErrClipFormat = errors.New("matextras: not a clip of a known format")
	// ErrClipValue is returned for a shift, sample rate, block size or step index out of bounds.
	ErrClipValue = errors.New("matextras: clip value out of bounds")
)

// Clip is one decoded snoring clip, mono.
type Clip struct {
	// StartEpoch is the start in Unix seconds by the mat's clock: check it with PlausibleStart.
	StartEpoch uint32
	SampleRate uint16
	// Shift is the right shift the mat applied to the samples: it compares clips of one night.
	Shift uint8
	// Aborted says the mat cut the recording short.
	Aborted bool
	Samples []int16
}

// ParseClip validates and decodes one upload. A trailing partial block is dropped.
func ParseClip(body []byte) (Clip, error) {
	if len(body) < clipHeader || len(body) > MaxClipBody {
		return Clip{}, ErrClipSize
	}
	if string(body[:4]) != clipMagic || body[4] != clipVersion || body[5] != clipCodecADPCM {
		return Clip{}, ErrClipFormat
	}
	c := Clip{
		Shift:      body[6],
		Aborted:    body[7]&clipAborted != 0,
		SampleRate: binary.LittleEndian.Uint16(body[8:]),
		StartEpoch: binary.LittleEndian.Uint32(body[12:]),
	}
	perBlock := int(binary.LittleEndian.Uint16(body[10:]))
	if c.Shift > maxShift || c.SampleRate < minSampleRate || c.SampleRate > maxSampleRate ||
		perBlock < 2 || perBlock > maxBlockSamples || perBlock%2 != 0 {
		return Clip{}, ErrClipValue
	}
	size := blockHeader + perBlock/2
	blocks := (len(body) - clipHeader) / size
	if blocks < 1 || blocks > maxBlocks {
		return Clip{}, ErrClipSize
	}
	c.Samples = make([]int16, 0, blocks*perBlock)
	for i := range blocks {
		block := body[clipHeader+i*size:][:size]
		var err error
		if c.Samples, err = decodeBlock(c.Samples, block); err != nil {
			return Clip{}, err
		}
	}
	return c, nil
}

var stepTable = [maxStepIndex + 1]int32{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45,
	50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230,
	253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963,
	1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327,
	3660, 4026, 4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442,
	11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794,
	32767,
}

var indexTable = [8]int{-1, -1, -1, -1, 2, 4, 6, 8}

// decodeBlock decodes one IMA ADPCM block: int16 predictor, u8 step index, u8 zero, then 4-bit
// codes, low nibble first.
func decodeBlock(out []int16, block []byte) ([]int16, error) {
	predictor := int32(int16(binary.LittleEndian.Uint16(block)))
	index := int(block[2])
	if index > maxStepIndex {
		return nil, ErrClipValue
	}
	for _, b := range block[blockHeader:] {
		for _, code := range [2]byte{b & 0x0F, b >> 4} {
			step := stepTable[index]
			diff := step >> 3
			if code&1 != 0 {
				diff += step >> 2
			}
			if code&2 != 0 {
				diff += step >> 1
			}
			if code&4 != 0 {
				diff += step
			}
			if code&8 != 0 {
				diff = -diff
			}
			predictor = min(max(predictor+diff, -32768), 32767)
			index = min(max(index+indexTable[code&7], 0), maxStepIndex)
			out = append(out, int16(predictor))
		}
	}
	return out, nil
}

// PlausibleStart reports whether the start time can be true: after 2001 and not more than a day
// ahead of now.
func (c Clip) PlausibleStart(now time.Time) bool {
	return c.StartEpoch >= minStartEpoch && int64(c.StartEpoch) <= now.Add(maxFuture).Unix()
}

// Duration is the length of the audio.
func (c Clip) Duration() time.Duration {
	if c.SampleRate == 0 {
		return 0
	}
	return time.Duration(len(c.Samples)) * time.Second / time.Duration(c.SampleRate)
}

// WAV is the clip as a 16-bit mono PCM WAV file at the rate the mat recorded.
func (c Clip) WAV() []byte { return wav(c.Samples, uint32(c.SampleRate)) }

// PlaybackWAV is WAV at a rate a browser can play: a clip below 8000 Hz (4076, and 1019 from build
// 129) is raised to about 8152 Hz by linear interpolation.
func (c Clip) PlaybackWAV() []byte {
	rate := int(c.SampleRate)
	if rate == 0 || rate >= lowestPlayable {
		return c.WAV()
	}
	times := (playbackRate + rate/2) / rate
	out := make([]int16, 0, len(c.Samples)*times)
	for i, s := range c.Samples {
		next := s
		if i+1 < len(c.Samples) {
			next = c.Samples[i+1]
		}
		for k := range times {
			out = append(out, int16(int(s)+(int(next)-int(s))*k/times))
		}
	}
	return wav(out, uint32(rate*times))
}

func wav(samples []int16, rate uint32) []byte {
	le := binary.LittleEndian
	data := uint32(2 * len(samples))
	b := make([]byte, 0, wavHeader+2*len(samples))
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, wavHeader-8+data)
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)     // size of the format chunk
	b = le.AppendUint16(b, 1)      // PCM
	b = le.AppendUint16(b, 1)      // mono
	b = le.AppendUint32(b, rate)   //
	b = le.AppendUint32(b, 2*rate) // bytes a second
	b = le.AppendUint16(b, 2)      // bytes a sample
	b = le.AppendUint16(b, 16)     // bits a sample
	b = append(b, "data"...)
	b = le.AppendUint32(b, data)
	for _, s := range samples {
		b = le.AppendUint16(b, uint16(s))
	}
	return b
}
