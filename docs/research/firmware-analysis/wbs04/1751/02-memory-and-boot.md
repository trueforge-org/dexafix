# 02 — Memory map, CPU and boot

## CPU / ISA (observed)

All three code sections decode as **ARM Cortex-M, ARMv7-M, Thumb-2,
little-endian**. Evidence:

- `evidence/application/002-inspect_firmware_architecture_candidates.json`:
  rank-1 candidate `cpu_family=arm, isa_mode=thumb, word_size=32,
  byte_order=little, detector=cortex-m-vector-table`, rationale "128-byte aligned
  M-profile vector table … initial SP 0x20010000, odd Thumb Reset 0x1a051".
- `evidence/application/004-inspect_firmware_mmio.json`: a `cortex_m_ppb_scs`
  block at **0xE000E000** (the ARMv7-M System Control Space / SCB) and Cortex-M
  peripheral regions at `0x40047000`, `0x4003e000`, … (base-0x40000000
  peripheral window). These are architectural proof of Cortex-M.

The `assumed_variant: armv7-m` in `sections.json` is **confirmed**. The specific
SoC/MCU part is **unknown** — only the generic Cortex-M peripheral layout is
visible (0x40000000 peripheral base, 0xE000E000 PPB).

## Vector tables and load bases (observed)

Each section's first 8 bytes are `{initial_SP, reset_vector}` (ARMv7-M):

| Section | File @0 bytes | initial SP | reset vector (Thumb) | reset code | `assumed_base` |
| --- | --- | --- | --- | --- | --- |
| application | `00 00 01 20 / 51 a0 01 00` | 0x20010000 | 0x0001A051 | 0x1A050 | **0x4000** |
| bootloader | `00 00 01 20 / 29 0b 00 00` | 0x20010000 | 0x00000B29 | 0xB28 | **0x0** |
| wifi (blob) | — | 0x20010000 (reported) | 0x1A051 (reported) | — | 0x0 |

(application/bootloader from `evidence/<section>/003-inspect_firmware_vector_table.json`;
bootloader raw bytes observed directly.)

### Verifying `assumed_base` and `assumed_variant`

- **Application base 0x4000 (confirmed).** The application is linked to run at
  **0x4000**, above the 0x4000 (16 KiB) bootloader/reserved region. Its reset
  vector 0x1A050 and initial SP 0x20010000 match the WBS04 recipe's
  `stackPointer = 536936448 = 0x20010000`
  (`pkg/yow/profile/firmware.go` → recipe JSON). `legacy.go` enforces exactly
  this: `u32(data,0x84)==p.StackPointer`, and the reset target
  `0x1A050 ∈ [0x4000, app.size+0x4000 = 0x7F3C8)` with the Thumb bit set. Both
  hold (observed). The Ghidra raw-binary mapping used by the central run maps file
  offset 0 → 0x4000 and seeds entry 0x1A050 (noted in every pseudocode header).
- **Bootloader base 0x0 (confirmed).** Reset handler 0xB28 lies inside the 16 KiB
  image (0x0–0x4000), and the application sits immediately above at 0x4000 — a
  standard split-image layout: the bootloader owns the reset vector at
  address 0, then hands off to the application vector table at 0x4000 (the MCU's
  VTOR is pointed there). 92 active ARM exception entries in the bootloader, 203
  in the application (`active_arm_entry_count`).
- **wifi base 0x0:** the "vector table" the detector reports is an artefact of the
  blob's first words; the wifi section is a **Broadcom radio image**, not a
  Cortex-M program that runs on the host core (see `05-wifi-radio.md`). Treat its
  base/vectors as **not meaningful** for the host.

## RAM / flash map (inferred from the above + MMIO)

| Region | Range | Evidence | Confidence |
| --- | --- | --- | --- |
| Bootloader flash | 0x00000000 – 0x00004000 (16 KiB) | bootloader base 0x0, app base 0x4000 | observed/inferred |
| Application flash | 0x00004000 – 0x0007F3C8 | app base + size 0x7B3C8 | observed |
| Internal flash ceiling (`MCU_FLASH_SIZE`) | — | strings `[IFLASH] Offset + length > MCU_FLASH_SIZE`, `[IFLASH] BL erase forbidden` @app ~0x6d3xx | observed (name), value unknown |
| SRAM | top at 0x20010000 (initial SP) | vector table | observed (top), size unknown |
| Peripherals | 0x40000000-based | MMIO groups 0x40047000, 0x4003e000 | observed |
| System Control Space (SCB/NVIC) | 0xE000E000 | MMIO `cortex_m_ppb_scs` | observed |
| External flash | separate SPI/flash part | DBLIB strings `[DBLIB_PORT] Can't open External Flash`, `dblib_0/1/2`, `fw_0/fw_1` | observed (presence), part unknown |

The WBS04 recipe's `flashLimit = 1048576` (1 MiB) is the model's internal-flash
ceiling used by the patcher; `defaultFlashLimit` in `legacy.go` is 0x80000. This
image's application (0x7B3C8) fits comfortably under both.

## Boot and firmware-update path (observed strings, inferred flow)

- The **bootloader** (reset at 0xB28) runs first from 0x0 and transfers to the
  application at 0x4000. Internal-flash writes are gated: `[IFLASH] BL erase
  forbidden` shows the bootloader region is write-protected from the app side.
- The **application** performs over-the-air update via the Withings cloud
  (`currentfw=%d` in the `action=new` login string @app 0x7bc1a; `get_firmware_version=%d`;
  `Could not download firmware`; `download_resource …`). A new image is staged in
  external-flash banks (DBLIB `fw_0`/`fw_1`, `[DBLIB][ERASEBANK] Bank %d`,
  `[DBLIB_PORT][COPYBANKTOBANK]`).
- A **Bluetooth update** path also exists: `[BT_UP] Update started %d`, `[BT_UP]
  Disconnect and reboot!` (@app ~0x6e835) — firmware delivered over the WPP/iAP BT
  link (see `03-architecture.md` / `06-bluetooth-wpp.md`).
- `Version mismatch, please upgrade. Got %d, expected %d or 1` @app 0x672a6 — a
  version-gate message.

Full details in `04-boot-and-firmware-update.md`.
