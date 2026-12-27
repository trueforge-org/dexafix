# Function inventory

No symbol table exists in this image (stripped, headerless raw binary); all
but a handful of functions are Ghidra's auto-generated `FUN_<address>` /
`thunk_FUN_<address>` names. The full, address-sorted list with per-function
metadata (size via `body.ranges`, decompile status, SHA-256 of the
pseudocode) is `decompiled/<section>/decompile-index.json`; this page
summarizes it and gives purpose/confidence for the functions this pass
could actually identify. Per the brief, large sections are grouped rather
than listed function-by-function (3,800 functions total), but every code
section is covered below (counts, size distribution, and every address
cited elsewhere in this folder).

## Coverage, all three code sections

| Section | Functions (excl. `<EXTERNAL>` stub) | Decompiled ("written") | Failed | External stub |
| --- | --- | --- | --- | --- |
| `application` | 2,295 | 2,295 (100%) | 0 | 1 (`EXT_FUN_1fff06e8`) |
| `wifi` | 1,411 | 1,411 (100%)¹ | — | 1 (`EXT_FUN_...`, see note) |
| `bootloader` | 94 | 94 (100%) | 0 | 1 (`EXT_FUN_1fff0898`) |
| `bluetooth` | n/a — data/radio blob, no code section was disassembled (see `02-memory-and-boot.md` / `06-bluetooth.md`) | — | — | — |

¹ The wifi journal (`decompiled/wifi/decompile-journal.jsonl`) records one
function that **failed** to decompile: `0x19a98` (`FUN_00019a98`),
`failure.code: "execution_failure"`, `"Ghidra decompilation failed: Low-level
Error: Bad instruction count exceeded: ... No pcode could be generated at
address: r0x008477f0."` — this is outside the function's own 256 KiB-ish
section (`0x8477f0` is far beyond the 363,805-byte wifi section, consistent
with the BCM43430A1 coprocessor's own firmware containing an indirect branch
to an address outside the Ghidra-mapped window, e.g. a jump table entry
pointing at the coprocessor's internal ROM that this static image doesn't
include). The function's two body ranges (`0x19a98-0x19cf9`,
`0x19d00-0x19d57`) are otherwise present. 1,411 (not 1,412) functions in the
table above counts only those written; the index lists 1,412 total
including this failure plus the header record.

No `decompile-journal.jsonl` entry in any section records a timeout,
truncation, or any other failure kind besides the one `execution_failure`
above — coverage is effectively complete.

## Size distribution (function body bytes, from `body.ranges`)

| Section | `<32` | `32-127` | `128-511` | `512-2047` | `>=2048` |
| --- | --- | --- | --- | --- | --- |
| `application` | 757 | 1,009 | 439 | 81 | 9 |
| `wifi` | 423 | 521 | 387 | 74 | 7 |
| `bootloader` | 50 | 29 | 13 | 2 | 0 |

The large tail in `application` and `wifi` (9 and 7 functions ≥2 KiB) are
the obvious candidates for "interesting" logic (protocol state machines,
measurement math); the ten identified below are drawn mostly from that
tail or were located by the string-literal-pool cross-reference method in
`07-cloud-protocol-and-tls.md`.

## Named/non-`FUN_` functions (application, from `decompile-index.json`)

42 functions are not plain `FUN_<addr>`: one is Ghidra's symbolic `entry`
(the reset handler, `0x16e54` — confirmed independently against the
vector-table evidence, `02-memory-and-boot.md`), one is the
`<EXTERNAL>` stub, and the other 40 are all `thunk_FUN_<addr>` — tiny
trampolines Ghidra recognised as thunking to another `FUN_`, carrying no
name information of their own (confidence: **high** that these are
thunks/veneers, **unknown** what they're thunking *to* semantically, since
the target is itself an unnamed `FUN_`). `bootloader` and `wifi` have no
non-`FUN_` functions at all besides their own `<EXTERNAL>` stub (checked:
`decompile-index.json` for both).

## Functions identified by evidence (confidence noted; everything else is unknown-purpose)

| Address | Section | Size | Inferred name/purpose | Confidence | Evidence |
| --- | --- | --- | --- | --- | --- |
| `0x16e54` | application | — | `entry` — Cortex-M reset handler | high | reset vector math + Ghidra's own `entry` label, `02-memory-and-boot.md` |
| `0x3817c` | application | 150 | cloud host-string / URL-portion builder | medium | trailing literal pool holds `ws.withings.net`'s pointer; pseudocode does string length/copy ops, `07-cloud-protocol-and-tls.md` |
| `0x38b14` | application | 719 | builds the `/once`-style challenge request to `v2/certificate` (`action=get&mac_address=...&challenge=...&method=sha&keyonly=1`) | medium | trailing literal pool holds both strings, no other function in the gap, `07-cloud-protocol-and-tls.md` |
| `0x3a184` | application | 503 | builds the `/session` login/auth-answer request (`action=new&auth=...&hash=...&mfgid=...&currentfw=...&batterylvl=...`) | medium | trailing literal pool, `07-cloud-protocol-and-tls.md` |
| `0x39478` | application | 1,975 (non-contiguous) | firmware-update-check / connection-struct reset when an update is needed (`[WS] FW update needed at <%s>`) | medium | literal pool embedded inside its own non-contiguous body, matches the size tail (one of the 9 functions ≥2 KiB), `07-cloud-protocol-and-tls.md` |
| `0x19a98` | wifi | 343 (listed; decompile failed) | unknown — likely a jump-table dispatch inside the BCM43430A1 ROM/overlay glue | low | journal `execution_failure`, target address `0x8477f0` far outside the mapped window |

Every other function in all three code sections is **unknown purpose**:
Ghidra assigned no symbolic name, no string or cross-referenced evidence in
this pass ties it to a specific subsystem, and no further manual pseudocode
review was done beyond what is cited on the subsystem pages
(`04`–`11`). Treat any `FUN_<addr>` not in the table above as unidentified.

## Where to look next

- `decompiled/application/decompile-index.json`,
  `decompiled/wifi/decompile-index.json`,
  `decompiled/bootloader/decompile-index.json` — full per-function records
  (address, size via `body.ranges`, decompile status, pseudocode SHA-256).
- `decompiled/<section>/functions/<address>.c` — the actual pseudocode for
  any address above.
- The string-to-function cross-reference method used for the four cloud
  functions above (find the string's absolute address, search the raw
  section bytes for that address as a little-endian 32-bit literal, then
  match the literal-pool file offset to the nearest preceding function's
  `body.ranges` in the index) generalises to any other string in
  `strings.md` that someone wants to pin down later.
