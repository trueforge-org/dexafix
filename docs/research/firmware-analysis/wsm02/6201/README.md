# wsm02_6201_stock — static analysis

**Identity**: Withings **WSM02** firmware, version **6201**, stock legacy four-section container.

**Product identification — observed, not assumed the device is a scale.** The brief asked this
analysis to determine from the image itself whether `WSM02` is a weighing scale, since the model
code alone does not say so. It is **not**: the application section contains an under-mattress
**pressure-sensor** pipeline (ADC → mmHg calibration → sleep-stage/apnea/snoring/movement/heart-
rate-variability analytics; `08-measurement-display-power.md`), a command named
`WPP_CMD_WSM_GENERAL_SETTINGS` (the device naming a command after its own `WSM` product family;
`07-ble-setup.md`), and a per-model cloud hostname `wsm02-bs%s.withings.net`
(`05-network-protocol.md`) — and **no** load-cell/strain-gauge, bio-impedance, or body-composition
(fat/muscle/bone/hydration) string of any kind anywhere in the image (`strings.md`'s negative-
evidence section). This matches `docs/developer/21-more-withings-devices-plan.md`'s own
documentation of `WSM02` as the **Sleep / Sleep Analyzer**, an under-mattress sleep-tracking mat —
confirmed here independently, from the firmware's own content, not merely carried over from that
document.

- File: `firmware-files/wsm02_6201_stock.bin`, 914,360 bytes.
- SHA-256: `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3`.
- Corroborated by two independent public sources quoted in
  `docs/developer/21-more-withings-devices-plan.md` (`nphil/openthings` issue #1 and
  `rworne/withings-ble-protocol-study`'s `docs/SLEEP.md`), both reporting the same digest for the
  stock image originally served from `https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin`.
- **Not** inspectable by `tools/yowfirmware` (`go run ./tools/yowfirmware inspect --model WSM02
  firmware-files/wsm02_6201_stock.bin` → `"Unsupported scale model or recipe"` — `WSM02` is absent
  from the tool's supported-model list). This page's container cross-check (`01-container.md`)
  was therefore done by hand against `pkg/yow/patch/legacy.go`'s own logic, byte-for-byte, not by
  a successful tool run.

## Summary

This is authorized static analysis only — nothing from the image was executed. The container
holds four sections in the same legacy format used across this repository's other stock images: a
**main-MCU application** (ARMv7-M Thumb, load base `0x4000` — confirmed from the container
header's own embedded reset vector, not merely assumed; entry `0xde9c`), a **Wi-Fi co-processor
blob** and a **Bluetooth co-processor blob** that are **byte-for-byte identical** to the ones
already analysed for `WBS04` (and shared further with `WBS05`/`WBS06`;
`09-wifi-bluetooth-coprocessors.md`) — i.e. the Sleep Analyzer and several Withings scales reuse
the exact same combo-radio firmware — and a **16 KiB bootloader** (declared version 6, but a
*different* byte-for-byte blob from `WBS04`'s own version-6 bootloader).

The application implements: a Withings cloud-sync client ("WsLib") over HTTPS, with **picotls**
(TLS 1.3, Ed25519 client certificate, CSR generation) — a library this review did **not** find in
`WBS04`'s application; a Wi-Fi station/AP-mode client with its own DHCP server for setup; **BLE
with a `WPP_CMD_*` command dispatcher used for onboarding** (per the device's published "no
Bluetooth after setup" spec), including a notable finding that the same picotls stack is also
wired into a "**WPPS**" (WPP Secure) layer carried **over BLE**, not only over Wi-Fi — new evidence
for a device this repository's own `docs/developer/21-more-withings-devices-plan.md` had
previously treated as unconfirmed for TLS-over-BLE; an under-mattress pressure-ADC measurement
pipeline computing sleep stage, apnea/hypopnea index, snoring, movement and heart-rate-variability
metrics; an OLED display (not the dual-LCD of the scale family); external SPI flash for raw-data
logging and firmware-update staging; a FreeRTOS/lwIP/WICED (`wwd_`) networking stack; and the same
interactive UART debug shell pattern (`shell>`) found across this device family. No battery/
charging subsystem was found — consistent with a mains/USB-powered mattress sensor, not a
battery-powered handheld device.

## Headline findings

- **Container**: fully parsed by hand against `pkg/yow/patch/legacy.go`'s exact logic (every CRC,
  bound and version-word check recomputed and matched); every byte of the 914,360-byte file
  accounted for (`01-container.md`).
- **Not a weighing scale** — the under-mattress pressure/sleep analytics pipeline and the total
  absence of load-cell/impedance/body-composition strings settle this from the firmware's own
  content (`08-measurement-display-power.md`, `strings.md`).
- **Shares its Wi-Fi/Bluetooth radio firmware with scale products** (`WBS04`, `WBS05`, `WBS06`),
  byte-for-byte identical — a stock combo-radio component reused across an otherwise unrelated
  product line (`09-wifi-bluetooth-coprocessors.md`).
- **Uses picotls (TLS 1.3) with an Ed25519 client certificate**, both over HTTPS/Wi-Fi and, newly
  found here, over a BLE "WPPS" channel — resolving `WBS04`'s own "TLS library unidentified" open
  question for this specific device, and refining this repository's existing device-plan page's
  uncertainty about TLS-over-BLE on this model (`06-tls.md`, `07-ble-setup.md`).
- **A per-model cloud hostname**, `wsm02-bs%s.withings.net`, distinct from the scale family's
  generic host (`05-network-protocol.md`) — not previously documented in this repository.
- **A leaked developer build path** names the toolchain (`cortex-toolchain`), a newlib version
  (`4.3.0.20230120`) and a developer username (`mbouillot`), recorded here as data found in the
  image, not acted on (`03-architecture.md`).
- **No key, certificate or credential value was extracted or hashed**: four high-entropy byte runs
  in the application section are flagged as unidentified candidates (offset + SHA-256 only, per
  the brief's rule), not confirmed as any specific secret (`06-tls.md`).
- **No symbol table anywhere**: all 2,512/1,411/110 application/wifi/bootloader functions are
  `FUN_<addr>`; subsystem attribution throughout this document set comes from strings, not symbols
  (`functions.md`).

## Coverage

| Section | Functions | Written | Failed | External thunks | Decompiled dir |
| --- | --- | --- | --- | --- | --- |
| application | 2,513 | 2,512 | 0 | 1 | `decompiled/application/` |
| wifi | 1,412 | 1,411 | 1 | 0 | `decompiled/wifi/` (carried over unchanged from `WBS04`'s identical blob) |
| bootloader | 111 | 110 | 0 | 1 | `decompiled/bootloader/` |
| bluetooth | — | — | — | — | none (opaque radio blob, byte-identical to `WBS04`'s, as expected) |

Source: `decompiled/*/decompile-journal.jsonl` status counts (`functions.md`).

## Document index

1. `01-container.md` — container header, section records, CRCs, byte accounting, parser cross-check.
2. `02-memory-and-boot.md` — CPU/ISA, load bases, RAM/flash/MMIO map, boot path.
3. `03-architecture.md` — RTOS/libraries (FreeRTOS, lwIP, WICED, picotls, newlib), call-graph overview.
4. `04-boot-and-update.md` — bootloader state machine, update/gold-recovery flow.
5. `05-network-protocol.md` — Wi-Fi client/AP, the Withings cloud ("WsLib") sync protocol.
6. `06-tls.md` — picotls/TLS 1.3 setup and certificate verification.
7. `07-ble-setup.md` — BLE `WPP_CMD_*` dispatcher, pairing, and the "WPPS" TLS-over-BLE finding.
8. `08-measurement-display-power.md` — pressure/sleep measurement, OLED display, power, console shell.
9. `09-wifi-bluetooth-coprocessors.md` — the vendored Broadcom radio firmware, shared with `WBS04`/`WBS05`/`WBS06`.
10. `functions.md` — function inventory and coverage, grouped by address range.
11. `strings.md` — notable strings with addresses, plus the negative-evidence list for the product identification.

## Open questions (collected from all pages)

- Exact MCU part/vendor (no identifying string found).
- The bootloader's true load base (`0x0` is REA's unconfirmed default).
- Whether `WSLIB_SIGNATURE_ERROR` on the firmware-update path reflects a real cryptographic
  signature check, or a CRC/length check reusing that name.
- The GATT service/characteristic UUIDs actually used for BLE onboarding and "WPPS".
- How (or whether) per-user/per-side recognition is determined for this product.
- Identity of the four high-entropy byte runs in the application section.
- Exact meaning of `type=1` vs. `type=4` in the raw-data cloud-store calls.

## How to reproduce

```bash
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WSM02 firmware-files/wsm02_6201_stock.bin   # fails: unsupported model
python3 -c "
import zlib, struct
data = open('firmware-files/wsm02_6201_stock.bin','rb').read()
print(hex(zlib.crc32(data[:0x28])), hex(struct.unpack_from('<I', data, 0x28)[0]))
"
strings -n 6 firmware-files/wsm02_6201_stock/sections/application.bin | grep -i pressure
```

All evidence JSON referenced above is under
`firmware-files/wsm02_6201_stock/evidence/<section>/`; all pseudocode is under
`firmware-files/wsm02_6201_stock/decompiled/<section>/functions/<address>.c`. No section's `.bin`
was modified; nothing from the image was executed.
