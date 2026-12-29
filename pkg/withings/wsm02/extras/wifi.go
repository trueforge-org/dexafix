package matextras

import (
	"encoding/binary"
	"encoding/hex"
	"errors"

	matlive "github.com/trueforge-org/dexafix/pkg/withings/wsm02/live"
)

// HeaderWifi is the response header that offers a new network, on TLS replies only.
const HeaderWifi = "X-Yow-Wifi"

const (
	wifiOfferVersion = 1
	maxSSID          = 32
	minPassword      = 8
	maxPassword      = 64
)

var (
	// ErrNoKey is returned when a signing key is all zero.
	ErrNoKey = errors.New("matextras: no signing key")
	// ErrSSID is returned for a network name that is not 1 to 32 bytes.
	ErrSSID = errors.New("matextras: a Wi-Fi network name is 1 to 32 bytes")
	// ErrPassword is returned for a password that is neither empty nor 8 to 64 bytes.
	ErrPassword = errors.New("matextras: a Wi-Fi password is 8 to 64 bytes, or empty for an open network")
)

// WifiOffer returns the value of X-Yow-Wifi that moves a mat to another network: the proof time,
// a version, the length, the encrypted name and password and a tag, as hex. adminKey is the mat's
// matlive.AdminKey and ts comes from Stamps.Next. The value holds the password, encrypted: do not
// log it.
func WifiOffer(adminKey matlive.Key, ts uint32, ssid string, password Password) (string, error) {
	switch {
	case adminKey.IsZero():
		return "", ErrNoKey
	case len(ssid) < 1 || len(ssid) > maxSSID:
		return "", ErrSSID
	case password != "" && (len(password) < minPassword || len(password) > maxPassword):
		return "", ErrPassword
	}
	plain := append([]byte{byte(len(ssid))}, ssid...)
	plain = append(plain, byte(len(password)))
	plain = append(plain, password...)

	head := binary.LittleEndian.AppendUint32(nil, ts)
	head = append(head, wifiOfferVersion, byte(len(plain)))
	block := binary.LittleEndian.AppendUint32([]byte("YWK1"), ts)
	var stream [8]byte
	for i, c := range plain {
		if i%8 == 0 {
			binary.LittleEndian.PutUint64(stream[:], matlive.Tag(adminKey, binary.LittleEndian.AppendUint32(block, uint32(i/8))))
		}
		head = append(head, c^stream[i%8])
	}
	tag := matlive.Tag(adminKey, append([]byte("YWF1"), head...))
	return hex.EncodeToString(binary.LittleEndian.AppendUint64(head, tag)), nil
}

// WifiStatus is the outcome byte of a YWFS report.
type WifiStatus uint8

// The outcomes of a Wi-Fi change.
const (
	WifiMoved           WifiStatus = 1
	WifiProofRejected   WifiStatus = 2
	WifiWriteFailed     WifiStatus = 3
	WifiClockOff        WifiStatus = 4
	WifiBadFormat       WifiStatus = 5
	WifiJoinFailed      WifiStatus = 6
	WifiNoAddress       WifiStatus = 7
	WifiHubUnreachable  WifiStatus = 8
	WifiLost            WifiStatus = 9
	WifiInterrupted     WifiStatus = 10
	WifiRadioBusy       WifiStatus = 11
	JoinCodeKeyRejected            = 2 // WifiReport.JoinCode: check the password
	JoinCodeNotFound               = 3 // network not found, or not authenticated
)

var wifiStatusNames = []string{
	"", "moved", "proof_rejected", "write_failed", "clock_off", "bad_format", "join_failed",
	"no_address", "server_unreachable", "lost", "interrupted", "radio_busy",
}

// String returns a short code for the outcome.
func (s WifiStatus) String() string { return statusName(wifiStatusNames, uint8(s)) }

// WifiReport is the mat's signed outcome of a Wi-Fi change.
type WifiReport struct {
	Status WifiStatus
	// JoinCode and DHCPCode are the stock codes of the test join.
	JoinCode, DHCPCode uint8
	// TS is the proof time of the offer this answers.
	TS uint32
}

// ParseWifiReport verifies and decodes a YWFS upload under the mat's admin key. Believe it only
// when it came over TLS and Stamps.Answers(TS).
func ParseWifiReport(body []byte, adminKey matlive.Key) (WifiReport, error) {
	r, err := parseReport(body, magicWifiReport, []matlive.Key{adminKey})
	if err != nil {
		return WifiReport{}, err
	}
	return WifiReport{Status: WifiStatus(r.status), JoinCode: r.detail0, DHCPCode: r.detail1, TS: r.ts}, nil
}

// AdminHeaders returns the X-Yow-Wifi and X-Yow-Kl headers of one reply, or nil when there are
// none. Nothing is sent without TLS: the mat only reads headers there, and the key change carries
// the new key in the clear.
func AdminHeaders(tls bool, wifiOffer, keyOffer string) map[string]string {
	if !tls || wifiOffer == "" && keyOffer == "" {
		return nil
	}
	headers := map[string]string{}
	if wifiOffer != "" {
		headers[HeaderWifi] = wifiOffer
	}
	if keyOffer != "" {
		headers[HeaderBluetoothKey] = keyOffer
	}
	return headers
}
