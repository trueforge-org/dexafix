# Function inventory

Source: `decompiled/<section>/decompile-index.json` + `decompile-journal.jsonl`. This image ships
**no symbol table** — every function decompiled is named `FUN_<address>` by Ghidra (or
`<EXTERNAL>::EXT_FUN_<target>` for the one external thunk per section); no section had any
function with an original name recovered. Per the brief's rule, names below are **inferred** at
the granularity of address ranges (from the subsystem strings documented in `04`–`09`), not
claimed per-function, and that is stated explicitly rather than guessed per-symbol.

## Coverage (all addresses in each section's own numbering; see `02-memory-and-boot.md` for the
load base of each)

| Section | Total functions | `written` (pseudocode produced) | `failed` | `external` | Entry |
| --- | --- | --- | --- | --- | --- |
| application | 2465 | 2464 | 0 | 1 (`<EXTERNAL>::EXT_FUN_1fff0cb4`, a call into the main MCU's own boot ROM at `0x1fff0cb4` — a typical Cortex-M system-ROM address, not part of this image) | `0x175c0` (`entry`) |
| wifi | 1412 | 1411 | 1 (`FUN_00019a98`, Ghidra decompilation failed: "Bad instruction count exceeded" / decoder payload-exhaustion error) | 0 | `0x2084` (`entry`) |
| bootloader | 95 | 94 | 0 | 1 (`<EXTERNAL>::EXT_FUN_1fff0898`, same boot-ROM pattern, address `0x1fff0898`) | `0x9d8` (`entry`) |
| bluetooth | n/a — no function graph recovered (opaque radio blob, no Cortex-M vector table found; see `09-wifi-bluetooth-coprocessors.md`) | — | — | — | — |

Both `application` and `bootloader` reference the same class of address (`0x1fff0xxx`) as an
external thunk target — the Cortex-M **system boot ROM** region some vendors map there (e.g.
bootloader/IAP routines baked into silicon), consistent with both the application and the
bootloader calling into on-chip ROM rather than flash code for some low-level operation
(candidate: flash erase/program primitives). This is **inferred** from the address convention
only, not confirmed against a vendor ROM listing. These counts and the single `wifi` failure match
`wbs04_2231_stock`'s `wifi` journal exactly (same section, byte-identical), down to the same
failing function address and the same failure reason, confirming the `wifi` blob analysed there
and here is the same artefact.

## Address-range grouping (application, 2464 functions, load base `0x4000`)

No section boundaries beyond the single application blob are recorded by the linker in this
image (no `.map` file shipped), so the ranges below are purely a count-bucketing aid, not
confirmed module boundaries. This application is 481072 bytes, smaller than `wbs04_2231_stock`'s
557112-byte application, so it has one fewer 64 KiB bucket (6 vs. 7):

| Range (file-relative load addr) | Function count | Likely area (from nearby strings, not per-function confirmed) |
| --- | --- | --- |
| `0x4000–0xffff` | 183 | Startup/runtime init, low-level drivers (closest to `entry` at `0x175c0`, which falls in the next bucket) |
| `0x10000–0x1ffff` | 345 | lwIP/network stack, LCD/backlight |
| `0x20000–0x2ffff` | 316 | mixed drivers |
| `0x30000–0x3ffff` | 318 | mixed drivers / Wi-Fi glue |
| `0x40000–0x4ffff` | 403 | Withings cloud client ("WS"/"WsLib") — the bulk of the `action=`/`[WS]` strings in `05-network-protocol.md` cluster in/near this size range, by rough proximity, not an individually-walked cross-reference |
| `0x50000–0x5fb30` | 899 (largest bucket) | BLE/WPP command dispatcher and GATT, shell command table, weight measurement/calibration, screen/power (the dense `shell>`-reachable debug surface in `08-measurement-display-power.md`) |

These area labels are **inferred** from which strings' cross-references (not individually walked
here) land in each bucket by rough proximity, not from reading every function body; they are a
map for a deeper pass, not a final attribution. A rigorous version would use `find_xrefs_to_name`
per string and intersect with these ranges — left as an open follow-up (the brief's "deeper REA,
optional" track), same caveat as `wbs04_2231_stock`'s equivalent table.

## wifi section (1411 functions written, load base `0x0`, Broadcom WLAN ucode)

Not meaningfully attributable to subsystems by a DexaFix reviewer: this is **third-party vendored
code** (`09-wifi-bluetooth-coprocessors.md`), byte-identical to (and therefore carrying the same
internal structure as) `wbs04_2231_stock`'s `wifi` section. No further breakdown attempted.

## bootloader section (94 functions written, load base `0x0` (unconfirmed, see
`02-memory-and-boot.md`), 16 KiB)

Small enough to summarize directly: 94 functions implementing the boot-state machine named in
`04-boot-and-update.md` (`NORMAL_BOOT`/`GOLD_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2`/`FIRST_BOOT`),
flash erase/program/CRC-check routines, and the one external-ROM thunk noted above. Individual
function-to-state attribution was not performed (would need per-function string/constant
cross-reference, not done at this pass's depth). This bootloader has one fewer function than
`wbs04_2231_stock`'s 96-function (version 12) bootloader — consistent with the two being separate
compiles of the same source with small per-model differences, not the identical binary.
