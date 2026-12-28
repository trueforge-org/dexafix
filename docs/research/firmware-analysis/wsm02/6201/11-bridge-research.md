# WSM02 6201: Bluetooth research with the Go bridge

The first deliverable is **a repeatable identity probe, not setup**.
An operator selects one mat, connects, records its GATT layout and gets
an identity reply twice across separate connections. A WBS12 nearby
must still be recognized as a scale. No Wi-Fi credentials, account keys,
configuration, reset or firmware transfer are needed for this milestone.

This is the Bluetooth part of [W0 and W2](10-dexafix-support-requirements.md#work-packages).
The [BLE evidence](07-ble-setup.md) describes the two candidate layouts.
The [public Sleep study](../../../withings-ble-protocol-study/docs/SLEEP.md)
records **6251**, not a successful DexaFix connection to **6201**.
The procedure below has not been run on a mat.

## Before opening a connection

Use a mat you control and a machine with local Bluetooth access. Record
its current setup state without resetting it. Close any companion app
that might reconnect. Run one collector at a time: an open connection
from the first tool can make the second scan look empty. Do not remove
an existing bond just to get a clean trace. Record whether the OS was
already bonded before the attempt.

Keep the original output outside the checkout. Use a fresh directory
per run, and keep only the selected unit's observations in a fixture.
Replace device names, addresses and serials consistently. Rebuild any
binary fixture from synthetic fields rather than assuming a hex dump
has been sanitized by editing its printable strings.

## Use the existing tools first

Start with `dexafix-scale-diag`, not the setup wizard. This is the
standalone Go command in `bridge/cmd/dexafix-scale-diag`. It uses the
bridge radio without a server, invitation, browser or database. The
following commands use the current CLI syntax. Run them on the Bluetooth
host with the binary on PATH. From a source checkout, enter the separate
`bridge/` Go module and substitute `go run ./cmd/dexafix-scale-diag`
for the executable name. A remote workspace without the host Bluetooth
adapter cannot substitute for that machine.

### 1. Scan without connecting

```sh
dexafix-scale-diag scan --duration=10s --json
```

Run once with the mat not advertising if possible, then again with it
in its normal discoverable setup state. Compare the candidate counts,
model hints and RSSI at close range. Duration defaults to 5 seconds and
accepts 1–15 seconds. The command keeps at most 32 candidates. It omits
raw names and identifiers. An `unknown` hint means no model was
recognized, not proof of Sleep. Signal strength can
help locate a candidate but cannot authenticate it. If two devices are
indistinguishable, cancel rather than guessing.

#### Empty scan on macOS

An earlier five-second run on macOS returned:

```json
{"version":1,"identity":"unsupported","firmware":"unsupported","truncated":false,"devices":[]}
```

`discover` initializes both `unsupported` strings before scanning. They
are capabilities of the scan command, not a reply from a peripheral.
`truncated:false` means the report did not cut off candidates at its cap.
The old result gives no count of advertisements before filtering.

Rebuild the diagnostic binary on the Mac after updating the checkout.
An old binary in `/tmp` does not change when the source changes. From
the repository root, use a new output name to keep the previous binary:

```sh
cd bridge
go build -o /tmp/dexafix-scale-diag-new ./cmd/dexafix-scale-diag
/tmp/dexafix-scale-diag-new scan --duration=10s --json
/tmp/dexafix-scale-diag-new scan --all --duration=10s --json
```

Use that same executable for the commands below. Check Bluetooth
permission for the terminal under System Settings → Privacy & Security →
Bluetooth. Close the companion app and any other collector. Compare
both scans in the same setup state; these are separate time windows.

| Result | Next step |
| --- | --- |
| `--all` is an unknown flag | Check the binary path and rebuild from the updated source. |
| Both scans empty | Check the OS permission, adapter, advertising state and whether another app has the connection. Compare with an independent BLE scanner in a separate run. |
| Only `--all` sees devices | The adapter receives advertisements. This does not identify a mat. Compare with the mat not advertising, then look for a consistent nearby candidate. |
| `WSM02` hint or shared service present | Use the prompted commands below. Do not select by RSSI alone. |
| `truncated:true` | The report reached its device limit. Use a quieter location or the filtered scan. |

`observations` counts valid candidate callbacks, not distinct devices
or on-air packets. `devices` is deduplicated within the scan. A missing
`observations` means zero. `knownServices` contains only recognized
advertised UUIDs; `--all` removes the candidate filter, not the output
redaction. The OS may coalesce advertisements or omit a service. There
is no stable cross-scan ordinal.

### 2. Inspect standard GATT fields

On Linux (BlueZ) or macOS (CoreBluetooth), run:

```sh
dexafix-scale-diag inspect --target=prompt --allow-os-pairing \
  --duration=10s --verbose --output ./mat-a-inspect-01.json
```

1. Select the candidate number from **this** scan. The previous scan's
   number is not a persistent target. Ctrl+C cancels. Allow Bluetooth
   access for the terminal on macOS if requested.
2. The OS may ask to pair. The flag acknowledges that possibility; it
   does not establish a bond. Record the prompt, decision and outcome.
3. Keep the redacted progress on stderr separate from the JSON report.
   Use a new path for each run. The tool will not overwrite an existing
   file. To view JSON instead, replace `--output …` with `--json`.
4. Check Device Information and Battery results separately. Missing
   battery information is not a failed WPP probe. With diagnostics on,
   macOS can also check specific known WPP characteristics and the local
   write limit. This does not issue a WPP request. For a full inventory
   use `gatt-layout`.

### 3. Discover the GATT layout

```sh
dexafix-scale-diag gatt-layout --target=prompt --allow-os-pairing --json
```

Available on Linux (BlueZ) and macOS (CoreBluetooth with cgo), not
Windows. The report stops at 64 services and 256 total characteristics.
`truncated` means there was more. On macOS `incomplete` on one service
means characteristic discovery failed there, not that it has none.

This is metadata discovery, not a GATT value read. Select a candidate
from the new scan. Match service and characteristic UUIDs as pairs
using the table below. If you need unfiltered selection, add `--all`
to this command as well. If the device is ambiguous, cancel. Compare
what is advertised with what is actually discovered after connection.

### 4. Request identity only

```sh
dexafix-scale-diag probe --target=prompt --allow-os-pairing --json
```

Select the same physical mat again. Add `--all` only if needed. The
bridge looks for a known WPP characteristic and subscribes to receive
notifications. This can trigger OS pairing. The CLI writes an identity
request and closes the link without negotiating a scale MTU, changing
the debug mask, reading a dump or starting setup. A failure is not
proof of a wrong firmware version: record whether layout discovery
worked and whether the OS asked to pair. Repeat after disconnect.

Check `model`, `service`, `hardware`, `bootloader` and `firmware`. The
service identifies the transport, not the model. The probe derives a
model hint from the reply name and omits unrecognized names. A working
probe on firmware 6251 is not a 6201 result.

Both commands print indented JSON by default. `--json` makes it compact,
`--verbose` sends progress to stderr, and `--output PATH` writes JSON to
a new file instead of stdout. Do not publish unreviewed output.

### 5. Stop before the debug dump

**Do not use `dump` as a probe-only command.** The CLI refuses a Sleep
advertisement hint. The dump workflow also stops if the identity reply
names a Sleep mat. Neither check can identify an unnamed device with a
failed probe. The current diagnostic
profiles in `dump_profiles.go` are Body Smart (WBS13, BL2, 1311, factory
state 1) and Body Scan (WBS08, BL12, 3201). A matching profile can
continue automatically. On mismatch or probe failure the CLI can offer
to continue anyway. Decline that prompt. Neither path is a Sleep profile.

`dump.go` `runDumpWithOptions` first calls `probeDumpPrerequisites`, then
can send a debug-mask write (`0x0117`) and a diagnostic read (`0x0118`).
The first can change device state. `--reset-mask` requests zero, not the
previous value. `--raw-output` saves reassembled sections in `DXFDUMP1`,
not an advertisement log, GATT inventory, over-the-air capture or firmware
backup. It can contain private material. Neither option makes the dump
appropriate for WSM02. Reuse the transport and probe **before** the mask
branch as described below, not the scale debug operations.

## What the radio observations mean

Use the full UUID, not just its first eight digits. Look for each
characteristic **under its own service**. A scan reports advertisements,
not the connected GATT database. An omitted advertised UUID does not
rule out a service. Do not copy the numeric ATT handles from 6251.

| Observation | Interpretation | Next action |
| --- | --- | --- |
| `00000020-5749-5448-003f-000000000000` with `00000024-5749-5448-003f-000000000000` | Candidate model-specific WPP layout | Check characteristic properties and subscription, then request identity. |
| `00000000-0000-5749-5448-494e47530000` with `00000004-0000-5749-5448-494e47530000` | Candidate shared WPP layout; also used by WBS12 | Defer model selection until identity. Do not let table order pick the model. |
| `00000005-0000-5749-5448-494e47530000` under the shared service | A candidate WPPS characteristic, not an authenticated channel | Record properties separately. Do not send ordinary WPP frames there as a fallback. |
| Name only, unknown service, or incomplete service/characteristic pair | Not enough evidence for a protocol write | Report the missing observation and disconnect. |

## How the diagnostic paths fit together

- `bridge/internal/radio/tiny.go` checks advertised services against
  `scale.WPPServices()` on macOS and Windows. The `003f` service must be
  known there; changing the CLI label alone cannot recover a dropped
  advertisement. The shared `Central.Scan` filter must also accept a
  Sleep name without that service. `--all` selects a diagnostic backend
  instead of changing which devices the setup wizard can see.
- `bridge/cmd/dexafix-scale-diag/main.go` merges callbacks by the OS id
  and reports only safe hints. `inspect.go` checks consent, performs a
  fresh scan, prompts for one candidate and time-bounds the operation.
  The selected backend must also own the probe connection: it knows
  which peripherals were seen. The layout reader instead inventories
  the GATT database without relying on `findWPP` choosing a pair first.
- The probe shares transport and decoding with the prerequisite check
  in `dump.go`, not the mask or diagnostic-read workflow. The existing
  request is `0x0101`, TLV `0x012a`, bytes `01 01 00 00 00 01`.
  A matching scale must stop after identity too. A malformed reply
  cannot authorize a fallback to a scale command.

The public 6251 capture also includes `0x0976` (`0x01`) alongside
`0x012a`. The local probe sends only `0x012a`; whether a particular mat
requires the extra TLV is unknown.

The 6251 ATT `0x05` on CCCD write is a comparison case, not a reason to
force pairing on every mat. Link encryption and a WPPS handshake are
different observations. No WSM02 provisioning support follows from
successful discovery alone.

### Next step: desktop provisioning (proposed)

The Go desktop window connects the helper to DexaFix. It is not the
candidate picker. The server-driven setup panel selects the device.
Use the standalone CLI until a repeatable probe exists; then wire the
same classifier into the paired flow:

1. `bridge/main.go` and `bridge/internal/app` already supply
   `radio.Factory`. Keep the LE path, not Bluetooth Classic. In
   `pkg/yow/bridge/proto/commands.go`, keep `wireModels` for scale
   operations. Negotiate a separate detection-only Sleep capability with
   the DexaFix bridge. Do not make WSM02 a valid firmware target simply
   to let it through scan validation.
2. In `pkg/yow/bridge/agent/execute.go`, follow `device.scan.start`,
   candidate events, `device.scan.stop`, `device.connect` and
   `device.probe`. Only connect an id from the current scan. Reject
   replies from a prior connection generation. Keep the result pending
   until the identity reply, not the advertisement, decides the family.
3. Split identity read from model promotion in
   `pkg/yow/bridge/scale/session.go`. Today `Session.Probe` can select
   WBS12 from `WPPProfile` and negotiates `0x0155` for supported modern
   BLE scales. Resolve the shared pair **before** scale-specific
   promotion, secret validation and MTU negotiation. A confirmed WBS12
   keeps its existing behavior. A confirmed Sleep identity goes to the
   proposed `pkg/yow/bridge/sleep` adapter. An ambiguous reply permits
   disconnect only.
4. Display `WSM02 / 6201 / BL6 — detected, setup unavailable` in the
   panel for that exact result. Treat 6251 and other versions separately.
   Forward only allow-listed identity fields for a pending probe. The
   backend must independently reject scale commands for a mat, even if
   a stale panel submits them. End with `device.disconnect` and clear
   the candidate, decoder and pending operation before another run.
5. Only after W0 confirms the setup sequence should the wizard expose
   a separate Sleep configuration step. Keep debug tooling local. No
   arbitrary command sender, section export or dump action belongs in
   the browser relay.

### Develop without a Bluetooth adapter

Use the existing fake scanner and GATT reader patterns in `main_test.go`
and `inspect_test.go` under `bridge/cmd/dexafix-scale-diag`. Use the
fake backend and transport patterns in `dump_backend_test.go` and
`dump_transport_test.go` for the identity operation. Capture outgoing
commands in the fake; assert **which writes did not happen** as well as
checking the result. A simulated WPP exchange cannot prove that the OS
can discover, bond or subscribe to a real mat.

| Synthetic input or failure | Required observation |
| --- | --- |
| Sleep name first, `003f` service later | One candidate with updated evidence, no automatic connection. |
| WBS12 and WSM02 on the shared pair | Two candidates, two independently classified replies, no setup writes. |
| Connect succeeds, service lookup fails | Report connection success and missing pair separately. |
| Subscription denied, pairing declined | No identity write; close once. |
| Identity split across notifications | One decoded result, one request, no subsequent WPP command. |
| Recognized WBS13 or WBS08 responds | Probe still exits without a mask write or dump. |
| Truncated TLV, timeout or stale notification | No retained identity, no retry against another peripheral. |
| Synthetic identifier embedded in a reply | Absent from stdout, stderr, JSON, snapshots and relay events. |

## Evidence record for each attempt

Use one alias per physical unit and a new connection number per attempt.
Keep a private local copy of any original dump. The following is a blank
research worksheet, not the current tool's output schema:

```text
run / unit alias / connection number:
OS / Bluetooth stack / bridge revision:
mat state / previously bonded / companion app disconnected:
advertised name class / service UUIDs / signal strength if available:
selected service / characteristic UUIDs and properties:
subscription outcome / pairing prompt / retry result:
identity request kind / elapsed time / notification lengths:
model / firmware / bootloader / hardware revision reported:
last completed step / exact sanitized error / disconnect result:
second connection agrees / missing evidence / next change:
```

Use `not exposed` when a platform hides a field, `not attempted` when a
step never ran and `absent` only after successful enumeration. Keep
address aliases consistent across the two attempts. Do not use a BLE
address or an OS peripheral identifier as the enrolled Wi-Fi MAC.
