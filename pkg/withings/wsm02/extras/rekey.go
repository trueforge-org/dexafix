package matextras

import (
	"encoding/binary"
	"encoding/hex"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// HeaderBluetoothKey is the response header that offers a new Bluetooth key, on TLS replies only.
const HeaderBluetoothKey = "X-Yow-Kl"

// ProofKey is the key a mat of this build checks the key change under: the admin key from build
// 115, the live key before.
func ProofKey(build int, mac, secret string) (matlive.Key, error) {
	if AtLeast(build, BuildAdminKey) {
		return matlive.AdminKey(mac, secret)
	}
	return matlive.LiveKey(mac, secret)
}

// KeyReportKeys are the keys a YRKS report of a mat of this build may be signed with. The admin key
// always counts (only the mat can derive it from 115 on); the live key only for an older build, so
// that a leaked live key cannot forge a report.
func KeyReportKeys(build int, mac, secret string) ([]matlive.Key, error) {
	admin, err := matlive.AdminKey(mac, secret)
	if err != nil {
		return nil, err
	}
	if AtLeast(build, BuildAdminKey) {
		return []matlive.Key{admin}, nil
	}
	// LiveKey refuses exactly what AdminKey refused above.
	live, _ := matlive.LiveKey(mac, secret)
	return []matlive.Key{admin, live}, nil
}

// KeyOffer returns the value of X-Yow-Kl that gives a mat a new Bluetooth key: the proof time, the
// key and a tag, 56 hex digits. The value holds the key in the clear: do not log it.
func KeyOffer(proofKey matlive.Key, ts uint32, newKey BluetoothKey) (string, error) {
	if proofKey.IsZero() {
		return "", ErrNoKey
	}
	if newKey == (BluetoothKey{}) {
		return "", ErrBluetoothKey
	}
	out := binary.LittleEndian.AppendUint32(nil, ts)
	out = append(out, newKey[:]...)
	tag := matlive.Tag(proofKey, append([]byte("RKY1"), out...))
	return hex.EncodeToString(binary.LittleEndian.AppendUint64(out, tag)), nil
}

// KeyStatus is the outcome byte of a YRKS report.
type KeyStatus uint8

// The outcomes of a key change.
const (
	KeyApplied          KeyStatus = 1
	KeyProofRejected    KeyStatus = 2
	KeyWriteFailed      KeyStatus = 3
	KeyClockOff         KeyStatus = 4
	KeyBadFormat        KeyStatus = 5
	KeyNoAccount        KeyStatus = 6
	KeyAccountAmbiguous KeyStatus = 7
	KeyReadbackMismatch KeyStatus = 8
	KeyNoUser           KeyStatus = 9
)

var keyStatusNames = []string{
	"", "applied", "proof_rejected", "write_failed", "clock_off", "bad_format",
	"account_not_found", "account_ambiguous", "readback_mismatch", "no_user",
}

// String returns a short code for the outcome.
func (s KeyStatus) String() string { return statusName(keyStatusNames, uint8(s)) }

// Terminal reports whether offering the same key again cannot help.
func (s KeyStatus) Terminal() bool { return s >= KeyNoAccount && s <= KeyNoUser }

// KeyReport is the mat's signed outcome of a key change.
type KeyReport struct {
	Status KeyStatus
	// TS is the proof time of the offer this answers.
	TS uint32
}

// ParseKeyReport verifies and decodes a YRKS upload under one of the keys of KeyReportKeys. Keep the
// old key until a report with KeyApplied arrives over TLS and Stamps.Answers(TS).
func ParseKeyReport(body []byte, keys ...matlive.Key) (KeyReport, error) {
	r, err := parseReport(body, magicKeyReport, keys)
	if err != nil {
		return KeyReport{}, err
	}
	return KeyReport{Status: KeyStatus(r.status), TS: r.ts}, nil
}
