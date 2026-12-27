# functions.md — function inventory (ws50_1521_stock)

Derived from `decompiled/<section>/decompile-index.json`. The image is
**symbol-less**: Ghidra named every function `FUN_<address>` and no debug
symbols exist, so names are **unknown** unless an inferred role is given below.
Sizes are the sum of each function's decompiled address ranges.

Coverage (from the journals): **every** inventoried function decompiled
successfully — status `written`, **0 failures** in all three sections.

| Section | Functions | Decompiled | Failed | Code bytes | min/median/max size |
| --- | --- | --- | --- | --- | --- |
| application | 2129 | 2129 | 0 | 296 808 | 1 / 59 / 5570 |
| bootloader | 88 | 88 | 0 | 6 421 | 1 / 27 / 559 |
| wifi (Broadcom blob) | 637 | 637 | 0 | 102 909 | 1 / 75 / 3953 |
| bluetooth (Broadcom blob) | — | n/a | n/a | n/a | not decompiled (radio blob) |
| **total** | **2854** | **2854** | **0** | | |

Addresses are absolute (application load base `0x4000`; bootloader/wifi base
`0x0`). The byte totals are code only; the remainder of each section is
rodata, literal pools and padding.

## Identified anchor functions (application) — inferred

Each is the Ghidra function whose body holds the literal-pool pointer to the
cited string (method: compute `0x4000 + string_offset`, locate that u32 in the
section, take the containing function). Mapping confidence is **inferred**.

| Address | Role (inferred) | Evidence string (app offset) |
| --- | --- | --- |
| `FUN_00010c7c` | WPP: process fw-update command | `[WPP] Process fw update` (`0x5c43b`) |
| `FUN_00010ea4` | WPP: probe command handler | `[WPP] WPP_CMD_PROBE received` (`0x5c40d`) |
| `FUN_000110b4` | WPP: command dispatcher (unknown-opcode log) | `[WPP] WARNING unknown command received: %04X` (`0x5c537`) |
| `FUN_00018060` | device identity / 16-byte device key | `[DEVICE] Device key: …` (`0x5d2b6`) |
| `FUN_00019d34` | cloud URL builder | `http://%s/%s` (`0x5d8fd`) |
| `FUN_0001aac0` | measure-group JSON builder + store actions | `{"measuregrps":[` (`0x5d7de`), `action=store` (`0x5db15`) |
| `FUN_0001b104` | cloud action/session builder, `once` nonce | `once` (`0x5ddec`) |
| `FUN_0001b344` | login request builder (`action=new&auth&hash`) | `action=new&auth=%s&hash=%s&…` (`0x5d882`) |
| `FUN_0001e6b0` | measurement (weight/impedance debug) | `adc max = … weight[0] = %d` (`0x5e883`) |

Reset handler: `0x33218` (from the vector table; not wrapped as a named
function in the index). MD5 primitives live near app offsets `0x24cf0`,
`0x40f78`, `0x41324` and SHA-1 near `0x24300` (constants, see
`03-architecture.md`); the exact enclosing hash functions were not pinned.

## Application size distribution (by 0x8000 window)

| Window (abs addr) | Funcs | Code bytes |
| --- | --- | --- |
| `0x00000-0x08000` | 21 | 13 591 |
| `0x08000-0x10000` | 113 | 22 755 |
| `0x10000-0x18000` | 143 | 24 121 (WPP/BT dispatch cluster) |
| `0x18000-0x20000` | 162 | 24 809 (device id + cloud cluster) |
| `0x20000-0x28000` | 208 | 30 256 |
| `0x28000-0x30000` | 115 | 24 279 |
| `0x30000-0x38000` | 186 | 26 459 (reset handler `0x33218`) |
| `0x38000-0x40000` | 102 | 31 845 |
| `0x40000-0x48000` | 121 | 27 240 (MD5/SHA primitives) |
| `0x48000-0x50000` | 314 | 30 939 |
| `0x50000-0x58000` | 497 | 31 607 |
| `0x58000-0x60000` | 147 | 8 907 |

## bootloader (88 funcs) — unknown

Stripped; no readable strings. Entry/reset `0xfc4`. First-stage boot only (see
`07-radio-and-bootloader.md`). All names **unknown**.

## wifi (637 funcs) — Broadcom vendor firmware, out of scope

These are BCM4330 WLAN RTOS functions, not Withings code. Identified as
third-party (Broadcom), so per the "own + unidentifiable" scope they are
inventoried but **not named/analysed**. Bucketed distribution:

| Window | Funcs | Window | Funcs |
| --- | --- | --- | --- |
| `0x2000-0x4000` | 34 | `0x12000-0x14000` | 33 |
| `0x4000-0x6000` | 35 | `0x14000-0x16000` | 14 |
| `0x6000-0x8000` | 56 | `0x16000-0x18000` | 9 |
| `0x8000-0xa000` | 49 | `0x1c000-0x1e000` | 33 |
| `0xa000-0xc000` | 84 | `0x1e000-0x20000` | 46 |
| `0xc000-0xe000` | 79 | `0x20000-0x22000` | 26 |
| `0xe000-0x10000` | 53 | `0x22000-0x24000` | 51 |
| `0x10000-0x12000` | 26 | `0x24000-0x26000` | 8 |
| | | `0x28000-0x2a000` | 1 |

Per-function pseudocode for all sections is in
`decompiled/<section>/functions/<address>.c`.
