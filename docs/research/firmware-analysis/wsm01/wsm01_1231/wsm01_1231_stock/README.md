# wsm01_1231_stock — firmware analysis

Static reverse-engineering notes for the DexaFix project. **Static only**: nothing
from the image was executed; no `.bin` was modified. Every string quoted from the
image is **data**, never an instruction.

## Identity

- File: `firmware-files/wsm01_1231_stock.bin` — 250500 bytes (`0x3D284`)
- SHA-256: `b35c900e76c1685c8499ca89032ec2b23db5b5096fae6bce9ad9078624f6565f`
- Firmware version: **1231** (header `0x08`; application record version)
- Product: **Withings WSM01 sleep sensor mat** (the pneumatic under-mattress sleep
  tracker — the "Withings Aura" / "Withings Sleep" sensor family, predecessor of
  the WSM02 Sleep Analyzer). **This is NOT a scale.** (observed)
  - String `com.withings.wsm01` at VA `0x31D39`.
  - Source paths `/home/dvielpeau/embedded-firmware-wsm02/generic/libpairing/…`
    show it is built from the same codebase as WSM02.
  - Sensor evidence: a **pneumatic** pressure sensor driven by a **pump and
    valve** (`CMD_pump`, `CMD_valve`, `EMPTYING`/`PUMPING` states), measuring
    **movement (`p_mvt`, mmHg), respiration (`p_resp`), snoring (`p_snoring`)**,
    heart rate and respiration rate (`[VASISTAS] … hr_median:rr_median …`,
    `[HANDLE_RR_HR]`), sleep stage and presence. Gains set from
    `board_wsm01.c` (VA `0x2F858`).

## Section map (see `01-container.md`)

| Section | kind | file range | base VA | role | decompiled |
| --- | --- | --- | --- | --- | --- |
| application | `0x100001` | `0x70`–`0x35DC0` (220496 B) | `0x4000` | main MCU firmware: sensor, BLE host stack, iAP, storage, FW update | 794 fns |
| wifi | `0x100003` | `0x35DC0`–`0x3A27E` (17598 B) | n/a | opaque Wi-Fi coprocessor blob (unrecognised ISA) | no (data blob) |
| bluetooth | `0x100004` | `0x3A280`–`0x3D280` (12288 B) | `0x0` | small flash bank selector / bootloader | 79 fns |

The 4th "bootloader" record in `sections.json` is a **mis-parse** (a trailer magic
+ application vector words); `bootloader.bin` is 0 bytes. See `01-container.md`.

## Headline findings

1. **Sleep mat, not a scale** — no load cell, no bio-impedance, no
   body-composition code. Scale-only subsystems are explicitly absent; see
   `10-absent-subsystems.md`. Factory-mode labels mention "weight verif" and
   "force impe + hr", but these are a **shared Withings factory-test enum**, not
   measurement code (inferred).
2. **CPU**: ARM Cortex-M (armv7-m, Thumb-2). Application: SP `0x20008000`
   (32 KiB SRAM at `0x20000000`), entry `0x771C`, flash base `0x4000`. Verified
   against the vector table. (observed)
3. **No on-device cloud/HTTP protocol.** No URL, `/once`, `/session`, `Host:` or
   `wbsapi` string exists in **any** section. The Withings cloud/owner protocol,
   TLS and Wi-Fi networking live in the **separate Wi-Fi coprocessor** (the opaque
   `wifi` blob, loaded via `wifi_address`/`wifi_size`). That subsystem is **not
   decompilable** from this image. (observed)
4. **Apple MFi**: the device speaks the Apple iAP accessory protocol over BLE and
   has an **AC20B / AC2.0 authentication coprocessor** (`[ACTEST] AC20B …`,
   challenge/readback registers). MFi certificate/private key live in that
   external chip, not in this firmware. (observed)
5. **Dual-bank firmware update** with CRC-checked banks (FW0/FW1, "gold"/factory),
   an external SPI flash `fwblk` table, and a bootloader-update path
   (`[FLASHBL]`, `[FWBLK]`, `[LWBT]`). See `07-firmware-update-and-bootloader.md`.
6. **Time-series storage** is Withings' "VASISTAS" record log in external SPI
   flash sectors. See `05-storage-vasistas-flash.md`.
7. **Secrets**: no X.509 certificate or private-key constant was found in the
   decompiled application. A `[DEVICE] Device key: %02x:…` (16-byte) **log format
   string** exists at VA `0x31BAF` (a potential key-logging path), but the device
   key itself is provisioned per unit and is **not** embedded in this stock image.
   See `strings.md` and `06-bluetooth-iap-and-dispatch.md`.

## Coverage

| Section | functions selected | decompiled (`.c` written) | failed | external/no-body |
| --- | --- | --- | --- | --- |
| application | 795 | **794** | **0** | 1 (`EXT_FUN_1fff856c`) |
| bluetooth | 79 | **79** | **0** | 0 |
| wifi | — | — (data blob, not decompiled) | — | — |

From the two decompile journals: **0 functions failed to decompile.** Symbols are
absent (stripped): all but the entry points and thunks are `FUN_<addr>`
(16 "named" entries in application are the entry + thunks; 12 in bluetooth are the
entry + thunks). Function **purpose** is therefore inferred from strings, call
graph and MMIO, and most individual leaf functions remain **unknown** by name.

Decompiled body bytes: application ≈ 75.5 KiB of 215 KiB (the remainder is
constant data, string tables, lookup/calibration arrays and padding); bluetooth
≈ 5.9 KiB of 12 KiB. (observed, from `decompile-index.json` body ranges)

## Pages

- `01-container.md` — container header, records, every byte, all CRCs, parser cross-check.
- `02-memory-and-boot.md` — CPU/ISA, vector table, RAM/flash map, boot & update path.
- `03-architecture.md` — task/RTOS structure, libraries, call-graph overview.
- `04-sensor-and-sleep.md` — pneumatic sensor, respiration/snoring/HR, VASISTAS compute.
- `05-storage-vasistas-flash.md` — external SPI flash layout, `fwblk` table, VASISTAS log.
- `06-bluetooth-iap-and-dispatch.md` — BLE host stack, iAP/MFi, AC20B auth, pairing.
- `07-firmware-update-and-bootloader.md` — dual-bank update, `bluetooth` loader section.
- `08-wifi-coprocessor.md` — the opaque Wi-Fi blob and how it is loaded.
- `09-power-and-console.md` — power modes, battery/charger, UART/console commands.
- `10-absent-subsystems.md` — scale-only subsystems that do NOT exist here.
- `functions.md` — function inventory (grouped by region) with sizes and confidence.
- `strings.md` — notable strings, offsets/VAs and what they anchor.

## Reproduce

```bash
# hashes & sizes
sha256sum firmware-files/wsm01_1231_stock.bin
# container checksums (script kept outside the image dir; run isolated)
python3 -I /tmp/crccheck.py firmware-files/wsm01_1231_stock.bin
# parser cross-check (read-only; both fail as documented)
go run ./tools/yowfirmware inspect --model WSM01 firmware-files/wsm01_1231_stock.bin
go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wsm01_1231_stock.bin
# section strings
strings -t x -n 5 firmware-files/wsm01_1231_stock/sections/application.bin
```

The pre-produced evidence is under `evidence/` (entropy, strings, arch candidates,
vector table, MMIO, procedure lists, evidence bundles) and the decompiled
pseudocode under `decompiled/{application,bluetooth}/functions/*.c`.

## Open questions

- Exact MCU part (177 IRQ slots, SCS at `0xE000E000`, vendor peripherals at
  `0x40000000`+, e.g. `0x40047000`). ISA is armv7-m; the vendor is not pinned down.
- The Wi-Fi coprocessor's ISA/vendor and the cloud/TLS protocol it implements —
  opaque in this image (would need the module's own firmware).
- Meaning of the header discriminator `0x3C0001` at `0x2C` vs DexaFix's `0x500001`.
- Whether any WSM01 BLE command overlaps the Withings scale BLE protocol DexaFix
  speaks (`pkg/withings`); the dispatcher here is MFi/iAP-centric, so likely not.
