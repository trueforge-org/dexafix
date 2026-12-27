# functions — coverage and per-section inventory

Derived from the three `decompiled/<section>/decompile-index.json` files and the
per-function journals. The image is **symbol-less**, so every function name is a
Ghidra placeholder `FUN_<addr>`; the "role" column is inferred only where a
string cross-reference ties the address to a subsystem, otherwise **unknown**.
The exhaustive list (address, size, SHA-256 of pseudocode, body ranges) is in
each section's `decompile-index.json`; the pseudocode is in
`decompiled/<section>/functions/<addr>.c`.

## Coverage summary

| Section | Functions | Decompiled (body written) | No body / failed | Code bytes |
| --- | --- | --- | --- | --- |
| application | 2242 | 2241 (`written`) | 1 `external` (no analyzable body) | 271 750 |
| bootloader | 90 | 89 (`written`) | 1 `external` | 5 940 |
| wifi (Broadcom blob) | 1412 | 1411 (`written`) | 1 `failed` | 227 181 |
| bluetooth (Broadcom blob) | — | — (not decompiled; data blob) | — | — |
| **total (code sections)** | **3744** | **3741 `.c`** | **2 external + 1 failed** | **504 871** |

So **3741 of 3744** enumerated functions have a `.c` pseudocode file; 2 are
external stubs with no body and 1 wifi function failed to decompile. The 3741
`.c` files match the count noted in the task brief. The bluetooth section is a
vendor radio blob and was intentionally not decompiled (`10-…md`).

## application — grouping (load base `0x4000`)

Functions span `0x4578`‥`0x76000`. They are unnamed; the practical index is the
subsystem string map in `strings.md`. Largest functions (candidate hubs):

| Address | Size | Note |
| --- | --- | --- |
| `0x4df8` | 5312 | largest; generic utility/libc-like |
| `0x405bc` | 3562 | — |
| `0x21dc8` | 3214 | — |
| `0x6ba8` | 2928 | — |
| `0x77a8` | 2791 | — |
| `0x257c4` | 2627 | — |
| `0x16328` | 2366 | — |
| `0x1f228` | 2319 | — |

Subsystem entry points are best reached from the referenced strings:
pneumatic/sleep (`0x5baac`‥`0x5ca2e` string region → `09-sensor-sleep.md`),
WS cloud protocol (`0x6e54e`‥`0x711ae` → `06-network-protocol.md`), httpd/mDNS
(`0x65xxx`‥`0x6dxxx`), BLE/WPP (`0x657eb`+ → `08-ble-wpp.md`). Resolving exact
handler functions for each string requires xref analysis not run in this pass
(**open**).

## bootloader — grouping (load base `0x0`)

90 functions, `0x450`‥`0x2800` region; entry `0x93C`. Largest:

| Address | Size | Note |
| --- | --- | --- |
| `0x1b4c` | 525 | — |
| `0x6b0` | 447 | — |
| `0x19ac` | 305 | — |
| `0x1794` | 281 | — |

Roles: reset/init, CRC validators (internal/external FW), fault dumper,
DC-DC/power, jump-to-application — see `04-boot-and-update.md`. Specific
address↔role mapping is **unknown** (unnamed; not individually traced).

## wifi — grouping (Broadcom WLAN firmware, load base `0x0`)

1412 functions; these are **third-party Broadcom BCM43430 firmware** internals
(`10-wifi-bluetooth-coprocessors.md`), not WSM02 code. Largest is `0x3b184`
(10 306 bytes). Out of scope for WSM02 reconstruction; retained as produced.
