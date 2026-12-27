# 02 — Memory map and boot (wsm01_711_stock)

Static analysis. Addresses marked **VA** are virtual (load) addresses; otherwise
they are file offsets. Facts come from the pre-produced evidence under
`evidence/application/` and the raw header bytes verified in `01-container.md`.

## CPU / ISA (observed)

From `evidence/application/002-inspect_firmware_architecture_candidates.json`
(rank-1 candidate) and `003-inspect_firmware_vector_table.json`:

- Architecture: **ARM Cortex-M, armv7-m, Thumb-2, 32-bit little-endian.**
  Detector: `cortex-m-vector-table` (a 128-byte-aligned M-profile vector table
  with a valid initial SP and odd (Thumb) reset vector).
- This matches `assumed_variant: "armv7-m"` in `sections.json`.

## Vector table and load base (observed)

The application section's first 1024 bytes decode as a Cortex-M vector table:

| Field | Value | Note |
| --- | --- | --- |
| Initial stack pointer | `0x20008000` | top of 32 KiB SRAM at `0x20000000` |
| Reset vector (raw) | `0x1F03D` | Thumb bit set |
| Reset code address | `0x1F03C` (VA) | entry point (`entry` in `decompile-index.json`) |
| Vector table VA | `0x4000` | = `assumed_base`; table at section offset 0 |
| Examined slots | 256 (1024 bytes) | 201 active ARM entries, 191 external IRQ slots |

Verification: the carved application starts at file `0x70`; `u32(0x70) =
0x20008000` (SP) and `u32(0x74) = 0x1F03D` (reset) match the vector-table
summary. `assumed_base = 0x4000` is therefore the flash load address of the
application image (the first 0x4000 of the address space is not in this file —
it holds the resident bootloader / vector alias; the application is a second-stage
image linked at `0x4000`). The reset vector `0x1F03C` lands inside the application
(VA range `0x4000`–`~0x33000`), confirming the base. (observed / inferred)

Note the entry differs from wsm01_1231, whose reset code address is `0x771C`;
711 is a different (earlier) build with a larger application (243932 vs 220496 B)
and a different link layout. (observed)

## RAM / flash map (inferred from SP, MMIO and strings)

| Region | Address | Evidence | Mark |
| --- | --- | --- | --- |
| Application flash (this image) | VA `0x4000`–`~0x33000` | load base + code span (functions `0x4778`–`0x2EE60`) | observed |
| Resident area below app | VA `0x0`–`0x4000` | app linked at `0x4000`; low flash not in this file | inferred |
| SRAM | `0x20000000`–`0x20008000` (32 KiB) | initial SP = `0x20008000` | observed |
| Cortex-M PPB (SCB/NVIC/SysTick) | `0xE000E000` | MMIO map, `cortex_m_ppb_scs` | observed |
| Vendor peripherals | `0x40000000`+ | MMIO groups (below) | observed |
| External SPI flash | off-chip | `fwblk` table, DBLIB banks, VASISTAS log | observed (strings) |

## Vendor / MCU candidate (inferred)

`evidence/application/004-inspect_firmware_mmio.json` resolves 451 MMIO accesses
across 176 peripheral groups. The top vendor bases are classic **NXP Kinetis
K-series** layout:

- `0x400FF000` (GPIO), `0x40048000` (SIM), `0x40064000` (MCG), `0x40072000`
  (ADC/DAC area), `0x4003D000` (RTC), `0x4003B000`, `0x40008000`.

This points to an **NXP Kinetis Cortex-M4** as the main MCU (inferred,
moderate confidence — no SVD profile was supplied, so register names are not
matched and the exact part is **unknown**). The SCS/NVIC at `0xE000E000` is
architectural, not vendor-specific. (observed bases; vendor inferred)

## Boot and firmware-update path (observed strings, inferred flow)

1. **ROM/resident bootloader** (below VA `0x4000`, not in this image) validates and
   jumps to the application at VA `0x4000`.
2. The application's `InitDbLib` / `[INITDBLIB]` logic validates a **dual-bank
   store** (ROM / Bank1 / Bank2) and can recover/copy banks
   (`[DBLIB] Recover ROM from Bank%d`, `[INITDBLIB] Copying Bank1 on Bank2`).
   See `05-storage-vasistas-flash.md`.
3. A **`[FLASHBL]` bootloader-update** routine can reflash the internal
   bootloader from a copy held in external SPI flash, selected via the `fwblk`
   table (`bootloader_from_external`, `[FLASHBL] Update bootloader from version
   %d to %lu`, CRC-checked). See `07-firmware-update-and-bootloader.md`.
4. New application firmware arrives over BLE/WPP (`[WPP] Process fw update`,
   `fw type`, `fw size`) and over iAP; the `[LWBT]` / `fwblk` machinery also
   manages the **bluetooth** coprocessor image.

No part of the boot chain in this image performs cloud download or TLS; network
firmware delivery is done by the host app over BLE/iAP (and the Wi-Fi coprocessor
for Wi-Fi transport). (observed / inferred)

## Open questions

- Exact NXP Kinetis part number (IRQ count, flash size) — not pinned without an
  SVD/part match. (unknown)
- The contents and load address of the resident bootloader at VA `< 0x4000` —
  not present in this image. (unknown)
