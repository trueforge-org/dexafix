package sleep

import (
	"context"
	"errors"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
)

// ErrorKind tells apart the failures a caller must handle differently.
type ErrorKind int

// The kinds of error.
const (
	// ProtocolError is a malformed frame or a reply the mat refused.
	ProtocolError ErrorKind = iota + 1
	// ValueError is an argument that cannot be used.
	ValueError
	// ConnectionError is a lost link.
	ConnectionError
	// NotAMatError is a device on the shared service that is not a Sleep mat.
	NotAMatError
	// LinkedError is a mat still linked to a Withings account (challenge 0x0128).
	LinkedError
	// NotProbedError is an operation before a successful probe of this connection.
	NotProbedError
	// UnsupportedFirmwareError is a firmware version or bootloader we do not know.
	UnsupportedFirmwareError
	// OutcomeUnknownError is an OTA that was started and did not finish cleanly.
	OutcomeUnknownError
	// WifiError is a device-reported Wi-Fi join failure, with its Code and fields.
	WifiError
)

// Error is an error whose message may be shown to the user. It never holds a password or a secret.
type Error struct {
	Kind    ErrorKind
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Is matches by kind and code, so errors.Is finds a family error even when its message has detail.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || t.Kind != e.Kind {
		return false
	}
	return t.Code == "" || t.Code == e.Code
}

func protocolError(msg string) error {
	return &Error{Kind: ProtocolError, Code: "PROTOCOL", Message: msg}
}
func valueError(code, msg string) error {
	return &Error{Kind: ValueError, Code: code, Message: msg}
}

// The errors that callers check with errors.Is.
var (
	ErrNotAMat = &Error{
		Kind:    NotAMatError,
		Code:    "NOT_A_MAT",
		Message: "This device is not a Sleep mat (WSM02)",
	}
	ErrLinkedToWithings = &Error{
		Kind:    LinkedError,
		Code:    "LINKED_TO_WITHINGS",
		Message: "This Sleep mat is linked to a Withings account; reset it (hold the pin for 5 seconds) and try again",
	}
	ErrSignInRefused = &Error{
		Kind:    LinkedError,
		Code:    "SIGN_IN_REFUSED",
		Message: "The Sleep mat refused the account key",
	}
	ErrSignInMismatch = &Error{
		Kind:    ProtocolError,
		Code:    "SIGN_IN_MISMATCH",
		Message: "The Sleep mat did not prove that it holds the account key",
	}
	ErrNotProbed = &Error{
		Kind:    NotProbedError,
		Code:    "NOT_PROBED",
		Message: "Probe the Sleep mat first",
	}
	ErrUnsupportedFirmware = &Error{
		Kind:    UnsupportedFirmwareError,
		Code:    "UNSUPPORTED_FIRMWARE",
		Message: "Unsupported Sleep mat firmware",
	}
	ErrServerUnsupported = &Error{
		Kind:    UnsupportedFirmwareError,
		Code:    "SERVER_UNSUPPORTED",
		Message: "Install patched Sleep mat firmware before reading or changing the server",
	}
	ErrAlreadyStarted = &Error{
		Kind:    ProtocolError,
		Code:    "OTA_ALREADY_STARTED",
		Message: "OTA START was already sent on this connection; reconnect and probe first",
	}
	ErrOutcomeUnknown = &Error{
		Kind:    OutcomeUnknownError,
		Code:    "OTA_OUTCOME_UNKNOWN",
		Message: "OTA outcome is unknown. Reconnect and probe; do not assume the old or new image is running.",
	}
	ErrDisconnected = &Error{
		Kind:    ConnectionError,
		Code:    "DISCONNECTED",
		Message: "Sleep mat disconnected",
	}

	ErrWifiBadKey = &Error{
		Kind:    WifiError,
		Code:    "WIFI_BAD_KEY",
		Message: "Wi-Fi password was not accepted",
	}
	ErrWifiNetworkNotFound = &Error{
		Kind:    WifiError,
		Code:    "WIFI_NO_NETWORK",
		Message: "Wi-Fi network was not found, or it did not accept the password",
	}
	ErrWifiJoinFailed = &Error{
		Kind:    WifiError,
		Code:    "WIFI_JOIN_FAILED",
		Message: "Wi-Fi join failed",
	}
	ErrWifiNoAddress = &Error{
		Kind:    WifiError,
		Code:    "WIFI_NO_ADDRESS",
		Message: "Wi-Fi joined but the mat got no address (DHCP failed)",
	}
	ErrWifiServerLookup = &Error{
		Kind:    WifiError,
		Code:    "WIFI_SERVER_LOOKUP",
		Message: "Wi-Fi joined but the server name could not be found",
	}
	ErrWifiFactoryLookup = &Error{
		Kind:    WifiError,
		Code:    "WIFI_FACTORY_LOOKUP",
		Message: "Wi-Fi joined but the mat could not look up its factory server name (firmware before 116 tests the factory target)",
	}
	ErrWifiServerUnreachable = &Error{
		Kind:    WifiError,
		Code:    "WIFI_SERVER_UNREACHABLE",
		Message: "Wi-Fi joined but the server could not be reached, or its certificate or answer was refused",
	}
	ErrWifiSaveNotVerified = &Error{
		Kind:    WifiError,
		Code:    "WIFI_SAVE_NOT_VERIFIED",
		Message: "Wi-Fi joined but the mat did not verify saving the network",
	}
	ErrWifiAssociationFailed = &Error{
		Kind:    WifiError,
		Code:    "WIFI_ASSOCIATION_FAILED",
		Message: "Wi-Fi joined but the mat did not confirm saving the network",
	}
)

func wifiFailure(sentinel *Error, detail string) error {
	return &Error{Kind: sentinel.Kind, Code: sentinel.Code, Message: sentinel.Message + ": " + detail}
}

// ErrTimeout is what an operation returns when the mat did not answer in time. It matches
// context.DeadlineExceeded.
var ErrTimeout error = timeoutError{}

type timeoutError struct{}

func (timeoutError) Error() string        { return "Sleep mat response timed out" }
func (timeoutError) Timeout() bool        { return true }
func (timeoutError) Is(target error) bool { return target == context.DeadlineExceeded }

// IsTimeout reports whether err is a timeout: of the mat, of a context or of the transport.
func IsTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &t) && t.Timeout())
}

// IsProtocol reports whether err is a protocol error.
func IsProtocol(err error) bool {
	// errors.Is looks at the whole tree: the cause behind ErrOutcomeUnknown counts too.
	return scale.IsProtocol(err) || errors.Is(err, &Error{Kind: ProtocolError})
}
