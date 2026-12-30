package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// HeaderEmailToken carries the token of an e-mail confirmation link. It travels in a header, never
// in a URL, so it does not end up in access logs.
const HeaderEmailToken = "X-Dexafix-Email-Token"

// EmailStep is what the e-mail confirmation page shows, or where to go on.
type EmailStep struct {
	Redirect string `json:"redirect,omitempty"`
	Mode     string `json:"mode,omitempty"` // "waiting" or "invalid"
	Notice   string `json:"notice,omitempty"`
	Error    string `json:"error,omitempty"`
	Status   int    `json:"status,omitempty"` // HTTP status of the page; 200 when zero
}

// EmailConfirmPage is the page of a sign-in that waits for the address to be confirmed.
func (c *Client) EmailConfirmPage(ctx context.Context) (EmailStep, error) {
	var o EmailStep
	err := c.Get(ctx, "/pages/email/confirm", &o)
	return o, err
}

// EmailResend sends the confirmation e-mail of the waiting sign-in again.
func (c *Client) EmailResend(ctx context.Context) (EmailStep, error) {
	var o EmailStep
	err := c.Post(ctx, "/auth/email/resend", nil, &o)
	return o, err
}

// EmailConfirm uses the token of a confirmation link.
func (c *Client) EmailConfirm(ctx context.Context, token string) (EmailStep, error) {
	var o EmailStep
	resp, err := c.Raw(ctx, http.MethodPost, "/auth/email/confirm", nil, http.Header{HeaderEmailToken: {token}})
	if err != nil {
		return o, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return o, errorFrom(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&o); err != nil {
		return o, fmt.Errorf("backend answer: %w", err)
	}
	return o, nil
}

// AdminVerifyEmail switches the requirement of confirmed e-mail addresses on or off.
func (c *Client) AdminVerifyEmail(ctx context.Context, on bool) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, "/admin/verify-email", map[string]bool{"enabled": on})
}

// AdminConfirmEmail marks a user's address as confirmed.
func (c *Client) AdminConfirmEmail(ctx context.Context, id int64) (AdminResult, error) {
	return c.adminDo(ctx, http.MethodPost, adminUserPath(id, "/email-confirm"), nil)
}
