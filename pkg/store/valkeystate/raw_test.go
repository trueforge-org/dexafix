package valkeystate

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
)

func TestRawGivesTheClientForCodeThatKeepsItsOwnKeys(t *testing.T) {
	mr := miniredis.RunT(t)
	v, err := Open(context.Background(), "redis://"+mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	c := v.Raw()
	if err := c.Do(context.Background(), c.B().Set().Key("yow:x").Value("1").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if got, _ := mr.Get("yow:x"); got != "1" {
		t.Fatalf("got %q", got)
	}
}
