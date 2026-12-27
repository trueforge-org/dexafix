//go:build linux

package cmd

import (
	"strings"
	"testing"
	"time"
)

func TestServeYowStopsWithAnErrorWhenItsListenerDies(t *testing.T) {
	secret := strings.Repeat("y", 40)
	api, _ := yowAPI(t, secret)
	health, listen := freeAddr(t), freeAddr(t)
	_, done := serveInBackground(t, "http://"+health+"/readyz", "serve", "yow", "--backend-url", api.URL,
		"--yow-secret-file", writeSecretFile(t, secret+"\n"), "--yow-listen", listen, "--health-listen", health)
	killListener(t, listen)
	if err := waitEnded(t, done); err == nil {
		t.Fatal("a gateway without its listener ended without an error")
	}
}

func TestServeYowCarriesOnWhenItsHealthListenerDies(t *testing.T) {
	logs := captureLog(t)
	secret := strings.Repeat("y", 40)
	api, _ := yowAPI(t, secret)
	health := freeAddr(t)
	stop, done := serveInBackground(t, "http://"+health+"/readyz", "serve", "yow", "--backend-url", api.URL,
		"--yow-secret-file", writeSecretFile(t, secret+"\n"), "--yow-listen", freeAddr(t), "--health-listen", health)
	killListener(t, health)
	for i := 0; i < 1000 && !strings.Contains(logs.String(), "the health listener stopped"); i++ {
		select {
		case err := <-done:
			t.Fatalf("the gateway stopped with its health listener: %v", err)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	if err := waitEnded(t, done); err != nil {
		t.Fatal(err)
	}
}
