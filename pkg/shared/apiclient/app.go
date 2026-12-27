package apiclient

import (
	"context"
	"net/url"
)

// ReturnCookie is the sealed cookie that remembers, across a sign-in, which page of the phone app
// to return to. The frontend only looks whether it is there; the backend seals and opens it.
const ReturnCookie = "dexafix_return"

// AppRequest is what the phone app asked for on /app/authorize.
type AppRequest struct {
	Challenge string `json:"challenge"`
	State     string `json:"state"`
	Device    string `json:"device"`
}

func (a AppRequest) query() string {
	return url.Values{"challenge": {a.Challenge}, "state": {a.State}, "device": {a.Device}}.Encode()
}

// The actions of AppDecision.
const (
	AppAllow       = "allow"
	AppDeny        = "deny"
	AppSignInAgain = "signin" // end the session, so that the person signs in again and comes back
)

// AppDecision is what the person pressed on the consent page, with what confirms it.
type AppDecision struct {
	AppRequest
	Action   string `json:"action"`
	Password string `json:"password,omitempty"`
	Code     string `json:"code,omitempty"`
}

// AppConsent is what the consent page shows.
type AppConsent struct {
	Invalid bool `json:"invalid,omitempty"` // a parameter of the request is not acceptable
	SignIn  bool `json:"sign_in,omitempty"` // nobody is signed in: go to the sign-in page
	// NeedPassword and NeedCode say what confirms the approval; SignInAgain says that only a new
	// sign-in can (an old session of an account without a password).
	NeedPassword bool `json:"need_password,omitempty"`
	NeedCode     bool `json:"need_code,omitempty"`
	SignInAgain  bool `json:"sign_in_again,omitempty"`
	// Callback is the address of the app, set once the person decided.
	Callback string `json:"callback,omitempty"`
	Error    string `json:"error,omitempty"`
	Status   int    `json:"status,omitempty"`
}

// AppConsentPage asks what to show for a request of the app.
func (c *Client) AppConsentPage(ctx context.Context, a AppRequest) (AppConsent, error) {
	var out AppConsent
	err := c.Get(ctx, "/pages/app-authorize?"+a.query(), &out)
	return out, err
}

// AppDecide sends the person's decision.
func (c *Client) AppDecide(ctx context.Context, d AppDecision) (AppConsent, error) {
	var out AppConsent
	err := c.Post(ctx, "/app/authorize", d, &out)
	return out, err
}

// AppScales is what /app/scales needs to know about its request.
type AppScales struct {
	Invalid bool `json:"invalid,omitempty"`
	SignIn  bool `json:"sign_in,omitempty"`
}

// AppScalesPage checks the challenge of /app/scales and keeps the way back when nobody is signed in.
func (c *Client) AppScalesPage(ctx context.Context, challenge string) (AppScales, error) {
	var out AppScales
	err := c.Get(ctx, "/pages/app-scales?"+url.Values{"challenge": {challenge}}.Encode(), &out)
	return out, err
}

// AppReturn takes the page to return to after a sign-in, "" when there is none, and forgets it.
func (c *Client) AppReturn(ctx context.Context) (string, error) {
	var out struct {
		Target string `json:"target"`
	}
	err := c.Post(ctx, "/app/return", nil, &out)
	return out.Target, err
}
