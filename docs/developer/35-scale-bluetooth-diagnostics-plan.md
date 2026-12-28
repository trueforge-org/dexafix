# Plan: Bluetooth diagnostics for scales

**Status: discovery, standard GATT inspection and the in-memory WBS13 debug
dump are implemented.** The `scan` command reports BLE candidates without
connecting. The `inspect` command has BlueZ (Linux) and CoreBluetooth (macOS)
backends. A macOS hardware run with one WBS08 connected and found neither the
standard Device Information nor Battery service. A repeat with the scale
unpaired gave the same result. These runs do not rule out macOS caching or
changes across firmware versions. Windows inspection and model-specific reads
are pending. An advertised model hint is not confirmed identity. The macOS
`dump` path uses the bridge's TinyGo WPP connection, not the native
CoreBluetooth inspector. The CLI builds on macOS with cgo, and a macOS run
against a WBS08 Body Scan (bootloader 12, firmware 3201, factory-state 0)
returned an accepted one-section dump after explicit confirmation of the
WBS13 prerequisite mismatch: 8429 bytes, 133 chunks, 84 records and 2 bank
markers. That validates framing only, not WBS13 semantics or content. A second
macOS run with the recognized WBS08 profile auto-matched and returned the same
framing counts; `--raw-output` created the capture file, and `--reset-mask`
acknowledged the zero-mask reset. The raw file's contents have not been
checked by the tool or docs yet.

## Sleep mat discovery and identity

The standalone diagnostic CLI also supports `scan --all`, `gatt-layout`,
`inspect --sleep` and `probe`. The [Sleep workflows](../research/firmware-analysis/wsm02/6201/11-bridge-research.md#choose-the-diagnostic-workflow)
separate initial onboarding candidates from authentication-required
responses. `inspect --sleep` reads only allow-listed Sleep metadata
on Linux and macOS. It reports lengths, known semaphore states and
validated service-data flags and format, never the identifier. See [the WSM02 Bluetooth procedure](../research/firmware-analysis/wsm02/6201/11-bridge-research.md)
for the Mac build command, selection, service UUIDs and evidence limits.
The default scan includes Sleep hints. `--all` bypasses candidate filtering
for a local scan, not identifier redaction or device selection. Layout
lists metadata only. The explicit `probe` operation shares the dump
prerequisite identity exchange, skips sensitive fields and stops before
any scale-specific operation. It does not make WSM02 a dump profile.

## Original scope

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
Do not reuse a probe that also requests a device secret just to get identity
for inspection. The documented identity exchange used by `probe` and the dump
prerequisite check is the exception: it
parses past the identity reply's secret and never reports or stores it.
macOS support is required for the first WBS08 hardware check: the available
scale is tested from a Mac. Keep the Linux BlueZ path as an additional backend.
Do not claim hardware support on any platform until its radio path is tested.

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
Start with standard BLE Device Information and Battery characteristics on an
explicitly selected scale. The standard reads are independent of any WPP
firmware profile. Report missing services and characteristics as unsupported;
never fall back to the setup probe or to undocumented requests. Some operating
systems may initiate pairing when a protected characteristic is read. Require
explicit consent for that possibility; the command never initiates pairing
itself or accepts pairing prompts on the operator's behalf. Add model-specific
categories only where the profile documents the corresponding
read and hardware confirms it:

| Category | Candidate data |
| --- | --- |
| Device and link | Model, hardware and firmware versions, BLE signal strength and service availability |
| Device health | Battery, charging state, and documented non-sensitive fault or status codes |
| Diagnostics | Documented self-test results and counters that can be read without starting a self-test or clearing state |
| Public certificate | Certificate metadata and optional local PEM export, subject to the gate below |

For the WBS08, the longer-term goal is a supported debug dump. First identify
which diagnostic entry, if any, is documented for the exact firmware and what
data it exposes. Use the same BLE/WPP transport as the WBS13 reference for
any documented Withings diagnostic operation, not standard GATT as a
substitute. An advertised Withings service does not confirm a diagnostic
interface. Keep collecting supported read-only fields even when a debug dump
is unavailable.

The `dump` command first sends the documented read-only WBS13 identity probe
over the same BLE/WPP connection. It selects a recognized dump profile from the
probed name, bootloader and firmware:

- WBS13: name `Body Smart`, bootloader `2`, firmware `1311`, with factory-state
  TLV `0x012C = 1` checked as the documented factory-new reference.
- WBS08: name `Body Scan`, bootloader `12`, firmware `3201`. Factory-state is
  device state and is reported, not required, so `0` or an absent TLV does not
  prompt.

If a recognized profile passes its checks, Dump continues without prompting.
If no profile matches, a required check mismatches, or the probe cannot be
read, it lists the safe differences and prompts whether to continue; default
No. Declining exits without sending the mask request. After confirmation it
sends the debug-mask request followed by the read-all request. It validates
every section's declared length, accumulates every section, requires an empty
end marker, handles WPP error frames explicitly and counts records and bank
markers. The response stays in memory unless the operator explicitly passes
`--raw-output PATH`: that writes accepted sections to a new owner-only file
using the `DXFDUMP1` container (8-byte magic, big-endian section count, then
big-endian length and exact bytes per section). Raw capture is never printed to
stdout and may contain identifiers, session secrets or other raw dump data.

The mask request may leave debug state changed. Passing `--reset-mask` sends
the zero mask (`0x0117`, TLV `0x011E = 0`) on the same connection after the
dump attempt once the initial mask was sent, including after a rejection or
error, with a fresh 5s timeout. An acknowledged reset means the zero mask was
acknowledged, not that the original debug state was verified; a missing
acknowledgement is reported and exits nonzero.

The upstream README describes the record-selection mask `0x7FFF` and an
exclusion table as the firmware's dump-handler and filter behaviour. It does not
state that the client sends those values; this command does not apply that
filter itself.

Serialize reads and set a per-read deadline, a whole-session deadline and a
response-size limit. Preserve results already collected when an optional read
fails. In the summary and versioned JSON report, mark each item as collected,
unsupported, denied, timed out, or invalid. Distinguish a partial capture from
a failure to identify or connect to the scale. With `inspect --verbose`,
timed progress goes to stderr, including the radio backend, selection, service
discovery, standard field outcomes and cleanup. The report can distinguish a
known Withings service from the standard services without sending a WPP
request. On macOS, the verbose path also reports whether the expected WBS08
or WBS13 WPP characteristic was discovered and, when available, the maximum
write length CoreBluetooth reports. This is not an ATT MTU measurement.
A field marked missing under standard GATT may still be available through
WPP. JSON on stdout is unchanged.

Default reports mask persistent device identifiers and omit raw replies,
network names, household profiles, health readings and credentials. Use only
parsed, allow-listed fields in reports and errors. `inspect --output PATH`
saves a JSON capture locally instead of printing the report to stdout. The
file includes a bounded trace of diagnostic events, even without `--verbose`.
It uses owner-only permissions where supported and refuses to overwrite an
existing file. Capture does not include raw replies or banks;
analysis of saved data is a separate step.

## Public certificate from bank `0x12B`

The [YourOwnWeigh WBS13 v1311 README][wbs13] identifies `0x12B` as the TLS
client-certificate record and explicitly excludes it from the documented
Bluetooth diagnostic dump. It does not document a separate certificate-only
export. Leave `0x12B` export unavailable unless a supported **certificate-only
export** is verified for the exact model and firmware.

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
trying again. Discovery alone need not be repeated when the bridge already
confirmed the WBS08 service. For the inspection run, select the scale from
the fresh candidate list and review the service flags before drawing any
conclusions. No standard GATT identity or battery read has been confirmed
for WBS08.

[wbs13]: https://github.com/yourownweigh/YourOwnWeigh/blob/main/firmware/wbs13/v1311/README.md
