package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	sharedbridge "github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeclient "github.com/trueforge-org/dexafix/pkg/yow/bridge/client"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
)

const bridgeKeyTimeout = 20 * time.Second

// defaultBridgeStateDir is the same folder dexafix-bridge keeps its pairing in, so the diagnostic
// finds an existing pairing without another flag.
func defaultBridgeStateDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "dexafix-bridge")
}

// bridgePairingRequested reports whether settings should use the server pairing: an explicit
// state folder, or the default dexafix-bridge pairing when one is stored on this computer.
func bridgePairingRequested(stateDir string) bool {
	if stateDir != "" {
		return true
	}
	_, err := bridgeclient.Load(defaultBridgeStateDir())
	return err == nil
}

// runBridgeSettings reads one explicitly selected mat with the account key the server holds for an
// already-registered mat. The local dexafix-bridge pairing authenticates the read-only request. The
// key is kept in memory only, never shown, logged or passed on a command line.
func runBridgeSettings(ctx context.Context, selected scanner, candidate discovered, found discoveryReport, discoveryTime time.Duration, out, stderr io.Writer, outputPath string, asJSON bool, stateDir string, expect settingsExpect, nearby bool) int {
	backend, ok := selected.(scale.Backend)
	if !ok {
		io.WriteString(stderr, "WPP transport unavailable.\n")
		return 1
	}
	if stateDir == "" {
		stateDir = defaultBridgeStateDir()
	}
	pairing, err := bridgeclient.Load(stateDir)
	if err != nil {
		return settingsFailure(stderr, "load the bridge pairing", err)
	}
	var key string
	if mac := challengeMAC(ctx, backend, candidate.deviceID); mac != "" {
		key, err = bridgeAccountKey(ctx, pairing, mac)
		if err != nil {
			fmt.Fprintf(stderr, "Could not read the mat's account key from the server: %s.\n", err)
		}
		defer func() { key = "" }()
	}
	report := settingsReport{Selected: candidate, BeforeConnectMS: discoveryTime.Milliseconds(), CandidateCount: len(found.Devices)}
	code := report.collect(ctx, backend, key, expect, nearby)
	if asJSON || outputPath != "" {
		if err := writeDiagnostic(out, outputPath, asJSON, report); err != nil {
			io.WriteString(stderr, "Could not write diagnostic report.\n")
			return 1
		}
		return code
	}
	report.writeText(out)
	return code
}

// challengeMAC connects once, asks the mat for its identity without signing in, and closes the
// link again. A mat that stored an account key answers with a challenge holding its MAC; a factory
// mat gives no MAC here and needs no key.
func challengeMAC(ctx context.Context, backend scale.Backend, id string) string {
	session := sleep.New(sleep.Options{})
	link, err := backend.Connect(ctx, id, session.Receive, session.Disconnected)
	if err != nil {
		return ""
	}
	session.Attach(link)
	defer session.Close()
	_, mac, err := session.ProbeChange(ctx, "", "")
	if err != nil {
		return ""
	}
	return mac
}

// bridgeAccountKey asks DexaFix for the stored key of the challenged mat, authenticated by the
// bridge pairing's credential. Nothing secret is logged or put in the URL.
func bridgeAccountKey(ctx context.Context, pairing bridgeclient.Pairing, mac string) (string, error) {
	endpoint := pairing.Server + sharedbridge.PathSleepAccountKey + "?" + url.Values{"mac": {mac}}.Encode()
	rctx, cancel := context.WithTimeout(ctx, bridgeKeyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", errors.New("the server address of the pairing is invalid")
	}
	req.Header.Set("Authorization", "Bearer "+pairing.Credential)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "DexaFix-scale-diag")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("could not reach the server")
	}
	defer res.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(res.Body, 4097))
	defer clear(body)
	if res.StatusCode != http.StatusOK {
		return "", bridgeKeyRefusal(res.StatusCode)
	}
	if readErr != nil || len(body) > 4096 {
		return "", errors.New("invalid answer from the server")
	}
	var out sharedbridge.SleepAccountKey
	if json.Unmarshal(body, &out) != nil || out.MAC != mac || !validBridgeAccountKey(out.Secret) {
		return "", errors.New("invalid answer from the server")
	}
	return out.Secret, nil
}

func bridgeKeyRefusal(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return errors.New("the server refused the bridge pairing; pair the bridge again if it was revoked")
	case http.StatusForbidden:
		return errors.New("the bridge pairing may not read this mat's key")
	case http.StatusNotFound:
		return errors.New("the server did not find this mat in the selected bridge pairing's household; verify the bridge pairing and device")
	case http.StatusTooManyRequests:
		return errors.New("too many attempts; try again later")
	default:
		return fmt.Errorf("the server answered HTTP %d", status)
	}
}

func validBridgeAccountKey(key string) bool {
	if len(key) != sleep.AccountSecretLen {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}
