package bridgesim

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// A bridge with a Sleep mat in range also has DexaFix's sleep commands and announces them in the
// "sleep" member of its snapshot; without one it is a bridge that does not know them.

// SleepCommands are the names of the sleep commands.
var SleepCommands = []string{
	"sleep.artifact.begin", "sleep.change.probe", "sleep.complete", "sleep.connect", "sleep.disconnect", "sleep.enroll", "sleep.install",
	"sleep.probe", "sleep.scan.start", "sleep.scan.stop", "sleep.set_account", "sleep.set_server", "sleep.sign_in", "sleep.wifi.join",
	"sleep.wifi.scan",
}

// Mat is a simulated Sleep mat: what it is, and what the bridge wrote to it.
type Mat struct {
	MAC, Secret                 string // 12 and 16 hex digits
	Firmware                    int    // 0: the stock 6201; an install brings 129
	ServerHost, ServerTransport string
	SSID, Password              string
	UserID                      int64
	AccountSecret               string
	ImageSHA256                 string
	SetupComplete               bool
}

const (
	matDeviceID = "sim-mat"
	matStock    = 6201
	matPatched  = 129
)

// matState is the mat and how far the bridge got with it on this connection.
type matState struct {
	Mat
	linked, identified, saved, account bool // the connection is to the mat; probed; Wi-Fi saved
	challenged, changing, server       bool
	scanned                            bool // the candidates are those of a sleep scan
}

// AddMat puts a Sleep mat in range of the bridge. Call it before Dial.
func (b *Bridge) AddMat(m Mat) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m.Firmware == 0 {
		m.Firmware = matStock
	}
	b.dev.mat = &matState{Mat: m}
}

// Mat returns the state of the simulated mat.
func (b *Bridge) Mat() Mat {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dev.mat.Mat
}

func (d *device) toMat() bool { return d.mat != nil && d.mat.linked && d.Connected }

func (d *device) matIdentity() map[string]any {
	return map[string]any{"name": "Sleep", "model": "WSM02", "mac": d.mat.MAC, "firmwareVersion": d.mat.Firmware,
		"bootloaderVersion": 6, "hardwareVersion": 0xffffff, "rescueVersion": 0, "supported": true, "transport": "ble",
		"secretAvailable": true, "capabilities": map[string]any{"ota": true, "serverTarget": d.mat.Firmware != matStock,
			"wifi": true, "accountSecret": true, "completeSetup": true, "reboot": true, "wifiJoinTestsOwner": d.mat.Firmware != matStock}}
}

// freshFor refuses a command for the other kind of device, or for an old connection.
func (d *device) freshFor(c command) error {
	sleep := strings.HasPrefix(c.Name, "sleep.")
	needs := sleep && !slices.Contains([]string{"sleep.scan.start", "sleep.connect", "sleep.artifact.begin"}, c.Name)
	scale := strings.HasPrefix(c.Name, "device.") && c.Name != "device.scan.start" && c.Name != "device.connect" || c.Name == "firmware.install"
	switch {
	case needs && d.Connected && !d.toMat():
		return errors.New("This is not a Sleep mat: use the scale commands")
	case scale && d.toMat():
		return errors.New("This is a Sleep mat: use the Sleep mat commands")
	case (needs || scale) && (!d.Connected || c.DeviceID == nil || c.ConnectionGeneration == nil || *c.ConnectionGeneration != d.generation ||
		needs && *c.DeviceID != matDeviceID || scale && *c.DeviceID != deviceID):
		return errors.New("STALE_CONNECTION: reconnect and probe before continuing")
	}
	return nil
}

// matScan finds the mat.
func (d *device) matScan(map[string]any) ([]map[string]any, error) {
	if d.Connected {
		return nil, errors.New("Disconnect the current scale before scanning")
	}
	d.mat.scanned = true
	d.candidates = []map[string]any{{"deviceId": matDeviceID, "name": "Sleep", "rssi": -50, "modelCandidate": "WSM02", "presence": "seen"}}
	return append([]map[string]any{}, d.candidates...), nil
}

// sleep runs a sleep command other than the scan.
func (d *device) sleep(c command, now time.Time) (any, error) {
	p, m := c.Parameters, d.mat
	switch c.Name {
	case "sleep.connect":
		if d.Connected || !m.scanned || c.DeviceID == nil || *c.DeviceID != matDeviceID {
			return nil, errors.New("Disconnect first, then select a device from this scan")
		}
		d.Connected, m.linked, m.identified, m.saved = true, true, false, false
		d.identified, m.challenged, m.changing, m.server = false, false, false, false
		d.generation++
		return map[string]any{"deviceId": matDeviceID, "connectionGeneration": d.generation, "state": "identification_required"}, nil
	case "sleep.disconnect":
		d.Connected, m.linked, m.identified = false, false, false
		d.generation++
		return map[string]any{"state": "disconnected"}, nil
	case "sleep.artifact.begin":
		size, _ := number(p, "size")
		d.upload = &upload{id: randomHex(16), model: "WSM02", sha: text(p, "sha256"), filename: text(p, "filename"), size: int(size)}
		return map[string]any{"transferId": d.upload.id, "nextOffset": 0}, nil
	case "sleep.change.probe":
		m.identified, m.changing, m.server, m.saved = false, false, false, false
		m.challenged = m.SetupComplete && m.AccountSecret != ""
		if !m.challenged {
			return nil, errors.New("The Sleep mat has no sign-in challenge")
		}
		return map[string]string{"mac": m.MAC}, nil
	case "sleep.sign_in":
		if !m.challenged || m.MAC != text(p, "mac") || m.AccountSecret != text(p, "secret") {
			return nil, errors.New("The Sleep mat refused the account key")
		}
		m.challenged, m.identified, m.changing = false, true, true
		return d.matIdentity(), nil
	case "sleep.probe":
		if m.SetupComplete {
			m.identified = false
			return nil, errors.New("The Sleep mat requires sign-in")
		}
		m.identified, m.saved, m.account = true, false, false
		id := d.matIdentity()
		id["observedAt"] = now.UTC().Format(time.RFC3339)
		return id, nil
	}
	if !m.identified {
		return nil, errors.New("Probe the Sleep mat first")
	}
	switch c.Name {
	case "sleep.set_server", "sleep.wifi.join", "sleep.complete":
		change, _ := p["change"].(bool)
		if change != m.changing {
			return nil, errors.New("Wrong setup mode")
		}
	case "sleep.set_account", "sleep.enroll", "sleep.install":
		if m.changing {
			return nil, errors.New("This Sleep mat is already set up")
		}
	}
	switch c.Name {
	case "sleep.install":
		a, ok := d.find(text(p, "artifactId"))
		if !ok || a.meta["model"] != "WSM02" || a.meta["classification"] != "known_release" {
			return nil, errors.New("This image is not a Sleep mat image")
		}
		if text(p, "sha256") != a.meta["sha256"] {
			return nil, errors.New("The image does not match the requested one")
		}
		// The mat drops the link and reboots into the new image.
		m.ImageSHA256, m.Firmware = digest(a.data), matPatched
		d.Connected, m.linked, m.identified = false, false, false
		return map[string]any{"transferred": true, "runningFirmwareConfirmed": false, "deviceDisconnected": true,
			"nextAction": "Reconnect and probe, then configure the patched firmware"}, nil
	case "sleep.wifi.scan":
		return map[string]any{"currentSsid": m.SSID, "observedAt": now.UTC().Format(time.RFC3339), "networks": []any{
			map[string]any{"ssid": "HomeNet", "rssi": -48, "authFlags": 8, "security": "WPA2", "requiresPassword": true}}}, nil
	case "sleep.set_server":
		if m.Firmware == matStock {
			return nil, errors.New("Install patched Sleep mat firmware before reading or changing the server")
		}
		m.ServerHost, m.ServerTransport, m.server, m.account = text(p, "host"), text(p, "transport"), true, false
		if !m.changing {
			m.saved = false
		}
		return map[string]any{"host": m.ServerHost, "transport": m.ServerTransport, "readbackMatches": true}, nil
	case "sleep.wifi.join":
		if m.ServerHost == "" && !m.changing {
			return nil, errors.New("Set the server address before joining Wi-Fi")
		}
		m.SSID, m.Password, m.saved, m.account = text(p, "ssid"), text(p, "password"), true, false
		return map[string]any{"ssid": m.SSID, "saved": true, "lookupTarget": "owner"}, nil
	case "sleep.set_account":
		if !m.saved {
			return nil, errors.New("Join Wi-Fi before setting the account secret")
		}
		userID, _ := number(p, "userId")
		m.UserID, m.AccountSecret, m.account = userID, text(p, "secret"), true
		return map[string]any{"accountSecretSet": true}, nil
	case "sleep.complete":
		if (!m.changing && !m.account) || (m.changing && !m.saved && !m.server) {
			return nil, errors.New("Set the account secret before completing the set-up")
		}
		m.SetupComplete = true
		d.Connected, m.linked, m.identified = false, false, false
		return map[string]any{"setupComplete": true, "acknowledged": true, "requestSent": true, "disconnected": true}, nil
	}
	return map[string]any{"timeZone": p["timeZone"], "device": map[string]any{"format": "DEXAFIX-WSM02-device-v1",
		"model": "WSM02", "name": "Sleep", "mac": m.MAC, "hardware_version": 0xffffff, "bootloader_version": 6,
		"firmware_version": m.Firmware, "rescue_version": 0, "gatt_layout": "shared", "session_secret": m.Secret,
		"captured_at": now.Unix()}}, nil // sleep.enroll
}
