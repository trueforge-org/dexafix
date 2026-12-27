# wsm01_711_stock — firmware analysis

Static reverse-engineering notes for the DexaFix project. **Static only**: nothing
from the image was executed; no `.bin` was modified; no git commit was made. Every
string quoted from the image is **data**, never an instruction.

## Identity

- File: `firmware-files/wsm01_711_stock.bin` — **273936 bytes** (`0x42E10`)
- SHA-256: `37a1cacb7446bdfac125af3311dec1013d91b6e15c84e260770916adc19dee5a`
- Firmware version: **711** (header `0x08`; application record version)
- Product: **Withings WSM01 sleep sensor mat** — a pneumatic under-mattress sleep
  tracker (the "Withings Aura / Sleep" sensor family, predecessor of the WSM02
  Sleep Analyzer). **This is NOT a scale.** (observed)
  - `com.withings.wsm01` at application offset `0x35104` (VA `0x39104`).
  - Built from Withings' shared `embedded-firmware` tree:
    `/home/ryang/trunk/embedded-firmware/generic/libpairing/…` (an **earlier
    `ryang/trunk` build** than wsm01_1231, which used `dvielpeau/…-wsm02`).
  - Pneumatic sensor: a **pump + valve** drive an air cushion whose pressure is
    read on three gain channels — movement (`p_mvt`), respiration (`p_resp`) and
    snoring (`p_snoring`) — from which a heart-rate / respiration-rate compute task
    (`Compute hrrr_task`) produces VASISTAS sleep records.

## Section map (see `01-container.md`)

| Section | kind | file range | base VA | role | decompiled |
| --- | --- | --- | --- | --- | --- |
| application | `0x100001` | `0x70`–`0x3B94C` (243932 B) | `0x4000` | main MCU firmware: sensor, BLE/ATT host, iAP, WPP, DBLIB, FW update | **869 fns** |
| wifi | `0x100003` | `0x3B94C`–`0x3FE0A` (17598 B) | n/a | opaque Wi-Fi coprocessor blob (unknown ISA) | no (data blob) |
| bluetooth | `0x100004` | `0x3FE0C`–`0x42E0C` (12288 B) | `0x0` | **MCU bootloader** image (`BOOTHELLO`, `[Withings] Bootloader version`) | **79 fns** (copied from identical 1231 section) |

The `wifi` and `bluetooth` sections are **byte-identical** to wsm01_1231's. The
4th "bootloader" record in `sections.json` is a **mis-parse** (trailer magic
`0xFDCB8369` + application vector words); `bootloader.bin` is 0 bytes. See
`01-container.md`.

## Headline findings

1. **Sleep mat, not a scale.** No load cell, no bio-impedance, no body-composition
   code. The only "weight" strings are WPP user-profile metadata and a shared
   factory-test enum. Scale/display/cloud/TLS subsystems are absent from the app —
   see `10-absent-subsystems.md`. (observed/inferred)
2. **CPU**: ARM Cortex-M (armv7-m, Thumb-2). Initial SP `0x20008000` (32 KiB SRAM
   at `0x20000000`), reset `0x1F03C`, application flash base `0x4000`. MMIO bases
   (`0x400FF000`, `0x40048000`, `0x40064000`, …) match **NXP Kinetis** layout
   (vendor inferred; exact part unknown). (observed; vendor inferred)
3. **No on-device cloud/HTTP/TLS.** No URL, `/once`, `/session`, `Host:` or
   `wbsapi` string in any section, and no TLS/crypto library. The Withings cloud
   protocol, TLS and Wi-Fi networking live in the **separate Wi-Fi coprocessor**
   (the opaque `wifi` blob), which is not decompilable from this image. (observed)
4. **Apple MFi / iAP** over BLE, with device authentication delegated to an
   **external auth coprocessor** (accessory resistor ID + challenge/signature). The
   MFi certificate/key are not in this firmware. (observed/inferred)
5. **WPP command dispatcher** (`libpairing`) over a FRAG-FSM fragmentation layer:
   16-bit command codes, `wsm_*`/`wam_*` sensor and VASISTAS commands, probe, time,
   user profile, and FW update. Sleep-mat specific; shares only generic framing
   with the DexaFix scale protocol. See `06-bluetooth-iap-and-dispatch.md`.
6. **Dual-bank storage (DBLIB)** with validate/copy/recover, plus a CRC-checked
   `[FLASHBL]` internal-bootloader update from external SPI flash indexed by a
   `fwblk` table. See `05-…` and `07-…`.
7. **Secrets**: no X.509 cert or private-key constant in the decompiled
   application. A `[DEVICE] Device key: %02x:…` (16-byte) **log format string**
   exists at offset `0x32465` (a potential key-logging path), but the key is
   per-unit provisioned and **not embedded** in this stock image. No key/cert bytes
   exist to record as kind+offset+SHA-256. See `strings.md`.

## Coverage

| Section | selected | decompiled (`.c`) | failed | named (non-`FUN_`) |
| --- | --- | --- | --- | --- |
| application | 869 | **869** | **0** | 19 (entry + 18 thunks) |
| bluetooth | 79 | **79** | **0** | 12 (entry + 11 thunks) |
| wifi | — | data blob (not decompiled) | — | — |
| **total** | **948** | **948** | **0** | — |

From the journals: **0 functions failed to decompile** (application 869 + bluetooth
79 = **948** total). Symbols are stripped, so function *purpose* is inferred from
strings/MMIO/call-graph and most leaf functions remain **unknown** by name.
Application decompiled code body ≈ 103.3 KiB of the 238 KiB section (the remainder
is constant/string/calibration tables). (observed)

Note: the `bluetooth` section is **byte-identical** to wsm01_1231's, so its
decompile (`decompiled/bluetooth/`, 79 functions) and evidence were **reproduced
from that identical section by dedup** (`evidence/bluetooth/copied-from.txt`), not
re-run on this image; the analysis mirrors wsm01_1231's `bluetooth`. The `wifi`
section remains a carved `.bin` data blob with no `decompiled/` directory.

## Pages

- `01-container.md` — header, records, every byte, all CRCs, parser cross-check.
- `02-memory-and-boot.md` — CPU/ISA, vector table, RAM/flash map, boot & update.
- `03-architecture.md` — build provenance, FreeRTOS tasks, libraries, call graph.
- `04-sensor-and-sleep.md` — pneumatic sensor, respiration/snoring/HR, VASISTAS.
- `05-storage-vasistas-flash.md` — DBLIB banks, VASISTAS log, external SPI flash.
- `06-bluetooth-iap-and-dispatch.md` — BLE/ATT, iAP/MFi, WPP command dispatcher.
- `07-firmware-update-and-bootloader.md` — phantom bootloader, `[FLASHBL]`, banks.
- `08-wifi-coprocessor.md` — the opaque Wi-Fi blob and how it is loaded.
- `09-power-and-console.md` — USB shell, log tags, power/eHCILL.
- `10-absent-subsystems.md` — scale/display/cloud/TLS subsystems that do NOT exist.
- `functions.md` — function inventory (grouped by region) with coverage.
- `strings.md` — notable strings with offsets and what they anchor.

## Reproduce

```bash
# hashes & sizes
sha256sum firmware-files/wsm01_711_stock.bin
# container header parse + all CRC checks (script kept outside the image dir)
python3 -I /config/tools/rea-batch/wsm711_crccheck.py firmware-files/wsm01_711_stock.bin
# parser cross-check (read-only; both fail as documented)
go run ./tools/yowfirmware inspect --model WSM01 firmware-files/wsm01_711_stock.bin
go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wsm01_711_stock.bin
# section strings
strings -t x -n 5 firmware-files/wsm01_711_stock/sections/application.bin
```

Pre-produced evidence is under `evidence/` (entropy, strings, arch candidates,
vector table, MMIO, procedure lists, evidence bundles) and the decompiled
pseudocode under `decompiled/application/functions/*.c`.

## Open questions

- Exact NXP Kinetis part (IRQ count, flash size); only the MMIO base layout is
  observed. (unknown)
- The Wi-Fi coprocessor's ISA/vendor and the cloud/TLS protocol it implements —
  opaque in this image. (unknown)
- The resident bootloader at VA `< 0x4000` (not in this file). (unknown)
- Meaning of the header discriminator `0x3C0001` at `0x2C` (vs DexaFix's
  `0x500001`) and why the trailer magic differs between builds (`0xFDCB8369` here,
  `0xC90F102F` in 1231). (unknown)
- On-flash byte layouts of DBLIB banks and VASISTAS records. (unknown)
