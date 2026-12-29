package apiclient

import (
	"context"
	"net/http"
	"strconv"

	"github.com/trueforge-org/dexafix/pkg/shared/socketproxy"
)

// The Sleep mat live view: the page data, the WebSocket that carries the ephemeral frames of the
// signed-in person's own mat, and the message shape the browser script reads. No secret of the mat
// (its live key or target) is ever part of a message.

// Message types of the Sleep mat live socket.
const (
	SleepLiveReady = "ready"
	SleepLiveFrame = "frame"
	SleepLiveError = "error"
)

// SleepLivePage is what the Sleep mat live view page needs to render its state before any frame
// arrives. Mats are the labels of the mats mapped to the person right now.
type SleepLivePage struct {
	Available  bool     `json:"available"`
	Enabled    bool     `json:"enabled"`
	Configured bool     `json:"configured"`
	Mats       []string `json:"mats,omitempty"`
}

// SleepLiveMessage is one message of the live socket. Type is ready, frame or error. At is the
// gateway's receive time of the frame in Unix milliseconds. The values are sent as the mat reported
// them; InBed is the mat's presence bit.
type SleepLiveMessage struct {
	Type          string   `json:"type"`
	Message       string   `json:"message,omitempty"`
	Mats          []string `json:"mats,omitempty"`
	Label         string   `json:"label,omitempty"`
	At            int64    `json:"at,omitempty"`
	InBed         bool     `json:"in_bed"`
	HR2           int32    `json:"hr2"`
	DPNorm        int32    `json:"dp_norm"`
	PresenceScore int16    `json:"presence_score"`
	Missing       uint32   `json:"missing,omitempty"`
	Rebooted      bool     `json:"rebooted,omitempty"`
}

func sleepLivePagePath(userID int64) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/pages/sleep-live"
}

func sleepLiveSocketPath(userID int64) string {
	return "/users/" + strconv.FormatInt(userID, 10) + "/sleep/live/socket"
}

// SleepLivePage returns the live view page data for the person: whether this server has Sleep mat
// support, whether mat traffic and the live target are on, and the mats mapped to the person.
func (c *Client) SleepLivePage(ctx context.Context, userID int64) (SleepLivePage, error) {
	var out SleepLivePage
	err := c.Get(ctx, sleepLivePagePath(userID), &out)
	return out, err
}

// SleepLiveSocket returns the handler that proxies the browser's live view socket of the person to
// the backend. The request must carry the visitor (WithRequest). direct is the backend's handler in
// the same process, which is called instead of the network; nil for a backend elsewhere.
func (c *Client) SleepLiveSocket(direct http.Handler, userID int64) http.Handler {
	var rt http.RoundTripper = c.hc.Transport
	return socketproxy.Handler(socketproxy.Options{
		Base: c.base, Path: Prefix + sleepLiveSocketPath(userID), Transport: rt, Direct: direct,
		Prepare: func(in, out *http.Request) {
			c.visitor(out, requestOf(in.Context()))
		},
	})
}
