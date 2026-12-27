# Plan: Bluetooth diagnostics for scales

**Status: proposed.** No tool has been built or tried on hardware.

Build `dexafix-scale-diag`, a standalone Go command that collects the most
diagnostic information a selected scale exposes through its supported,
read-only Bluetooth interfaces. Use the existing Withings Body Smart (WBS13)
code and stock firmware 1311 as the reference implementation, not as the only
supported target. Other scale models and firmware, including YOW builds, get
separate profiles and hardware checks.

## Where it goes

Put the command in `bridge/cmd/dexafix-scale-diag/` so it builds separately
from the desktop bridge but can reuse the `bridge/internal/radio` adapters.
It is CLI-only, with no GUI or Gio dependency. Reuse shared packages from the
root module where they fit: BLE transport and WPP framing in `pkg/yow/bridge`,
and model profiles in `pkg/yow/profile`. Give the command an interface limited
to approved diagnostic reads rather than access to the full setup session.
Do not reuse a probe that also requests a device secret just to get identity.
Start hardware verification on Linux with BlueZ. Keep
Windows and macOS support provisional until each radio path is tested.

The command needs no running DexaFix instance, bridge invitation, database,
or internet connection. Do not add a server endpoint or expose the diagnostics
through the browser. Do not send commands that change settings, consume stored
readings, reboot, reset or flash the scale.

## Collection and reporting

Scan briefly, let the operator select one device explicitly, and confirm the
model and firmware before selecting a diagnostic profile. Fail closed on an
unknown profile: report basic discovery information but send no model-specific
requests. Use the scale's normal pairing and access controls.

Keep scanning, deadlines, report formatting and certificate parsing shared.
Put the supported transport and diagnostic operations in a profile keyed by
model and firmware. A new scale should need a profile and fixtures, not a fork
of the command. Do not send WBS13 operations to another model as a fallback.
Each allow-listed operation names its source, expected reply format and size
limit, and why it does not change device state.
Start with identity and firmware versions. Add other categories only where the
profile documents the corresponding read and hardware confirms it:

| Category | Candidate data |
| --- | --- |
| Device and link | Model, hardware and firmware versions, BLE signal strength and service availability |
| Device health | Battery, charging state, and documented non-sensitive fault or status codes |
| Diagnostics | Documented self-test results and counters that can be read without starting a self-test or clearing state |
| Public certificate | Certificate metadata and optional local PEM export, subject to the gate below |

Serialize reads and set a per-read deadline, a whole-session deadline and a
response-size limit. Preserve results already collected when an optional read
fails. In the summary and versioned JSON report, mark each item as collected,
unsupported, denied, timed out, or invalid. Distinguish a partial capture from
a failure to identify or connect to the scale.

Default reports mask persistent device identifiers and omit raw replies,
network names, household profiles, health readings and credentials. Use only
parsed, allow-listed fields in reports and errors. Keep captures local, and
write requested files with owner-only permissions where supported. Do not
overwrite existing files.

## Public certificate from bank `0x12B`

The [YourOwnWeigh WBS13 v1311 README][wbs13] is the starting reference for
this model. Treat `0x12B` as a candidate source location, not as permission to
read the bank. Verify whether the supported diagnostic interface exposes a
**certificate-only export** for that location on this exact firmware. A bank
reference alone is not evidence of such an interface.

If supported, request only the public X.509 certificate object. Parse it with
Go's `crypto/x509`, reject malformed or extra data, and report a SHA-256
fingerprint and validity dates. On explicit request, export only the parsed
certificate as PEM. Parsing does not establish that the certificate is trusted.
Treat its subject and serial number as device-identifying data; leave them out
of the default report.

If the interface cannot return the certificate on its own, reports access
denied, or requires a raw bank read, record the certificate as unavailable.
Do not dump the bank, extract private keys or session secrets, or use the
certificate to authenticate to a service. A public certificate already supplied
by the operator can be inspected offline, but must be marked as file-sourced,
not as collected over Bluetooth.

## Implementation and acceptance

1. **Confirm the profile.** Pin the upstream reference, record which reads are
   supported on WBS13 v1311, and resolve whether its certificate export meets
   the gate above. Leave unverified operations out of the allow-list.
2. **Build the command.** Implement explicit device selection, the bounded
   session, typed results and local reports. Add certificate export only if
   phase 1 confirms a supported certificate-only path.
3. **Test without a radio.** Use a fake transport and synthetic replies. Check
   that an unknown firmware sends no profile requests, optional failures preserve
   earlier results, cancellation closes the link, and unexpected bytes are not
   written or logged. Exercise the certificate parser with synthetic certificates,
   malformed data and trailing data. Confirm the command builds separately and
   adds no Bluetooth dependency to the server module.
4. **Verify on a real scale.** Run twice on an authorized WBS13 v1311 and record
   the firmware, host OS, and per-item outcomes in a redacted report. Check that
   setup and normal weighing still work afterward. If the certificate is
   exported, compare its fingerprint with an independent authorized reference
   where available. Record unavailable items as such; a simulator result is not
   evidence of access on hardware.
5. **Add the WBS08 Body Scan.** Use the available WBS08 as the first hardware
   target if a WBS13 is not available. Record its firmware version and verify
   its own diagnostic reads before enabling a profile. Check certificate
   support separately; do not assume bank `0x12B` has the same meaning on the
   WBS08. Confirm both models use the same command and report format once both
   have been tested.

### Coordinate the WBS08 hardware run

Build the command and finish the simulator checks before asking for the scale.
Agree on the test and tell the operator when ready. **Do not start a Bluetooth
scan or connection until the operator explicitly confirms that the WBS08 is in
lookup mode.** If the window closes, stop and wait for confirmation before
trying again. The first run should only confirm discovery and identity. Review
those results together before enabling any additional diagnostic reads.

[wbs13]: https://github.com/yourownweigh/YourOwnWeigh/blob/main/firmware/wbs13/v1311/README.md
