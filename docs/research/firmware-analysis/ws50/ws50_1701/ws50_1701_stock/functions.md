# WS-50 (WBS02) firmware 1701 — function inventory

Source: `decompiled/<section>/decompile-index.json` (one entry per
function Ghidra's auto-analysis found, plus one `header` journal record in
each `decompile-journal.jsonl` that is metadata, not a function — see
`README.md` coverage table).

This is a **symbol-less, stripped** image: Ghidra named almost every
function `FUN_<hex address>` or `thunk_FUN_<hex address>` (an internal
tail-call veneer to another `FUN_*`); no library or author-chosen names
survive. Per the brief's rule, this page does **not** guess names — it
groups the inventory by section and flags the handful of functions this
pass could tie to a specific role from nearby strings (marked **inferred**),
leaving everything else **unknown** purpose. A full 2,380+637+88-row table
with one row per function is not reproduced verbatim here (it would just
restate `decompile-index.json`); instead this page gives the counts, the
named/thunk functions, and the address ranges this pass could anchor to a
subsystem page.

## `application` (480,788 bytes, load base `0x4000`) — 2,380 functions

- **Coverage: 2,380 / 2,380 decompiled (100%)**, 0 failures. The journal's
  2,381st line is a `header` record (format/provider metadata), not a
  function.
- Named by Ghidra (not `FUN_*`): `entry` at `0x1461c` (confirmed = the
  application's reset vector, `02-memory-and-boot.md`), plus **27**
  `thunk_FUN_*` internal veneers (addresses `0x53ea6`, `0x5487e`,
  `0x54ae2`, `0x54b20`, `0x55b8a`, `0x5668e`, `0x566f8`, `0x566fc`,
  `0x58e42`, `0x58e56`, `0x58e5a`, `0x58e5e`, `0x5ab5c`, `0x5ab60`,
  `0x5ac4c`, `0x5b0a4`, `0x5b0a8`, `0x5b0b0`, `0x5b0b4`, `0x5b0f2`,
  `0x5b15a`, `0x5b15e`, `0x5c534`, `0x5c538`, `0x5c53c`, `0x5ffb0`, and
  one more at `0x58e42`'s neighbourhood — see `decompile-index.json` for
  the exact list; each thunks to another `FUN_*` in the same section,
  confirming these are compiler-generated call veneers, not a PLT to an
  external library (this is a bare-metal image with no dynamic linking).
- Every other function is `FUN_<address>`, purpose **unknown** except
  where a subsystem page above ties a nearby string to a feature area
  (no specific function address was confirmed as the owner of a given
  string in this pass — see the caveat at the top of
  `04-network-and-login.md`, `05-wifi-bluetooth-and-update.md`,
  `06-bootloader-and-boot.md` and `07-display-measurement-console.md`:
  all of their findings are **string-level**, not function-level).
- The 15 largest functions by decompiled byte range (candidates for
  "top-level" dispatch/state-machine code, **not otherwise confirmed**):
  `0x41d50` (5,291 B), `0x70b8` (5,090 B), `0x40730` (4,918 B), `0x3b5c8`
  (4,771 B), `0x4af80` (3,815 B), `0x33ad8` (3,411 B), `0x99e0` (2,975 B),
  `0x43428` (2,565 B), `0x3e9d8` (2,410 B), `0x3f42c` (2,403 B), `0x20aa0`
  (2,386 B), `0x8760` (2,358 B), `0x11bd0` (2,358 B), `0x1257c` (2,196 B),
  `0x4672c` (2,070 B).
- Several functions have **non-contiguous** bodies (e.g. `FUN_000045a0`:
  ranges `0x45a0-0x4833`, `0x4870-0x4a5f`, `0x4a88-0x4c77` — one logical
  function Ghidra split across three address ranges, typically because of
  an interleaved jump table or literal pool); `decompile-index.json`'s
  `body.non_contiguous` flag marks every such case.

## `wifi` (201,124 bytes, Broadcom radio firmware, load base `0x0`) — 637 functions

- **Coverage: 637 / 637 decompiled (100%)**, 0 failures (same journal-header
  caveat as above).
- Named by Ghidra: only `entry` at `0x6178`.
- This section's evidence and decompile output were **reused from
  `ws30_921_stock`** because the bytes are byte-identical
  (`evidence/wifi/copied-from.txt`; confirmed independently with
  `sha256sum` in this pass). Function addresses here are therefore shared
  across both models' images, not WS-50-specific.
- Not analysed further in this pass beyond what `05-wifi-bluetooth-and-
  update.md` infers from `application`-side strings; this is vendor
  (Broadcom) radio firmware, out of scope for DexaFix's own protocol work.

## `bootloader` (16,384 bytes, load base `0x0`) — 88 functions

- **Coverage: 88 / 88 decompiled (100%)**, 0 failures (same journal-header
  caveat as above).
- Named by Ghidra: `entry` at `0xfc4` (confirmed = the bootloader's reset
  vector), plus **13** `thunk_FUN_*` veneers: `0x1332`, `0x1336`, `0x133a`,
  `0x133e`, `0x1342`, `0x165c`, `0x1660`, `0x1664`, `0x1668`, `0x166c`,
  `0x1c7e`, `0x24c0`, and one more — see `decompile-index.json` for the
  exact list.
- Purpose of individual functions **unknown**; `06-bootloader-and-boot.md`
  infers the overall CRC-check/dual-image flow from this section's strings
  only, not from tracing which of the 88 functions implements which step.

## `bluetooth` — not decompiled (by design)

`sections.json` marks this section's `kind` as a data/radio blob
(`0x100003`); per the brief, sections of this kind have no
`decompiled/<section>/` directory, and none was produced. No structural
header, vector table or printable strings were found in it either (see
`01-container.md`), consistent with it being opaque radio firmware/patch
data rather than ARM code Ghidra could usefully disassemble even if asked.

## Totals

| Section | Functions | Decompiled | Named (non-`FUN_*`) | Failures |
| --- | --- | --- | --- | --- |
| `application` | 2,380 | 2,380 (100%) | 28 (`entry` + 27 thunks) | 0 |
| `wifi` | 637 | 637 (100%) | 1 (`entry`) | 0 |
| `bootloader` | 88 | 88 (100%) | 14 (`entry` + 13 thunks) | 0 |
| `bluetooth` | n/a (data blob) | n/a | n/a | n/a |
| **Total code functions** | **3,105** | **3,105 (100%)** | **43** | **0** |
