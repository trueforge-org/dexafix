# Memory, CPU and boot — `sct01_1401_stock`

All CPU/ISA/base claims come from `evidence/application/` and the raw vector
bytes; marked **observed / inferred / unknown**.

## CPU / ISA (observed)

- **ARMv7-M (ARM Cortex-M, Thumb-2)**, little-endian, 32-bit. Source:
  `evidence/application/002-inspect_firmware_architecture_candidates.json` —
  detector `cortex-m-vector-table` matched (1 candidate table) and
  `instruction-signature-census` top profile `arm-thumb-le` (3563 hits);
  `embedded-elf-census`, `uimage-header`, `esp-image-header` and
  `elf-dynamic-table` all `no_match` (headerless raw image, no ELF/uImage).
- `assumed_variant` in `sections.json` is `armv7-m`; this is **confirmed** by the
  valid Cortex-M vector table (below), not merely assumed.
- Exact MCU part/vendor is **unknown**: no SVD, no part-number string. Peripheral
  drivers name an **Azoteq IQS213** capacitive sensor and a **Broadcom BCM43430A1/
  BCM4343A1** combo radio (`strings.md`), but those are companions, not the host
  MCU.

## Load base and entry (observed / confirmed)

From `evidence/application/003-inspect_firmware_vector_table.json` and the raw
bytes at file offset `0x84` (= application section offset 0):

| Fact | Value | Source |
| --- | --- | --- |
| Load base (`assumed_base`) | `0x4000` | `sections.json`; **confirmed** below |
| Vector table address | `0x4000` (section offset 0) | vector-table evidence |
| Initial stack pointer (SP) | `0x20010000` | `data[0x84:0x88]` = `00 00 01 20` |
| Reset vector word | `0x000172a5` | `data[0x88:0x8C]` = `a5 72 01 00` |
| Reset code address | `0x172a4` (Thumb) | reset word with bit0 cleared |
| Active ARM vector entries | 202 of 256 | vector-table summary |
| `vtor_aligned` | true | vector-table summary |

**Why the base is confirmed, not assumed**: with base `0x4000`, the reset handler
`0x172a4` and every active handler slot fall inside the application's own code
range `[0x4000, 0x4000+0x65670) = [0x4000,0x69670)`. SP `0x20010000` is a typical
Cortex-M SRAM top. The reset function at `0x172a4` decompiles as a standard C
runtime entry (zeroes `.bss`, copies `.data`, then branches to the app) —
`decompiled/application/functions/0x172a4.c` (named `entry`). A wrong base would
scatter the handler addresses outside any mapped code; they all land in-range, so
`0x4000` is the real link address. (This is the base REA also seeded the raw-binary
analysis with — see the journal `limitations`: "maps file offset 0 at 0x4000 and
seeds the entry 0x172a4".)

## RAM / flash map (inferred unless noted)

- **SRAM top `0x20010000`** (observed from initial SP) ⇒ the `0x20000000` SRAM
  region of a Cortex-M; size ≥ 64 KiB up to SP. **Inferred**.
- **Internal flash** holds the application at base `0x4000` (so `0x0000–0x3FFF`
  below it is reserved — consistent with the 16 KiB **bootloader** sitting at the
  bottom of flash and the vector table of the app being relocated to `0x4000`).
  **Inferred** from base + the bootloader's role.
- One application function thunks to an **external** address `0x1fff05c8`
  (`decompiled/application/decompile-index.json`, `EXT_FUN_1fff05c8`). `0x1fff0000`
  is the classic **system/boot ROM** window on several Cortex-M parts; this is
  **inferred** to be a vendor boot-ROM routine, part otherwise **unknown**.
- **External SPI flash** is present and is the firmware-bank + database store:
  the console/`DBLIB` strings name `rom=0, bank1=1, bank2=2`, `fw_0/fw_1`,
  `dblib_0/1/2`, `raw_data`, and errors `[DBLIB_PORT] Can't open External Flash`,
  `[DBLIB_PORT][COPYBANKTOBANK]` (`strings.md`). **Observed** (strings), layout
  details **inferred** — see `04-boot-and-update.md`.

## Boot and firmware-update path (observed from bootloader strings)

The 16 KiB **bootloader** section (version 10, compile date **Thu Mar 24
18:41:30 CET 2016**, observed string `[Withings] Compile date : ... on
clement-Precision-M2800`) implements a multi-mode boot state machine. Observed
mode strings (`sections/bootloader.bin`):

- `******** FIRST BOOT ********` / `BOOTHELLO`
- `******** UPDATE BOOT 1 ********`, `******** UPDATE BOOT 2 ********`,
  `UPDATE BOOT - CRC failed`, `UPDATE BOOT - Erasing internal flash`,
  `UPDATE BOOT - Flashing firmware`, `UPDATE BOOT - Ready to boot`
- `******** GOLD BOOT ********`, `GOLD BOOT - Erasing internal flash`,
  `GOLD BOOT - Flashing firmware`, `GOLD BOOT - Ready to boot`
- enum tokens `UPDATE_BOOT_1`, `UPDATE_BOOT_2`, `GOLD_BOOT`, `NORMAL_BOOT`,
  `DEFAULT_BOOT`; `Reboot to `, `mfgid corrupted` / `mfgid write error`.

Interpretation (**inferred**): on normal boot the bootloader validates and jumps
to the application at `0x4000`. On an update, it reads the new image from an
external-flash **bank** (`UPDATE_BOOT_1/2` = the A/B bank chosen), CRC-checks it,
erases and reflashes internal flash, then boots. `GOLD_BOOT` is a factory-
recovery fallback that reflashes a known-good "gold" image. The bootloader also
initialises `iqs213`, `tpa_ldo` (thermopile sensor LDO) and `bat_measure` early
(observed strings), i.e. it can show a minimal UI / check battery before the app
runs. See `04-boot-and-update.md` for the cloud side of the update check.

## Unknowns

- Host MCU part number and exact flash/RAM sizes (no SVD/part string).
- Precise internal-flash partitioning and the external-flash bank offsets (only
  the bank *indices* are observed).
- The `0x1fff05c8` external routine (boot-ROM) — address observed, identity
  unknown.
