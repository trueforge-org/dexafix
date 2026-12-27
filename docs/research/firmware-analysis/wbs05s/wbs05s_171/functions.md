# Function inventory

Status: **observed** counts/addresses/sizes, from
`decompiled/<section>/decompile-index.json`; **purpose columns are
inferred or unknown**, as marked. No function in any of the three code
sections carries an original symbol — Ghidra's auto-analysis found only
unnamed `FUN_<addr>` entries (and the two reset handlers it could name
`entry` by matching the seeded entry point, see `02-memory-and-boot.md`).
**Do not read "grouped" below as "every function in this range does X"** —
it means "this range contains no functions with resolvable identity beyond
what's stated; representative samples were spot-checked where noted."

Per the brief, large ranges are grouped rather than listed one row per
function; the full one-row-per-function data (address, exact size, SHA-256
of its pseudocode) is in each section's own `decompile-index.json`, not
duplicated here.

## Coverage summary (all three code-bearing sections)

| Section | Functions (Ghidra-recognised) | Address range covered | Section's real end | Uncovered tail |
| --- | --- | --- | --- | --- |
| `application` | 2,416 | `0x8004630`–`0x805e100` | `0x8075a80` | ~94 KiB (see `02-memory-and-boot.md`, "coverage gap") |
| `bootloader` | 136 real + 7 `EXTERNAL:` stubs into RAM (`0x20000078` etc., not code in this image) | `0x8000198`–`0x8002d08` | `0x8004000` | ~5 KiB |
| `wifi` | 1,531 | `0x21d0`–`0x5efda` | `0x6ad14` | ~11 KiB |
| `bluetooth` | 0 (no `decompiled/bluetooth/`, expected — vendor radio config/patch blob, not code; see `01-container.md`/`02-memory-and-boot.md`) | n/a | n/a | n/a |

Decompile-journal status (`decompile-journal.jsonl`, one line per attempted
function plus one header line):

| Section | Journal rows (excl. header) | Written (success) | Non-written | Detail |
| --- | --- | --- | --- | --- |
| `application` | 2,416 | 2,415 | 1 | status unexamined in this pass beyond counting (one row carries no `status: written`; not individually triaged here) |
| `bootloader` | 143 | 136 | 7 | all 7 are `status: external` — `EXTERNAL:0x1`…`0x7`, `<EXTERNAL>::EXT_FUN_*` targets in the RAM range `0x20000078`–`0x200002xx`; these are thunk targets Ghidra could not resolve into this image's own code (expected, not failures: `01-container.md`/`02` note the bootloader calls into RAM at points — e.g. a reset trampoline into the application) |
| `wifi` | 1,531 | 1,530 | 1 | one genuine decompiler failure: `0x200e0` (`FUN_000200e0`), non-contiguous body (`0x200e0`–`0x20341` + `0x20348`–`0x2039f`), `failure.code: execution_failure`, message starts `"Ghidra decompilation failed: Low-level Error: Bad instruction count exceeded: ... No pcode could be generated at address: r0x008477f0. The effective native decompiler payload allowance is 50 MiB..."` — a genuine decompiler resource limit, not a data/code misclassification this task could resolve without re-running analysis |

## `application` — grouped by 4 KiB window (observed function counts per window)

The lower ~372 KiB (`0x8004000`–`0x805e100`) is covered; everything above
`0x805e100` has zero Ghidra-recognised functions (see
`02-memory-and-boot.md`).

| Window | Functions | Notes |
| --- | --- | --- |
| `0x8004000`–`0x8004fff` | 5 | includes the reset handler `entry` @ `0x801010c` (see `02-memory-and-boot.md`) and `FUN_08004630` @ `0x8004630`, a `memchr`-shaped byte-search loop (spot-checked; **inferred** libc-style primitive, no symbol) |
| `0x8005000`–`0x800ffff` | 142 | small (median ~51 bytes), mostly ≤500-byte helper routines; **unknown** purpose beyond "runtime-support-sized" without per-function tracing |
| `0x8010000`–`0x801ffff` | 326 | same character as above |
| `0x8020000`–`0x802ffff` | 310 | same character as above |
| `0x8030000`–`0x803ffff` | 237 | same character as above |
| `0x8040000`–`0x804ffff` | 230 | same character as above |
| `0x8050000`–`0x805dfff` | 1,166 | denser cluster (up to 99 functions in one 4 KiB window, e.g. `0x805c000`–`0x805cfff`); **unknown** which subsystem this is, since no string cluster used elsewhere in this report's docs 04–11 falls in this address range — it precedes, but is distinct from, the string-only (undecompiled) cloud/Wi-Fi/BLE/display code described from `0x8063000` up |
| `0x805e000`–`0x805e100` | 4 | the last functions before the coverage gap begins |
| *(gap, no functions)* `0x805e100`–`0x8075a80` | 0 | contains, by string evidence only, the Wi-Fi host driver, BLE/HCI stack, Withings cloud protocol, TLS/picotls, measurement and display code described in `06`–`10` |

Across the whole section: 2,416 functions, sizes from 1 to 1,345 bytes
(median 51, mean 95.3); 442 functions are ≤16 bytes (thunk/trampoline-sized)
and 69 exceed 500 bytes. No function name, library identity, or call-graph
edge was established for any of them beyond the one spot-checked `memchr`-
shaped routine and the two reset handlers — this task did not attempt to
name the remaining ~2,410 functions individually; doing so would need
either symbol recovery against a known libc/RTOS build, or substantially
more decompiled-function reading than this pass performed.

## `bootloader` — grouped by 4 KiB window

| Window | Functions | Notes |
| --- | --- | --- |
| `0x8000000`–`0x8000fff` | 33 | includes the reset handler `entry` @ `0x8000918` (full body quoted in `02-memory-and-boot.md`) |
| `0x8001000`–`0x8001fff` | 31 | unnamed helpers |
| `0x8002000`–`0x8002d08` | 72 | unnamed helpers; the section's actual flash/CRC/update logic (strings quoted in `04-boot-and-firmware-update.md`) lives **above** `0x8002d08`, in the uncovered tail |
| *(gap)* `0x8002d08`–`0x8004000` | 0 | the firmware-update state machine, by string evidence |

## `wifi` — grouped by 4 KiB window (abbreviated; see the index for the full map)

Covered range `0x21d0`–`0x5efda` is dense and fairly even (mostly 10–65
functions per 4 KiB window, with a few denser clusters at `0x2a000`
(42), `0x30000`–`0x32000` (54/34/61) and `0x3a000`–`0x3b000` (65/54)).
This section's own identity string
(`"43430a1-roml/sdio-g-pool-…Version: 7.45.96_TOB…"`, see `06-wifi.md`)
sits at `0x6ab3a`, in this section's uncovered tail
(`0x5efda`–`0x6ad14`), so even the radio firmware's self-reported version
banner is outside what Ghidra turned into functions. The single genuine
decompile failure is at `0x200e0` (see the journal table above). No
function name or purpose beyond "unnamed, BCM43430A1 radio-firmware
routine" was established for any of the 1,531 functions in this pass.

## Open questions

- *Unknown*: which, if any, of the 2,416 `application` functions correspond
  to named WICED/`mhd_wifi_*`, `WsLib_*`, picotls, or screen-state-machine
  entry points described in `06`–`10` — none of those names' call sites are
  decompiled, so no address could be attributed to them in this pass.
- *Unknown*: whether the dense `0x8050000`–`0x805dfff` cluster in
  `application` (1,166 functions) is itself one coherent subsystem (e.g.
  a statically-linked library) or several; this task did not sample enough
  individual functions there to tell.
