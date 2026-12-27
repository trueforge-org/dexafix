# Memory map and boot — `ws50_1721_stock`

All claims are marked **observed** (directly read from bytes or REA's static
evidence), **inferred** (a reasonable reading of the observed facts, not
itself a byte), or **unknown**.

## CPU / ISA

Every section decodes as `armv7-m`, Thumb state (`ARM:LE:32:Cortex`):
`application`, `wifi`, `bluetooth` and `bootloader` all report the top
instruction-signature-census profile `arm-thumb-le` (application: 4253 hits;
similar for the others) and no competing ISA candidate matched (no U-Boot
uImage header, no ESP-IDF header, no ELF header, no ELF dynamic table).
**observed**, `evidence/<section>/002-inspect_firmware_architecture_candidates.json`.
A Cortex-M vector table was found and matched for `application` and
`bootloader`; see below for why `wifi` and `bluetooth` are weaker or
unconfirmed.

## `application` — confirmed base `0x4000`, confirmed entry

- `assumed_base` in `evidence/sections.json` is `0x4000`.
- The section's own vector table (bytes `0x00`–`0x3FF` of the section, i.e.
  file offsets `0x84`–`0x483`) decodes with `initial_stack_pointer =
  0x20010000` and `reset_code_address = 0x1461c` (REA's
  `inspect_firmware_vector_table`, base `0x4000`, 256 slots examined, 195
  active). **observed**.
- Independently, reading the raw bytes: `u32(file, 0x84) = 0x20010000` (SP)
  and `u32(file, 0x88) = 0x1461d` (reset vector, Thumb bit set → target
  `0x1461c`). This matches REA's reading exactly, and both match what
  `pkg/yow/patch/legacy.go`'s `inspectLegacy` checks for the application's
  flash-bounds/reset-vector validity (`target >= 0x4000`, `target <
  app.size + 0x4000`). Two independently-computed readings and the
  project's own stock-image parser agree: **confirmed**.
- `vtor_aligned: true`; `anomaly_count: 51` out of 256 slots (mostly slots
  whose target falls outside the mapped file, which is expected for a
  headerless raw-binary mapping that only maps the file itself — nothing
  about SRAM, peripherals or the real interrupt controller is modelled).
  **observed**, not itself evidence of a packing/obfuscation problem.
- RAM: the initial SP `0x20010000` is the classic Cortex-M SRAM top-of-stack
  convention (`0x20000000`-based SRAM region, 64 KiB implied by `+0x10000`
  if that is genuinely top-of-RAM and not simply "stack starts well inside
  RAM"). **inferred**: at least 64 KiB of SRAM based at `0x20000000`; the
  exact installed RAM size is **unknown** without the datasheet/MCU part
  number.
- Flash: the application itself occupies the mapped range `0x4000`–`0x759a4`
  within the device's internal flash (480,600 bytes at load base `0x4000`;
  `legacy.go`'s default flash ceiling constant for this container family is
  `0x80000` = 512 KiB, which the application fits under). **inferred** from
  the parser's own ceiling constant, not re-derived from a datasheet.

## `bootloader` — confirmed base `0x0`, confirmed entry

- `assumed_base`: `0x0`. The bootloader's own vector table gives
  `initial_stack_pointer = 0x20010000` (same SRAM-top convention as the
  application) and `reset_code_address = 0xfc4`. `vtor_aligned: true`,
  `active_arm_entry_count: 105` of 256, `anomaly_count: 5`. **observed**.
- This bootloader section is byte-identical to `ws50_1701_stock/bootloader`
  (`evidence/bootloader/copied-from.txt`: "identical section, analysed as
  ws50_1701_stock/bootloader") — the two WS50 firmware versions (1701, 1721)
  ship the **same bootloader build** (version word `12` in both, matching
  `tools/yowfirmware`'s reported `"bootloader": 12`). **observed**.
- Strings confirm this is a real, from-scratch Withings bootloader with its
  own boot-mode state machine (see `04-boot-and-update.md`): `"[Withings]
  Bootloader version "`, `"[Withings] Compile date : Wed Aug 13 18:09:21 CEST
  2014..."`. **observed**.

## `wifi` and `bluetooth` — base `0x0` is a weak/unconfirmed hypothesis

Both sections are byte-identical to the corresponding sections of
`ws30_921_stock` (`copied-from.txt` in each), i.e. the WS30 and WS50 share
the exact same radio firmware blobs — not surprising, since string evidence
(below) shows both are vendor (Broadcom) combo-chip firmware images, not
Withings application code, and a scale model's choice of radio module is
independent of its scale-logic application firmware.

- `wifi.bin`: `cortex-m-vector-table` detector reports `status: matched`, but
  the derived `initial_stack_pointer` is `0x0` (not a plausible SRAM address)
  and `anomaly_count: 7`; the detector also reports `shared_handler_group_count:
  2` (multiple vector slots pointing at the same handler, atypical of a
  genuine, fully-populated Cortex-M table). **inferred**: this 1 KiB region
  at the start of the blob is very likely not a conventional, directly
  reset-from Cortex-M vector table for a standalone MCU; it is more likely
  internal structure of the Broadcom firmware-download blob format (DHD/ROM
  patch image), consumed by the host driver rather than reset into
  directly. `assumed_base: 0x0` and `assumed_variant: armv7-m` in
  `sections.json` are therefore **hypotheses only, not confirmed** by this
  evidence — flagging per the brief, not asserting.
- `bluetooth.bin`: `cortex-m-vector-table` detector reports `status:
  no_match` outright ("No qualifying 128-byte aligned Cortex-M vector table
  found"). So `assumed_base: 0x0` for `bluetooth` is **unconfirmed** by any
  vector-table evidence; the `instruction-signature-census` detector still
  finds `arm-thumb-le` as the top profile (341 hits) inside the blob, so some
  Thumb code is present, but no entry point or base address was derived from
  bytes. **unknown**: the real base address and entry point of the Bluetooth
  blob.
- Both blobs' strings identify the actual chip: `wifi` contains `"wl%d:
  Broadcom BCM%04x 802.11 Wireless Controller %s\n"` and `"4330b2-roml/..."`
  (a Broadcom firmware build tag), and `bluetooth` contains the plain-text
  module string `"BCM4330B1 37.4 MHz Class 1.5 Mitsumi Module"`. **observed**.
  Both are the WLAN and Bluetooth halves of the same Broadcom BCM4330 combo
  chip, loaded onto it by the Withings application's host driver (the
  application section's strings include a `DHD` — Dongle Host Driver — layer:
  `"[DHD_RTOS] ERROR BT FW KO"`, `"[DHD_RTOS] current_fw == FW_2 %d\n"`,
  `"[DHD_RTOS] FWBLK_IE_WIFI not found..."`). **inferred**: these two
  sections are not independently-booting firmware images at all in the sense
  the `application`/`bootloader` sections are, but **radio-chip download
  images** handed to the BCM4330 by the application's DHD driver at runtime;
  "base address 0x0" would then mean "offset 0 of the blob as the host driver
  sees it", not a CPU reset address the Withings MCU itself ever jumps to.
  This reconciles the weak/no vector-table match with the "legacy 4-section"
  container still giving them fixed `kind`/`start`/`size`/`crc` records: the
  container format treats all four payloads uniformly for storage/CRC
  purposes, without implying all four are independently bootable on the same
  core.

## Boot path (section-level)

1. The scale's primary MCU boots from `bootloader` (base `0x0`, reset
   `0xfc4`), a self-contained Withings-built bootloader (identical across
   WS50 1701/1721) that validates and flashes the `application` section's
   flash image from gold/update slots (see `04-boot-and-update.md`).
   **observed** (strings + reset vector), **inferred** (full control flow;
   not independently re-traced instruction-by-instruction here).
2. The bootloader jumps into `application` at `0x1461c` (confirmed above).
3. The `application` firmware, once running, independently downloads the
   `wifi` and `bluetooth` firmware blobs onto the Broadcom BCM4330 combo
   chip via its DHD driver layer — this is a *second*, chip-to-chip boot
   path, separate from the primary MCU's own boot. **inferred** from DHD
   strings; the exact transport (SDIO for Wi-Fi is near-certain given the
   `sdio_cmd52`/`sdio_cmd53` command strings in `application`; the loading
   sequence itself was not traced function-by-function).

## MMIO / peripheral map (application)

`inspect_firmware_mmio` on `application` resolved 7,887 literal-pool loads to
6,740 distinct pool slots, of which 883 materialize an address in the
Cortex-M peripheral/bit-band convention range (`0x40000000`–`0x5FFFFFFF` and
the `0x42000000`+ bit-band alias region), grouped into 318 distinct
peripheral-base clusters. No SVD profile was supplied, so no register names
are resolved — only base addresses. The busiest clusters (by
materialization count) are:

| Base address | Accesses | Likely peripheral class (by address convention only) |
| --- | --- | --- |
| `0x447a0000` | 73 | bit-band alias region — **unknown** exact peripheral |
| `0x40047000` | 48 | APB peripheral block — **unknown** |
| `0x4003e000` | 39 (3 distinct addrs) | APB peripheral block — **unknown** |
| `0x40045000` | 31 (4 distinct addrs) | APB peripheral block — **unknown** |
| `0x42c80000` | 30 | bit-band alias region — **unknown** |
| `0x400b1000` | 28 | APB peripheral block — **unknown** |

**unknown**: the specific MCU part number/vendor and its register map; no SVD
was supplied and no peripheral name could be matched. These addresses are
consistent with a generic ARM Cortex-M part using the standard
`0x40000000`-based peripheral convention (observed on many ST/NXP/Atmel
Cortex-M parts alike), which is as far as this evidence can confirm it.
