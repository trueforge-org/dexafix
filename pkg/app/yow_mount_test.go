package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTheCombinedServerRunsTheGatewayThroughTheInProcessDoor(t *testing.T) {
	srv, _ := newApp(t)
	t.Cleanup(srv.Close)
	svc, err := srv.StartYow(context.Background(), "127.0.0.1:0", "", "127.0.0.1:0", "v-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	var status int
	for end := time.Now().Add(5 * time.Second); status == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if resp, err := http.Post("http://"+svc.Addrs()[0].String()+"/once", "application/x-www-form-urlencoded", strings.NewReader("action=get")); err == nil {
			resp.Body.Close()
			status = resp.StatusCode
		}
	}
	if status == 0 {
		t.Fatal("no answer from the gateway")
	}
	// StartYow sets the gateway's secret, so a second call needs its own server: the first gateway
	// is serving and reads it.
	other, _ := newApp(t)
	t.Cleanup(other.Close)
	if _, err := other.StartYow(context.Background(), "not an address", "", "127.0.0.1:0", "v"); err == nil {
		t.Fatal("a bad address was accepted")
	}
	if _, err := other.StartYow(context.Background(), "127.0.0.1:0", "", "not an address", "v"); err == nil {
		t.Fatal("a bad live UDP address was accepted")
	}
	if liveClose(nil) != nil {
		t.Fatal("liveClose(nil) is not nil")
	}
}

func TestAStoreWithoutTheYowTablesGetsNoYowOptions(t *testing.T) {
	if opts := yowBackendOptions(nil); opts != nil {
		t.Fatalf("%d options for a store that has no DB handle", len(opts))
	}
}
