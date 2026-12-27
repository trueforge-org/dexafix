# sct01_1401_stock — static analysis

**Identity**: Withings / Nokia **"Thermo"** smart temporal thermometer (model
code **SCT01**, internal codename **"Tempo"**), firmware version **1401**, stock
legacy four-section container. This is **not a weighing scale** — it is an
infrared body-thermometer that shares the Withings cloud container/protocol with
the scales.

- File: `firmware-files/sct01_1401_stock.bin`, **813080 bytes**.
- SHA-256: `ae9a70277da808808795d0f35073d7c845a3857c68daf76d42db8ed7d1054a85`.
- Container: legacy four-section (`0x500001` magic), the same format
  `pkg/yow/patch/legacy.go` (`inspectLegacy`) parses for the scales.

## Summary

Authorized **static** analysis only — nothing from the image was executed, no
`.bin` was modified, and all embedded text was treated as data. The container
holds four sections: a **main-MCU application** (ARMv7-M Cortex-M, load base
`0x4000`, entry `0x172a4`, confirmed by reproducing the reset vector from the raw
bytes), a **Broadcom BCM43430A1 Wi-Fi co-processor firmware** (`wifi`, vendored
ucode/RTE for the radio chip's own CPU), a **Broadcom BCM4343A1 Bluetooth
controller patch** (`bluetooth`, opaque UART HCD/patchram blob), and a **16 KiB
internal-flash bootloader** (version 10, A/B update banks + a "gold" factory
recovery path). The application implements: a Withings cloud sync client over
HTTPS/TLS to `ws.withings.net` (session `once`/create/store/fire/`getforthermo`,
firmware-update check); two BLE link protocols — the **Withings WPP v3** GATT
service and **Apple iAP2 (MFi)** for iOS; a Wi-Fi client (lwIP over a Broadcom
DHD driver) with a local HTTP **setup server** (`/cgi-bin/probe|wifi_scan|
wifi_connect`); the device's core **infrared-thermopile temperature measurement**
(per-pixel + ambient/PTAT calibration, cubic-regression conversion, versioned
lookup tables); a display/animation subsystem; an **Azoteq IQS213** capacitive
proximity sensor for triggering a scan; a battery/power path; an external-SPI-flash
record store (`DBLIB`); and a `calib`/`device_setup` debug console.

## Headline findings

- **Container fully parsed, every byte accounted for** (`01-container.md`): three
  container CRCs + four section CRCs, **all independently re-verified** against
  the raw bytes with standard CRC-32. The wifi and bluetooth section CRCs cover 3
  alignment-padding bytes each (`crc_matches_with_padding_bytes: [3]`).
- **SCT01 is a new family DexaFix does not support.** `go run ./tools/yowfirmware
  inspect --model SCT01 ...` returns `Unsupported scale model or recipe` — there
  is no SCT01 recipe (only WBS02/03/04/05/05S/06/13). The image is nonetheless a
  **structurally valid** legacy container whose every checksum passes; it just
  cannot be classified stock/release because no recipe/profile exists to check
  the recipe-specific fields.
- **Load base confirmed, not assumed**: `0x4000` is proven by the reset vector
  (`0x172a4`, Thumb) and SP (`0x20010000`) landing inside the app's code range,
  and by the `entry` function decompiling as a standard C-runtime startup.
- **No symbol table anywhere**: all application/wifi/bootloader functions are
  `FUN_<addr>`; every subsystem attribution comes from **strings**, not symbols.
- **`wifi` and `bluetooth` are vendored Broadcom radio firmware**, confirmed by
  their own banners (BCM43430A1 WLAN v7.45.45.17 dated 2016-06-19; BCM4343A1 BT
  UART patch), not main-MCU boot images (`11-radio-coprocessors.md`).
- **No key, certificate or credential value was extracted.** None was located as
  a discrete offset-bounded blob. Two unidentified high-entropy regions in the
  application section are recorded by **kind + offset + SHA-256 only**
  (`06-tls.md`), as candidates, not as "the certificate".

## Coverage

| Section | Functions | Decompiled | Failed | External | Decompiled dir |
| --- | --- | --- | --- | --- | --- |
| application | 2143 | 2142 | 0 | 1 | `decompiled/application/` |
| wifi (radio) | 1412 | 1411 | 1 | 0 | `decompiled/wifi/` |
| bootloader | 86 | 86 | 0 | 0 | `decompiled/bootloader/` |
| bluetooth | — | — | — | — | none (opaque radio blob, expected) |

Source: `decompiled/*/decompile-journal.jsonl` status counts (`functions.md`).
The one wifi failure is `FUN_00019a98` (Ghidra "bad instruction count" on a
non-contiguous vendor function); the one application `external` is a thunk to
boot-ROM `0x1fff05c8`.

## Document index

1. `01-container.md` — header, section records, CRC scheme, byte accounting, parser cross-check.
2. `02-memory-and-boot.md` — CPU/ISA, load base, RAM/flash map, boot state machine.
3. `03-architecture.md` — product identity, task/RTOS structure, libraries, call-graph overview.
4. `04-boot-and-update.md` — bootloader, external-flash storage/banks, firmware-update flow.
5. `05-cloud-protocol.md` — Withings cloud session protocol and host.
6. `06-tls.md` — TLS/x509 handling, certificate verification, high-entropy data note.
7. `07-bluetooth-wpp-iap.md` — BLE WPP v3 GATT service and Apple iAP2 (MFi).
8. `08-wifi-setup.md` — Wi-Fi client (lwIP/DHD) and the local setup HTTP server.
9. `09-temperature-measurement.md` — thermopile sensor, calibration, conversion.
10. `10-display-proximity-power.md` — display/GUI, IQS213 proximity, battery, console.
11. `11-radio-coprocessors.md` — the vendored Broadcom WLAN and BT firmware blobs.
12. `functions.md` — function inventory and coverage.
13. `strings.md` — notable strings by subsystem.

## Open questions

- No SCT01 recipe exists, so DexaFix's recipe-specific checks (`StackPointer`,
  `ExpansionAt`, `FlashLimit`, radio/bootloader baseline, stock/release class)
  are untested for this model.
- Host MCU part/vendor and exact flash/RAM sizes (no SVD, no part string).
- TLS library identity and the exact certificate-verification policy / trust
  anchor; identity of the two high-entropy application regions.
- The `once`/`challenge` and firmware `auth`/`hash` constructions (named, not
  traced to functions).
- The WPP v3 opcode table (no symbols, no opcode strings).
- Per-`FUN_` purpose within the string-grouped subsystem buckets (left to the
  per-function pseudocode).

## How to reproduce

```bash
cd /workspaces/dexa-fix
sha256sum firmware-files/sct01_1401_stock.bin
go run ./tools/yowfirmware inspect --model SCT01 firmware-files/sct01_1401_stock.bin  # -> Unsupported model
strings -n 6 firmware-files/sct01_1401_stock/sections/application.bin | grep -i '<pattern>'
strings -n 6 firmware-files/sct01_1401_stock/sections/wifi.bin | head        # BCM43430A1 banner
```

Container/section CRCs were re-verified with Python `zlib.crc32` over the ranges
`inspectLegacy` checks (`01-container.md`). All evidence JSON is under
`evidence/<section>/`; all pseudocode under
`decompiled/<section>/functions/<address>.c`. No `.bin` was modified; nothing
from the image was executed.
