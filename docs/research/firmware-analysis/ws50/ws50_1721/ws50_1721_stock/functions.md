# Function inventory — `ws50_1721_stock`

## Methodology and coverage

Source: `decompiled/<section>/decompile-index.json` (the function list REA's
`decompile_all` produced) cross-checked against
`decompiled/<section>/decompile-journal.jsonl` (per-function outcome).

| Section | Functions listed | Journal records | Failures | Named (non-`FUN_`) |
| --- | --- | --- | --- | --- |
| `application` | 2,376 | 2,377 (= functions + 1 summary record) | **0** | 0 |
| `bootloader` | 88 | 89 | **0** | 0 |
| `wifi` | 637 | 638 | **0** | 0 |
| `bluetooth` | n/a — no `decompiled/` directory (data/radio blob, not disassembled as code for this image) | — | — | — |

Every function in every analysed section has `status: "written"` with a
body available (`"body": {"available": true, ...}`) and no journal entry
carries a failure/error status — **0 decompile failures across all 3,101
functions**. **No symbol survived** in any section: every function's `name`
is `null` in the index, i.e. every one is `FUN_<address>` with no
Ghidra-recovered or original name. This report does **not** assert a
function-by-function purpose for all 3,101 functions — doing so reliably
would need either a symbol table (absent) or an exhaustive call-graph/
string-xref trace of each one (out of scope for this static pass; flagged
as future, deeper-RE work per the brief). What follows is address-range
structure (which the full index makes free to derive) plus the specific
functions this report's string-driven subsystem docs (`04`–`07`) could
reasonably tie to a feature **by string proximity only**, marked
accordingly — never asserted as a confirmed call-site.

## `application` — 2,376 functions, address range `0x45a0`–`0x645b0`

All function entry points fall inside a single contiguous `.text`-like
range starting just after the vector table/header (`0x4000`–`0x459f`) and
ending by `0x645b0`; no function entry point was found at or beyond
`0x68000`, which is where the string/rodata table begins (`0x68c22`
onward, see `strings.md`) — consistent with a conventional
code-then-rodata layout for this binary, and with the high-entropy
candidate key material at `0x66000`–`0x67bff` sitting in the gap between
the last code and the string table. **observed** (histogram below),
**inferred** (the code/rodata layout interpretation).

Function-entry-point density by 16 KiB (`0x4000`) bucket of VA:

| VA bucket start | Functions starting in this bucket |
| --- | --- |
| `0x4000` | 19 |
| `0x8000` | 31 |
| `0xc000` | 83 |
| `0x10000` | 62 |
| `0x14000` | 111 |
| `0x18000` | 89 |
| `0x1c000` | 64 |
| `0x20000` | 74 |
| `0x24000` | 51 |
| `0x28000` | 108 |
| `0x2c000` | 90 |
| `0x30000` | 101 |
| `0x34000` | 53 |
| `0x38000` | 42 |
| `0x3c000` | 71 |
| `0x40000` | 22 |
| `0x44000` | 55 |
| `0x48000` | 62 |
| `0x4c000` | 86 |
| `0x50000` | 125 |
| `0x54000` | 291 |
| `0x58000` | 226 |
| `0x5c000` | 246 |
| `0x60000` | 200 |
| `0x64000` | 14 |

No reliable per-bucket subsystem label could be established: an attempt to
confirm which function(s) reference specific key strings (the cloud
`action=` templates, the `Host:`/`User-Agent:` HTTP builder strings, the
TLS ciphersuite names) by searching every `decompiled/application/functions/
*.c` file for the string's VA, as a literal or as a Ghidra `DAT_<addr>`
reference, found **no matches at all** for any of the strings checked
(`Host: %s%s%s:%hu\r\n` at `0x77cb7`, `action=new&auth=...` at `0x6f737`,
`method=sha` at `0x6f648`, `v2/certificate` at `0x6f5ac`). This means
Ghidra's static analysis, in this headerless raw-binary session, did not
resolve the pointer loads that reference this address range into labelled
`DAT_`/string references inside the decompiled bodies examined (consistent
with heavy use of PC-relative literal pools or jump/format-string tables
the limited auto-analysis didn't fully propagate) — so **the specific
function(s) implementing the HTTP client, the cloud `action=` calls, the
HTTPD, and the TLS setup could not be identified by address in this pass**,
beyond the subsystem-level string evidence in `04`–`07`. This is reported
as a limitation, not glossed over: deeper RE (REA's own
`procedure_references`/`find_xrefs_to_name`/`correlate_static_and_runtime`
against a live-opened Ghidra session, not attempted here per the brief's
"build on existing evidence, don't re-run the bulk decompile") would be the
next step to close this gap.

## `bootloader` — 88 functions, address range `0x410`–`0x26e0`

| VA bucket start (1 KiB) | Functions |
| --- | --- |
| `0x400` | 12 |
| `0x800` | 1 |
| `0xc00` | 3 |
| `0x1000` | 16 |
| `0x1400` | 14 |
| `0x1800` | 8 |
| `0x1c00` | 9 |
| `0x2000` | 16 |
| `0x2400` | 9 |

The bootloader's reset vector (`0xfc4`, confirmed in
`02-memory-and-boot.md`) falls in the `0x800` bucket (which has only 1
function entry point starting exactly there or just after — consistent
with a short reset/init routine that then calls out to the bulk of the
mode-selection and flashing logic in the later buckets). No per-function
purpose was confirmed beyond this; the boot-mode strings (`04-boot-and-
update.md`) were not individually tied to a function address in this pass
for the same reason as `application` (no resolved string xrefs in the
decompiled bodies checked).

## `wifi` — 637 functions, address range `0x2b38`–`0x289f4`

This is the Broadcom BCM4330 WLAN firmware blob (`05-radios.md`); its
"functions" are Ghidra's code-pattern-based disassembly of the blob, not
confirmed entry points the host MCU calls (the blob's own base address and
whether it is even directly-executed-in-place is itself unconfirmed — see
`02-memory-and-boot.md`). Density by 8 KiB bucket:

| VA bucket start | Functions | | VA bucket start | Functions |
| --- | --- | --- | --- | --- |
| `0x2000` | 34 | | `0x14000` | 14 |
| `0x4000` | 35 | | `0x16000` | 9 |
| `0x6000` | 56 | | `0x1c000` | 33 |
| `0x8000` | 49 | | `0x1e000` | 46 |
| `0xa000` | 84 | | `0x20000` | 26 |
| `0xc000` | 79 | | `0x22000` | 51 |
| `0xe000` | 53 | | `0x24000` | 8 |
| `0x10000` | 26 | | `0x28000` | 1 |
| `0x12000` | 33 | | | |

(No functions in `0x18000`–`0x1a000` — a gap, possibly a data table inside
the blob.) Not pursued further: this blob is shared verbatim with
`ws30_921_stock` and was not the focus of this WS50-1721-specific pass.

## `bluetooth` — not disassembled for this image

Expected per the brief: its `evidence/bluetooth/` folder has no
`decompile_all` record and `decompiled/bluetooth/` does not exist, because
REA's architecture-candidate scan found `no_match` for a Cortex-M vector
table in this blob (`02-memory-and-boot.md`) — there was no confirmed entry
point to seed a disassembly from `assumed_base`/`assumed_variant` alone.
This is the central run's own scoping decision reflected faithfully here,
not a gap introduced by this report.
