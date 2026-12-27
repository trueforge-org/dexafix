package apiclient

import (
	"context"
	"strconv"
)

// Attention counts what waits for the person: invitations to households, weigh-ins they may claim
// and notices they have not read.
type Attention struct {
	Invites  int `json:"invites"`
	WeighIns int `json:"weigh_ins"`
	Notices  int `json:"notices"`
}

// Attention asks what waits for the user.
func (c *Client) Attention(ctx context.Context, userID int64) (Attention, error) {
	var a Attention
	err := c.Get(ctx, "/users/"+strconv.FormatInt(userID, 10)+"/attention", &a)
	return a, err
}
