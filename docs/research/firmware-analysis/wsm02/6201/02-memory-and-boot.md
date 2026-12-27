# Memory map and boot

## CPU / ISA

**Observed**: the application and bootloader sections both carry a valid 128-byte-aligned ARM
Cortex-M (M-profile) vector table at their own offset 0 (`evidence/application/003-…vector_table`,
`evidence/bootloader/003-…vector_table`): initial SP `0x20010000`, an odd (Thumb-bit-set) Reset
vector, and several further handlers that decode as valid Thumb code. The instruction-signature
census over the whole application section found `arm-thumb-le` the dominant profile by a wide
margin (4,064 hits vs. 355 for the runner-up `arm-a32-le`;
`evidence/application/002-…architecture_candidates.json`). `sections.json`'s `assumed_variant` of
`armv7-m` for every section is consistent with this; the exact M-profile sub-variant
(`armv7-m` vs. `armv7e-m` vs. an `armv8-m` variant) is **unconfirmed** — REA's own note on the
candidate says the decoder does not distinguish them from raw Thumb bytes alone, and no SVD/MCU
part-number string was found (see below).

## Load base — confirmed, not merely assumed

`sections.json` records `assumed_base: "0x4000"` for the **application** section and `"0x0"` for
**wifi**, **bluetooth** and **bootloader**. The application's `0x4000` base is independently
**confirmed** (not just carried over from the carving step) two ways:

1. **Container header cross-check** (`01-container.md`): the container's own header embeds the
   application's **Thumb Reset vector as an absolute address**, `0x0000DE9D` at file offset
   `0x88`. Clearing the Thumb bit gives the target `0xDE9C`. `legacy.go`'s own bounds check
   requires this target to land inside `[0x4000, 0x4000 + app.size)` — and it does
   (`0x4000 ≤ 0xDE9C < 0x4000 + 498260 = 0x80C14`). This only holds if the application is mapped
   starting at `0x4000`; at base `0x0` the same reset word would not make sense as a flash address
   for a device whose own container format reserves the first `0x4000` bytes of flash for itself
   (header + bootloader-adjacent region on other legacy devices in this family).
2. **Raw architecture-candidate scan** (`evidence/application/002-…architecture_candidates.json`):
   scanning the **carved section alone**, with no knowledge of the real flash placement, the
   vector-table detector reports `reset_code_address: "0xde9c"` and `initial_sp: "0x20010000"` for
   a **relative** candidate base of `0x0` — i.e. the *shape* of the table (SP first, then an odd
   Reset vector 4 bytes later) is confirmed independent of placement; the *absolute* placement at
   real flash address `0x4000` comes from (1), the container header, exactly as for every other
   legacy-container device already reviewed in this repository (`WBS04`'s own
   `02-memory-and-boot.md` uses the identical method).

The **bootloader**'s `0x0` base is **unconfirmed** — it is REA's raw-binary default, not
independently verified the same way (the bootloader's own container record has no analogous
absolute-address field to cross-check against, the same caveat `WBS04`'s review already recorded).
Its own vector table (initial SP `0x20010000`, Reset `0x9D8/2=0x4EC`... — decoded value `reset
vector` word `0x9D8` with Thumb bit, target `0x9D8`, consistent with `evidence/bootloader/003-
…vector_table.json`'s `reset_code_address: "0x9d8"`) is internally consistent with a small,
self-contained first-stage loader, but whether it truly executes from address `0x0` or from some
vendor-specific boot-flash-alias address is **unknown**.

The **wifi** and **bluetooth** sections' `0x0` "base" is **not a main-MCU load address at all** —
see `09-wifi-bluetooth-coprocessors.md`: both sections are byte-for-byte identical to the `wifi`
and `bluetooth` sections already analysed for `WBS04` (same SHA-256), i.e. vendored Broadcom
combo-chip radio firmware for a separate CPU inside the Wi-Fi/Bluetooth chip, not code that runs on
the main application MCU. Their `armv7-m`/`base 0x0` labels in `sections.json` are the carving
step's generic default for an unrecognised blob, not a confirmed Cortex-M mapping of the main MCU's
own flash.

## RAM / flash map

| Region | Evidence | Status |
| --- | --- | --- |
| Flash `0x0`–`0x3FFF` | Reserved ahead of the application's `0x4000` base; on the sibling `WBS04` image this holds the bootloader at an unconfirmed `0x0` base, and nothing in this image's container contradicts the same layout | inferred (by analogy with `WBS04`; this image's bootloader section is a **different** 16 KiB blob — different SHA-256 from `WBS04`'s, despite the same declared version number `6` — see `01-container.md` and `04-boot-and-update.md`) |
| Flash `0x4000`–`0x80C13` | Application image (498,260 bytes) | observed (container + vector table) |
| RAM, initial SP `0x20010000` | Both application and bootloader vector tables agree on this SP | observed |
| MMIO | 592 distinct address materializations across 325 peripheral-base groups in the application section (`evidence/application/004-…mmio.json`); top groups at `0x4003E000`, `0x40048000`, `0xE000E000` (Cortex-M NVIC/SCS — `architectural_block: "NVIC"`, confirmed from the architecture manual, not guessed), `0x40036000`, `0x5B000000`, `0x4003D000`, `0x435F4000` | observed addresses; **no peripheral is named** (`peripheral_name: null` throughout — no SVD profile was supplied, so these are address-convention buckets, not confirmed register blocks) |
| External SPI flash | Console strings `spiflash`, `"\tspiflash erase all -y"`, `"[SPI] device %p not requested"` (`evidence/application/bundle.json`) name a discrete SPI-attached flash chip separate from the main MCU's internal flash, used for raw sensor-data logging (`raw_data_flash_usage_get: used_byte=%u, filled_sector=%u`) | observed (strings); not located at a specific MMIO address in this pass |

No MCU vendor/part string (no `VLLS`, `Kinetis`, `NXP`, `STM32`, `LPC` or similar) was found in this
image's strings, unlike some other legacy devices in this family where such a hint exists; the
exact MCU part is **unknown**.

## Boot and firmware-update path

Summarised here; the state machine itself (with its named states) is in `04-boot-and-update.md`.
At the container level, `legacy.go`'s model (and this image's own header, confirmed in
`01-container.md`) is: one application image + one bootloader at fixed container offsets, the
bootloader holding its own version word at its last 4 bytes (`6`, matching the container record's
`detail` field for section 3), and the application's version word duplicated at its own last 4
bytes (`6201`, matching the container header's version field) — both **confirmed** by direct byte
read, not merely by trusting `sections.json`.

## Open questions

- Exact MCU part/vendor — no identifying string found.
- The bootloader's true load base (`0x0` is REA's default, not independently confirmed the way the
  application's `0x4000` was).
- Which, if any, of the 325 MMIO peripheral-base groups correspond to a pressure-sensor ADC/SPI/I2C
  controller specifically (the console strings in `08-measurement-display-power.md` name `adc`,
  `i2c`, `spi` subsystems by name, but this pass did not cross-reference specific string xrefs to
  specific MMIO base addresses).
