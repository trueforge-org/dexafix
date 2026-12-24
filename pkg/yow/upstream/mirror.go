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
	"bridge/src/yow_bridge/firmware/__init__.py",
	"bridge/src/yow_bridge/firmware/recipes/WBS02.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS03.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS04.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS05.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS05S.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS06.json",
	"bridge/src/yow_bridge/firmware/recipes/WBS13.json",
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
	"bridgeproto.commands":         "contracts/bridge/v1/commands.json#commands",
	"bridgeproto.Private":          "server/ts/bridge.ts#privateResults",
	"bridgeproto.Event.Operation":  "server/ts/bridge.ts#message",
	"bridgeproto.DeriveCredential": "server/ts/bridge.ts#exchange",
	"bridgeproto.RunID":            "server/ts/bridge.ts#bridgeRunId",
}
