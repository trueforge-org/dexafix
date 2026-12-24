package scale

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// ErrorKind tells apart the errors that YOW's bridge tells apart.
type ErrorKind int

// The kinds: a scale that breaks or refuses the protocol (YOW's ProtocolError), a value that is not
// usable (its ValueError) and a lost connection.
const (
	ProtocolError ErrorKind = iota + 1
	ValueError
	ConnectionError
)

// Error is an error whose message is YOW's and may be shown to the user. It holds no secrets.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

func protocolError(msg string) error { return &Error{ProtocolError, msg} }
func valueError(msg string) error    { return &Error{ValueError, msg} }

var errDisconnected error = &Error{ConnectionError, "Scale disconnected"}

// decodeError is a ValueError for text that is not in the expected encoding, worded like Python's.
func decodeError(encoding string, b []byte) error {
	i, reason := 0, "ordinal not in range(128)"
	if encoding == "ascii" {
		for i < len(b) && b[i] < utf8.RuneSelf {
			i++
		}
	} else {
		reason = "invalid start byte"
		for i < len(b) {
			r, n := utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && n == 1 {
				break
			}
			i += n
		}
		if i < len(b) && b[i] >= 0xc2 && b[i] <= 0xf4 {
			reason = "invalid continuation byte"
			if !utf8.FullRune(b[i:]) {
				reason = "unexpected end of data"
			}
		}
	}
	var c byte
	if i < len(b) {
		c = b[i]
	}
	return valueError(fmt.Sprintf("'%s' codec can't decode byte 0x%02x in position %d: %s", encoding, c, i, reason))
}

// encodeError is the ValueError for text that is not ASCII, worded like Python's.
func encodeError(value string) error {
	runes := []rune(value)
	first := slices.IndexFunc(runes, func(r rune) bool { return r >= utf8.RuneSelf })
	last := first
	for last+1 < len(runes) && runes[last+1] >= utf8.RuneSelf {
		last++
	}
	what := fmt.Sprintf("characters in position %d-%d", first, last)
	if first == last {
		escape := `\x%02x`
		switch r := runes[first]; {
		case r > 0xffff:
			escape = `\U%08x`
		case r > 0xff:
			escape = `\u%04x`
		}
		what = fmt.Sprintf("character '"+escape+"' in position %d", runes[first], first)
	}
	return valueError("'ascii' codec can't encode " + what + ": ordinal not in range(128)")
}

// ErrTimeout is what an operation returns when the scale did not answer in time. It matches
// context.DeadlineExceeded.
var ErrTimeout error = timeoutError{}

type timeoutError struct{}

func (timeoutError) Error() string        { return "scale response timed out" }
func (timeoutError) Timeout() bool        { return true }
func (timeoutError) Is(target error) bool { return target == context.DeadlineExceeded }

// IsTimeout reports whether err is a timeout: of the scale, of a context or of the transport.
func IsTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &t) && t.Timeout())
}

// IsProtocol reports whether err is YOW's ProtocolError.
func IsProtocol(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == ProtocolError
}

// ErrorInfo is the error of the bridge contract, as sent to the server and shown in the panel.
type ErrorInfo struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// maxErrorMessage is how much of an error message is passed on, in characters.
const maxErrorMessage = 240

// Cancelled is the error of an operation that was cancelled, which is only possible before OTA START.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.run
func Cancelled() ErrorInfo {
	return ErrorInfo{"CANCELLED", "Operation cancelled before OTA START", true}
}

// OutcomeUnknown replaces the error of a failed firmware.install whose START was already sent.
//
// yow:mirror bridge/src/yow_bridge/application.py#OTA_OUTCOME_UNKNOWN
var OutcomeUnknown = ErrorInfo{"OTA_OUTCOME_UNKNOWN", "OTA outcome is unknown. Reconnect and probe; do not assume the old or new image is running.", false}

// Describe turns an error into the contract's error.
//
// yow:mirror bridge/src/yow_bridge/application.py#Application.error
func Describe(err error) ErrorInfo {
	switch {
	case errors.Is(err, context.Canceled):
		return Cancelled()
	case IsTimeout(err):
		return ErrorInfo{"TIMEOUT", "Scale response timed out; reconnect and probe before retrying", true}
	}
	message := err.Error()
	if r := []rune(message); len(r) > maxErrorMessage {
		message = string(r[:maxErrorMessage])
	}
	if message == "" {
		message = "Error"
	}
	return ErrorInfo{"OPERATION_FAILED", message, false}
}
