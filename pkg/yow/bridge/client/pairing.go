// Package bridgeclient is the Go translation of the program around YourOwnWeigh's bridge
// (bridge/src/yow_bridge/__main__.py): pairing from a pasted invitation, the stored pairing and the
// WebSocket to the server, on top of pkg/yow/bridge/agent. It pairs with YOW's broker and with the
// DexaFix server, which differ only in their paths.
package bridgeclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/bridgeapi"
	bridgeagent "github.com/trueforge-org/dexafix/pkg/yow/bridge/agent"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
)

// Invitation is what is pasted into the bridge.
type Invitation struct {
	Version   int    `json:"version"`
	Server    string `json:"server"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	// Type is bridgeapi.InvitationType for the DexaFix server's own door, "" for YOW's.
	Type string `json:"type"`
}

// Pairing is what the bridge keeps to reconnect. It holds the credential.
type Pairing struct {
	Server     string `json:"server"`
	Credential string `json:"credential"`
	HelperID   string `json:"helperId"`
	ExpiresAt  int64  `json:"expiresAt,omitempty"`
	Type       string `json:"type,omitempty"`
}

func paths(kind string) (exchange, socket string) {
	if kind == bridgeapi.InvitationType {
		return bridgeapi.PathExchange, bridgeapi.PathSocket
	}
	return bridgeproto.PathExchange, bridgeproto.PathSocket
}

var (
	errOrigin     = errors.New("Server must be an origin URL, without credentials or a path")
	errInsecure   = errors.New("Use HTTPS, or HTTP on this computer's loopback address")
	errNoHost     = errors.New("Server hostname is missing")
	errInvitation = errors.New("Invalid pairing invitation")
	errNoPairing  = errors.New("Server did not return a bridge credential")
)

// serverURL checks the address of a server and returns its origin.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#server_url
func serverURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errOrigin
	}
	password, _ := u.User.Password()
	if u.User.Username() != "" || password != "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return nil, errOrigin
	}
	loopback := slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return nil, errInsecure
	}
	if u.Hostname() == "" {
		return nil, errNoHost
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// ParseInvitation reads a pasted invitation.
func ParseInvitation(raw []byte) (Invitation, error) {
	var in Invitation
	if json.Unmarshal(bytes.TrimSpace(raw), &in) != nil || in.Version != 1 || in.Token == "" ||
		(in.Type != "" && in.Type != bridgeapi.InvitationType) {
		return Invitation{}, errInvitation
	}
	if _, err := serverURL(in.Server); err != nil {
		return Invitation{}, err
	}
	return in, nil
}

// noRedirect keeps the token and the credential from going anywhere else.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// httpClient is a copy of base that follows no redirect; base nil is the default client, which
// honours the proxy variables.
func httpClient(base *http.Client) *http.Client {
	c := http.Client{}
	if base != nil {
		c = *base
	}
	c.CheckRedirect = noRedirect
	return &c
}

// ExchangeTimeout is how long pairing may take.
const ExchangeTimeout = 20 * time.Second

// ExchangeOption changes an exchange.
type ExchangeOption func(*bridgeproto.ExchangeRequest)

// WithVerifier answers the challenge of an invitation that was made with one; "" sends none.
func WithVerifier(verifier string) ExchangeOption {
	return func(r *bridgeproto.ExchangeRequest) { r.Verifier = verifier }
}

// Exchange trades an invitation for a pairing. base may be nil.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#exchange
func Exchange(ctx context.Context, base *http.Client, in Invitation, userAgent string, options ...ExchangeOption) (Pairing, error) {
	origin, err := serverURL(in.Server)
	if err != nil {
		return Pairing{}, err
	}
	path, _ := paths(in.Type)
	request := bridgeproto.ExchangeRequest{Token: in.Token, AttemptID: bridgeproto.NewToken()[:32]}
	for _, o := range options {
		o(&request)
	}
	body, _ := json.Marshal(request) // strings
	ctx, cancel := context.WithTimeout(ctx, ExchangeTimeout)
	defer cancel()
	// The origin was parsed and the path is ours: this cannot fail.
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, origin.String()+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	res, err := httpClient(base).Do(req)
	if err != nil {
		return Pairing{}, fmt.Errorf("Pairing request failed: %w", err)
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if res.StatusCode/100 != 2 {
		return Pairing{}, refusal(res.StatusCode, reply)
	}
	var out Pairing
	if err != nil || json.Unmarshal(reply, &out) != nil || out.Credential == "" || out.HelperID == "" {
		return Pairing{}, errNoPairing
	}
	out.Server, out.Type = origin.String(), in.Type
	return out, nil
}

// refusal says why pairing was refused, without repeating what the server or a proxy wrote: it may
// echo credentials or requests.
func refusal(status int, body []byte) error {
	// An edge rejection is different from a bad invitation.
	if status == http.StatusForbidden && string(bytes.TrimSpace(body)) == "error code: 1010" {
		return errors.New("Cloudflare blocked this HTTP client (403/1010). Update the bridge and retry.")
	}
	message := map[int]string{
		401: "Invitation is invalid, expired, or already used. Generate a new invitation.",
		403: "Server or proxy refused pairing (HTTP 403). Check its access rules; this does not mean the invitation expired.",
		409: "A bridge is already paired. Disconnect it in Firmware Bridge before pairing another.",
		429: "Too many pairing attempts. Wait ten minutes, then generate a new invitation.",
	}[status]
	if message == "" {
		message = fmt.Sprintf("Pairing request failed (HTTP %d).", status)
	}
	return errors.New(message)
}

// pairingFile is the name of the stored pairing in the state directory.
const pairingFile = "pairing.json"

// Save keeps the pairing in dir, readable by its owner only.
func Save(dir string, p Pairing) error {
	data, _ := json.Marshal(p) // strings and a number
	return bridgeagent.WriteFile(filepath.Join(dir, pairingFile), data)
}

// Load reads the pairing kept in dir.
//
// yow:mirror bridge/src/yow_bridge/__main__.py#main
func Load(dir string) (Pairing, error) {
	var p Pairing
	data, err := os.ReadFile(filepath.Join(dir, pairingFile))
	if err != nil {
		return p, err
	}
	if json.Unmarshal(data, &p) != nil || p.Credential == "" {
		return Pairing{}, errors.New("The stored pairing cannot be read; pair again")
	}
	if _, err := serverURL(p.Server); err != nil {
		return Pairing{}, err
	}
	return p, nil
}

// Forget removes the pairing kept in dir, if there is one.
func Forget(dir string) error {
	err := os.Remove(filepath.Join(dir, pairingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
