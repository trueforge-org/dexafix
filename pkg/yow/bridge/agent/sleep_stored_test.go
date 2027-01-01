package bridgeagent

import (
	"errors"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

// setUp takes a mat through the set-up to just before sleep.complete.
func (r *matRig) setUp() {
	r.t.Helper()
	r.probedMat()
	r.result("sleep.set_server", serverParams)
	r.result("sleep.wifi.join", wifiParams)
	r.result("sleep.set_account", accountParams)
}

func (r *matRig) wantLogs(lines ...string) {
	r.t.Helper()
	for _, line := range lines {
		if !r.logged(line) {
			r.t.Fatalf("no %q in %v", line, r.logs)
		}
	}
}

func (r *matRig) noSecretsLogged() {
	r.t.Helper()
	for _, private := range []string{matSecret, accountKey, wifiPassword} {
		if r.logged(private) {
			r.t.Fatalf("%s was logged: %v", private, r.logs)
		}
	}
}

func TestTheLogTellsWhatTheMatStoredAtEveryStageAndAfterTheRestart(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Firmware: 129})
	r.setUp()
	r.result("sleep.complete", nil)
	r.wantLogs(
		"Stored on the mat (after probe): server not set",
		"Stored on the mat (after probe): Wi-Fi network not set",
		`set_server: wrote server "dexafix.example:8443" over https, read-back matches: true`,
		`Stored on the mat (after set_server): server "dexafix.example:8443" over https`,
		"wifi.join: join 0, DHCP 0, DNS 0, probe 0, association 0",
		`Stored on the mat (after wifi.join): Wi-Fi network "HomeNet"`,
		"set_account: the mat accepted the account key",
		"Stored on the mat (after set_account): firmware 129, bootloader 6, factory state 1",
		"complete_setup: the mat acknowledged it",
		"complete_setup: restart request sent true, acknowledged true, link closed true",
		"After restart: the mat asked for a sign-in and accepted the account key",
		"cannot be read back",
		"Stored on the mat (after restart)",
		"After restart: the server persisted",
		"After restart: the Wi-Fi network persisted",
	)
	r.noSecretsLogged()
	if s := r.a.Snapshot(); s.State != "disconnected" || s.Mat != nil {
		t.Fatalf("%+v", s)
	}
}

func TestTheCheckAfterTheRestartSaysWhatWentWrong(t *testing.T) {
	for _, tc := range []struct {
		name   string
		faults matwppsim.Faults
		lines  []string
	}{
		{"another key", matwppsim.Faults{OtherKey: true}, []string{"REFUSED the account key"}},
		{"no proof", matwppsim.Faults{BadProof: true}, []string{"did not prove that it holds the account key"}},
		{"nothing kept", matwppsim.Faults{ForgetSettings: true}, []string{
			"without asking for a sign-in: the account key was NOT stored",
			"After restart: the server is not set: it did NOT persist",
			"After restart: the Wi-Fi network is not set: it did NOT persist",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newMatRig(t, matwppsim.Options{Firmware: 129, Faults: tc.faults})
			r.setUp()
			if done := r.result("sleep.complete", nil); done["setupComplete"] != true {
				t.Fatalf("%v", done)
			}
			r.wantLogs(tc.lines...)
			r.noSecretsLogged()
		})
	}
}

func TestAMatThatCannotBeReachedAfterTheRestartDoesNotFailTheSetUp(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Firmware: 129}, func(c *Config) { c.MatRestartWait = 200 * time.Millisecond })
	r.setUp()
	r.link.mu.Lock()
	r.link.connect = errors.New("out of range")
	r.link.mu.Unlock()
	if done := r.result("sleep.complete", nil); done["setupComplete"] != true {
		t.Fatalf("%v", done)
	}
	r.wantLogs("not ready yet: out of range", "Could not reconnect to the Sleep mat after the restart", "NOT verified")
}

func TestALinkThatDoesNotCloseAfterTheCheckIsLogged(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Firmware: 129})
	r.link.laterClose = errors.New("the radio would not let go")
	r.setUp()
	r.result("sleep.complete", nil)
	r.wantLogs("Closing the link after the check failed: the radio would not let go")
}

func TestTheLogNamesTheStepThatFailed(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Linked: true})
	r.connectMat()
	r.fails("linked to a Withings account", "sleep.probe", nil)
	r.wantLogs("probe: step failed", "LINKED_TO_WITHINGS")

	r = newMatRig(t, matwppsim.Options{Firmware: 129, Faults: matwppsim.Faults{ErrorCommand: 0x134}})
	r.probedMat()
	r.result("sleep.set_server", serverParams)
	r.fails("not accepted", "sleep.wifi.join", message{"ssid": "HomeNet", "password": "wrong-password"})
	r.wantLogs("wifi.join: join 2", "wifi.join: step failed", "WIFI_BAD_KEY")
	r.result("sleep.wifi.join", wifiParams)
	r.fails("rejected command", "sleep.set_account", accountParams)
	r.wantLogs("set_account: step failed")
}

func TestWhatPersisted(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{})
	other := "other"
	r.a.persisted("server", "mine", errors.New("no"), nil)
	r.a.persisted("server", "mine", nil, &other)
	r.wantLogs("the server could not be checked", "the server differs from what was written: it did NOT persist")
}

func TestAMatThatDoesNotAnswerAfterTheRestartIsNotVerified(t *testing.T) {
	r := newMatRig(t, matwppsim.Options{Firmware: 129, Faults: matwppsim.Faults{DropCommand: 0x128}},
		func(c *Config) { c.MatRestartWait = 500 * time.Millisecond })
	r.setUp()
	r.result("sleep.complete", nil)
	r.wantLogs("The Sleep mat is not ready yet", "NOT verified")
}
