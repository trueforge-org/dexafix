package apiclient

import (
	"context"
	"net/url"
)

// YOWScaleObservation is the result of one intentional scale setup action. It carries the scale's
// secret, which the admin list records.
type YOWScaleObservation struct {
	ObservedAt int64   `json:"observed_at"`
	Finder     string  `json:"finder"`
	Model      string  `json:"model"`
	Name       string  `json:"name"`
	MAC        string  `json:"mac"`
	Secret     string  `json:"secret"`
	Firmware   *uint32 `json:"firmware"`
	Hardware   *uint32 `json:"hardware"`
	Bootloader *uint32 `json:"bootloader"`
	Rescue     *uint32 `json:"rescue"`
	Transport  string  `json:"transport"`
	Supported  *bool   `json:"supported"`
}

// YOWScaleObservationsPage holds one page and its optional cursor for the next older page.
type YOWScaleObservationsPage struct {
	Rows []YOWScaleObservation `json:"rows"`
	Next int64                 `json:"next,omitempty"`
}

func (c *Client) AdminYOWScaleObservations(ctx context.Context, before string) (YOWScaleObservationsPage, error) {
	var out YOWScaleObservationsPage
	err := c.Get(ctx, "/admin/yow/scale-observations?before="+url.QueryEscape(before), &out)
	return out, err
}
