# WBS08 vs WBS13: shared code and differences

This page compares the Body Scan (WBS08) 3201 image with the Body Smart
([WBS13 1311](../../wbs13/1311/README.md)) image, to show how much is shared
and what a future
DexaFix WBS08 support effort could reuse. WBS13 is already a supported model
([more-devices plan](../../../../developer/21-more-withings-devices-plan.md));
WBS08 is detection-only.

The two images come from the **same modern Withings source tree**: both
application sections were
built on the host `psiclet-P15v` (WBS13 `2025-07-08`, WBS08 `2025-10-16`) with
the same
`cortex-toolchain` newlib 4.3.0. That is an **inference** from the build
banners and the large body
of shared strings and structures below, not proof of a shared repository. One
artifact is shared
**byte-for-byte** (the Wi-Fi blob); the rest is "same design, model-specific
values".

## At a glance

| Area | WBS13 1311 | WBS08 3201 | Shared? |
| --- | --- | --- | --- |
| Container header | inner TLV only (words `1,80`, 20-byte records) | **44-byte outer preamble** + same inner TLV + **whole-file trailer CRC** | derived variant |
| Section kinds | 1 app, 4 bootloader, **12 wireless (ST)**, 13 wifi | 1 app, 4 bootloader, 13 wifi, **14 bluetooth (Broadcom)** | app/boot/wifi kinds shared |
| Main MCU | ST-class, app base `0x08008000` | **NXP Kinetis** (inferred), app base `0x0` | different |
| Wi-Fi blob | WICED `7.45.96_TOB`, SHA `7287a095…` | **identical bytes** (`7287a095…`) | **byte-identical** |
| Bluetooth | kind 12 ST BLE/FUS "wireless" | kind 14 Broadcom **BCM43436S BT 5.2** | different silicon |
| TLS | picotls, Ed25519-only, `CN=WBS13` model CA | picotls, Ed25519-only, `CN=WBS08` model CA | same stack, per-model CA |
| Cloud sync | `/once`→`/session`→`/measure`, SHA-256 login | same flow, same login builder | same protocol |
| Measurement | MAX30009 BIA + body composition | MAX30009 BIA **+ IPG + ECG + afib + PWV/vascular age** | WBS08 is a superset |
| Config store | DBLIB items + CFS flash | DBLIB items + CFS flash | same design |

## Container (a WBS13 variant)

WBS08 reuses the WBS13 TLV header verbatim — header words `(1, 80)`, four
20-byte
`<kind,len,start,size,crc32,version>` records, a header CRC — but wraps it in
a **44-byte outer
preamble** (total size, version, application start/size/CRC, and the
preamble's own CRC-32) and
appends a **4-byte whole-file trailer CRC** ([container](01-container.md)).
WBS13 has neither
([WBS13 container](../../wbs13/1311/01-container.md)). The section-kind set
also shifts: both carry
kind 1 (application), kind 4 (bootloader) and kind 13 (wifi), but WBS13's kind
12 "wireless" (an ST
BLE/FUS stack) is replaced by WBS08's **kind 14** Broadcom Bluetooth blob.

**For support:** a WBS08 firmware patcher cannot reuse the WBS13 container
parser unchanged. It must
skip/validate the outer preamble, recompute the preamble CRC and the
whole-file trailer CRC in
addition to the header and section CRCs, and accept kind 14. DexaFix's patcher
lives in
[`pkg/yow/patch`](../../../../developer/12-yow-design.md) (`inspect.go`,
`apply.go`, `repair.go`);
a WBS08 recipe would be a new container profile there, distinct from `wbs13.go`.

## Cloud protocol (effectively identical)

Both speak the same Withings scale protocol and build the session request from
the **same format
string**. WBS13's login builder ([WBS13
cloud](../../wbs13/1311/08-cloud-protocol.md)) and WBS08's
([cloud](08-cloud-protocol.md)) differ only in the `appname` token and, in
WBS08, an added `redir=1`
field:

```text
action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1
  &enrich=t&trademark=%d&network=%d&httpslink=2&hashmethod=sha256&trigger=weather,ds
  &withaccids=1[&redir=1]&feature_mask=%u
```

- Both append `%cappliver=%d&appname=<model>&apppfm=device` (WBS13 → `WBS13`,
  WBS08 → `WBS08`).
- Both compute the login hash as **`SHA-256("auth:secret:once")`** in hex
  (`hashmethod=sha256`),
  with `auth`/`secret` taken from DBLIB items (WBS13: items 1 and 3; the same
  DBLIB-item design is
  present on WBS08, item IDs not re-traced here — an open item).
- Host: WBS13 defaults to `ws.withings.net` (DBLIB item 2, beta rewrite via item
  `0xD1`); WBS08 uses
  the template `wbs08-bs%s.withings.net`.

**For support:** this is the strongest reuse. DexaFix's scale-protocol code
[`pkg/withings/proto`](../../../../developer/13-yow-protocol.md) (`login.go`,
`measure.go`,
`form.go`, `overlay.go`) implements exactly this family (the SHA-256
`auth:secret:once` login,
`/once`/`/session`/`/measure`, the roster overlay). A WBS08 model would reuse
it with a new model
entry rather than new protocol code.

## TLS (same stack, per-model trust anchor)

Both use **picotls** with an Ed25519-only scheme (`CHACHA20_POLY1305`), the
same client-certificate
provisioning (`Client certif available`/`not provisioned`, a CSR template) and
the same `[CRTVFY]`
chain verifier ([WBS08 TLS](09-tls.md), [WBS13
TLS](../../wbs13/1311/09-tls.md)). The only
difference is the compiled-in trust anchor: a self-signed 230-byte Ed25519
`CA:TRUE` certificate
whose CN is the model name.

| | WBS13 | WBS08 |
| --- | --- | --- |
| Model CA subject | `CN=WBS13` | `CN=WBS08` |
| Location | app `0xA1BF7` (VA `0x080A9BF7`) | app `0xC84BA` (VA `0xC84BA`, base 0) |
| Bytes / SHA-256 | 230 / `cda443d1…` | 230 / `03c1e394…` |
| Validity | 2022-11-03 .. 2122-11-02 | 2021-02-16 .. 2121-02-15 |

**For support:** the scale verifies the server against its own model CA and
does not check the
server hostname (as on WBS13). A DexaFix TLS endpoint that already satisfies
the WBS13 constraints
(ECDSA/Ed25519 server chain within the record-size limit) covers WBS08 the
same way; only the
per-model CA pin differs. The per-device **client** certificate lives in DBLIB
on both
([client identity](12-client-identity-extraction.md)), not in the image.

## Measurement (WBS08 is a superset)

Both drive a **MAX30009** analog front end and upload Withings-typed measure
groups via
`v2/measure`. WBS13 computes weight and bioimpedance body composition; WBS08
adds the full Body-Scan
cardio suite — combined IPG/BCG/ECG acquisition, atrial-fibrillation
detection, and pulse-wave
velocity / vascular age — on top of segmental BIA
([measurement](10-measurement-ecg-bia.md)).

**For support:** the measure-upload path is shared, so WBS08 readings would
arrive through the same
reconcile path. New **measure type codes** for ECG waveforms, afib, PWV and
vascular age would need
mapping in
[`pkg/models/measuretypes.go`](../../../../developer/12-yow-design.md) (the
impedance and
phase types the WBS13 work already added are reused); the exact WBS08 type
codes are not enumerated
from this image.

## Radios

The **Wi-Fi section is byte-identical** between WBS08, WBS13 1311 and WBS05S
171 (same WICED/Broadcom
image, SHA `7287a095…`) ([Wi-Fi](06-wifi.md)) — a true shared artifact. The
**Bluetooth** side
differs: WBS13 carries an ST BLE/FUS "wireless" section; WBS08 carries a
Broadcom **BCM43436S BT
5.2** patch blob in a new container slot
([Bluetooth/WPP](07-bluetooth-wpp.md)). The host-side BLE
"WPP" command service and GATT model are the same design on both, so the
bridge-side WPP vocabulary
would carry over even though the radio silicon does not.

## Summary for a future port

| Reusable with little change | Needs WBS08-specific work |
| --- | --- |
| Scale protocol (`/once`/`/session`/`/measure`, SHA-256 `auth:secret:once`) — `pkg/withings/proto` | Firmware container profile: outer preamble + trailer CRC + kind 14 in `pkg/yow/patch` |
| TLS posture (picotls, Ed25519, no hostname check) | Per-model CA pin `CN=WBS08` |
| Roster/measure reconcile path | New measure type codes for ECG/afib/PWV/vascular age |
| BLE WPP command/GATT design; detection profile (already present in `pkg/yow/profile`) | A firmware recipe + pinned stock hash; Kinetis/Broadcom specifics if flashing is attempted |
| Wi-Fi blob (identical to WBS13) | Bluetooth blob is a different Broadcom part |

This comparison is static only; no firmware was executed and no WBS08 support
code was written.
See the [entry overview](README.md) for scope and the per-subsystem pages for
the evidence behind
each row.
