package matproto

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// Limits of what the firmware holds.
const (
	// MaxSessionID is the longest session id: the mat's buffer is 31 characters and a NUL.
	MaxSessionID = 30
	// MaxOnce is the longest one-time value: the firmware refuses over 31.
	MaxOnce = 31
	// MaxFirstName is the most characters of a sleeper's name.
	MaxFirstName = 16
)

// StatusLoginAgain is the status that makes the mat log in again: for a failed login and for an
// unknown session, always with HTTP 200.
const StatusLoginAgain = 2555

// ErrReply is returned for a value a reply cannot carry.
var ErrReply = errors.New("matproto: value does not fit a reply")

// Ind are the settings of a session reply. An unset one is left out.
type Ind struct {
	LG       string `json:"lg,omitempty"`
	STP      *int   `json:"stp,omitempty"`
	TMP      *int   `json:"tmp,omitempty"`
	MuteMic  *bool  `json:"mm,omitempty"`
	Presence *bool  `json:"ps,omitempty"`
	Apnea    *bool  `json:"apnea,omitempty"`
	// HighFreqSync makes the mat sync every few minutes instead of every twelve hours.
	HighFreqSync *bool `json:"highfreqsync,omitempty"`
}

// Person is the one sleeper of a mat. What is not known is left out, never made up.
type Person struct {
	// ID is both the account id and the user id the mat writes into its rows.
	ID        int64    `json:"id"`
	FirstName string   `json:"fn,omitempty"`
	HeightM   *float64 `json:"ht,omitempty"`
	Sex       *int     `json:"sx,omitempty"`
	WeightKg  *float64 `json:"wt,omitempty"`
}

// SessionOffer is the firmware update offer of a session reply (syp.blc and syp.sha1). BLC holds
// the image token, so do not log it.
type SessionOffer struct {
	BLC  string `json:"blc"`
	SHA1 string `json:"sha1"`
}

// SessionInput is what a session reply is built from.
type SessionInput struct {
	SessionID string
	// UTC is the server clock (syp.utc).
	UTC    int64
	CTP    *scaleproto.CTP
	Ind    Ind
	Person *Person
	// Offer is the optional firmware image offer (syp.blc and syp.sha1).
	Offer *SessionOffer
}

type sessionSP struct {
	AccountIDs []int64  `json:"accountids"`
	Users      []Person `json:"users"`
}

type sessionBody struct {
	SessionID string `json:"sessionid"`
	Syp       struct {
		UTC  int64  `json:"utc"`
		BLC  string `json:"blc,omitempty"`
		SHA1 string `json:"sha1,omitempty"`
	} `json:"syp"`
	CTP *scaleproto.CTP `json:"ctp,omitempty"`
	Ind *Ind            `json:"ind,omitempty"`
	SP  *sessionSP      `json:"sp,omitempty"`
}

func validSessionOffer(o *SessionOffer) bool {
	if o == nil {
		return true
	}
	if o.BLC == "" || len(o.BLC) > MaxOfferURL || o.SHA1 == "" || len(o.SHA1) != 40 {
		return false
	}
	for i := 0; i < len(o.BLC); i++ {
		if o.BLC[i] <= ' ' || o.BLC[i] >= 0x7f {
			return false
		}
	}
	for _, c := range []byte(o.SHA1) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

type envelope struct {
	Status int `json:"status"`
	Body   any `json:"body,omitempty"`
}

// asciiJSON is compact JSON with every non-ASCII character written as \uXXXX.
func asciiJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, ErrReply
	}
	var b strings.Builder
	for _, r := range string(raw) {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return []byte(b.String()), nil
}

func fixed(v any) []byte {
	b, _ := asciiJSON(v) // our own types with no floats
	return b
}

// ProbeReply is the bare {"status":0} of /once action=probe.
func ProbeReply() []byte { return fixed(envelope{}) }

// OKReply is {"status":0,"body":{}}, the answer to an accepted upload, delete or event.
func OKReply() []byte { return fixed(envelope{Body: struct{}{}}) }

// LoginAgainReply is {"status":2555}.
func LoginAgainReply() []byte { return fixed(envelope{Status: StatusLoginAgain}) }

// ActivityReply answers a stored activity with its id, which the mat names in its updates.
func ActivityReply(id int64) []byte {
	return fixed(envelope{Body: map[string]int64{"id": id}})
}

// AssociationReply answers /v2/association: no associations.
func AssociationReply() []byte { return fixed(envelope{Body: map[string][]int{"associations": {}}}) }

// DeviceReply answers /v2/device: no gateway devices.
func DeviceReply() []byte { return fixed(envelope{Body: map[string][]int{"devices": {}}}) }

// OnceReply is the reply of /once action=get.
func OnceReply(once string) ([]byte, error) {
	if once == "" || len(once) > MaxOnce {
		return nil, ErrReply
	}
	return fixed(envelope{Body: map[string]string{"once": once}}), nil
}

// SessionReply is the reply of /session action=new.
func SessionReply(in SessionInput) ([]byte, error) {
	if in.SessionID == "" || len(in.SessionID) > MaxSessionID || !validSessionOffer(in.Offer) {
		return nil, ErrReply
	}
	b := sessionBody{SessionID: in.SessionID, CTP: in.CTP}
	b.Syp.UTC = in.UTC
	if in.Offer != nil {
		b.Syp.BLC = in.Offer.BLC
		b.Syp.SHA1 = in.Offer.SHA1
	}
	if in.Ind != (Ind{}) {
		b.Ind = &in.Ind
	}
	if in.Person != nil {
		p := *in.Person
		if r := []rune(p.FirstName); len(r) > MaxFirstName {
			p.FirstName = string(r[:MaxFirstName])
		}
		b.SP = &sessionSP{AccountIDs: []int64{p.ID}, Users: []Person{p}}
	}
	return asciiJSON(envelope{Body: b})
}

// Header is an extra header of a reply (the X-Yow-* commands).
type Header struct{ Name, Value string }

var reserved = []string{"date", "content-type", "content-length", "cache-control", "connection", "transfer-encoding"}

// Frame writes the bytes of an HTTP/1.1 reply. Content-Length is always there and the connection
// always kept: the stock parser refuses "Connection: close" with a length, and it sends the
// /session on the connection of the /once. A name or value with CR or LF, a name that is not a
// token and the headers Frame writes itself are refused.
func Frame(now time.Time, status int, body []byte, extra ...Header) ([]byte, error) {
	reason := map[int]string{200: "OK", 400: "Bad Request", 403: "Forbidden", 404: "Not Found",
		413: "Payload Too Large", 429: "Too Many Requests", 500: "Internal Server Error", 503: "Service Unavailable"}[status]
	if reason == "" {
		return nil, ErrReply
	}
	var b strings.Builder
	b.WriteString("HTTP/1.1 " + strconv.Itoa(status) + " " + reason + "\r\n" +
		"Date: " + now.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT\r\n" +
		"Content-Type: application/json\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"Cache-Control: no-store\r\n" +
		"Connection: keep-alive\r\n")
	for _, h := range extra {
		if !headerOK(h) {
			return nil, ErrReply
		}
		b.WriteString(h.Name + ": " + h.Value + "\r\n")
	}
	b.WriteString("\r\n")
	return append([]byte(b.String()), body...), nil
}

func headerOK(h Header) bool {
	if h.Name == "" || strings.ContainsAny(h.Value, "\r\n\x00") {
		return false
	}
	for _, c := range []byte(h.Name) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	for _, r := range reserved {
		if strings.EqualFold(h.Name, r) {
			return false
		}
	}
	return true
}
