# Function inventory

Source: `decompiled/<section>/decompile-index.json` + `decompile-journal.jsonl`. Like every other
legacy-container device reviewed in this repository, this image ships **no symbol table** — every
function is named `FUN_<address>` (or `EXT_FUN_<address>` for an external/boot-ROM thunk). Names
below are **inferred** at the granularity of address ranges, from the subsystem strings documented
in `03`–`09`, never claimed per-function.

## Coverage

| Section | Total functions | `written` | `failed` | `external` | Entry |
| --- | --- | --- | --- | --- | --- |
| application | 2,513 | 2,512 | 0 | 1 (`<EXTERNAL>::EXT_FUN_1fff0d78`, a call into the main MCU's boot ROM at `0x1fff0d78` — the typical Cortex-M system-ROM address range, not part of this image) | `0xde9c` |
| wifi | 1,412 | 1,411 | 1 (`FUN_00019a98`, `execution_failure`: Ghidra's decompiler exceeded its instruction-count/payload budget; not individually chased down, same unresolved function `WBS04`'s review already flagged for this identical blob) | 0 | `0x2084` |
| bootloader | 111 | 110 | 0 | 1 (`<EXTERNAL>::EXT_FUN_1fff080c`, same boot-ROM pattern) | `0x9d8` |
| bluetooth | n/a — no function graph recovered (opaque radio blob, same as `WBS04`'s identical byte-for-byte section; see `09-wifi-bluetooth-coprocessors.md`) | — | — | — | — |

Both `application` and `bootloader` reference the same `0x1fff0xxx` address convention for their
one external thunk each — the Cortex-M **system boot ROM** region some vendors map there, same
pattern `WBS04`'s review already recorded as **inferred**, not confirmed against a specific vendor
ROM listing.

## Address-range grouping (application, 2,512 functions, load base `0x4000`, spanning file-relative
addresses `0x4650`–`0x5c1b8`)

No linker `.map` ships with this image, so these ranges are a count-bucketing aid only, not
confirmed module boundaries — cross-referenced against where the relevant subsystem strings sit by
code-size proximity, not individually walked per function:

| Range | Function count | Likely area (inferred from nearby subsystem strings, not per-function confirmed) |
| --- | --- | --- |
| `0x4000–0xffff` | 254 | Startup/runtime init, low-level drivers (closest to `entry` at `0xde9c`) |
| `0x10000–0x1ffff` | 351 | lwIP/network stack, DHCP client/server |
| `0x20000–0x2ffff` | 350 | mixed drivers; WICED/`wwd_` Wi-Fi glue |
| `0x30000–0x3ffff` | 291 | mixed drivers; BLE SMP/pairing, GATT |
| `0x40000–0x4ffff` | 478 | WsLib/Withings cloud client (`05-network-protocol.md`'s `action=`/host strings), picotls/TLS (`06-tls.md`) |
| `0x50000–0x5ffff` | 788 (largest bucket) | WPP/WPPS command dispatcher (`07-ble-setup.md`), pressure/sleep measurement pipeline and calibration, OLED display, console shell (`08-measurement-display-power.md`) |

These area labels follow the same methodology, and carry the same caveat, as `WBS04`'s own
`functions.md`: a rigorous version would run `find_xrefs_to_name` per subsystem string and
intersect with these ranges — left as an open follow-up (the brief's "deeper REA, optional" track).

## wifi section (1,412 functions, load base `0x0`, vendored Broadcom WLAN ucode)

Byte-identical to `WBS04`'s `wifi` section (`09-wifi-bluetooth-coprocessors.md`); not re-attributed
in this pass — third-party vendored code with its own internal structure unrelated to the
application. No further breakdown attempted, same as `WBS04`'s own review of this identical blob.

## bootloader section (111 functions, load base `0x0`, unconfirmed — see `02-memory-and-boot.md`,
16 KiB, a *different* blob from `WBS04`'s own bootloader despite the same declared version `6`)

Small enough to summarize directly: 110 decompiled functions implementing the boot-state machine
named in `04-boot-and-update.md` (`FIRST_BOOT`/`GOLD_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2`), flash
erase/program/CRC-check routines, and the one external-ROM thunk noted above. Individual
function-to-state attribution was not performed (would need per-function string/constant
cross-reference, not done at this pass's depth).
