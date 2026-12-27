# Function inventory — `wbs05_1651_stock`

Source of truth: `decompiled/<section>/decompile-index.json` (full per-function metadata: exact
address, body byte ranges, decompile status, pseudocode file path) and
`decompiled/<section>/decompile-journal.jsonl` (per-function run log, including every failure).
This page summarises and groups that data; it does not reproduce all 4140 rows verbatim (the
brief permits grouping large sections). Every number below was computed directly from those two
files (commands not preserved as a script; counts are reproducible by replaying the same
`python3 -I -c '...json.load(...)'` queries against the index/journal files).

## Coverage summary

| Section | Total functions | `written` (pseudocode produced) | `external` | `failed` | Entry |
| --- | --- | --- | --- | --- | --- |
| application | 2633 | 2632 | 1 (`<EXTERNAL>::EXT_FUN_1fff0cd4`) | 0 | `0x19a4c` |
| wifi | 1412 | 1411 | 0 | 1 (`FUN_00019a98`) | `0x2084` |
| bootloader | 95 | 93 (+1 `entry`, +1 `external`) | 1 (`<EXTERNAL>::EXT_FUN_1fff0898`) | 0 | `0x9d8` |
| bluetooth | 0 (data section, not disassembled) | — | — | — | n/a |
| **Total code functions** | **4140** | **4136** | **2** | **1** | |

- The one **failure** (`wifi`, `FUN_00019a98`, body range `[0x19a98,0x19cf9)` +
  `[0x19d00,0x19d57)`, non-contiguous) failed with Ghidra's own
  `"Bad instruction count exceeded"` / decompiler payload-exhaustion error
  (`decompiled/wifi/decompile-journal.jsonl`) — a pathologically large/complex function for the
  decompiler's default payload allowance, not a sign of corrupt or obfuscated code by itself.
  Disassembly-level analysis of this function was not attempted in this pass.
- The two **external** entries (`application`'s `EXT_FUN_1fff0cd4`, `bootloader`'s
  `EXT_FUN_1fff0898`) are calls that land outside any mapped section, both in the `0x1FFF_0xxx`
  range — see `02-memory-and-boot.md`: this is consistent with both the application and the
  bootloader independently calling into the same on-chip boot-ROM region at two different
  entry offsets, most plausibly two different ROM API routines (**inferred**, not resolved to a
  named ROM API).

## Symbol recovery

The image ships with **no symbol table and no debug info**. Of all `4140` code functions, only
`61` carry a name other than Ghidra's synthetic `FUN_<hex-address>`:

| Section | `entry` | `thunk_FUN_<addr>` (direct-jump trampoline to another local function) | `<EXTERNAL>::...` |
| --- | --- | --- | --- |
| application | 1 | 57 | 1 |
| wifi | 1 | 16 | 0 |
| bootloader | 1 | 11 | 2 (1 `external`, 1 `thunk_EXT_FUN_...` appearing twice at `0x23fe`/`0x26e0`) |

Every `thunk_FUN_*` name is Ghidra's own detection of a tail-call/trampoline shape (a function
whose body is just a jump to another local function), **not** a recovered original name. No
function's real purpose/name is known; every attribution in this report's subsystem pages
(`04`–`11`) comes from nearby string literals and cross-section naming conventions, never from a
symbol.

## Address-range grouping (where the functions physically sit)

### `application` (base `0x4000`, 2633 functions, 10-bucket view by 0x10000-byte range)

| Range (file-relative, section starts at VA `0x4000`) | Function count | Notable correlated evidence (from this report's other pages) |
| --- | --- | --- |
| `0x00000`–`0x10000` | 155 | entry (`0x19a4c` lands just past this bucket), early init/startup |
| `0x10000`–`0x20000` | 370 | — |
| `0x20000`–`0x30000` | 341 | — |
| `0x30000`–`0x40000` | 315 | — |
| `0x40000`–`0x50000` | 252 | — |
| `0x50000`–`0x60000` | **921** (densest bucket) | this range contains the cloud-protocol/TLS/WsLib string cluster this report cites in `07-cloud-protocol.md`/`08-tls.md` (string file offsets `0x71a3f`–`0x762b9`, i.e. VA `0x75a3f`–`0x7a2b9`, fall inside `0x50000`–`0x70000`, spanning this bucket and the next) |
| `0x60000`–`0x70000` | 278 | upper tail of the WsLib/TLS string cluster; application section ends at file offset `0x7ad28` (VA `0x7ad28+0x4000`... i.e. this section's last byte is at relative offset `0x7ad27`, just past this bucket) |

No attempt was made in this pass to resolve which *individual* function(s) in the `0x50000`–
`0x70000` range reference each string cited in `07-cloud-protocol.md`/`08-tls.md`/`09-...`/
`11-...` by address (see each page's "Open questions"); the bucket counts above only show that
the densest concentration of small functions coincides with the same region of the file that
holds the highest concentration of notable cloud/TLS/measurement/console strings — a correlation,
not a proven call-site mapping.

### `wifi` (base `0x0`, 1412 functions, 10-bucket view by 0x8000-byte range)

| Range | Function count | Note |
| --- | --- | --- |
| `0x00000`–`0x08000` | 153 | entry `0x2084` falls here |
| `0x08000`–`0x10000` | 115 | |
| `0x10000`–`0x18000` | 102 | |
| `0x18000`–`0x20000` | 146 | contains the one `failed` function, `FUN_00019a98` |
| `0x20000`–`0x28000` | 244 (densest) | |
| `0x28000`–`0x30000` | 189 | |
| `0x30000`–`0x38000` | 91 | |
| `0x38000`–`0x40000` | 132 | |
| `0x40000`–`0x48000` | 226 | |
| `0x48000`–`0x50000` | 14 (tail) | section ends at `0x58d1d`; wait — section size is `363805` (`0x58d1d`) bytes, so this bucket view only reaches `0x50000`; the remaining `0x50000`–`0x58d1d` tail (36,125 bytes) holds the Broadcom build-banner strings documented in `05-wifi.md` but was not separately bucketed here |

### `bootloader` (base `0x0`, 95 functions — full list, small enough to enumerate)

All 95 functions sit in the narrow range `0x470`–`0x26e0` (the rest of the 16 KiB section, from
`0x26e4` to `0x3fff`, holds no function — likely padding, literal/string data, or unreferenced
code the auto-analysis did not create a function over). Representative addresses (first/last few;
full list is every row of `decompiled/bootloader/decompile-index.json`):

```
0x470   FUN_00000470   (first function)
0x558   FUN_00000558
0x62c   FUN_0000062c
0x720   FUN_00000720
0x9d8   entry
...
0x2402  FUN_00002402
0x241a  FUN_0000241a
0x2472  FUN_00002472
0x2556  FUN_00002556
0x2576  FUN_00002576
0x259a  FUN_0000259a
0x25a6  FUN_000025a6
0x25c0  FUN_000025c0
0x25e4  FUN_000025e4
0x262a  FUN_0000262a
0x268c  FUN_0000268c
0x26b8  FUN_000026b8
0x26c4  FUN_000026c4
0x26e0  <EXTERNAL>::thunk_EXT_FUN_1fff0898   (last function)
EXTERNAL:0x1  <EXTERNAL>::EXT_FUN_1fff0898   (the external ROM target itself)
```

None of the 95 bootloader functions were individually attributed to a specific boot-mode string
(`UPDATE_BOOT_1`, `GOLD_BOOT`, etc. — see `04-boot-and-update.md`) in this pass; with only 95
functions this would be a tractable next step (far more tractable than the 2633/1412-function
code sections), left as an open item.

## How to get the exact, non-grouped list

Every function's exact address, name, status, and pseudocode file path is in
`decompiled/<section>/decompile-index.json`'s `functions` array; the corresponding pseudocode is
at `decompiled/<section>/functions/<address>.c`. This report's grouping above is a navigation aid
over that ground truth, not a replacement for it.
