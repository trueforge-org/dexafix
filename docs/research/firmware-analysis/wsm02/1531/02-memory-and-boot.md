# 02 — CPU, memory map and boot

Static analysis only. Addresses are **load addresses** unless written "file
offset". Section load bases come from `evidence/sections.json` and are confirmed
below against the reset vectors.

## 1. CPU / ISA — observed

- **ARM Cortex-M (ARMv7-M), Thumb-2.** Evidence:
  - `evidence/application/002-inspect_firmware_architecture_candidates.json`:
    detector `cortex-m-vector-table` → *matched* (1 candidate vector table in
    the first 64 KiB); `instruction-signature-census` → top profile
    `arm-thumb-le` with 3665 hits; `uimage-header`, `esp-image-header`,
    `embedded-elf-census` all *no_match*.
  - Bootloader strings `CFSR = %08x`, `BFAR = %08x`, `AFSR = %08x`
    (`sections/bootloader.bin`) name the Cortex-M Configurable/BusFault/Aux
    fault-status registers — Cortex-M specific.
- `assumed_variant = "armv7-m"` in `sections.json` for all four sections is
  consistent with the above. Ghidra decoded with `ARM:LE:32:Cortex` in Thumb
  state (decompile journal `limitations`).
- Exact part number: **unknown** (no on-chip part string found in the
  application). The host MCU drives a Broadcom BCM43430/BCM4343 combo radio over
  SDIO/UART (see `10-wifi-bluetooth-coprocessors.md`); the MCU itself is a
  separate Cortex-M, vendor not identified from the bytes.

## 2. Load bases and entry points — observed / verified

| Section | load base (`assumed_base`) | entry (reset) | verification |
| --- | --- | --- | --- |
| application | `0x4000` | `0x1981C` (Thumb) | header `u32@0x88 = 0x0001981D`; `(reset &~1) = 0x1981C` ✓, Thumb bit set ✓ |
| bootloader | `0x0` | `0x93C` | Ghidra seeded entry `0x93c` (journal); SP/reset at file offset 0 of the section |
| wifi | `0x0` | n/a (data blob) | Broadcom WLAN firmware, not host-executed |
| bluetooth | `0x0` | n/a (data blob) | Broadcom BT patch/config blob |

The application's vector table sits at the start of the section
(file offset `0x84` → load `0x4000`):

- **Initial SP** `u32@0x84 = 0x20010000` → SRAM top. RAM region therefore
  based at `0x20000000` with the stack ceiling at `0x20010000` (≥ 64 KiB usable
  below it). (observed)
- **Reset vector** `u32@0x88 = 0x0001981D` → reset handler at `0x1981C` (Thumb).
  This is the parser's `reset` check (`legacy.go:70-71`): target must satisfy
  `0x4000 <= 0x1981C < app.size+0x4000`, which holds (`app end = 0x76070`). ✓
- `evidence/application/003-inspect_firmware_vector_table.json` decoded 256
  vector slots (1024 bytes). External IRQ handler addresses are present but
  unnamed (no SVD supplied) — individual IRQ→peripheral mapping is **unknown**.

## 3. Inferred memory map

| Region | Address | Basis |
| --- | --- | --- |
| Internal flash — bootloader | `0x00000` – `0x04000` (16 KiB) | bootloader section size 16 384, base `0x0` |
| Internal flash — application | `0x04000` – … | app load base `0x4000` (header-verified) |
| SRAM | `0x20000000` – `0x20010000` (≥64 KiB) | initial SP `0x20010000` |
| External flash (SPI) | off-chip | strings `DBLIB_PORT] Can't open External Flash`, `du (flash disk usage)`, bank-based VASISTAS store — see `05-storage-vasistas.md` |
| Peripheral/MMIO | `0x40000000`+ (typical Cortex-M) | `004-inspect_firmware_mmio.json` lists 942 literal-pool address materializations; exact peripheral map **unknown** (no SVD; literal-pool loads not traced to accesses) |

The split (16 KiB bootloader at `0x0`, application from `0x4000`) exactly matches
the two code sections' sizes and bases, so the on-device internal flash image is
`bootloader || application`, and the radio blobs live wherever the host streams
them to the combo chip (not mapped into the Cortex-M address space).

## 4. Boot path — observed (strings) / inferred (flow)

1. Reset → **bootloader** at `0x93C` (ROM/flash at `0x0`). Bootloader strings:
   `BOOTHELLO` (file off `0x2730`), fault handlers, CRC validators
   (`[CRC] INTERNAL FW CHECKING` off `0x2AF7`, `[CRC] EXTERNAL FW1 CHECKING`
   off `0x2A80`, `CRC 1 OK` / `CRC 1 mismatch`, `CRC total %x, crc_ok %d`),
   `Blank/corrupted area`, `DEFAULT_BOOT` (off `0x2960`).
2. Bootloader validates the **internal** application CRC (the record-0 CRC
   scheme from `01-container.md`) and the **external** firmware images (FW1/FW2
   held in external flash) before handing control to the application at
   `0x4000` → `0x1981C`. (inferred from the CRC string set; the exact pass/fail
   branch is in bootloader functions, unnamed.)
3. Application `0x1981C` runs FreeRTOS init and spawns the task set
   (`03-architecture.md`).

The firmware-update / re-flash side of this path is in `04-boot-and-update.md`.
