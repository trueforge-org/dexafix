package mainbackend

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Names and limits of the flows. The two-step verification flow is described in internal_twofactor.go,
// passkeys in internal_passkey.go, password reset in reset.go and TLS in tlsserve.go.
const (
	oauthCookiePrefix = "oauth_state_"
	oauthStateTTL     = 10 * time.Minute
	maxFlashLen       = 300

	resetAdminTTL = 24 * time.Hour
	resetEmailTTL = time.Hour

	maxResetIP      = 10 // reset e-mails per client address within the failure window
	maxResetAddr    = 3  // reset e-mails per e-mail address and client address within the failure window
	maxResetAddrAll = 20 // reset e-mails per e-mail address from all addresses together
	resetPath       = "/password/reset"

	settingRequire2FA   = "auth.require_2fa"
	require2FAOff       = "off"
	require2FAAdmins    = "admins"
	require2FAEveryone  = "everyone"
	mfaCookie           = "dexafix_mfa"
	sealMFA             = "mfa"
	mfaTTL              = 5 * time.Minute
	maxMFAFail          = 5 // wrong codes per account within the failure window
	defaultTOTPIssuer   = "DexaFix"
	secondFactorMessage = "That code is not right. Try the next code, or use a recovery code."

	passkeyCookie       = "dexafix_webauthn"
	sealPasskeyRegister = "webauthn-register"
	sealPasskeyLogin    = "webauthn-login"
	passkeyTTL          = 5 * time.Minute
	maxPasskeyName      = 64
	defaultPasskeyName  = "Passkey"

	maxTokenNameLen = 64
	maxEmailLen     = 254
	minHeightCm     = 50
	maxHeightCm     = 280
	minAgeYears     = 5   // the youngest age a birth date of an account may give
	minProfileAge   = 1   // and of a guest or child profile: YourOwnWeigh's own minimum
	maxAgeYears     = 120 // and the oldest

	// reauthWindow is how recent the sign-in of a user without a password must be for a sensitive
	// change, where recent sign-in is required.
	reauthWindow = 10 * time.Minute

	// scalePageSize is how many readings the scale page shows at a time.
	scalePageSize = 100

	settingTLSMode  = "tls.mode"
	settingTLSCert  = "tls.cert"  // PEM chain, stored encrypted with the other settings
	settingTLSKey   = "tls.key"   // PEM private key, stored encrypted
	settingTLSNames = "tls.names" // names for a self-signed certificate, from when the Admin page asked for them
	settingHTTP3    = "http3.enabled"
	settingHTTPS    = "tls.port" // TCP port for HTTPS; HTTP/3 uses the same number on UDP

	defaultHTTPSPort = "8443"

	selfSignedDays  = 365
	selfSignedRenew = 30 * 24 * time.Hour // regenerate when less than this is left
)

// label capitalises a provider name for display.
func label(name string) string {
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func dayOrDash(t *time.Time, none string) string {
	if t == nil {
		return none
	}
	return t.UTC().Format(dateLayout)
}

func userPath(id int64, tab string) string {
	p := "/u/" + strconv.FormatInt(id, 10)
	if tab != "" {
		p += "/" + tab
	}
	return p
}

// settingsPath is the address of a user's settings page with a message to show.
func settingsPath(userID int64, msg string) string {
	return flashPath(userPath(userID, "settings"), msg)
}

// securityPath is settingsPath for the Security page of the settings.
func securityPath(userID int64, msg string) string {
	return flashPath(userPath(userID, "settings/security"), msg)
}

func flashPath(path, msg string) string {
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	return path + "?" + apiclient.FlashQuery(msg)
}

// flashParam reads the message passed to a page after a redirect.
func flashParam(r *http.Request) string {
	msg := r.URL.Query().Get("msg")
	if len(msg) > maxFlashLen {
		msg = msg[:maxFlashLen]
	}
	return msg
}
