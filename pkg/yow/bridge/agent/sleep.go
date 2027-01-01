package bridgeagent

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/patch"
)

// The commands for a Sleep mat are DexaFix's own: YOW has none. The order and the safety rules of
// the set-up are those of package sleep: the server address, Wi-Fi, and only when Wi-Fi was saved
// the account secret, then complete set-up and close the link.

var (
	errIsMat       = errors.New("This is a Sleep mat: use the Sleep mat commands")
	errNotMat      = errors.New("This is not a Sleep mat: use the scale commands")
	errSleepScan   = errors.New("These devices are from a Sleep mat scan: use sleep.connect")
	errScaleScan   = errors.New("These devices are from a scale scan: scan for a Sleep mat first")
	errNotMatImage = errors.New("This image is not a Sleep mat image")
	errUnpinned    = errors.New("Only a pinned patched Sleep mat image can be installed")
	errImageHash   = errors.New("The image does not match the requested one")
	errNeedServer  = errors.New("Set the server address before joining Wi-Fi")
	errNeedWifi    = errors.New("Join Wi-Fi before setting the account secret")
	errNeedAccount = errors.New("Set the account secret before completing the set-up")
	errChangeProbe = errors.New("Probe the selected Sleep mat for a change before signing in")
	errChangeOnly  = errors.New("An associated Sleep mat cannot be enrolled or flashed in change mode")
	errChangeWrite = errors.New("Save a server address or Wi-Fi network before restarting")
	errRestart     = errors.New("The Sleep mat did not confirm the restart request")
	errLayout      = errors.New("The Bluetooth layout of this Sleep mat is unknown; reconnect")
)

// mat is the session with a Sleep mat and how far its set-up got on this connection. The fields are
// used by one operation at a time.
type mat struct {
	*sleep.Session
	layout                string
	server, wifi, account bool // the steps done
	// What was written, to compare after the restart. The account key is kept in memory only.
	host, ssid, key string
	challengeMAC    string
	changing        bool
}

// matLayout names the GATT pair the link uses; "" when it is not one a mat has.
func matLayout(info scale.TransportInfo) string {
	switch info.WPPProfile {
	case scale.SharedWPPProfile:
		return bridgeproto.LayoutShared
	case bridgeproto.SleepModel:
		return bridgeproto.LayoutModel63
	}
	return ""
}

// describeMatError is describe for the errors of package sleep, which have codes of their own.
func describeMatError(err error) scale.ErrorInfo {
	var own *sleep.Error
	switch {
	case errors.Is(err, context.Canceled):
		return scale.Cancelled()
	case sleep.IsTimeout(err):
		return scale.ErrorInfo{Code: "TIMEOUT", Message: "Sleep mat response timed out; reconnect and probe before retrying", Retryable: true}
	case errors.As(err, &own):
		return scale.ErrorInfo{Code: own.Code, Message: own.Message, Retryable: own.Kind == sleep.WifiError || own.Kind == sleep.ConnectionError}
	}
	return scale.Describe(err)
}

// connectMat opens the link to a mat of the last sleep scan.
func (a *Agent) connectMat(ctx context.Context, c command) (any, error) {
	a.mu.Lock()
	candidate, found := a.candidate(c)
	switch {
	case a.connected || !found:
		a.mu.Unlock()
		return nil, errSelectFirst
	case !a.sleepScan:
		a.mu.Unlock()
		return nil, errScaleScan
	}
	a.deviceID = &candidate.DeviceID
	backend, oldScale, oldMat := a.backend, a.session, a.mat
	a.mu.Unlock()
	closeOld(oldScale, oldMat)
	// The session is there before the link is: callbacks can arrive while it connects.
	m := &mat{Session: sleep.New(sleep.Options{Timings: a.cfg.MatTimings, Now: a.cfg.Now, Logf: a.cfg.Logf})}
	closed := make(chan struct{})
	a.mu.Lock()
	a.session, a.mat, a.closed = nil, m, closed
	a.mu.Unlock()
	transport, err := backend.Connect(ctx, candidate.DeviceID, m.Receive, a.lost(closed, func() bool { return a.mat == m }, m.Disconnected))
	if err != nil {
		return nil, err
	}
	m.Attach(transport)
	m.layout = matLayout(transport.Info())
	a.mu.Lock()
	defer a.mu.Unlock()
	a.connected = true
	a.generation++
	return map[string]any{"deviceId": candidate.DeviceID, "connectionGeneration": a.generation, "state": "identification_required"}, nil
}

func (a *Agent) disconnectMat(ctx context.Context) (any, error) {
	a.mu.Lock()
	m, closed := a.mat, a.closed
	a.mu.Unlock()
	// A clean goodbye; the link is closed whatever the mat says, or whether it was probed.
	if err := m.Disconnect(ctx); err != nil {
		a.cfg.Logf("The Sleep mat did not confirm the disconnect: %v", err)
	}
	if err := m.Close(); err != nil {
		return nil, err
	}
	return a.disconnected(closed), nil
}

func (a *Agent) matSession() *mat {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mat
}

// executeMat performs a long sleep command.
func (a *Agent) executeMat(ctx context.Context, c command) (any, error) {
	switch c.name {
	case bridgeproto.CmdSleepScanStart:
		return a.scan(c, true)
	case bridgeproto.CmdSleepConnect:
		return a.connectMat(ctx, c)
	case bridgeproto.CmdSleepDisconnect:
		return a.disconnectMat(ctx)
	case bridgeproto.CmdSleepArtifactBegin:
		return a.beginMat(c)
	}
	m := a.matSession()
	if bridgeproto.SleepChangeWrite(c.name) && (string(c.params["change"]) == "true") != m.changing {
		return nil, errChangeProbe
	}
	if m.changing && (c.name == bridgeproto.CmdSleepSetAccount || c.name == bridgeproto.CmdSleepEnroll || c.name == bridgeproto.CmdSleepInstall) {
		return nil, errChangeOnly
	}
	switch c.name {
	case bridgeproto.CmdSleepChangeProbe:
		m.resetWrites()
		_, mac, err := m.ProbeChange(ctx, "", "")
		if err != nil {
			return nil, err
		}
		m.challengeMAC = mac
		return map[string]string{"mac": mac}, nil
	case bridgeproto.CmdSleepSignIn:
		mac, _ := text(c.params["mac"])
		if m.challengeMAC != mac || m.changing {
			return nil, errChangeProbe
		}
		key, _ := text(c.params["secret"])
		identity, _, err := m.ProbeChange(ctx, mac, key)
		if err != nil {
			m.challengeMAC = ""
			a.stepFailed("sign_in", err)
			return nil, err
		}
		m.changing, m.key = true, key
		a.logStored(ctx, m, "after probe")
		return identity, nil
	case bridgeproto.CmdSleepProbe:
		m.resetWrites()
		identity, err := m.Probe(ctx)
		if err != nil {
			a.stepFailed("probe", err)
			return identity, err
		}
		a.logStored(ctx, m, "after probe")
		return identity, nil
	case bridgeproto.CmdSleepInstall:
		return a.installMat(ctx, c, m)
	case bridgeproto.CmdSleepWifiScan:
		return m.WifiScan(ctx)
	case bridgeproto.CmdSleepSetServer:
		m.server, m.account = false, false
		if !m.changing {
			m.wifi = false
		}
		host, _ := text(c.params["host"])
		transport, _ := text(c.params["transport"])
		m.host = ""
		result, err := m.SetServer(ctx, host, transport)
		m.server = err == nil
		if err != nil {
			a.stepFailed("set_server", err)
		} else {
			m.host = result.Host
			a.cfg.Logf("set_server: wrote server %q over %s, read-back matches: %t", result.Host, result.Transport, result.ReadbackMatches)
		}
		a.logStored(ctx, m, "after set_server")
		return result, err
	case bridgeproto.CmdSleepWifiJoin:
		if !m.server && !m.changing {
			return nil, errNeedServer
		}
		m.wifi, m.account = false, false
		ssid, _ := text(c.params["ssid"])
		password, _ := text(c.params["password"])
		m.ssid = ""
		result, err := m.SetWifi(ctx, ssid, password)
		m.wifi = err == nil && result.Saved
		if m.wifi {
			m.ssid = ssid
		}
		// A refused join still has its codes; a lost one has none.
		if result.SSID != "" {
			a.cfg.Logf("wifi.join: join %d, DHCP %d, DNS %d, probe %d, association %d, looked up the %s name, address %q, BSSID %q, saved %t",
				result.WifiCode, result.DHCPCode, result.DNSCode, result.ProbeCode, result.AssociationCode,
				result.LookupTarget, result.TargetIP, result.BSSID, result.Saved)
		}
		if err != nil {
			a.stepFailed("wifi.join", err)
		}
		a.logStored(ctx, m, "after wifi.join")
		return result, err
	case bridgeproto.CmdSleepSetAccount:
		if !m.wifi {
			return nil, errNeedWifi
		}
		userID, _ := c.integer("userId", 0)
		secret, _ := text(c.params["secret"])
		m.account, m.key = false, ""
		if err := m.SetAccountSecret(ctx, uint32(userID), secret); err != nil {
			a.stepFailed("set_account", err)
			a.logStored(ctx, m, "after set_account")
			return nil, err
		}
		m.account, m.key = true, secret
		a.cfg.Logf("set_account: the mat accepted the account key")
		a.logStored(ctx, m, "after set_account")
		return map[string]bool{"accountSecretSet": true}, nil
	case bridgeproto.CmdSleepComplete:
		if m.changing {
			return a.finishMatChange(ctx, m)
		}
		if !m.account {
			return nil, errNeedAccount
		}
		acknowledged := false
		reboot, err := m.FinishSetup(ctx, func() {
			acknowledged = true
			// Nothing is read here: nothing goes between set-up complete and the restart.
			a.cfg.Logf("complete_setup: the mat acknowledged it")
		})
		if acknowledged {
			a.cfg.Logf("complete_setup: restart request sent %t, acknowledged %t, link closed %t", reboot.RequestSent, reboot.Acknowledged, reboot.Disconnected)
		}
		if err != nil {
			a.stepFailed("complete_setup", err)
		}
		if reboot.Disconnected {
			a.mu.Lock()
			closed, backend, device := a.closed, a.backend, *a.deviceID
			a.mu.Unlock()
			a.disconnected(closed)
			a.checkAfterRestart(ctx, backend, device, m)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"setupComplete": true, "acknowledged": reboot.Acknowledged, "requestSent": reboot.RequestSent,
			"disconnected": reboot.Disconnected}, nil
	default: // sleep.enroll
		return a.enrollMat(c, m)
	}
}

func (m *mat) resetWrites() {
	m.server, m.wifi, m.account, m.changing = false, false, false, false
	m.host, m.ssid, m.key, m.challengeMAC = "", "", "", ""
}

// An associated mat only needs a restart; 0x0113 and the account write are for factory setup.
func (a *Agent) finishMatChange(ctx context.Context, m *mat) (any, error) {
	if !m.server && !m.wifi {
		return nil, errChangeWrite
	}
	reboot, err := m.Reboot(ctx)
	if err != nil {
		return nil, err
	}
	if !reboot.RequestSent || (!reboot.Acknowledged && !reboot.Disconnected) {
		return nil, errRestart
	}
	if !reboot.Disconnected {
		if err := m.Close(); err != nil {
			return nil, err
		}
	}
	a.mu.Lock()
	closed, backend, device := a.closed, a.backend, *a.deviceID
	a.mu.Unlock()
	a.disconnected(closed)
	a.checkAfterRestart(ctx, backend, device, m)
	m.resetWrites()
	return map[string]bool{"acknowledged": reboot.Acknowledged, "requestSent": true, "disconnected": true}, nil
}

func (a *Agent) enrollMat(c command, m *mat) (any, error) {
	id, unprobed := m.Identity()
	secret, lost := m.Secret()
	if err := cmp.Or(unprobed, lost); err != nil {
		return nil, err
	}
	if m.layout == "" {
		return nil, errLayout
	}
	record := bridgeproto.SleepRecord{Format: bridgeproto.SleepRecordFormat, Model: id.Model, Name: id.Name, MAC: id.MAC,
		HardwareVersion: id.HardwareVersion, BootloaderVersion: id.BootloaderVersion, FirmwareVersion: id.FirmwareVersion,
		RescueVersion: id.RescueVersion, GATTLayout: m.layout, SessionSecret: secret, CapturedAt: a.cfg.Now().Unix()}
	return map[string]any{"device": record, "timeZone": c.params["timeZone"]}, nil
}

func (a *Agent) beginMat(c command) (any, error) {
	size, _ := c.integer("size", -1)
	sha, _ := text(c.params["sha256"])
	filename, _ := text(c.params["filename"])
	return a.startUpload(bridgeproto.SleepModel, sha, filename, int(size))
}

func (a *Agent) installMat(ctx context.Context, c command, m *mat) (any, error) {
	id, _ := text(c.params["artifactId"])
	a.mu.Lock()
	i := slices.IndexFunc(a.artifacts, func(x stored) bool { return x.meta.ArtifactID == id })
	if i < 0 {
		a.mu.Unlock()
		return nil, errNotMatImage
	}
	image, device := a.artifacts[i], a.deviceID
	a.mu.Unlock()
	if image.meta.Model != bridgeproto.SleepModel {
		return nil, errNotMatImage
	}
	// Checked again from the bytes, right before they go to the mat.
	inspected, err := a.describe(image.data, bridgeproto.SleepModel)
	if err != nil {
		return nil, err
	}
	if sha, _ := text(c.params["sha256"]); sha != inspected.SHA256 {
		return nil, errImageHash
	}
	if inspected.Classification != string(patch.KnownRelease) {
		return nil, errUnpinned
	}
	if _, err := m.Identity(); err != nil {
		return nil, err
	}
	release, err := a.prepareTransfer(c, inspected.SHA256, bridgeproto.SleepModel, device)
	if err != nil {
		return nil, err
	}
	defer release()
	return m.Install(ctx, image.data, func(stage string, done, total int) { a.progress(c, stage, done, total) })
}

// disconnected waits for the callback of a closed link and forgets the session.
func (a *Agent) disconnected(closed chan struct{}) any {
	// The snapshot of the lost link comes before the result, as with YOW.
	select {
	case <-closed:
	case <-time.After(a.cfg.CloseWait):
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.connected, a.session, a.mat = false, nil, nil
	a.generation++
	return map[string]string{"state": "disconnected"}
}
