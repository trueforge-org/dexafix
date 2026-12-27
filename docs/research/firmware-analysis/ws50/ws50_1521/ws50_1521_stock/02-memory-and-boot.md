# 02 — Memory map and boot (ws50_1521_stock)

Evidence: `evidence/<section>/003-inspect_firmware_vector_table.json`,
`evidence/<section>/002-inspect_firmware_architecture_candidates.json`,
`evidence/sections.json`, and the raw header bytes (see `01-container.md`).

## CPU / ISA — observed + inferred

- **ARMv7-M, Thumb-2** (little-endian). Confirmed by the vector-table decode
  (`assumed_variant: armv7-m`) and by Ghidra decoding the application as
  `ARM:LE:32:Cortex` in Thumb state. The reset vector has its Thumb bit set
  (`0x33219`), as required for Cortex-M. **Observed.**
- The MCU is **inferred** to be a **Freescale/NXP Kinetis** Cortex-M4: the
  application uses the Kinetis-specific low-power mode **VLLS** — string
  `go in VLLS standby mode for X seconds` (application.bin off `0x5ba56`). VLLS
  (Very-Low-Leakage Stop) is a Kinetis-family mode. The exact part is
  **unknown** (no part-number string observed).
- SRAM top = `0x20010000` (initial SP), i.e. a 64 KiB SRAM window at
  `0x20000000`. **Observed** from the vector table and header.

## Application load map — observed

| Item | Value | Source |
| --- | --- | --- |
| Load base | `0x4000` | `evidence/application/003` `base_address`; `assumed_base` |
| Vector table | at `0x4000` (offset 0) | `003` `vector_table_address` |
| Initial SP | `0x20010000` | header `0x84`, `003` `initial_stack_pointer` |
| Reset handler | `0x33218` (Thumb `0x33219`) | header `0x88`, `003` `reset_code_address` |
| NMI handler | `0x332bd` | header `0x8C` |
| Active vectors | 191 of 256 slots | `003` `active_arm_entry_count` |

The reset handler `0x33218` lies inside the application address span
`[0x4000, 0x4000+0x68b2c) = [0x4000, 0x6cb2c)`, which confirms both
`assumed_base = 0x4000` and `assumed_variant = armv7-m`. **Observed.**

## Bootloader load map — observed

| Item | Value | Source |
| --- | --- | --- |
| Load base | `0x0` | `evidence/bootloader/003` `base_address` |
| Initial SP | `0x20010000` | `003` `initial_stack_pointer` |
| Reset handler | `0xfc4` | `003` `reset_code_address` |
| Active vectors | 105 of 256 | `003` `active_arm_entry_count` |
| Size | 16384 (`0x4000`) | section record |

## Flash layout — inferred (consistent)

Putting the two together gives a clean internal-flash picture:

```
0x00000 ┌──────────────────────────┐
        │ bootloader (0x4000 bytes)│  runs at base 0x0, SP 0x20010000, reset 0xfc4
0x04000 ├──────────────────────────┤
        │ application (0x68b2c)    │  runs at base 0x4000, reset 0x33218
        │   … up to 0x6cb2c        │
        └──────────────────────────┘
          internal flash limit = 0x80000 (512 KiB default, FlashLimit=0 in recipe)
SRAM:   0x20000000 .. 0x20010000 (64 KiB), stack grows down from 0x20010000
```

- The bootloader occupies the **first 16 KiB** of flash (`0x0..0x4000`); the
  application begins exactly at `0x4000`. This matches both the bootloader's
  base `0x0` and the application's base `0x4000`. **Inferred** (bases are from
  the vector tables; the flash offsets are the standard Kinetis layout).
- `legacy.go` enforces `app.size + 0x4000 <= FlashLimit` with the 512 KiB
  default; 428844 + 0x4000 = 0x6cb2c < 0x80000. **Observed** (bound holds).
- The **wifi** and **bluetooth** sections are **not** MCU-flash code for this
  CPU; they are Broadcom BCM4330 radio images uploaded to the companion chip at
  runtime (see `06-radio-and-bootloader.md`). Their `assumed_base` of `0x0`
  and the wifi vector table (`initial_stack_pointer: 0x0`) are heuristic only
  and should not be read as a real Cortex-M map.

## Boot and firmware-update path — observed/inferred

- **Boot:** on reset the Kinetis starts the **bootloader** at `0x0`
  (SP `0x20010000`, PC `0xfc4`). The bootloader validates and jumps to the
  application at `0x4000`. The bootloader version word (`12`) is the last u32
  of the bootloader section. String evidence in the application references a
  boot trace: `[UPDATE BOOT TRACE] *** WARNING *** Timer wakeup cause not known`
  (app off `0x59d31`). **Inferred** (bootloader body is stripped of strings).
- **Firmware update** is driven from the application over two channels:
  - **Bluetooth/WPP:** `[WPP] Process fw update` (off `0x5c43b`),
    `[WPP] fw size = %lu` (`0x5c3bd`), `[WPP] fw type = %d` (`0x5c4bb`),
    `[WS] FIRMWARE UPDATE` (`0x5dbcc`).
  - **Cloud:** `action=new&…&currentfw=%d&…` (`0x5d882`) reports the current
    firmware version; `[CNLIB] Firmware uptodate` (`0x5e0b3`) and
    `update_state: check external flash firmware block status` (`0x5ebec`)
    indicate images are staged in **external flash** before being applied
    (`FIRMWARE 1:` / `FIRMWARE 2:` banks, off `0x62685`/`0x6262c`;
    `Erase firmware section`, `0x642e7`).
  - **Details of how the bootloader verifies an update (signature? CRC only?)
    are unknown** — the bootloader section carries no decodable strings and was
    not decompiled for a verification routine. See open questions in README.
