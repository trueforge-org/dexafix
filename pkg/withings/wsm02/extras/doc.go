// Package matextras is the pure protocol code of the extras a patched Withings Sleep mat (WSM02)
// adds to its sync: the Wi-Fi and Bluetooth key changes with their signed outcome reports, the UDP
// control packets (check-in request, Bluetooth wake, calibration), the snoring clips, the firmware
// update over Wi-Fi and the data of the sleep-state pushes. The live frames and the command headers
// are in matlive. It does no I/O and imports the standard library and matlive only.
//
// The wire contract is in docs/developer/38-wsm02-extras-protocol.md. It comes from OpenThings
// (MIT), read from its code and not tried on a mat by DexaFix.
package matextras

// The lowest firmware build of each extra. The builds are those of the patched firmware, which the
// mat reports as currentfw.
const (
	BuildReboot        = 103 // the reboot and ble commands, and updates over Wi-Fi
	BuildLive          = 104 // the live stream and the calibration limits
	BuildSleepPush     = 105 // events 76 and 77
	BuildPushEvidence  = 106 // JSON data on events 76 and 77
	BuildClips         = 109 // snoring clips
	BuildBluetoothWake = 112 // control operation 6
	BuildKeyChange     = 114 // 112 and 113 take the header but do not work
	BuildAdminKey      = 115 // the mat derives the key of the proofs itself
	BuildWifiChange    = 119 // 115 and 116 have faults that 119 fixes
	BuildCheckIn       = 116 // control operation 7
	BuildPartnerLimits = 125 // partner ratio and weight, and entry limits above 8 mmHg
)

// The patched builds are 100 to 999.
const (
	buildFirstPatched   = 100
	buildFirstUnpatched = 1000
)

// UploadType is the "type" of the /maint upload that carries clips and outcome reports.
const UploadType = 9

// AtLeast reports whether build is a patched build (100 to 999) of at least min. The stock image
// (6201) is never one.
func AtLeast(build, min int) bool {
	return build >= buildFirstPatched && build < buildFirstUnpatched && build >= min
}
