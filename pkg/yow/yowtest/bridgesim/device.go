package bridgesim

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/withings/scalesim"
)

// profile is what the probe of a model reports.
type profile struct {
	wire, name                   string // the model code on the bridge contract and the advertised name
	bootloader, stock, hostLimit int
	classic                      bool
}

var profiles = map[scalesim.Model]profile{
	scalesim.WBS13:  {"WBS13", "Body Smart", 2, 1311, 48, false},
	scalesim.WBS05:  {"WBS05", "Body+", 6, 1651, 48, false},
	scalesim.WBS05S: {"WBS05S", "Body+", 8, 171, 48, false},
	scalesim.WBS04:  {"WBS04", "Body Cardio", 12, 2231, 48, false},
	scalesim.WBS06:  {"WBS06", "Body", 4, 1181, 48, false},
	scalesim.WS30:   {"WBS03", "WS-30", 15, 921, 59, true},
	scalesim.WS50:   {"WBS02", "Withings WS50", 12, 1721, 59, true},
}

var wireModels = []string{"WBS06", "WBS03", "WBS13", "WBS04", "WBS02", "WBS05", "WBS05S"}

const (
	deviceID   = "sim-scale"
	chunkBytes = 32768
)

type artifact struct {
	data []byte
	meta map[string]any
}

type upload struct {
	id, model, sha, filename string
	size                     int
	data                     []byte
}

type outcome struct {
	fingerprint string
	event       map[string]any
}

// Device is what the bridge did to the scale, for a test to look at.
type Device struct {
	Firmware                     int
	ServerHost, ServerTransport  string
	SSID, Password               string
	UTCSeconds, GOff, DST, NGOff int64
	Connected, SetupComplete     bool
	Secret                       string
}

// device is the simulated scale and the bridge's own state; Bridge.mu guards it.
type device struct {
	Device
	profile                profile
	target                 int // the YOW firmware an install brings
	mac                    string
	generation             int
	identified, otaStarted bool
	candidates             []map[string]any
	artifacts              []artifact
	upload                 *upload
	history                map[string]outcome
	active                 map[string]any
	running                *operation
	sequence               int
	mat                    *matState // nil: the bridge knows no sleep commands
}

func newDevice(s *scalesim.Scale) device {
	p := profiles[s.Model]
	return device{profile: p, target: s.Firmware, Device: Device{Firmware: p.stock, SSID: "Demo Wi-Fi", Secret: s.Secret},
		mac: strings.ToUpper(strings.ReplaceAll(s.MAC, ":", "")), history: map[string]outcome{}}
}

// Device returns the state of the simulated scale.
func (b *Bridge) Device() Device {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dev.Device
}

// SetFirmware puts the scale on another firmware, as if it had been flashed before.
func (b *Bridge) SetFirmware(version int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dev.Firmware, b.Scale.Firmware = version, version
}

func (d *device) owner() bool { return d.Firmware != d.profile.stock }

func (d *device) capabilities() map[string]any {
	owner := d.owner()
	// The Body Smart and the Body+ models need YOW firmware for Wi-Fi and the clock only on the
	// Body Smart; every model can be flashed.
	setup := owner || d.profile.wire != "WBS13"
	transports := []string{}
	switch {
	case !owner:
	case d.profile.classic || (d.profile.wire == "WBS04" && d.Firmware < 101):
		transports = []string{"http"}
	default:
		transports = []string{"http", "https"}
	}
	return map[string]any{"ota": true, "serverRead": owner, "serverWrite": owner, "serverTransports": transports,
		"hostnameMaxBytes": d.profile.hostLimit, "wifiWrite": setup, "wifiRead": "ssid-only", "completeSetup": setup,
		"setTime": setup, "enrollment": setup, "firmwareRead": false, "otaDestinationRead": false}
}

func (d *device) identity() map[string]any {
	transport, hardware := "ble", 0xffffff
	if d.profile.classic {
		transport, hardware = "classic", 1
	}
	return map[string]any{"model": d.profile.wire, "name": d.profile.name, "mac": d.mac, "firmwareVersion": d.Firmware,
		"bootloaderVersion": d.profile.bootloader, "hardwareVersion": hardware, "rescueVersion": 0xffffff, "supported": true,
		"transport": transport, "connectionWarning": nil, "secretAvailable": true, "secret": d.Secret,
		"capabilities": d.capabilities()}
}

func (d *device) snapshot() map[string]any {
	var identity any
	if d.identified && d.Connected {
		identity = d.identity() // never of a mat: connecting to one forgets it
	}
	artifacts := []map[string]any{}
	for _, a := range d.artifacts {
		artifacts = append(artifacts, a.meta)
	}
	state := "disconnected"
	var id any
	if d.Connected {
		state, id = "connected", deviceID
		if d.toMat() {
			id = matDeviceID
		}
	}
	out := map[string]any{"helperVersion": "bridgesim", "os": "simulated", "simulated": true, "models": wireModels,
		"backends": []string{}, "deviceId": id, "connectionGeneration": d.generation, "state": state, "device": identity,
		"candidates": append([]map[string]any{}, d.candidates...), "activeOperation": d.active, "artifacts": artifacts}
	if d.mat != nil {
		out["sleep"] = map[string]any{"version": 1, "change": true}
		if d.toMat() && d.mat.identified {
			out["mat"] = d.matIdentity()
		}
	}
	return out
}

func (d *device) candidate(id string) map[string]any {
	for _, c := range d.candidates {
		if c["deviceId"] == id {
			return c
		}
	}
	return nil
}

func text(p map[string]any, key string) string { s, _ := p[key].(string); return s }

func number(p map[string]any, key string) (int64, bool) {
	f, ok := p[key].(float64)
	return int64(f), ok && f == float64(int64(f))
}

// instant answers the commands that do not wait for the radio.
func (d *device) instant(c command) (any, error) {
	switch c.Name {
	case "bridge.describe":
		return d.snapshot(), nil
	case "operation.get":
		for _, o := range d.history {
			if o.event["operationId"] == text(c.Parameters, "operationId") {
				return cloneEvent(o.event), nil
			}
		}
		return nil, errors.New("Unknown operation")
	}
	op := d.running
	if op != nil && op.c.Name == "firmware.install" && d.otaStarted {
		return nil, errors.New("CANNOT_CANCEL_AT_STAGE: OTA has already started")
	}
	if op != nil {
		if c.Name == "device.scan.stop" || c.Name == "sleep.scan.stop" {
			op.done()
		} else if op.c.OperationID != text(c.Parameters, "operationId") {
			return nil, errors.New("Unknown active operation")
		} else {
			op.cancel()
		}
	}
	return map[string]any{"stopped": true}, nil
}

// scan finds the scale when its radio is the one asked for. The model of a candidate is only a
// hint: the probe tells which scale it is.
func (d *device) scan(p map[string]any) ([]map[string]any, error) {
	if d.Connected {
		return nil, errors.New("Disconnect the current scale before scanning")
	}
	model := text(p, "model")
	if !slices.Contains(wireModels, model) {
		return nil, errors.New("Unsupported model")
	}
	if seconds, ok := number(p, "durationSeconds"); p["durationSeconds"] != nil && (!ok || seconds < 1 || seconds > 60) {
		return nil, errors.New("Scan duration must be 1–60 seconds")
	}
	d.candidates = nil
	if d.mat != nil {
		d.mat.scanned = false
	}
	if (model == "WBS02" || model == "WBS03") == d.profile.classic {
		d.candidates = []map[string]any{{"deviceId": deviceID, "name": d.profile.name, "rssi": -45, "modelCandidate": model, "presence": "seen"}}
	}
	return append([]map[string]any{}, d.candidates...), nil
}

var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

func ascii(s string, min, max int) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return len(s) >= min && len(s) <= max
}

func (d *device) configuration(now time.Time) map[string]any {
	server := map[string]any{"supported": false}
	if d.owner() {
		server = map[string]any{"supported": true, "unset": true}
		if d.ServerHost != "" {
			server = map[string]any{"supported": true, "unset": false, "host": d.ServerHost, "transport": d.ServerTransport}
		}
	}
	return map[string]any{"observedAt": now.UTC().Format(time.RFC3339), "server": server,
		"wifi": map[string]any{"supported": true, "ssid": d.SSID}}
}

// execute runs a command on the connected scale or on the local artifacts.
func (d *device) execute(c command, scale *scalesim.Scale, now time.Time) (any, error) {
	p, observed := c.Parameters, now.UTC().Format(time.RFC3339)
	if strings.HasPrefix(c.Name, "sleep.") {
		return d.sleep(c, now)
	}
	switch c.Name {
	case "device.connect":
		if d.Connected || c.DeviceID == nil || d.candidate(*c.DeviceID) == nil || *c.DeviceID != deviceID {
			return nil, errors.New("Disconnect first, then select a device from this scan")
		}
		d.Connected, d.identified = true, false
		if d.mat != nil {
			d.mat.linked = false
		}
		d.generation++
		return map[string]any{"deviceId": deviceID, "connectionGeneration": d.generation, "state": "identification_required"}, nil
	case "device.disconnect":
		d.Connected, d.identified = false, false
		d.generation++
		return map[string]any{"state": "disconnected"}, nil
	case "device.probe":
		d.identified = true
		id := d.identity()
		id["observedAt"] = observed
		return id, nil
	case "firmware.generate":
		// As our bridge agent: the bridge builds no image, the DexaFix server sends one.
		if model := text(p, "model"); !slices.Contains(wireModels, model) {
			return nil, errors.New("Unknown firmware model")
		}
		return nil, errors.New("This bridge does not build firmware: the DexaFix server provides it")
	case "artifact.begin":
		size, ok := number(p, "size")
		model, sha := text(p, "model"), text(p, "sha256")
		if !ok || size < 100 || size > 2<<20 || !slices.Contains(wireModels, model) || len(sha) != 64 {
			return nil, errors.New("Invalid firmware upload declaration")
		}
		d.upload = &upload{id: randomHex(16), model: model, sha: sha, filename: text(p, "filename"), size: int(size)}
		return map[string]any{"transferId": d.upload.id, "nextOffset": 0}, nil
	case "artifact.chunk":
		u := d.upload
		offset, ok := number(p, "offset")
		if u == nil || text(p, "transferId") != u.id || !ok || int(offset) != len(u.data) {
			return nil, errors.New("Upload offset or transfer ID mismatch")
		}
		data, err := base64.StdEncoding.DecodeString(text(p, "dataBase64"))
		if err != nil || len(data) < 1 || len(data) > chunkBytes || len(data)+len(u.data) > u.size {
			return nil, errors.New("Upload chunk exceeds declared bounds")
		}
		u.data = append(u.data, data...)
		return map[string]any{"nextOffset": len(u.data)}, nil
	case "artifact.finish":
		u := d.upload
		if u == nil || text(p, "transferId") != u.id {
			return nil, errors.New("Unknown upload")
		}
		d.upload = nil
		if len(u.data) != u.size || digest(u.data) != u.sha {
			return nil, errors.New("Firmware upload length/hash mismatch")
		}
		// As the real bridge, an image is known by its hash, however it got there.
		classification := "custom"
		if u.sha == digest(Image(u.model, d.target)) || u.model == "WSM02" && u.sha == digest(Image("WSM02", matPatched)) {
			classification = "known_release"
		}
		return d.add(u.data, u.model, u.filename, classification), nil
	case "artifact.discard":
		d.upload = nil
		d.artifacts = slices.DeleteFunc(d.artifacts, func(a artifact) bool { return a.meta["artifactId"] == text(p, "artifactId") })
		return map[string]any{"discarded": true}, nil
	case "firmware.inspect", "artifact.read":
		a, ok := d.find(text(p, "artifactId"))
		if !ok {
			return nil, errors.New("Unknown artifact")
		}
		if c.Name == "firmware.inspect" {
			return a.meta, nil
		}
		offset, ok := number(p, "offset")
		if p["offset"] != nil && (!ok || offset < 0 || int(offset) > len(a.data)) {
			return nil, errors.New("Invalid firmware download offset")
		}
		part := a.data[offset:min(int(offset)+chunkBytes, len(a.data))]
		next := int(offset) + len(part)
		return map[string]any{"dataBase64": base64.StdEncoding.EncodeToString(part), "nextOffset": next, "done": next == len(a.data)}, nil
	}
	return d.provision(c, scale, now)
}

// provision runs the commands that need a probed scale.
func (d *device) provision(c command, scale *scalesim.Scale, now time.Time) (any, error) {
	p, observed := c.Parameters, now.UTC().Format(time.RFC3339)
	if !d.identified {
		return nil, errors.New("Probe & Complete Connection first")
	}
	caps := d.capabilities()
	switch c.Name {
	case "device.reveal_secret":
		return map[string]any{"secret": scale.Secret}, nil
	case "device.read_configuration":
		return d.configuration(now), nil
	case "device.set_server":
		if caps["serverWrite"] != true {
			return nil, errors.New("Install owner firmware before changing the server")
		}
		host, transport := strings.ToLower(text(p, "host")), text(p, "transport")
		if !ascii(host, 1, d.profile.hostLimit) || !hostRE.MatchString(host) || strings.HasSuffix(host, "withings.net") || strings.HasSuffix(host, "withings.com") {
			return nil, errors.New("Use a hostname or IPv4 address without a scheme, port, or path")
		}
		if !slices.Contains(caps["serverTransports"].([]string), transport) {
			return nil, errors.New("This firmware does not support the requested transport")
		}
		d.ServerHost, d.ServerTransport = host, transport
		scale.Host, scale.Transport = host, transport
		return map[string]any{"host": host, "transport": transport, "readbackMatches": true, "observedAt": observed}, nil
	}
	if caps["completeSetup"] != true {
		return nil, errors.New("Setup is not enabled for this firmware")
	}
	switch c.Name {
	case "device.enroll":
		if p["approved"] != true {
			return nil, errors.New("Confirm device import first")
		}
		id := d.identity()
		config := d.configuration(now)
		var host, transport any
		if d.ServerHost != "" {
			host, transport = d.ServerHost, d.ServerTransport
		}
		format := "YOW-BLE-device-v1"
		if d.profile.classic {
			format = "YOW-Classic-device-v1"
		}
		record := map[string]any{"format": format, "model": d.profile.wire, "name": d.profile.name, "mac": d.mac,
			"session_secret": scale.Secret, "firmware_version": d.Firmware, "bootloader_version": d.profile.bootloader,
			"hardware_version": id["hardwareVersion"], "rescue_version": id["rescueVersion"], "probe_identifier": "simulation",
			"captured_at": now.Unix(), "wifi_ssid": d.SSID, "owner_host": host, "owner_transport": transport}
		return map[string]any{"device": record, "configuration": config, "timeZone": p["timeZone"]}, nil
	case "device.connect_wifi":
		ssid, password := text(p, "ssid"), text(p, "password")
		if !ascii(ssid, 1, 32) || !ascii(password, 8, 63) {
			return nil, errors.New("Use a 1–32 byte ASCII SSID and 8–63 byte ASCII WPA2 password")
		}
		d.SSID, d.Password = ssid, password
		return map[string]any{"ssid": ssid, "storedSsidMatches": true, "joinStatus": "success", "observedAt": observed}, nil
	case "device.set_time":
		var v [4]int64
		for i, key := range []string{"utcSeconds", "goff", "dst", "ngoff"} {
			n, ok := number(p, key)
			if !ok {
				return nil, errors.New("Invalid clock fields")
			}
			v[i] = n
		}
		d.UTCSeconds, d.GOff, d.DST, d.NGOff = v[0], v[1], v[2], v[3]
		return map[string]any{"acknowledged": true}, nil
	}
	d.SetupComplete = true // device.complete_setup
	return map[string]any{"acknowledged": true, "expectedDisconnect": true}, nil
}

// Image is a synthetic patched image of a model and a release, for tests to upload. The simulator
// takes an upload of it for a known release.
func Image(model string, version int) []byte {
	data := make([]byte, 4096)
	copy(data, fmt.Sprintf("simulated %s %d", model, version))
	return data
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// add keeps an image; at most four are kept.
func (d *device) add(data []byte, model, filename, classification string) map[string]any {
	meta := map[string]any{"artifactId": randomHex(16), "model": model, "filename": filename, "version": d.target, "size": len(data),
		"sha256": digest(data), "classification": classification, "compatible": d.Connected && d.identified && model == d.profile.wire}
	if model == "WSM02" {
		meta["version"], meta["compatible"] = matPatched, d.toMat() && d.mat.identified
	}
	if len(d.artifacts) == 4 {
		d.artifacts = d.artifacts[1:]
	}
	d.artifacts = append(d.artifacts, artifact{data, meta})
	return meta
}

func (d *device) find(id string) (artifact, bool) {
	for _, a := range d.artifacts {
		if a.meta["artifactId"] == id {
			return a, true
		}
	}
	return artifact{}, false
}

// checkInstall is what is checked before OTA START; it returns the size of the image.
func (d *device) checkInstall(p map[string]any) (int, error) {
	if !d.identified {
		return 0, errors.New("Probe & Complete Connection first")
	}
	a, ok := d.find(text(p, "artifactId"))
	if !ok {
		return 0, errors.New("Unknown artifact")
	}
	if text(p, "sha256") != a.meta["sha256"] || a.meta["model"] != d.profile.wire {
		return 0, errors.New("Firmware confirmation does not match this device and image")
	}
	phrase := "FLASH"
	if a.meta["classification"] != "known_release" {
		phrase = "FLASH UNKNOWN"
	}
	if text(p, "confirmation") != phrase {
		return 0, fmt.Errorf("Type %s to confirm this firmware image", phrase)
	}
	return len(a.data), nil
}

// installed reboots the scale into the new firmware: it has to be probed again.
func (d *device) installed(scale *scalesim.Scale) {
	d.Firmware, scale.Firmware = d.target, d.target
	d.identified, d.otaStarted = false, false
}
