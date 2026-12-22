package upstream

// MirrorPrefix starts the comment that marks a Go symbol as mirroring YOW code: a line
// "// yow:mirror <yow path>#<symbol>" in its doc comment. Only packages under pkg/yow may carry it.
const MirrorPrefix = "yow:mirror "

// Files are the YOW files (relative to the repository root, at Commit) that Go code mirrors or
// that this package copies. Every path of Mirror is in this list, and UPSTREAM.md names each one.
var Files = []string{
	"LICENSE",
	"bridge/src/yow_bridge/__main__.py",
	"bridge/src/yow_bridge/application.py",
	"bridge/src/yow_bridge/models/session.py",
	"bridge/src/yow_bridge/simulation.py",
	"contracts/bridge/v1/README.md",
	"contracts/bridge/v1/command.schema.json",
	"contracts/bridge/v1/commands.json",
	"contracts/time/v1/README.md",
	"contracts/time/v1/vectors.json",
	"contracts/withings/README.md",
	"contracts/withings/ws30-baseline.sanitized.json",
	"server/static/firmware.js",
	"server/ts/app.ts",
	"server/ts/bridge.ts",
	"server/ts/bridge_node.ts",
	"server/ts/metrics.ts",
	"server/ts/models.ts",
	"server/ts/recognition.ts",
	"server/ts/scale_api.ts",
	"server/ts/screens.ts",
	"server/ts/withings_capture.ts",
	"server/ts/withings_protocol.ts",
	"server/ts/ws30_md5.ts",
	"tools/capture_wbs13_http.py",
	"tools/capture_ws30_http.py",
}

// Mirror maps a Go symbol ("<package name>.<Symbol>", or "<package name>.<Type>.<Method>") to the YOW
// function it follows ("<yow path>#<function>"). A test keeps it equal to the yow:mirror comments.
var Mirror = map[string]string{
	// pkg/yow/bridge/backend (bridgebackend)
	"bridgebackend.Broker.Invite":      "server/ts/bridge.ts#invitation",
	"bridgebackend.Broker.Exchange":    "server/ts/bridge.ts#exchange",
	"bridgebackend.Broker.Authorize":   "server/ts/bridge.ts#helperAuthorized",
	"bridgebackend.Broker.Command":     "server/ts/bridge.ts#command",
	"bridgebackend.Broker.handle":      "server/ts/bridge.ts#message",
	"bridgebackend.Broker.Revoke":      "server/ts/bridge.ts#revoke",
	"bridgebackend.Broker.ServeBridge": "server/ts/bridge.ts#prepareHelper",

	// pkg/yow/common (yowcommon)
	"yowcommon.CanonicalMAC":      "server/ts/scale_api.ts#canonicalMac",
	"yowcommon.SameHex":           "server/ts/scale_api.ts#sameHex",
	"yowcommon.Models":            "server/ts/models.ts#SCALE_MODELS",
	"yowcommon.Lookup":            "server/ts/models.ts#scaleModel",
	"yowcommon.IsBodyPlus":        "server/ts/models.ts#isBodyPlus",
	"yowcommon.MeasureTypes":      "server/ts/metrics.ts#METRICS",
	"yowcommon.MetricValue":       "server/ts/metrics.ts#metricValue",
	"yowcommon.HasValue":          "server/ts/metrics.ts#hasValue",
	"yowcommon.AppendsLocalUsers": "server/ts/scale_api.ts#APPENDS_LOCAL_USERS",
	"yowcommon.ParseRecord":       "server/ts/app.ts#parseDeviceRecord",

	// pkg/yow/scale/proto (scaleproto)
	"scaleproto.ParseForm":        "server/ts/scale_api.ts#parameters",
	"scaleproto.Route":            "server/ts/scale_api.ts#handleScaleRequest",
	"scaleproto.BatteryLevel":     "server/ts/scale_api.ts#batteryLevel",
	"scaleproto.NewCode":          "server/ts/scale_api.ts#randomHex",
	"scaleproto.OnceReply":        "server/ts/scale_api.ts#once",
	"scaleproto.LoginHash":        "server/ts/scale_api.ts#newSession",
	"scaleproto.LoginShapeOK":     "server/ts/scale_api.ts#newSession",
	"scaleproto.VerifyLogin":      "server/ts/scale_api.ts#newSession",
	"scaleproto.MD5Hex":           "server/ts/ws30_md5.ts#ws30MD5",
	"scaleproto.ZoneTriplet":      "server/ts/scale_api.ts#zoneTriplet",
	"scaleproto.BirthTime":        "server/ts/scale_api.ts#birthTime",
	"scaleproto.AgeFromBirthDate": "server/ts/scale_api.ts#ageFromDOB",
	"scaleproto.NewRosterEntry":   "server/ts/scale_api.ts#rosterEntries",
	"scaleproto.ScreenIDs":        "server/ts/screens.ts#screenIds",
	"scaleproto.ScreenChoice":     "server/ts/screens.ts#screenChoice",
	"scaleproto.ShownScreens":     "server/ts/screens.ts#shownScreens",
	"scaleproto.SessionReply":     "server/ts/scale_api.ts#newSession",
	"scaleproto.DeleteReply":      "server/ts/scale_api.ts#deleteSession",
	"scaleproto.SessionRefusal":   "server/ts/scale_api.ts#newSession",
	"scaleproto.ScreenReply":      "server/ts/scale_api.ts#fixture",
	"scaleproto.SummaryReply":     "server/ts/scale_api.ts#fixture",
	"scaleproto.WeatherReply":     "server/ts/scale_api.ts#fixture",
	"scaleproto.QueryReply":       "server/ts/scale_api.ts#wbs13Query",
	"scaleproto.ParseEvent":       "server/ts/scale_api.ts#event",
	"scaleproto.EventReply":       "server/ts/scale_api.ts#event",
	"scaleproto.ParseMeasure":     "server/ts/scale_api.ts#parseGroups",
	"scaleproto.MeasureReply":     "server/ts/scale_api.ts#measure",
	"scaleproto.Frame":            "tools/capture_wbs13_http.py#response_bytes",
	"scaleproto.FrameAt":          "tools/capture_wbs13_http.py#response_bytes",

	// pkg/yow/scale/backend (scalebackend)
	"scalebackend.Service.RefreshReference": "server/ts/recognition.ts#refreshRecognitionWeight",
	"scalebackend.call.closeSession":        "server/ts/scale_api.ts#deleteSession",
	"scalebackend.Service.Handle":           "server/ts/scale_api.ts#handleScaleRequest",
	"scalebackend.call.newSession":          "server/ts/scale_api.ts#newSession",
	"scalebackend.call.measure":             "server/ts/scale_api.ts#measure",
	"scalebackend.call.requireSession":      "server/ts/scale_api.ts#requireDeviceSession",
	"scalebackend.ApplyCapture":             "server/ts/app.ts#fetchAndApplyProfile",
	"scalebackend.ForgetCaptured":           "server/ts/scale_api.ts#rosterEntries",
	"scaleproto.OverlayRoster":              "server/ts/scale_api.ts#rosterEntries",

	// pkg/yow/scale/api, capture and capturecheck: the yow-capture worker and its checks
	"scaleapi.CaptureFirmware":    "server/ts/withings_protocol.ts#captureWithingsSession",
	"scalecapture.Origin":         "server/ts/withings_capture.ts#WITHINGS_ORIGIN",
	"scalecapture.Worker.capture": "server/ts/withings_protocol.ts#captureWithingsSession",
	"scalecapture.Worker.post":    "server/ts/withings_capture.ts#withingsPost",
	"scalecapture.replyBody":      "server/ts/withings_capture.ts#withingsPost",
	"capturecheck.Users":          "server/ts/app.ts#parseCapture",
	"capturecheck.Roster":         "server/ts/app.ts#validatedRoster",
	"capturecheck.Fixture":        "server/ts/app.ts#validatedFixture",
	"capturecheck.Settings":       "server/ts/app.ts#captureSettings",
	"capturecheck.Check":          "server/ts/app.ts#fetchAndApplyProfile",

	// pkg/yow/bridge/proto (bridgeproto)
	"bridgeproto.Commands":           "server/ts/bridge.ts#BRIDGE_COMMANDS",
	"bridgeproto.Private":            "server/ts/bridge.ts#privateResults",
	"bridgeproto.ValidateParameters": "contracts/bridge/v1/command.schema.json#parameters",
	"bridgeproto.ParseEvent":         "server/ts/bridge.ts#message",
	"bridgeproto.Event.Operation":    "server/ts/bridge.ts#message",
	"bridgeproto.Event.Enrolment":    "bridge/src/yow_bridge/application.py#execute",
	"bridgeproto.Hash":               "server/ts/bridge.ts#bridgeHash",
	"bridgeproto.DeriveCredential":   "server/ts/bridge.ts#exchange",
	"bridgeproto.BearerCredential":   "server/ts/bridge.ts#helperAuthorized",
	"bridgeproto.RunID":              "server/ts/bridge.ts#bridgeRunId",
}
