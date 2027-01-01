package bridgeproto

// The allow-list of what of the bridge's events a browser may see (design section 21.2). A shape
// takes a decoded JSON value and returns what of it may pass; everything it does not name is
// dropped, so a new member of the bridge never reaches a browser by itself.
type shape func(v any) (any, bool)

// scalar passes strings, numbers, booleans and null: never an object or a list.
func scalar(v any) (any, bool) {
	switch v.(type) {
	case map[string]any, []any:
		return nil, false
	}
	return v, true
}

func list(elem shape) shape {
	return func(v any) (any, bool) {
		in, ok := v.([]any)
		if !ok {
			return nil, false
		}
		out := []any{}
		for _, e := range in {
			if f, ok := elem(e); ok {
				out = append(out, f)
			}
		}
		return out, true
	}
}

func object(members map[string]shape) shape {
	return func(v any) (any, bool) {
		in, ok := v.(map[string]any)
		if !ok {
			return nil, v == nil
		}
		out := map[string]any{}
		for k, s := range members {
			if e, has := in[k]; has {
				if f, ok := s(e); ok {
					out[k] = f
				}
			}
		}
		return out, true
	}
}

func scalars(names ...string) map[string]shape {
	m := map[string]shape{}
	for _, n := range names {
		m[n] = scalar
	}
	return m
}

func with(m map[string]shape, name string, s shape) map[string]shape { m[name] = s; return m }

// MaxErrorMessage is how much of an error message of the bridge is passed on, in characters.
const MaxErrorMessage = 240

var (
	errorShape = object(map[string]shape{"code": scalar, "retryable": scalar, "message": func(v any) (any, bool) {
		s, ok := v.(string)
		if r := []rune(s); len(r) > MaxErrorMessage {
			s = string(r[:MaxErrorMessage])
		}
		return s, ok
	}})

	candidateShape = object(scalars("deviceId", "name", "rssi", "modelCandidate", "presence"))

	artifactShape = object(scalars("artifactId", "model", "filename", "version", "size", "sha256", "classification", "releaseStatus", "compatible"))

	capabilitiesShape = object(with(scalars("ota", "serverRead", "serverWrite", "hostnameMaxBytes", "wifiWrite", "wifiRead",
		"wifiConnectionResult", "completeSetup", "setTime", "enrollment", "vendorFirmwareOfferRead", "firmwareRead", "otaDestinationRead"),
		"serverTransports", list(scalar)))

	// The probe identity: the secret shows during probe and is saved to the admin list.
	identityShape = object(with(scalars("model", "name", "mac", "secret", "firmwareVersion", "bootloaderVersion", "hardwareVersion",
		"rescueVersion", "observedAt", "supported", "transport", "connectionWarning", "secretAvailable"), "capabilities", capabilitiesShape))

	configurationShape = object(map[string]shape{
		"observedAt": scalar,
		"server":     object(scalars("supported", "unset", "host", "transport", "available", "error")),
		"wifi":       object(scalars("supported", "unset", "ssid", "observedAt", "available", "error")),
	})

	// The enrolment record without session_secret and probe_identifier.
	recordShape = object(scalars("format", "model", "name", "mac", "hardware_version", "bootloader_version", "firmware_version",
		"rescue_version", "captured_at", "wifi_ssid", "owner_host", "owner_transport"))

	sleepIdentityShape = object(with(scalars("name", "model", "mac", "hardwareVersion", "identifier", "bootloaderVersion",
		"firmwareVersion", "rescueVersion", "factoryState", "observedAt", "supported", "transport", "secretAvailable"),
		"capabilities", object(scalars("ota", "serverTarget", "wifi", "accountSecret", "completeSetup", "reboot", "wifiJoinTestsOwner"))))

	// The Sleep mat's record without session_secret.
	sleepRecordShape = object(scalars("format", "model", "name", "mac", "hardware_version", "bootloader_version",
		"firmware_version", "rescue_version", "gatt_layout", "captured_at"))
)

// operationShape is the state of an operation (the "progress" of an event and activeOperation of a
// snapshot); the result inside it is filtered by the operation's command.
func operationShape(v any) (any, bool) {
	in, _ := v.(map[string]any)
	name, _ := in["name"].(string)
	return object(map[string]shape{"operationId": scalar, "name": scalar, "state": scalar, "stage": scalar,
		"bytesDone": scalar, "bytesTotal": scalar, "error": errorShape, "result": resultShape(name)})(v)
}

func snapshotShape(v any) (any, bool) {
	return object(map[string]shape{
		"helperVersion": scalar, "os": scalar, "simulated": scalar, "models": list(scalar), "backends": list(scalar),
		"deviceId": scalar, "connectionGeneration": scalar, "state": scalar, "device": identityShape,
		"candidates": list(candidateShape), "activeOperation": operationShape, "artifacts": list(artifactShape),
		"sleep": object(scalars("version", "change")), "mat": sleepIdentityShape,
	})(v)
}

// resultShape is the allow-list of the result of one command. An unknown command passes nothing.
func resultShape(name string) shape {
	switch name {
	case CmdDescribe:
		return snapshotShape
	case CmdScanStart, CmdSleepScanStart:
		return object(map[string]shape{"candidates": list(candidateShape), "stopped": scalar})
	case CmdScanStop, CmdSleepScanStop, CmdOperationCancel:
		return object(scalars("stopped"))
	case CmdConnect, CmdSleepConnect:
		return object(scalars("deviceId", "connectionGeneration", "state"))
	case CmdDisconnect, CmdSleepDisconnect:
		return object(scalars("state"))
	case CmdProbe:
		return identityShape
	case CmdCompleteSetup:
		return object(scalars("acknowledged", "expectedDisconnect"))
	case CmdRevealSecret:
		return func(any) (any, bool) { return map[string]any{"available": true}, true }
	case CmdEnroll:
		return object(map[string]shape{"timeZone": scalar, "configuration": configurationShape, "device": recordShape})
	case CmdReadConfiguration:
		return configurationShape
	case CmdSetServer:
		return object(scalars("host", "transport", "readbackMatches", "observedAt"))
	case CmdConnectWifi:
		return object(scalars("ssid", "storedSsidMatches", "joinStatus", "observedAt"))
	case CmdSetTime:
		return object(scalars("acknowledged"))
	case CmdFirmwareGenerate, CmdFirmwareInspect, CmdArtifactFinish:
		return artifactShape
	case CmdFirmwareInstall:
		return object(scalars("transferred", "simulated", "runningFirmwareConfirmed", "nextAction"))
	case CmdArtifactBegin, CmdSleepArtifactBegin:
		return object(scalars("transferId", "nextOffset"))
	case CmdArtifactChunk:
		return object(scalars("nextOffset"))
	case CmdArtifactDiscard:
		return object(scalars("discarded"))
	case CmdArtifactRead:
		return object(scalars("dataBase64", "nextOffset", "done"))
	case CmdSleepProbe, CmdSleepChangeProbe, CmdSleepSignIn:
		return sleepIdentityShape
	case CmdSleepInstall:
		return object(scalars("transferred", "runningFirmwareConfirmed", "deviceDisconnected", "nextAction"))
	case CmdSleepWifiScan:
		return object(with(scalars("currentSsid", "observedAt"), "networks",
			list(object(scalars("ssid", "rssi", "authFlags", "security", "requiresPassword")))))
	case CmdSleepWifiJoin:
		return object(scalars("ssid", "saved", "lookupTarget", "wifiCode", "dhcpCode", "dnsCode", "probeCode",
			"associationCode", "targetIp", "bssid", "trialStamp", "stamp", "observedAt"))
	case CmdSleepSetServer:
		return object(scalars("host", "transport", "readbackMatches", "observedAt"))
	case CmdSleepSetAccount:
		return object(scalars("accountSecretSet"))
	case CmdSleepComplete:
		return object(scalars("acknowledged", "setupComplete", "requestSent", "disconnected"))
	case CmdSleepEnroll:
		return object(map[string]shape{"timeZone": scalar, "device": sleepRecordShape})
	case CmdOperationGet:
		return nestedEventShape
	}
	return func(any) (any, bool) { return nil, false }
}

// nestedEventShape filters the stored event that operation.get returns: it may be the reply of
// device.enroll or device.reveal_secret, secrets and all.
func nestedEventShape(v any) (any, bool) {
	in, _ := v.(map[string]any)
	name, _ := in["name"].(string)
	members := with(with(scalars("kind", "id", "operationId", "name", "deviceId", "connectionGeneration", "sequence"),
		"progress", operationShape), "error", errorShape)
	if name != CmdOperationGet { // never recurse
		members["result"] = resultShape(name)
	}
	return object(members)(v)
}
