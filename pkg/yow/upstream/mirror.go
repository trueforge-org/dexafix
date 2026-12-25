package upstream

// MirrorPrefix starts the comment that marks a Go symbol as mirroring YOW code: a line
// "// yow:mirror <yow path>#<symbol>" in its doc comment. Only packages under pkg/yow and pkg/withings
// may carry it. Only a copy or a direct translation of YOW code is marked: not what Withings' protocol
// dictates, nor our own design.
const MirrorPrefix = "yow:mirror "

// Files are the YOW files (relative to the repository root, at Commit) that our code translates or
// that the repository copies. Every path of Mirror is in this list, and UPSTREAM.md names each one.
var Files = []string{
	"LICENSE",
	"bridge/src/yow_bridge/__main__.py",
	"bridge/src/yow_bridge/application.py",
	"bridge/src/yow_bridge/firmware/__init__.py",
	"bridge/src/yow_bridge/firmware/recipes/WBS02.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS03.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS04.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS05.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS05S.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS06.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS13.json",
	"bridge/src/yow_bridge/models/protocol.py",
	"bridge/src/yow_bridge/models/registry.py",
	"bridge/src/yow_bridge/models/session.py",
	"bridge/src/yow_bridge/transports/__init__.py",
	"bridge/src/yow_bridge/transports/ble.py",
	"bridge/src/yow_bridge/transports/bluez.py",
	"bridge/src/yow_bridge/transports/classic_linux.py",
	"bridge/src/yow_bridge/transports/classic_macos.py",
	"contracts/bridge/v1/command.schema.json",
	"contracts/bridge/v1/commands.json",
	"contracts/time/v1/vectors.json",
	"contracts/withings/ws30-baseline.sanitized.json",
	"server/static/firmware.js",
	"server/ts/app.ts",
	"server/ts/body_type.ts",
	"server/ts/bridge.ts",
	"server/ts/metrics.ts",
	"server/ts/models.ts",
	"server/ts/scale_api.ts",
	"server/ts/screens.ts",
	"server/ts/withings_protocol.ts",
}

// Mirror maps a Go symbol ("<package name>.<Symbol>", or "<package name>.<Type>.<Method>") to the YOW
// code it translates ("<yow path>#<function>"). A test keeps it equal to the yow:mirror comments.
var Mirror = map[string]string{
	// pkg/yow/bridge/backend (bridgebackend)
	"bridgebackend.Broker.Exchange": "server/ts/bridge.ts#exchange",
	"bridgebackend.Broker.Command":  "server/ts/bridge.ts#command",
	"bridgebackend.Broker.handle":   "server/ts/bridge.ts#message",

	// pkg/yow/bridge/agent (bridgeagent)
	"bridgeagent.WriteFile":               "bridge/src/yow_bridge/firmware/__init__.py#atomic_write",
	"bridgeagent.systemBackends":          "bridge/src/yow_bridge/application.py#Application.snapshot",
	"bridgeagent.Agent.checkJournal":      "bridge/src/yow_bridge/application.py#Application.__init__",
	"bridgeagent.Agent.journal":           "bridge/src/yow_bridge/application.py#Application.journal",
	"bridgeagent.Agent.Snapshot":          "bridge/src/yow_bridge/application.py#Application.snapshot",
	"bridgeagent.Agent.Accept":            "bridge/src/yow_bridge/application.py#Application.accept",
	"bridgeagent.Agent.run":               "bridge/src/yow_bridge/application.py#Application.run",
	"bridgeagent.Agent.progress":          "bridge/src/yow_bridge/application.py#Application.progress",
	"bridgeagent.Agent.execute":           "bridge/src/yow_bridge/application.py#Application.execute",
	"bridgeagent.Agent.readConfiguration": "bridge/src/yow_bridge/application.py#Application.read_configuration",
	"bridgeagent.Agent.keep":              "bridge/src/yow_bridge/application.py#Application.artifact",
	"bridgeagent.Agent.Close":             "bridge/src/yow_bridge/__main__.py#run",

	// pkg/yow/bridge/client (bridgeclient)
	"bridgeclient.serverURL":      "bridge/src/yow_bridge/__main__.py#server_url",
	"bridgeclient.Exchange":       "bridge/src/yow_bridge/__main__.py#exchange",
	"bridgeclient.Load":           "bridge/src/yow_bridge/__main__.py#main",
	"bridgeclient.Client.Stop":    "bridge/src/yow_bridge/__main__.py#run",
	"bridgeclient.Client.Run":     "bridge/src/yow_bridge/__main__.py#run",
	"bridgeclient.Client.network": "bridge/src/yow_bridge/__main__.py#network",

	// pkg/yow/bridge/scale (scale)
	"scale.Session.CompleteSetup": "bridge/src/yow_bridge/models/session.py#ScaleSession.complete_setup",
	"scale.Session.owner":         "bridge/src/yow_bridge/models/session.py#ScaleSession.owner",
	"scale.Session.ReadServer":    "bridge/src/yow_bridge/models/session.py#ScaleSession.read_server",
	"scale.Hostname":              "bridge/src/yow_bridge/models/session.py#hostname",
	"scale.Session.SetServer":     "bridge/src/yow_bridge/models/session.py#ScaleSession.set_server",
	"scale.Session.ReadWifi":      "bridge/src/yow_bridge/models/session.py#ScaleSession.read_wifi",
	"scale.Session.ConnectWifi":   "bridge/src/yow_bridge/models/session.py#ScaleSession.connect_wifi",
	"scale.Session.SetTime":       "bridge/src/yow_bridge/models/session.py#ScaleSession.set_time",
	"scale.Cancelled":             "bridge/src/yow_bridge/application.py#Application.run",
	"scale.OutcomeUnknown":        "bridge/src/yow_bridge/application.py#Application.run",
	"scale.Describe":              "bridge/src/yow_bridge/application.py#Application.error",
	"scale.capabilitiesOf":        "bridge/src/yow_bridge/models/session.py#ScaleSession.capabilities",
	"scale.warningFor":            "bridge/src/yow_bridge/models/session.py#ScaleSession.connection_warning",
	"scale.Session.current":       "bridge/src/yow_bridge/models/session.py#ScaleSession.require_identity",
	"scale.Session.supported":     "bridge/src/yow_bridge/models/session.py#ScaleSession.require_probe",
	"scale.Session.Identity":      "bridge/src/yow_bridge/models/session.py#ScaleSession.public_identity",
	"scale.Session.Secret":        "bridge/src/yow_bridge/application.py#Application.execute",
	"scale.Session.Export":        "bridge/src/yow_bridge/models/session.py#ScaleSession.export",
	"scale.timestamp":             "bridge/src/yow_bridge/models/session.py#timestamp",
	"scale.models":                "bridge/src/yow_bridge/models/registry.py#MODELS",
	"scale.classicModelFor":       "bridge/src/yow_bridge/models/registry.py#classic_model_for",
	"scale.Session.Install":       "bridge/src/yow_bridge/models/session.py#ScaleSession.install",
	"scale.Frame":                 "bridge/src/yow_bridge/models/protocol.py#Frame",
	"scale.Frame.TLVs":            "bridge/src/yow_bridge/models/protocol.py#Frame.tlvs",
	"scale.Frame.Value":           "bridge/src/yow_bridge/models/protocol.py#Frame.value",
	"scale.EncodeTLV":             "bridge/src/yow_bridge/models/protocol.py#tlv",
	"scale.Encode":                "bridge/src/yow_bridge/models/protocol.py#encode",
	"scale.Decoder":               "bridge/src/yow_bridge/models/protocol.py#Decoder",
	"scale.Decoder.Feed":          "bridge/src/yow_bridge/models/protocol.py#Decoder.feed",
	"scale.SerialDecoder":         "bridge/src/yow_bridge/models/protocol.py#SerialDecoder",
	"scale.SerialDecoder.Feed":    "bridge/src/yow_bridge/models/protocol.py#SerialDecoder.feed",
	"scale.SerialPacket":          "bridge/src/yow_bridge/models/protocol.py#serial_packet",
	"scale.decodeProbe":           "bridge/src/yow_bridge/models/protocol.py#decode_probe",
	"scale.DefaultTimings":        "bridge/src/yow_bridge/models/session.py#CLASSIC_PROBE_FIRST_TIMEOUT",
	"scale.Session":               "bridge/src/yow_bridge/models/session.py#ScaleSession",
	"scale.Session.Receive":       "bridge/src/yow_bridge/models/session.py#ScaleSession.receive",
	"scale.Session.Disconnected":  "bridge/src/yow_bridge/models/session.py#ScaleSession.disconnected",
	"scale.Session.send":          "bridge/src/yow_bridge/models/session.py#ScaleSession.send",
	"scale.Session.wait":          "bridge/src/yow_bridge/models/session.py#ScaleSession.wait",
	"scale.Session.request":       "bridge/src/yow_bridge/models/session.py#ScaleSession.request",
	"scale.Session.Probe":         "bridge/src/yow_bridge/models/session.py#ScaleSession.probe",
	"scale.Backend":               "bridge/src/yow_bridge/transports/__init__.py#backend",
	"scale.wppServices":           "bridge/src/yow_bridge/transports/ble.py#WPP_SERVICES",
	"scale.ScaleCandidate":        "bridge/src/yow_bridge/transports/ble.py#scale_candidate",
	"scale.MaxWriteForMTU":        "bridge/src/yow_bridge/transports/ble.py#Backend.connect",

	// pkg/yow/bridge/ble (bridgeble)
	"bridgeble.Central.Scan":       "bridge/src/yow_bridge/transports/ble.py#Backend.scan",
	"bridgeble.Central.Connect":    "bridge/src/yow_bridge/transports/ble.py#Backend.connect",
	"bridgeble.Central.findWPP":    "bridge/src/yow_bridge/transports/ble.py#find_wpp",
	"bridgeble.Central.open":       "bridge/src/yow_bridge/transports/ble.py#Backend.connect",
	"bridgeble.BlueZ.Scan":         "bridge/src/yow_bridge/transports/ble.py#Backend.scan",
	"bridgeble.BlueZ.Connect":      "bridge/src/yow_bridge/transports/ble.py#Backend.connect",
	"bridgeble.findCharacteristic": "bridge/src/yow_bridge/transports/ble.py#find_wpp",
	"bridgeble.PairingPolicy":      "bridge/src/yow_bridge/transports/bluez.py#PairingAgent",
	"bridgeble.Adapter":            "bridge/src/yow_bridge/transports/bluez.py#BlueZ.adapter",
	"bridgeble.BlueZ.call":         "bridge/src/yow_bridge/transports/bluez.py#BlueZ.call",
	"bridgeble.BlueZ.prepare":      "bridge/src/yow_bridge/transports/bluez.py#BlueZ.prepare_ble",
	"bridgeble.BlueZ.pair":         "bridge/src/yow_bridge/transports/bluez.py#BlueZ.pair",
	"bridgeble.BlueZ.agent":        "bridge/src/yow_bridge/transports/bluez.py#BlueZ.agent",
	"bridgeble.BlueZ.notifyMTU":    "bridge/src/yow_bridge/transports/bluez.py#BlueZ.notify_mtu",

	// pkg/yow/bridge/classic (bridgeclassic)
	"bridgeclassic.Backend.Scan":                    "bridge/src/yow_bridge/transports/classic_linux.py#Backend.scan",
	"bridgeclassic.scan.report":                     "bridge/src/yow_bridge/transports/classic_macos.py#Backend.remember",
	"bridgeclassic.isScale":                         "bridge/src/yow_bridge/transports/classic_linux.py#scale_candidate",
	"bridgeclassic.Backend.Connect":                 "bridge/src/yow_bridge/transports/classic_linux.py#Backend.connect",
	"bridgeclassic.link.read":                       "bridge/src/yow_bridge/transports/classic_linux.py#Transport.read",
	"bridgeclassic.link.Write":                      "bridge/src/yow_bridge/transports/classic_linux.py#Transport.write",
	"bridgeclassic.link.Close":                      "bridge/src/yow_bridge/transports/classic_linux.py#Transport.close",
	"scale.ClassicModel":                            "bridge/src/yow_bridge/transports/classic_linux.py#candidate_model",
	"bridgeclassic.BlueZ.Scan":                      "bridge/src/yow_bridge/transports/classic_linux.py#Backend.scan",
	"bridgeclassic.BlueZ.Open":                      "bridge/src/yow_bridge/transports/classic_linux.py#Backend.connect",
	"bridgeclassic.serialConn.NewConnection":        "bridge/src/yow_bridge/transports/classic_linux.py#Profile.NewConnection",
	"bridgeclassic.serialConn.RequestDisconnection": "bridge/src/yow_bridge/transports/classic_linux.py#Profile.RequestDisconnection",
	"bridgeclassic.serialConn.Release":              "bridge/src/yow_bridge/transports/classic_linux.py#Profile.Release",
	"bridgeclassic.serialConn.Close":                "bridge/src/yow_bridge/transports/classic_linux.py#Transport.close",
	"bridgeclassic.serialConn.watchBus":             "bridge/src/yow_bridge/transports/classic_linux.py#Transport.watch_bus",

	// pkg/yow/patch (patch)
	"patch.Checker.Inspect":       "bridge/src/yow_bridge/firmware/__init__.py#inspect",
	"patch.Checker.inspectLegacy": "bridge/src/yow_bridge/firmware/__init__.py#inspect",
	"patch.Checker.inspectWBS13":  "bridge/src/yow_bridge/firmware/__init__.py#inspect_wbs13",
	"patch.Checker.inspectWBS05S": "bridge/src/yow_bridge/firmware/__init__.py#inspect_wbs05s",
	"patch.Checker.Apply":         "bridge/src/yow_bridge/firmware/__init__.py#apply",
	"patch.blocked":               "bridge/src/yow_bridge/firmware/__init__.py#BLOCKED",
	"patch.stockProfiles":         "bridge/src/yow_bridge/firmware/__init__.py#STOCK_PROFILES",

	// pkg/yow/profile (yowprofile)
	"yowprofile.Profiles":    "server/ts/models.ts#SCALE_MODELS",
	"yowprofile.ParseRecord": "server/ts/app.ts#parseDeviceRecord",
	"yowprofile.pinWS50":     "bridge/src/yow_bridge/firmware/recipes/WBS02.json#outputSha256",
	"yowprofile.pinWS30":     "bridge/src/yow_bridge/firmware/recipes/WBS03.json#outputSha256",
	"yowprofile.pinWBS04":    "bridge/src/yow_bridge/firmware/recipes/WBS04.json#outputSha256",
	"yowprofile.pinWBS05":    "bridge/src/yow_bridge/firmware/recipes/WBS05.json#outputSha256",
	"yowprofile.pinWBS05S":   "bridge/src/yow_bridge/firmware/recipes/WBS05S.json#outputSha256",
	"yowprofile.pinWBS06":    "bridge/src/yow_bridge/firmware/recipes/WBS06.json#outputSha256",
	"yowprofile.pinWBS13":    "bridge/src/yow_bridge/firmware/recipes/WBS13.json#outputSha256",

	// pkg/yow/bridge/firmware (bridgefirmware)
	"bridgefirmware.Worker.lookup": "server/ts/withings_protocol.ts#lookupWithingsFirmware",

	// pkg/withings/model (devicemodel)
	"devicemodel.Models":       "server/ts/models.ts#SCALE_MODELS",
	"devicemodel.MeasureTypes": "server/ts/metrics.ts#METRICS",
	"devicemodel.MetricValue":  "server/ts/metrics.ts#metricValue",

	// pkg/withings/proto (scaleproto)
	"scaleproto.BatteryLevel":       "server/ts/scale_api.ts#batteryLevel",
	"scaleproto.ZoneTriplet":        "server/ts/scale_api.ts#zoneTriplet",
	"scaleproto.AgeFromBirthDate":   "server/ts/scale_api.ts#ageFromDOB",
	"scaleproto.NewRosterEntry":     "server/ts/scale_api.ts#rosterEntries",
	"scaleproto.bodyTypeMask":       "server/ts/body_type.ts#bodyTypeMask",
	"scaleproto.ScreenIDs":          "server/ts/screens.ts#screenIds",
	"scaleproto.ScreenChoice":       "server/ts/screens.ts#screenChoice",
	"scaleproto.ShownScreens":       "server/ts/screens.ts#shownScreens",
	"scaleproto.SessionRefusal":     "server/ts/scale_api.ts#newSession",
	"scaleproto.ScreenReply":        "server/ts/scale_api.ts#fixture",
	"scaleproto.ParseEvent":         "server/ts/scale_api.ts#event",
	"scaleproto.validateMetricJSON": "server/ts/metrics.ts#validateMetricJson",
	"scaleproto.integer":            "server/ts/scale_api.ts#integer",
	"scaleproto.ParseMeasure":       "server/ts/scale_api.ts#parseGroups",

	// pkg/withings/backend (scalebackend)
	"scalebackend.ApplyCapture":   "server/ts/app.ts#fetchAndApplyProfile",
	"scalebackend.captured.setup": "server/ts/scale_api.ts#setupSettings",
	"scaleproto.OverlayRoster":    "server/ts/scale_api.ts#rosterEntries",

	// pkg/withings/api, capture and capturecheck: the yow-capture worker and its checks
	"scalecapture.Worker.capture": "server/ts/withings_protocol.ts#captureWithingsSession",
	"capturecheck.Users":          "server/ts/app.ts#parseCapture",
	"capturecheck.Roster":         "server/ts/app.ts#validatedRoster",
	"capturecheck.Fixture":        "server/ts/app.ts#validatedFixture",
	"capturecheck.screenLists":    "server/ts/app.ts#fetchAndApplyProfile",
	"capturecheck.Settings":       "server/ts/app.ts#captureSettings",

	// pkg/yow/bridge/proto (bridgeproto)
	"bridgeproto.BridgeMessage":    "bridge/src/yow_bridge/application.py#Application.emit",
	"bridgeproto.commands":         "contracts/bridge/v1/commands.json#commands",
	"bridgeproto.Private":          "server/ts/bridge.ts#privateResults",
	"bridgeproto.Event.Operation":  "server/ts/bridge.ts#message",
	"bridgeproto.DeriveCredential": "server/ts/bridge.ts#exchange",
	"bridgeproto.RunID":            "server/ts/bridge.ts#bridgeRunId",
}
