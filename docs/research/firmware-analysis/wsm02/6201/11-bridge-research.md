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
The [two-mat comparison](#two-mat-comparison)
confirms identity discovery on one unassociated 6201 mat, not setup.

## Two-mat comparison

The owner reported two distinct WSM02 mats on macOS. A was associated
with a Withings account; B was not. Both exposed the same shared
WITHINGS service and all five characteristics listed below. Neither
showed the model-specific `003f` service in connected discovery. The
service list does not distinguish the association states.

| Observation | A: associated | B: unassociated |
| --- | --- | --- |
| Filtered scan | One Sleep candidate, −45 dBm | One Sleep candidate, −40 dBm; five observations in 5 s |
| WPP transport | `00000004`, max-write 182 | `00000004`, max-write 182 |
| Ordinary request (15 bytes) | One 44-byte notification, `0x0128` | One 84-byte notification, `0x0101` |
| `--sleep` request (20 bytes) | One 44-byte notification, `0x0128` | One 84-byte notification, `0x0101` |
| Firmware | `6201` (owner-confirmed, not returned by WPP) | `6201` (both WPP probes) |
| WPP identity | Not returned | `WSM02`, label `Sleep`, firmware `6201`, bootloader `6`, hardware `16777215` (`0xffffff`), `factoryState:1` |

B returned the same decoded fields over two separate connections, first
with `--sleep` and then without it. Preserve `0xffffff` as reported, not
as proof of a particular board revision. The CLI normalizes the model
label; this is not a raw name capture. The probe confirms the reported
version, not a byte-for-byte match to the catalogued stock image.

**Implementation decision:** start with the ordinary `0x0101` identity
request on `00000004`. The extra `0x0976` TLV was unnecessary for B and
did not change A's result. Keep `--sleep` for comparisons. Dispatch on
the reply, not the UUID: accept a validated `0x0101` identity or stop on
`0x0128` and report authentication required. Do not retry on `00000005`
just because that characteristic exists. Both mats run version 6201. The [probe handler](07-ble-setup.md#why-one-mat-returns-identity-and-the-other-a-challenge)
returns a challenge only when an account secret is stored and the
session is not yet authenticated, so the stored-secret state, not the
firmware version, explains the different replies. This is a comparison of two devices,
not a before-and-after test on one. A’s bootloader, hardware revision
and factory state remain unverified.

## Choose the diagnostic workflow

Start with the same ordinary probe for either mat. Only one mat should
be advertising during each comparison. Select it from the fresh scan.

```sh
dexafix-scale-diag probe --target=prompt --allow-os-pairing --duration=5s --verbose --json
```

| Reply | JSON result | Next step |
| --- | --- | --- |
| Sleep identity on a compatible pair, factory state 1 | `status: identity`, `reply: 0x0101`, `workflow: initial-onboarding` | Record versions and factory state. Keep the mat unassociated while checking its readable metadata. This does not start onboarding. |
| Authentication challenge on a Sleep candidate | `status: authentication-required`, `reply: 0x0128`, `workflow: existing-association` | Stop the WPP exchange. Use the existing app for version information. The inspector below works independently of the identity exchange. |
| Sleep identity with absent or different factory state | `workflow: undetermined` | Keep the actual fields. Do not equate any other state with a proven association. |
| Body Comp identity on the shared pair | `model: WBS12`, no Sleep workflow | Stay on the detection-only scale path. |
| Shared service without a decisive reply | No confirmed model | Do not choose a product from the service or characteristic UUID alone. |

A challenge exits **1** because no identity was obtained. With `--json`
or `--output`, the CLI also emits a structured report with `model: unknown`
and no hardware, firmware or factory values. A Sleep advertisement is
only a `modelHint`. Without that hint on the shared pair, the challenge
alone does not select a Sleep workflow. The bridge stops as well: no
credential exchange, configuration or dump follows.

### Check what set-up stored

On the computer with a current DexaFix bridge pairing for the mat's household:

```sh
dexafix-scale-diag settings --expect-server=https://mat.example.com --expect-ssid=HomeNet \
  --target=prompt --allow-os-pairing --json --output=mat-report.json
```

The tool finds the local bridge pairing by default (or use `--bridge-state-dir=DIR`). It first
asks the mat for its identity, then asks the server for the challenged mat's stored account key
using the bridge credential. The key is held in memory only and never printed. For a mat without a
stored key no server lookup is made. Instead of the pairing, `--account-key-file=FILE` gives a
32-character hexadecimal key from a local file; the report needs one of the two sources.

The report includes discovery and BLE RSSI, GATT/WPP link information, timings, authentication outcome, firmware, hardware, bootloader, rescue and factory state, stored server and transport, saved Wi-Fi name, and the mat's fresh 2.4 GHz scan: the saved network's signal, security and authentication flags, and a count of other named networks. `--nearby-networks` includes the other SSIDs. The JSON and `--output` file are private, created owner-only and never overwritten. It writes nothing to the mat. The report also lists what the mat does not expose on this interface: current Wi-Fi association and BSSID/link metrics, IP lease, gateway, DNS and TLS state, post-boot logs, automatic sync attempts and history. The Wi-Fi password, account key and user id cannot be read back. A scan is not proof that the mat joined Wi-Fi. Tested with the simulated mat only; the authenticated readback was tried on a real mat.

### Read Sleep metadata on either mat

On Linux or macOS with cgo, run the following separately on A and B:

```sh
dexafix-scale-diag inspect --sleep --target=prompt --allow-os-pairing --duration=5s --verbose --json
```

The inspector requires a Sleep hint and a unique compatible GATT layout.
It makes no WPP requests, writes or subscriptions. OS access controls
still apply and the OS may ask to pair. The inspector reports:

- `layout: shared-wbs12-wsm02` or `model-63`, and the service UUID.
- `wpp` and, on the shared layout, `wpps`: presence and properties only.
- On the shared layout, `bonding` (06), `semaphore` (07), `service-data`
  (08): read once if marked readable. `bytes` is the length. An empty
  read differs from an absent field. The revised decoder adds `semaphore`
  for a one-byte 0 or 1, and `identifierForm` (`hash` or `mac`) plus
  `serviceFlags` for a validated 6201 header and matching total length.
  Unknown layouts keep their lengths without decoded fields. No bonding
  contents, MAC address or hash value appear in the report.

A denial stops further reads (`partial`, exit 1). Do not retry by
removing a bond. An incomplete inventory or duplicate matching entries
also stops reads. Compare field presence, access and lengths side by
side. They are observations, not proof of account or encryption state.
Keep `inspect` without `--sleep` for the standard fields. `probe --sleep`
is different: it still selects the optional second identity TLV.

### macOS results for both workflows

The owner ran `inspect --sleep` and the ordinary 15-byte `probe` on
both 6201 mats. Both inspections reported `available` on the shared
layout. WPP and WPPS each advertised write, write without response and
notify. All three metadata reads succeeded on each mat.

| Observation | A: bound | B: unbound |
| --- | --- | --- |
| Bonding (`06`) | 0 bytes | 0 bytes |
| Semaphore (`07`) | 1 byte | 1 byte |
| Service data (`08`) | 9 bytes | 11 bytes |
| WPP reply on `04` | One 44-byte `0x0128` frame | One 84-byte `0x0101` frame |
| CLI status | `authentication-required` | `identity` |
| CLI workflow | `existing-association` | `initial-onboarding` |

A's first five-second probe scan listed no candidates. The retry found
one and reported the challenge immediately. `model: unknown` alongside
`modelHint: WSM02` is intentional: no identity was returned. B again
reported firmware 6201, bootloader 6 and factory state 1. This verifies
both diagnostic branches on macOS, not account authentication or setup.

The original length-only results match the [6201 GATT formatter](07-ble-setup.md#what-the-three-read-only-characteristics-return):
A matches the hash form and B the MAC form. The structural decoder was
added after those runs. A report without `identifierForm` is not proof
of either form. The semaphore can be cleared by firmware cleanup, so do
not poll it. Continue to route workflows by the WPP reply, not by length,
flags or semaphore state.

### Why standard inspection said unsupported

B's first `inspect` timed out at the selection prompt, before a candidate
was selected. The repeat connected, discovered services and cleaned up.
Neither Device Information nor Battery Service was exposed. The JSON
`status:"unsupported"` applies only to those standard GATT reads. The
old `WBS12 profile` label referred to the shared UUID table entry. The
current label is `shared WBS12/WSM02 profile`, not a product identity. Use the WPP identity for firmware and model.

The limits also describe different operations. The macOS TinyGo adapter
uses `GetMTU()` from `tinygo.org/x/bluetooth` v0.17.0, which queries
`MaximumWriteValueLength(false)` (**without response**). The bridge
adds three ATT header bytes and subtracts them when computing its write
budget, yielding 182 here. The native inspector asks CoreBluetooth for
`CBCharacteristicWriteWithResponse` (**with response**) and returned
512. The bridge actually writes with response but uses the smaller
budget. Neither value establishes a WPP application chunk size. Both
identity requests fit comfortably. Do not raise transfer limits on this
evidence.

### Remaining acceptance work

Record H1 as partial: local CLI discovery, subscription and identity are
observed, but the trace does not show a new SMP bond, a WPPS handshake
or the complete desktop wizard. Keep B unassociated as a repeatable
baseline. The owner confirmed A’s firmware separately. No reset is needed.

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

### Full development output

By default every read command redacts: `scan` hides advertised names and
addresses, `probe` omits the MAC, secret and rescue version, and
`inspect --sleep` reports lengths and decoded structural fields only. Add
`--full` to emit everything the read obtained, for development on your own
mats:

- `scan --full`: the raw advertised `name` and `address` per candidate.
- `probe --full`: a `fullIdentity` block with the raw `0x0101` TLV hex,
  the MAC, the device secret, the hardware/bootloader/firmware numbers,
  the device identifier and the rescue version.
- `inspect --sleep --full`: `raw` hex of each read characteristic and the
  service-data `identifier` (the hash or MAC tail).

`--full` changes only what is printed; it sends no extra BLE traffic and
reads nothing more than the default. The secret it prints is the mat's
own pairing secret, which the official app and YOW tools can also read.
Treat a `--full` report as sensitive: do not paste it where the secret
or MAC should not go. Omit `--full` for a report you intend to share.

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

#### macOS observation and the next comparison

For associated mat A, the operator reported five filtered observations of one Sleep candidate
(−45 dBm) in ten seconds. An unfiltered run returned eight devices from
46 observations, including a Sleep hint at −46 dBm. Neither report listed
a known service on that candidate. The name filter was enough to find it.
Connected discovery then returned the shared WITHINGS service with these
characteristics (first UUID group shown, remainder `-0000-5749-5448-494e47530000`):

| Characteristic | Properties |
| --- | --- |
| `00000004` | write without response, write, notify |
| `00000005` | write without response, write, notify |
| `00000006` | read |
| `00000007` | read, notify |
| `00000008` | read |

The first probe scan found no candidates. The second found one at
−44 dBm and reported `identity probe timed out`. This error comes after
connection and subscription. The five-second exchange deadline includes
the write itself. The old output cannot establish whether the write
completed, any notification arrived, or a full reply was decoded.
It does not prove that WPPS is required. The owner later confirmed that A runs
6201; this first probe did not retrieve the version.

Rebuild and run the default probe first. If it times out, repeat on the
same mat with just `--sleep` added. Use a fresh selection each time:

```sh
dexafix-scale-diag probe --target=prompt --allow-os-pairing --duration=15s --verbose --json
dexafix-scale-diag probe --target=prompt --allow-os-pairing --duration=15s --verbose --json --sleep
```

The experimental variant is restricted to the two candidate Sleep pairs.
It adds `0x0976` with one byte `0x01` to the ordinary `0x0101` request
(20 bytes instead of 15). It does not change characteristics, retry,
or send setup commands. Only try it on an identified physical mat. The
shared UUID alone is not proof of a mat.

| Verbose output | Interpretation |
| --- | --- |
| No `subscribed` line | Check discovery, selection, connection and pairing before comparing request formats. |
| `identity write failed or timed out` | The write did not complete successfully. Do not infer the device parsed it. |
| Write completed, `notifications=0` | No notification reached the decoder during the exchange. Compare the two requests. |
| Notifications but no complete frames | Record lengths and `decode-error` if present. Investigate framing before changing the identity parser. |
| Complete frames, another last command | Record the command number. Do not treat another message as an identity reply. |
| Identity returned | Record model, firmware, bootloader and hardware, then repeat after disconnect to check reproducibility. |

#### Follow-up: both requests received command 0x0128

On the same Mac, both runs subscribed to characteristic `00000004` of
the shared service, with a reported maximum write of 182 bytes. The
operator observed the following before challenge handling was added:

| Request | Scan | RSSI | Write | Time to write completion | Notifications | Decoded result |
| --- | --- | --- | --- | --- | --- | --- |
| Default | 2 s | −55 dBm | 15 bytes | 32 ms | 1 × 44 bytes | One complete frame, `0x0128` |
| `--sleep` | 5 s | −53 dBm | 20 bytes | 33 ms | 1 × 44 bytes | One complete frame, `0x0128` |

On A the extra TLV did not change the observed command or size. The payloads
were not logged, so this is not evidence that they were identical. The
five-second delay was the CLI waiting for `0x0101` after another command
had arrived. `--duration` controls discovery, not this exchange.

The [public protocol study](../../../withings-ble-protocol-study/docs/PROTOCOL.md)
describes `0x0128` as an existing-association authentication challenge.
The owner confirmed A was associated and running 6201. The trace alone
does not establish account, bond state or firmware. Do not equate an OS pairing with device
account authentication. Do not remove the association or reset the mat
just to repeat this comparison.

`probe` and the prerequisite check in `dump` now stop on that command
with a nonzero exit and an authentication message. They send no answer,
offer no dump override and do not print the challenge. A’s firmware version
comes from the owner, not the challenge or standard GATT inspection.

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

## Local serial diagnostic shell {#wsm02-serial-shell}

This is an experimental, opt-in local UART workflow for your own WSM02.
It needs physical access and wiring; no firmware change is involved and the
tool never opens a serial port automatically. Everything below is from
static analysis of build 129, not from a retail mat or a logic analyser.

What the build 129 image shows:

- The application keeps an unauthenticated local serial diagnostic shell,
  separate from BLE and WPP. There is no standard USB-CDC interface.
- At boot the firmware checks PTD2 high; an attached UART with TX idle-high
  triggers the shell, and main startup blocks at the shell until it exits.
  Expect the shell to hold up networking until `exit` is sent.
- The firmware-derived wiring is PTD2, PTD3 and GND with UART2 at 1,000,000
  baud, 8N1 and no flow control. The pinout and 3.3V TTL levels are not
  verified on retail hardware: measure the pins before connecting and never
  connect 5V or RS-232. 8N1 is the conventional setting, not independently
  confirmed on the mat.
- Build 129 stubs these commands to no-ops: `bt`, `dblib`, `pressure`,
  `raw_data`, `reset_ctx`, `spiflash`, `update`, `wftl` and `wifi`. Do not
  rely on them.
- The read-only allow-list is `help`, `ls`, `debug_mask get`, `wlog get`,
  `wlog dump`, `bkp dump`, `boot_trace print` and `conso_log dump`. `probe`
  works but prints the device secret, MAC and MCU ID, so use it only as an
  explicit opt-in and treat its output as private.
- Do not send reset, flash, erase, log-level, calibration, clock or Wi-Fi
  commands. The shell line terminator is CR; Ctrl-D (`0x04`) also exits.
  Always send `exit` after collecting so startup and networking continue.

Use the diagnostic tool with an explicit port and acknowledgement:

```sh
dexafix-scale-diag serial --port=/dev/ttyUSB0 --confirm-uart --diagnose \
  --output=wsm02-serial.log
```

```sh
dexafix-scale-diag serial --port=/dev/tty.usbserial-0001 --confirm-uart \
  --output=wsm02-passive.log --duration=60s
```

```sh
dexafix-scale-diag serial --port=/dev/ttyUSB0 --confirm-uart --diagnose \
  --probe --output=wsm02-serial-with-probe.log
```

Start the tool before the mat boots to capture boot output and see the shell
prompt. The default is passive capture: it opens only `--port` (Linux or macOS,
not Windows), logs what arrives and writes nothing to the mat. `--diagnose` waits
for the literal `shell>` prompt, sends the allow-list one command at a time
while waiting for the prompt again, sends `exit`, and then keeps capturing
passively after exit for network attempts (`--after-exit`, default 30s; `0`
disables it). `--duration` bounds the whole session (default 2m). If the
prompt never appears no bytes are written. `--probe` adds `probe` and its
warning. Ctrl+C stops the session; in `--diagnose` it still tries to send
`exit` when the prompt was seen.

`--output` creates a new owner-only file (0600, never overwritten) containing
the raw serial bytes verbatim; the summary printed to the terminal is separate
metadata. The raw log may contain identifiers or secrets and is not redacted.
Output is capped at 8 MiB and only a summary is printed, not the log itself.
The tool does not parse or guess Wi-Fi, DHCP or server results, and reports a
lost link without claiming that `exit` was sent. It waits for the prompt with
a per-command timeout; a missing prompt skips later commands and is reported.
`--baud` accepts 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600 or
1000000 for wiring experiments. No real mat has been tried with this mode.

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
`0x012a`. The default probe sends only `0x012a`; whether a particular mat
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
3. Keep the shared-pair check in `pkg/yow/bridge/scale/session.go`.
   A Body Comp name is required for WBS12 promotion. The scale session
   rejects a Sleep identity or unrecognized shared identity and stops on
   a challenge. Route confirmed Sleep identities to a future dedicated
   adapter, never to the scale installer.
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
