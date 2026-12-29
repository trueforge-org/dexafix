// Package extrasbackend is the pure server-side inference for the firmware extras of a patched
// Withings Sleep mat (WSM02): the sleep-state push of builds 105 and newer, the queued X-Yow-Cmd
// check-in commands and their expiry, the Wi-Fi change offer and its signed outcome with rollback,
// the Bluetooth key rotation with its signed report and replay stamps, snoring-clip validation and
// WAV conversion, and the calibration limits of a build.
//
// Nothing here does I/O. Time comes from Options.Now, state is loaded and stored through the
// Repository interfaces, and the returned types and errors never print a Wi-Fi password or a
// Bluetooth key. The wire contract is docs/developer/38-wsm02-extras-protocol.md.
package extrasbackend
