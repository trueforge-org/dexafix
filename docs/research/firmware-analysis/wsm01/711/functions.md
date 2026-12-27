# functions.md — function inventory (wsm01_711_stock)

Derived from `decompiled/application/decompile-index.json` and
`decompile-journal.jsonl`. Pseudocode is in
`decompiled/application/functions/<addr>.c` (file name = function VA in hex).

## Coverage

| Section | selected | decompiled (`.c` written) | failed | named (non-`FUN_`) |
| --- | --- | --- | --- | --- |
| application | 869 | **869** | **0** | 19 (entry + 18 thunks) |
| bluetooth | 79 | **79** | **0** | 12 (entry `0x0EDC` + 11 thunks) |
| wifi | — | — (data blob) | — | — |
| **total** | **948** | **948** | **0** | — |

**0 functions failed to decompile** (application journal: 869 × `status:"written"`;
bluetooth journal: 79 × `status:"written"`; **948** total). The images are
**stripped**: only the entry and veneer thunks carry names; all other functions are
`FUN_<addr>`, so per-function *purpose* is **inferred** from strings/MMIO/call-graph
and most leaf functions are **unknown** by name.

The `bluetooth` section decompile (`decompiled/bluetooth/`, 79 functions, VA range
`0x410`–`0x2448`, base `0x0`) was **reproduced from the byte-identical wsm01_1231
`bluetooth` section by dedup** (`evidence/bluetooth/copied-from.txt`), not re-run on
this image. That section is the **MCU bootloader** (`BOOTHELLO`, `[Withings]
Bootloader version`); see `06-bluetooth-iap-and-dispatch.md`.

Decompiled code body ≈ **103.3 KiB** (sum of function body ranges). The rest of
the 238 KiB application section is constant/string/calibration tables (strings
start at file `~0x2B700`, VA `~0x2F700`). (observed)

## Named functions (observed)

| VA | Name | Note |
| --- | --- | --- |
| `0x1F03C` | `entry` | reset handler (vector-table reset vector `0x1F03D`) |
| `0x29898` | `thunk_FUN_000297C8` | veneer |
| `0x2C800`,`0x2C804` | `thunk_FUN_00016414` | veneer (×2) |
| `0x2CBE4`–`0x2CC0A` | `thunk_FUN_000174A8/1741C/17434/2CBFC/1744C/175EC/2CC50/17A04` | veneers near sensor code |
| `0x2CDD4`–`0x2CDDC` | `thunk_FUN_00019E48/2EE50/2EE60` | veneers |
| `0x2D70C`,`0x2D710`,`0x2DA6A` | `thunk_FUN_000219F0/21A0C` | veneers |
| `0x2ED62` | `thunk_FUN_0002D754` | veneer |

(The thunks are long-branch veneers emitted by the linker; their targets are the
`FUN_*` they name.)

## Regions (grouped; symbols stripped, roles inferred)

Function VAs span `0x4778`–`0x2EE60`. Bucketed per 16 KiB from the index, with the
dominant role inferred from strings/MMIO that cluster nearby:

| VA range | #fns | Inferred dominant content | Confidence |
| --- | --- | --- | --- |
| `0x4000`–`0x8000` | 37 | startup, clock, low-level drivers | low |
| `0x8000`–`0xC000` | 47 | drivers, FreeRTOS glue | low |
| `0xC000`–`0x10000` | 44 | BT host / ATT server | low |
| `0x10000`–`0x14000` | 62 | ATT / FRAG FSM / link | low |
| `0x14000`–`0x18000` | 37 | iAP state machine | low |
| `0x18000`–`0x1C000` | 76 | iAP / pairing / DBLIB | low |
| `0x1C000`–`0x20000` | 80 | DBLIB / flash drivers / entry (`0x1F03C`) | low |
| `0x20000`–`0x24000` | 116 | WPP dispatch / handlers | low |
| `0x24000`–`0x28000` | 38 | WPP handlers | low |
| `0x28000`–`0x2C000` | 138 | sensor compute, VASISTAS, shell | low |
| `0x2C000`–`0x2EE60` | 194 | WPP codec (`wpp_unpack_*`), sensor command handlers | low |

These groupings are heuristic (by address proximity to anchor strings), not a
verified call-graph partition. For any specific function, read its `.c` in
`decompiled/application/functions/`. (inferred)

## Anchor functions worth reading first (by nearby string)

- WPP dispatch loop — functions near the `[WPP] Process cmd=0x%x` /
  `unknown command received` strings (VA `~0x24000`–`0x26000`).
- Pressure/sensor acquisition — near `[PRESSURE] Bridge read` and `CMD_pump` /
  `CMD_valve` (VA `~0x30000`+ data; handlers `~0x28000`–`0x2C000`).
- DBLIB bank validate/recover — near `[INITDBLIB]` strings (VA `~0x1C000`).
- `[FLASHBL]` bootloader update — near the `[FLASHBL]` strings (VA `~0x37000`
  data; handlers `~0x1C000`–`0x20000`). (inferred)
