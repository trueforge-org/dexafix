# Function inventory

Source: `decompiled/<section>/decompile-index.json` + `decompile-journal.jsonl`. This image ships
**no symbol table** — every function decompiled is named `FUN_<address>` by Ghidra (or
`thunk_FUN_<target>` / `thunk_EXT_FUN_<target>` for thunks/externals); no section had any function
with an original name recovered. Per the brief's rule, names below are **inferred** at the
granularity of address ranges (from the subsystem strings documented in `04`–`09`), not claimed
per-function, and that is stated explicitly rather than guessed per-symbol.

## Coverage (all addresses in each section's own numbering; see `02-memory-and-boot.md` for the
load base of each)

| Section | Total functions | `written` (pseudocode produced) | `failed` | `external` | Entry |
| --- | --- | --- | --- | --- | --- |
| application | 2801 | 2800 | 0 | 1 (`<EXTERNAL>::thunk_EXT_FUN_1fff0d7c`, a call into the main MCU's own boot ROM at `0x1fff0d7c` — a typical Cortex-M system-ROM address, not part of this image) | `0x1a9e4` (`entry`) |
| wifi | 1412 | 1411 | 1 | 0 | `0x2084` (`entry`) |
| bootloader | 96 | 95 | 0 | 1 (`<EXTERNAL>::EXT_FUN_1fff0898`, same boot-ROM pattern, address `0x1fff0898`) | `0xa24` (`entry`) |
| bluetooth | n/a — no function graph recovered (opaque radio blob, no Cortex-M vector table found; see `09-wifi-bluetooth-coprocessors.md`) | — | — | — | — |

The single `wifi` function marked `failed` in `decompile-journal.jsonl` is one function Ghidra
could not produce pseudocode for; it was not individually chased down in this pass (see Open
questions in `03-architecture.md`). Both `application` and `bootloader` reference the same class
of address (`0x1fff0xxx`) as an external thunk target — this is the Cortex-M **system boot
ROM** region some vendors map there (e.g. bootloader/IAP routines baked into silicon), consistent
with both the application and the bootloader calling into on-chip ROM rather than flash code for
some low-level operation (candidate: flash erase/program primitives). This is **inferred** from
the address convention only, not confirmed against a vendor ROM listing.

## Address-range grouping (application, 2800 functions, load base `0x4000`)

No section boundaries beyond the single application blob are recorded by the linker in this
image (no `.map` file shipped), so the ranges below are purely a count-bucketing aid, not
confirmed module boundaries:

| Range (file-relative load addr) | Function count | Notable named thunks in range | Likely area (from nearby strings, not per-function confirmed) |
| --- | --- | --- | --- |
| `0x4000–0xffff` | 152 | `thunk_FUN_00013924`, `<EXTERNAL>::thunk_EXT_FUN_1fff0d7c` (at `0x668ee`, actually in the 0x60000 range — see below; listed once here as the only external) | Startup/runtime init, low-level drivers (closest to `entry` at `0x1a9e4`, which falls in the next bucket) |
| `0x10000–0x1ffff` | 381 | several `thunk_FUN_*` | lwIP/network stack (arp/tcp/udp assertion strings cluster in this size of code), lcd/backlight |
| `0x20000–0x2ffff` | 321 | — | mixed drivers |
| `0x30000–0x3ffff` | 324 | `thunk_FUN_00037198`, `thunk_FUN_00037450` | mixed drivers / Wi-Fi glue |
| `0x40000–0x4ffff` | 259 | `thunk_FUN_00044cd4`, `thunk_FUN_00044ce0` (both thunked from two different call sites) | Withings cloud client ("WS"/"WsLib") — this is where the bulk of the `action=`/`[WS]` strings in `05-network-protocol.md` are referenced from, by proximity of the string table |
| `0x50000–0x5ffff` | 611 (largest non-final bucket) | many thunks, incl. `thunk_FUN_0005bf4c`, `thunk_FUN_0005b99c` | BLE/WPP command dispatcher and GATT (`07-bluetooth-wpp.md`'s `WPP_CMD_*`/`ble_gatt_*` strings) |
| `0x60000–0x6ca88` | 752 (largest bucket) | `thunk_FUN_00067be6`, `thunk_FUN_00068870`/`...6884e` | Shell command table + measurement/calibration + screen/power (the dense `shell>`-reachable debug surface in `08-measurement-display-power.md`) |

These area labels are **inferred** from which strings' cross-references (not individually walked
here) land in each bucket by rough proximity, not from reading every function body; they are a
map for a deeper pass, not a final attribution. A rigorous version would use `find_xrefs_to_name`
per string and intersect with these ranges — left as an open follow-up (the brief's "deeper REA,
optional" track).

## wifi section (1412 functions, load base `0x0`, Broadcom WLAN ucode)

Not meaningfully attributable to subsystems by a DexaFix reviewer: this is **third-party vendored
code** (`09-wifi-bluetooth-coprocessors.md`) with its own internal structure unrelated to the
Withings application. No further breakdown attempted.

## bootloader section (96 functions, load base `0x0` (unconfirmed, see `02-memory-and-boot.md`), 16 KiB)

Small enough to summarize directly: 96 functions implementing the boot-state machine named in
`04-boot-and-update.md` (`NORMAL_BOOT`/`GOLD_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2`/`FIRST_BOOT`),
flash erase/program/CRC-check routines, and the one external-ROM thunk noted above. Individual
function-to-state attribution was not performed (would need per-function string/constant
cross-reference, not done at this pass's depth).
