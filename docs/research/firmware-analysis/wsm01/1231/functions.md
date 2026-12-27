# functions.md — function inventory

Derived from `decompiled/<section>/decompile-index.json`. The image is
**stripped**: only entry points and compiler thunks carry names; every other
function is `FUN_<addr>` and its purpose is **unknown** unless a nearby string or
the call graph implies one (then marked *inferred*, low confidence).

Addresses are VAs. Application base `0x4000`; bluetooth base `0x0`.

## Totals (observed)

| Section | addressed fns | `.c` written | failed | external (no body) | body bytes |
| --- | --- | --- | --- | --- | --- |
| application | 794 | 794 | 0 | 1 (`EXT_FUN_1fff856c` @ ROM `0x1FFF856C`) | ≈ 75 539 |
| bluetooth | 79 | 79 | 0 | 0 | ≈ 5 885 |

Each `.c` file is named by the function's hex VA, e.g.
`decompiled/application/functions/0x15ee0.c`.

## Named entries / thunks

- application: `entry` @ `0x771C` (reset handler). Thunks (tail-call veneers):
  `0x25944→0x22030`, `0x25FC6→0x25F98`, `0x28B68→0xA47C`, `0x28B6C→0x25BDE`,
  `0x28F9E→0x1B04C`, `0x28FA2→0x8AF8`, `0x2928A→0xAB38`,
  `0x2928E→EXT 0x1FFF856C`, `0x29292→0x25D04`, `0x29472→0xBC34`,
  `0x297AA/0x297AE→0x29644`, `0x2BF8E→0x25A14`, `0x2C000→EXT 0x1FFF856C`.
- bluetooth: `entry` @ `0xEDC`; thunks `0x124A→0x2448`, `0x124E→0x2438`,
  `0x1252→0x13AC`, `0x1256→0x13A2`, `0x125A→0x14D0`, `0x1534→0x15C0`,
  `0x1538→0x1548`, `0x153C→0x1560`, `0x1540→0x1564`, `0x1544→0x1704`,
  `0x1B2E→0x183C`.

The two thunks to ROM `0x1FFF856C` are the vendor in-application flash
programming entry (see `07-firmware-update-and-bootloader.md`).

## Application — by region (grouped; roles inferred from adjacent strings)

The 794 functions span `0x5368`–`0x2C000`. Function density rises toward the top
of the image, where the protocol/update/storage code and its string tables live.

| Region (VA) | fns | Inferred cluster (low confidence) |
| --- | --- | --- |
| `0x4000`–`0x8000` | 30 | startup / early init (entry at `0x771C`), core runtime |
| `0x8000`–`0xE000` | 91 | RTOS primitives, buffers/queues, math helpers |
| `0xE000`–`0x12000` | 47 | large handlers (`0xFADC` 1638 B, `0x106BC` 2248 B) — sensor/protocol |
| `0x12000`–`0x16000` | 35 | sensor DSP / HR-RR (near `[HANDLE_RR_HR]`) |
| `0x16000`–`0x1A000` | 88 | state machines (`0x15EE0` 2253 B, `0x19CF0` 912 B) |
| `0x1A000`–`0x20000` | 74 | BLE / iAP support |
| `0x20000`–`0x22000` | 34 | iAP session / dispatch |
| `0x22000`–`0x28000` | 185 | external-flash `fwblk` / `dblib` / VASISTAS (`0x227D8`, `0x25150`, `0x26336`, `0x23A44`) |
| `0x28000`–`0x2C000` | 209 | update manager, console parser (`0x2B0D0` 1081 B), thunks |

Largest functions: `0x15EE0` (2253 B), `0x106BC` (2248 B), `0xFADC` (1638 B),
`0x2B0D0` (1081 B), `0x19CF0` (912 B), `0x96A0` (691 B), `0xF7CC` (673 B),
`0x227D8` (629 B), `0x26336` (601 B), `0xEF68` (599 B). Their exact roles are
inferred only from the string clusters above and remain **unverified by name**.

## Bluetooth (bootloader) — by region

79 functions, `0x410`–`0x2448`. This is the resident bootloader (see `07`).
Largest: `0xC50` (485 B), `0x1C48` (423 B), `0x15C0` (267 B), `0x13AC` (265 B),
`0x1F2C` (259 B), `0x13A2` (257 B), `0x110C` (223 B), `0x1A50` (221 B). The CRC
bank-check and flash-open routines are among these; precise mapping is **unknown**
(stripped), but the string references in `bluetooth.bin` (`BOOTHELLO`, `CRC 1/2`,
`Cannot open flash`, `Blank/corrupted area`) anchor them to this section.

## How to read a function

```bash
# e.g. the largest application function
cat decompiled/application/functions/0x15ee0.c
# its metadata (ranges, sha256) is the matching record in:
decompiled/application/decompile-index.json
```
