package matextras

import (
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// ReportSize is the size of an outcome report: magic, version, status, two detail bytes, the proof
// time it answers and a SipHash-2-4 tag over the first 12 bytes.
const ReportSize = 20

const (
	magicKeyReport  = "YRKS"
	magicWifiReport = "YWFS"
	reportVersion   = 1
	reportSigned    = 12
)

var (
	// ErrReport is returned for an upload that is not an outcome report of the expected kind.
	ErrReport = errors.New("matextras: not an outcome report")
	// ErrReportTag is returned for a report that no given key signed.
	ErrReportTag = errors.New("matextras: outcome report tag does not verify")
)

// UploadKind tells the uploads of type 9 apart.
type UploadKind int

// The kinds of a type 9 upload.
const (
	UploadUnknown UploadKind = iota
	UploadClip
	UploadKeyReport
	UploadWifiReport
)

// ClassifyUpload tells by its first four bytes what a type 9 upload is.
func ClassifyUpload(body []byte) UploadKind {
	if len(body) < 4 {
		return UploadUnknown
	}
	switch string(body[:4]) {
	case clipMagic:
		return UploadClip
	case magicKeyReport:
		return UploadKeyReport
	case magicWifiReport:
		return UploadWifiReport
	}
	return UploadUnknown
}

// UploadReply is the answer to every upload of a known session, also to one that is dropped. Any
// other answer makes the mat send it again.
const UploadReply = `{"status":0,"body":{}}`

type report struct {
	status, detail0, detail1 uint8
	ts                       uint32
}

func parseReport(body []byte, magic string, keys []matlive.Key) (report, error) {
	if len(body) != ReportSize || string(body[:4]) != magic || body[4] != reportVersion {
		return report{}, ErrReport
	}
	for _, key := range keys {
		if key.IsZero() {
			continue
		}
		want := binary.LittleEndian.AppendUint64(nil, matlive.Tag(key, body[:reportSigned]))
		if subtle.ConstantTimeCompare(want, body[reportSigned:]) == 1 {
			return report{body[5], body[6], body[7], binary.LittleEndian.Uint32(body[8:12])}, nil
		}
	}
	return report{}, ErrReportTag
}

func statusName(names []string, code uint8) string {
	if int(code) < len(names) && names[code] != "" {
		return names[code]
	}
	return fmt.Sprintf("unknown_%d", code)
}
