# 02 — Memory, CPU and boot

Static analysis. Values verified against the carved vector tables in
`evidence/<section>/003-inspect_firmware_vector_table.json` and the raw bytes.

## CPU / ISA (observed)

- Architecture: **ARM Cortex-M, armv7-m, Thumb-2** (`assumed_variant: "armv7-m"`,
  decoded as `ARM:LE:32:Cortex` in Thumb state). Confirmed by a valid 128-byte
  aligned Cortex-M vector table at the start of both code sections and by the
  Thumb-bit reset vectors.
- System Control Space present at `0xE000E000` (`cortex_m_ppb_scs`, from the MMIO
  evidence), i.e. a standard Cortex-M NVIC/SCB.
- **177 external IRQ slots** are active in the application vector table (indices
  ≥ 16), so the part is a mid/large Cortex-M microcontroller. Exact vendor/part is
  **unknown**; vendor peripherals sit in the `0x40000000` block (e.g. a group at
  `0x40047000`, 31 accesses). (observed counts; part number unknown)

## Application section (base VA `0x4000`)

From the application vector table summary (observed):

| Field | Value |
| --- | --- |
| `base_address` | `0x4000` (file offset 0 maps here) |
| `vector_table_offset` | 0 (table at VA `0x4000`, VTOR-aligned) |
| `initial_stack_pointer` | `0x20008000` |
| `reset_code_address` | `0x771C` (Thumb; raw reset word `0x771D`) |
| active ARM entries | 187 (177 external IRQs + core exceptions) |

- Confirms `assumed_base = 0x4000` and `assumed_variant = armv7-m`: the raw first
  word at file `0x70` is `0x20008000` (SP), the second at `0x74` is `0x771D`
  (reset). The REA decompile seeded its entry at `0x771C`, matching. (observed)
- **RAM**: stack top `0x20008000` ⇒ SRAM region at `0x20000000`, at least 32 KiB
  used up to `0x20008000`. (inferred from SP)
- **Flash**: application mapped at `0x4000`. Application code+data span
  `0x4000`–`0x4000+0x35D50 = 0x39D50`. The `0x4000` offset implies a reserved
  low-flash region below the application (vector/bootloader area or a flash
  config block) that is not part of this section. (inferred)

## Bluetooth section (base VA `0x0`)

| Field | Value |
| --- | --- |
| `base_address` | `0x0` |
| `initial_stack_pointer` | `0x20008000` |
| `reset_code_address` | `0xEDC` (Thumb; raw `0xEDD`) |
| active ARM entries | 105 (95 external IRQs) |

- Same SRAM top (`0x20008000`) as the application ⇒ this runs on the **same MCU**,
  not a separate radio chip. (inferred) Its strings (`BOOTHELLO`, CRC checks of
  FW1/FW2, "Cannot open flash") identify it as a **small flash bank
  selector / bootloader**, not the BLE host stack (the BLE stack strings
  `[ATT]`, `[EHCILL]`, `[iAP]`, `[LWBT]` are in the *application* section). See
  `07-firmware-update-and-bootloader.md`. (observed/inferred)

## Boot & firmware-update path (observed strings, inferred flow)

The application contains a complete dual-bank / external-flash update manager:

- `[FLASHBL]` — bootloader self-update: reads the current bootloader block from
  the firmware-block table (`fwblk`), compares versions ("Bootloader is up to
  date (fwblk=%lu, current=%d)", "Update bootloader from version %d to %lu"),
  CRC-checks it ("Bootloader CRC OK/NOK"), erases and rewrites internal flash, and
  warns "the bootloader is now dead :(" on failure.
- `[FWBLK]` — an **external-flash firmware-block table** ("ext. table") with
  per-entry CRC and version, opened from SPI flash ("Can't open ext. flash",
  "ext. table corrupted (crc computed=0x%lx, extracted=0x%lx)",
  "unsupported ext. table ver=%d").
- `[LWBT]` — selects the active bank: `current_fw = FW0` / `FW1`,
  `FWBLK_IE_BT not found (take current_bank / other_bank)`.
- `is_gold` / `factory_fw` fields and `fw_info_1`/`fw_info_2` ⇒ two application
  banks plus a golden/factory image; CRC-1 and CRC-2 validate the smaller and
  larger firmware.
- `[INIT UPDATE] Downloading firmware at %x` and `wifi_address`/`wifi_size` ⇒ new
  firmware (including the Wi-Fi coprocessor blob) is downloaded (over the Wi-Fi
  module, not this MCU's network stack) and staged in external SPI flash, then the
  bootloader validates and promotes it. (inferred flow; each string observed)

The `bluetooth` section (base `0x0`) is the resident bootloader that runs on reset
at `0x0`, validates the two firmware images ("CRC 1/2 mismatch (smallest/biggest
fw)", "BOOTHELLO"), and jumps to the chosen application at `0x4000`. (inferred;
strings observed)
