# WBS08 vs WBS13: shared code and differences

This page compares the Body Scan (WBS08) 3201 image with the Body Smart
([WBS13 1311](../../wbs13/1311/README.md)) image, to show how much is
shared and what a future DexaFix WBS08 support effort could reuse. WBS13
is a supported model
([more-devices plan](../../../../developer/21-more-withings-devices-plan.md)).
This page was written when WBS08 was detection-only; DexaFix now supports it
(see goal 21 in the [YOW design](../../../../developer/12-yow-design.md)).

Both application sections were built on the host `psiclet-P15v` (WBS13
`2025-07-08`, WBS08 `2025-10-16`) with the same `cortex-toolchain` newlib
4.3.0 source path. That and the shared bytes below suggest a common
modern source tree; it is an inference, not proof of one repository. One
section is shared byte-for-byte (the Wi-Fi blob); other similarities are
measured below and are design or library level, not verified behavior.

## Measured similarity

Two independent comparisons were made against the WBS13 image:

- **Exact function bodies.** Each contiguous written WBS13 REA function
  body of at least 64 bytes (1,123 of 2,922 written WBS13 functions;
  200,284 bytes) was searched as raw bytes in both application sections,
  halfword-aligned. **123 unique matches** were found: 23,022 bytes, or
  **11.49%** of the eligible bytes (9.47% of WBS13 contiguous body
  bytes; 3.46% of the WBS13 application). Match sizes range from 64 to
  1,346 bytes (median 116); **88 of 123** lie at WBS13 addresses
  `>= 0x08060000`, the low-level library region. Examples are a
  memchr-like body (`0x080087C0`, 158 bytes, at WBS08 section offset
  `0x950`), a 64-bit division-like body (`0x080663C4`, 700 bytes, offset
  `0x70940`) and two modular-arithmetic bodies (`0x0806FA12`, 1,346
  bytes, offset `0x7A334`; `0x0806FF54`, 904 bytes, offset `0x7A876`).
  Raw identity includes any embedded literal pools and shows shared
  bytes only: the WBS08 side was not decoded separately, so it is not
  proof of shared behavior. No matched body was among those directly
  called by the WBS13 functions carrying the screen or BIA literals, and
  no match fell in the WBS13 BIA region `0x08012000–0x08014000`.
- **Printable strings.** Runs of 4 or more printable ASCII characters:
  8,654 in WBS13, 10,006 in WBS08, 6,239 shared (**62.35%** of WBS08).
  For runs of 8 or more: 3,549 / 3,948 / **3,057 shared (77.43% of
  WBS08)**. Shared strings are shared data, not shared behavior.

So library code and common text are shared widely; a shared device-logic
function was not identified by the exact-body comparison. The two images
nonetheless implement the same subsystems with the same designs; the
[function map](14-function-map.md) pairs the WBS08 and WBS13 functions
behind cloud login, the SHA-256 hash, the request URL, the measure
upload and the TLS client identity, and lists a concrete port plan.

## At a glance

| Area | WBS13 1311 | WBS08 3201 | Shared? |
| --- | --- | --- | --- |
| Container header | inner TLV only | **44-byte outer preamble** + same inner TLV + **whole-file trailer CRC** | WBS08 variant |
| Section kinds | 1 app, 4 bootloader, 12 wireless (ST), 13 wifi | 1 app, 4 bootloader, 13 wifi, **14 bluetooth (Broadcom)** | app/boot/wifi kinds |
| Main MCU | STM32-family inferred, app base `0x08008000` | MCU not established; app base `0x4000` favored | different |
| Wi-Fi blob | WICED `7.45.96_TOB`, SHA `7287a095…` | **identical bytes** (`7287a095…`) | **byte-identical** |
| Bluetooth | kind 12 ST BLE/FUS wireless | kind 14 Broadcom **BCM43436S BT 5.2** | different silicon |
| TLS | picotls, Ed25519-only observed, `CN=WBS13` CA | picotls labels and Ed25519 CA; scheme set not established | same design, per-model CA |
| Cloud sync | `/once`→`/session`→`/measure`, SHA-256 login | same request format, `appname=WBS08`, `redir=1` | same protocol |
| Measurement | MAX30009 BIA + body composition | MAX30009 BIA **+ IPG + ECG + afib + PWV/vascular age** | WBS08 adds sensors |
| Config store | DBLIB items + CFS flash | DBLIB items + CFS flash | same design |

## Container (a WBS13 variant)

WBS08 reuses the WBS13 TLV header design — words `(1, 80)`, four 20-byte
`<kind,len,start,size,crc32,version>` records, a header CRC — but wraps
it in a **44-byte outer preamble** (size, version, application
start/size/CRC and the preamble's own CRC-32) and appends a **4-byte
whole-file trailer CRC** ([container](01-container.md)). WBS13 has
neither ([WBS13 container](../../wbs13/1311/01-container.md)). Both
carry kind 1 (application), kind 4 (bootloader) and kind 13 (wifi), but
WBS13's kind 12 "wireless" (an ST BLE/FUS section) is replaced by
WBS08's **kind 14** Broadcom Bluetooth blob.

**For support:** a WBS08 firmware patcher cannot reuse the WBS13
container parser unchanged. It must validate the outer preamble,
recompute the preamble CRC and the whole-file trailer CRC in addition
to the header and section CRCs, and accept kind 14. DexaFix's patcher
lives in `pkg/yow/patch` (`inspect.go`, `apply.go`, `repair.go`); a
WBS08 recipe would be a new container profile there beside `wbs13.go`.

## Cloud protocol (same format string)

Both build the session request from the **same format string**. WBS13's
login builder ([WBS13 cloud](../../wbs13/1311/08-cloud-protocol.md)) and
WBS08's ([cloud](08-cloud-protocol.md)) differ in the `appname` token
and, in WBS08, an added `redir=1`:

```text
action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1
  &enrich=t&trademark=%d&network=%d&httpslink=2&hashmethod=sha256&trigger=weather,ds
  &withaccids=1[&redir=1]&feature_mask=%u
```

- Both append `%cappliver=%d&appname=<model>&apppfm=device` (WBS13 uses
  `WBS13`, WBS08 uses `WBS08`).
- WBS13's hash is traced to `SHA-256("auth:secret:once")` in hex
  (`hashmethod=sha256`), with `auth`/`secret` from DBLIB items 1 and 3.
  WBS08 has the same `hashmethod=sha256` login builder string; its hash
  assembly is named from strings, not traced to a single function
  ([cloud](08-cloud-protocol.md)).
- Host: WBS13 defaults to `ws.withings.net` (DBLIB item 2; beta rewrite
  via item `0xD1`); stock WBS08 uses the template `wbs08-bs%s.withings.net`.
  DexaFix's `df2` patch adds an owner host item to WBS08
  ([stock TLS verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

**For support:** this is the strongest reuse. DexaFix's scale-protocol
package `pkg/withings/proto` (`login.go`, `measure.go`, `form.go`,
`overlay.go`) implements this family (SHA-256 login,
`/once`/`/session`/`/measure`, roster overlay). `pkg/withings/model`
holds the model traits and has a WBS13 entry; a WBS08 entry does not
exist yet.

## TLS (same stack, per-model trust anchor)

Both use **picotls** (`ptls_init_ed25519_client_certificate_dynamic:`),
the `Client certif available`/`not provisioned` provisioning strings, a
CSR template, and a `[CRTVFY]` chain verifier. On WBS13 the observed code
admits Ed25519 only and skips the server hostname in the stock path
([WBS13 TLS](../../wbs13/1311/09-tls.md)); on WBS08 the scheme set and
hostname/validity behavior are not established ([WBS08 TLS](09-tls.md)).
Each image embeds a self-signed 230-byte Ed25519 `CA:TRUE` certificate
whose CN is the model name:

| | WBS13 | WBS08 |
| --- | --- | --- |
| Model CA subject | `CN=WBS13` | `CN=WBS08` |
| Location | app `0xA1BF7` | app `0xC84BA` |
| Bytes / SHA-256 | 230 / `cda443d1…` | 230 / `03c1e394…` |
| Validity | 2022-11-03 .. 2122-11-02 | 2021-02-16 .. 2121-02-15 |

**For support:** a DexaFix TLS endpoint that satisfies the WBS13
constraints (an Ed25519 leaf signed by the model CA within the
record-size limit) would be the design to test for WBS08; only the
per-model CA differs in the image, but the WBS08 verifier's exact rules
remain to be checked. The per-device **client** certificate lives in
DBLIB on both ([client identity](12-client-identity-extraction.md)).

## Measurement (WBS08 adds sensors)

Both contain a **MAX30009** front end and Withings-typed measure groups
via `v2/measure`. WBS13 computes weight and bioimpedance body
composition; WBS08 adds combined IPG/BCG/ECG acquisition,
atrial-fibrillation diagnostics, and pulse-wave velocity / vascular
age on top of segmental BIA ([measurement](10-measurement-ecg-bia.md)).
The exact-body comparison found no shared BIA function body, so the
measurement code is not shown to be shared beyond the common front end.

**For support:** the measure-upload path is shared, so WBS08 readings
would use the same reconcile path. `pkg/models/measuretypes.go` already
has keys for pulse-wave velocity (`91`), atrial-fibrillation results
(`130`, `139`), vascular age (`155`), segmental types (`173–175`) and
impedance/phase (`177`, `178`, `189`, `201–203`, `207`); whether the
WBS08 emits any of these codes is not enumerated from this image.

## Radios

The **Wi-Fi section is byte-identical** between WBS08, WBS13 1311 and
WBS05S 171 (same WICED/Broadcom image, SHA `7287a095…`)
([Wi-Fi](06-wifi.md)) — a true shared artifact. The **Bluetooth** side
differs: WBS13 carries an ST BLE/FUS "wireless" section; WBS08 carries a
Broadcom **BCM43436S BT 5.2** patch blob in a new container slot
([Bluetooth/WPP](07-bluetooth-wpp.md)). Both carry the host-side BLE
"WPP" command/GATT design; the bridge-side WPP vocabulary is the same
shape, but the WBS08 service pair and protocol are not verified on
hardware.

## Summary for a future port

| Reusable with little change | Needs WBS08-specific work |
| --- | --- |
| Scale protocol (`/once`/`/session`/`/measure`, SHA-256 `auth:secret:once` format) — `pkg/withings/proto` | Firmware container profile: outer preamble + trailer CRC + kind 14 in `pkg/yow/patch`; a recipe and pinned stock hash |
| Wi-Fi blob (identical to WBS13 and WBS05S) | Model entry in `pkg/withings/model`; per-model CA pin `CN=WBS08` |
| Roster/measure reconcile path | Verify WBS08 measure type codes against the existing table |
| BLE WPP detection already present (`pkg/yow/profile`, `pkg/yow/bridge/scale` service pair and identity-only path) | At the time of this comparison, `pkg/yow/profile` WBS08 was `DetectionOnly` with no bootloader or firmware list; it is now a served profile (goal 21 of the [YOW design](../../../../developer/12-yow-design.md)). Confirm the WPP flow and firmware model on hardware |
| Shared library/math bodies and common strings | MCU/Kinetis and Broadcom specifics if flashing is attempted |

This comparison is static only; no firmware was executed and no WBS08
support code was written. See the [entry overview](README.md) for scope
and the per-subsystem pages for the evidence behind each row.
