# Memory map and boot — `wbs05_1651_stock`

All items marked **observed** come from `evidence/<section>/003-inspect_firmware_vector_table.json`
(for `application` and `bootloader`; `wifi`'s vector-table evidence was produced centrally against
the byte-identical `wbs04_2231_stock/wifi.bin`, see `evidence/wifi/copied-from.txt`) and from the
raw-byte dump used in `01-container.md`. `bluetooth` has no vector-table evidence because it is a
radio configuration blob, not ARM code (confirmed below).

## CPU / ISA

- `assumed_variant: "armv7-m"` for every section in `evidence/sections.json`. **Confirmed**: the
  vector-table decoder's `vtor_aligned: true` and clean reset-vector decode (odd/Thumb addresses
  below) for `application` and `bootloader` are consistent with a Cortex-M (ARMv7-M, Thumb-2) core.
  No ARM/A32 or RISC-V vectors were found (`arm_ar_slot_count`, `riscv_slot_count`: `0` in both
  summaries).
- The MMIO scan of `application.bin` (`evidence/application/004-inspect_firmware_mmio.json`)
  found peripheral materializations clustered at `0x4000_0000`–`0x400F_F000` (APB/AHB peripheral
  space) and the Cortex-M System Control Space at `0xE000_E000` (SCB, NVIC blocks recognized by
  `architecture_manual` basis). This address layout is generic Cortex-M (shared by several MCU
  families); it is resolved below to a specific vendor family from string evidence.
- **MCU family, confirmed from strings, not just address-range convention**: `application.bin`
  contains the literal strings `Kinetis address 0x%x`, `Kinetis CRC 0x%x`, `Kinetis size 0x%x`,
  and power-mode strings `pmc <MODE> <SEC>: switch in MODE mode during SEC`, `vlls`, and
  `go in VLLS standby mode for X seconds : <nb_seconds> <button> (0:no it, 1:it)`. **VLLS**
  ("Very-Low-Leakage Stop") and the `pmc`/`PMC` (Power Management Controller) naming are
  **NXP/Freescale Kinetis**-specific terms (not STM32's naming for the equivalent low-power
  modes), and `Kinetis` is named outright. **Observed**: this is an **NXP (ex-Freescale) Kinetis**
  Cortex-M MCU, superseding this report's earlier working assumption of an STM32 part. The exact
  Kinetis sub-family (e.g. KL0x/KL2x/KE1x) was not pinned down (no part-number string found), but
  the peripheral-space/SCS addresses above are consistent with Kinetis's own memory map, which
  closely follows the generic Cortex-M convention.
- The bootloader's one `<EXTERNAL>` call target, `0x1fff0898` (`decompiled/bootloader` function
  index, address `0x23fe`/`0x26e0`), falls in the `0x1FFF_0000` region Kinetis parts also use for
  their boot ROM / factory configuration area (this region convention is shared across several
  Cortex-M vendors, including Kinetis). **Inferred**: likely a call into on-chip boot ROM, not
  resolved further by static analysis alone.

## Load addresses and entry points

| Section | `assumed_base` (recipe) | Confirmed by vector table | Initial SP | Reset target | Reset word (Thumb bit) |
| --- | --- | --- | --- | --- | --- |
| application | `0x4000` | `base_address: "0x4000"`, `vector_table_address: "0x4000"` | `0x20010000` | `0x19a4c` | `0x19a4d` (bit0=1, Thumb) |
| wifi | `0x0` | `base_address: "0x0"` (from the wbs04 copy) | not separately re-derived (identical bytes to wbs04) | `0x2084` (decompile-index entry) | — |
| bluetooth | `0x0` | no vector table (data blob) | n/a | n/a | n/a |
| bootloader | `0x0` | `base_address: "0x0"`, `vector_table_address: "0x0"` | `0x20010000` | `0x9d8` | consistent (Thumb) |

All four `assumed_base`/`assumed_variant` values in `evidence/sections.json` are **confirmed**:
- `application`'s own bytes at file offset `0x84` (= VA `0x4000` relative start) hold
  `0x20010000` (SP) then `0x19a4d` (reset), which is exactly what the vector-table tool reports as
  `initial_stack_pointer`/`reset_code_address` (`0x19a4c`, even-aligned code address under the odd
  Thumb-bit vector word) for a table based at `0x4000`. This cross-checks against
  `legacy.go`'s own assertion `u32(data,0x84) == p.StackPointer` and the reset-vector bounds check
  in `01-container.md`.
- `bootloader`'s vector table at file offset `0` (section-local) gives the same SP
  (`0x20010000`, i.e. end of a 64 KiB SRAM region starting at `0x2000_0000`, again consistent
  with an STM32F2/F4-class part) and reset target `0x9d8`, based at `0x0`.
- `wifi`'s table (from the byte-identical wbs04 copy) is based at `0x0`, consistent with how
  `legacy.go` treats non-application sections (no stack-pointer/reset check is performed on them;
  they are validated only by size/CRC/digest against the recipe baseline).

`active_arm_entry_count` was `203` of `256` decoded slots for `application` and `92` of `256` for
`bootloader` — i.e. most of the Cortex-M exception/IRQ vector table is populated with real handler
addresses rather than a default/fault stub, consistent with a fully-fledged RTOS image rather
than a minimal loader (bootloader having proportionally fewer live vectors, as expected for a
small boot-only program).

## RAM / flash map (inferred from the above, no SVD/datasheet consulted)

- **Flash**: application code is linked to run starting at `0x4000` (i.e. the first `0x4000`
  bytes of on-chip flash are reserved for something else — almost certainly the bootloader's own
  vector table + code, which in this image is a *separate* raw section based at `0x0`, so the two
  are not simultaneously mapped at the same physical flash address; they occupy different flash
  regions of the same on-chip flash that the real device maps independently). Kinetis parts
  conventionally map internal flash starting at `0x0000_0000`, consistent with the bootloader's
  own `0x0` base; the application's `0x4000` base is simply an offset further into that same
  flash, past the bootloader's reserved region. **Inferred**, not re-derived from a specific
  Kinetis part's datasheet.
- **RAM**: both application and bootloader vector tables give an initial SP of `0x2001_0000`,
  i.e. the top of a `64 KiB` SRAM region ending at `0x2001_0000` if SRAM starts at `0x2000_0000`
  (the generic Cortex-M SRAM base, which Kinetis also uses). **Inferred**.
- **Peripherals**: `0x4000_0000`–`0x400F_FFFF` (APB/AHB) and `0xE000_E000` (Cortex-M SCS/NVIC),
  **observed** from the MMIO scan's peripheral-group table (`evidence/application/004-...json`,
  `top_peripheral_groups`), with no register-level names resolved (no SVD supplied).
- **Wi-Fi/Bluetooth combo radio**: the `wifi` and `bluetooth` sections are firmware for an
  **external** radio chip. The `bluetooth` section's strings begin with `BRCMcfgS`/`BRCMcfgD` and
  `BCM4...` (`evidence/bluetooth/001-inspect_file_strings.json`, cross-checked with
  `strings sections/bluetooth.bin`), and the application section's own strings reference
  `bcm43438_release`/`bcm43438_request` and WICED's Wiced-Wifi-Driver (`[WWD]`) — **observed**:
  this is a **Broadcom/Cypress BCM43438**-class combo Wi-Fi+BT chip, driven by the application MCU
  over its own bus (SDIO/SPI typically for this chip family; not directly confirmed here), not a
  second general-purpose CPU running the `wifi.bin`/`bluetooth.bin` images as ARM code on the same
  memory map as `application.bin`. The `assumed_variant: armv7-m` recorded for `wifi` in
  `sections.json` describes how REA's raw-binary loader decoded it for disassembly, not a
  confirmed claim that the combo chip's own core is the same architecture as the app MCU
  (**unknown**: BCM43438's internal core ISA was not independently confirmed by this analysis).

## Boot and firmware-update path (from `decompiled/bootloader` + its strings)

Observed boot-mode strings in `bootloader.bin` (`strings -n 4`, cross-checked against the vector
table's `active_arm_entry_count: 92`):

```
BOOTHELLO
******** FIRST BOOT ********
[Withings] Bootloader version : %d
[Withings] Compile info : 2018-11-27 17:43:29+01:00 on laptop-GCO
mfgid corrupted
******** UPDATE BOOT 1 ********
******** UPDATE BOOT 2 ********
UPDATE BOOT - CRC failed
UPDATE BOOT - Erasing internal flash
UPDATE BOOT - Flashing firmware
mfgid write error
UPDATE BOOT - Ready to boot
******** GOLD BOOT ********
GOLD BOOT - Erasing internal flash
GOLD BOOT - Flashing firmware
GOLD BOOT - Ready to boot
Reboot to
UPDATE_BOOT_1
UPDATE_BOOT_2
GOLD_BOOT
NORMAL_BOOT
DEFAULT_BOOT
Unknown mode
```

**Inferred** boot flow from these literal strings (the mode-dispatch function itself was not
individually traced through pseudocode in this pass — see `functions.md` for coverage; the
strings alone give a reliable high-level shape):

1. On reset the bootloader (`bootloader.bin`, loaded at `0x0`, entry `0x9d8`) runs first.
2. It reads a persisted boot-mode flag (values at least `UPDATE_BOOT_1`, `UPDATE_BOOT_2`,
   `GOLD_BOOT`, `NORMAL_BOOT`, `DEFAULT_BOOT`; an `Unknown mode` fallback exists).
3. `NORMAL_BOOT`/`DEFAULT_BOOT` jump straight to the application image (based at `0x4000`).
4. `UPDATE_BOOT_1`/`UPDATE_BOOT_2` are a **two-stage field update**: the bootloader CRC-checks a
   staged firmware blob (`"UPDATE BOOT - CRC failed"`), erases internal flash, and writes the new
   image (`"UPDATE BOOT - Erasing internal flash"` / `"- Flashing firmware"`), then marks itself
   ready to boot normally (`"UPDATE BOOT - Ready to boot"`). The two-stage naming (`BOOT_1`/
   `BOOT_2`) suggests the update is itself resumable/split across two reset cycles, which would
   tolerate a power loss mid-flash — **inferred**, not traced in pseudocode.
5. `GOLD_BOOT` is a **factory-recovery path**: it restores a "gold" (golden/factory) firmware
   image from external flash if available (`"[GET GOLD] Getting firmwares info"`,
   `"[GET GOLD] Can't open ext. flash"`, `"[GET GOLD] Choosing firmware"`, `"No gold Update boot
   1/2"` as fallbacks when no gold image is staged).
6. A CRC-based integrity check of firmware blocks in flash runs independently of the boot-mode
   dispatch (`"[CRC] EXTERNAL FW1/FW2 CHECKING"`, `"[CRC] INTERNAL FW CHECKING"`,
   `"[CRC] FWBLK%d CRC %s"`, `"Blank/corrupted area"`, `"CRC Mismatch !"` / `"CRC Ok"`), covering
   both internal MCU flash and an external flash chip holding firmware blocks (`fwblk`), which
   also back the Bluetooth radio's own dual-bank firmware switching referenced from the
   application image (`"[LWBT] current_fw = FW0/FW1"`, `"FWBLK_IE_BT not found"` — see
   `04-bluetooth.md`).
7. The bootloader has its own hard-fault handler (`"[Hard fault handler: %p]"`,
   `BFAR/CFSR/HFSR/DFSR/AFSR` register dump strings), consistent with it running with its own
   vector table rather than only forwarding faults to the application.
8. `mfgid` (manufacturing ID) is read/written as part of the update flow (`"mfgid corrupted"`,
   `"mfgid write error"`) — **inferred** to be a factory-provisioned identity/serial value stored
   outside the firmware blocks that the bootloader checks before flashing (a corruption check,
   not analysed further here).

The bootloader's compile-time string, `2018-11-27 17:43:29+01:00 on laptop-GCO` (and a near
duplicate `...17:43:30...` a few bytes later, likely a second copy/padding artifact), is
**observed** evidence of the build date of bootloader version `6` shipped in this image; it is
*not* evidence of when application firmware `1651` itself was built (the application section's
own build timestamp was not located in this pass).

## Open questions

- No SVD/peripheral profile was supplied, so no MMIO access was resolved to a named register;
  peripheral roles (UART, SPI/SDIO to the radio chip, ADC for the bio-impedance measurement
  front-end, display controller bus) are inferred from strings and task names in
  `03-architecture.md` / the subsystem pages, not from register-level MMIO evidence.
- The exact flash/SRAM sizes and base addresses of the real STM32-class part were not looked up
  against a datasheet; this report only states what the vector tables and MMIO ranges observed
  are consistent with.
- `wifi`/`bluetooth` core ISA (of the BCM43438 chip itself) is unconfirmed; REA's
  `armv7-m`/`assumed_base` labels describe only how the raw bytes were fed to the disassembler for
  this image, not a verified fact about the radio chip's own processor.
