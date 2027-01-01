package bridgeagent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

func TestAnAssociatedMatChangesOnlyTheRequestedSettings(t *testing.T) {
	for _, tc := range []struct {
		name         string
		server, wifi bool
	}{
		{"server only", true, false}, {"Wi-Fi only", false, true}, {"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const mac = "24E42F5A0001"
			r := newMatRig(t, matwppsim.Options{Firmware: 129, Linked: true, AccountSecret: accountKey, UserID: 73,
				ServerHost: "old.example", ServerScheme: "https", SSID: "OldNet", Password: "old-password"})
			r.connectMat()
			auth := message{"mac": mac, "secret": accountKey}
			r.fails("Probe the selected", "sleep.sign_in", auth)
			challenge := r.result("sleep.change.probe", nil)
			if challenge["mac"] != mac || r.a.Snapshot().Mat != nil {
				t.Fatalf("challenge did not leave the mat locked: %v", challenge)
			}
			r.fails("Probe the selected", "sleep.sign_in", message{"mac": "24E42F5A0002", "secret": accountKey})
			r.fails("Probe the selected", "sleep.wifi.join", message{"change": true, "ssid": "HomeNet", "password": wifiPassword})
			id := r.result("sleep.sign_in", auth)
			raw, _ := json.Marshal(id)
			if id["mac"] != mac || strings.Contains(string(raw), accountKey) {
				t.Fatal("sign-in did not return a public identity")
			}
			r.fails("Save a server address", "sleep.complete", message{"change": true})
			r.fails("cannot be enrolled", "sleep.enroll", message{"approved": true})
			r.fails("Probe the selected", "sleep.wifi.join", wifiParams)
			wantHost, wantSSID := "old.example", "OldNet"
			if tc.server {
				wantHost = "new.example"
				r.result("sleep.set_server", message{"change": true, "host": wantHost, "transport": "https"})
			}
			if tc.wifi {
				wantSSID = "HomeNet"
				r.result("sleep.wifi.join", message{"change": true, "ssid": wantSSID, "password": wifiPassword})
			}
			r.result("sleep.complete", message{"change": true})
			st := r.mat.State()
			if !st.SetupComplete || st.Reboots != 1 || st.ServerHost != wantHost || st.SSID != wantSSID || st.AccountSecret != accountKey || st.UserID != 73 {
				t.Fatalf("change did not preserve the association: SSID %q, server %q, reboots %d", st.SSID, st.ServerHost, st.Reboots)
			}
			r.wantLogs("Stored on the mat (after restart)", "accepted the account key")
			r.noSecretsLogged()
		})
	}
}

func TestAMatThatDoesNotProveItsKeyCannotBeChanged(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Firmware: 129, Linked: true, AccountSecret: accountKey, Faults: matwppsim.Faults{BadProof: true}})
	r.connectMat()
	r.result("sleep.change.probe", nil)
	r.fails("did not prove", "sleep.sign_in", message{"mac": "24E42F5A0001", "secret": accountKey})
	r.fails("Probe the selected", "sleep.set_server", message{"change": true, "host": "new.example", "transport": "https"})
	if r.a.Snapshot().Mat != nil || r.mat.State().ServerHost != "" {
		t.Fatal("the failed sign-in unlocked the mat")
	}
}
