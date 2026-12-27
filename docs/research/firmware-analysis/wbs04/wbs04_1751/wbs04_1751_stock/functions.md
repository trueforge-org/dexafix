# functions.md — function enumeration and coverage

This image is **fully stripped**: every function Ghidra recovered is named
`FUN_<addr>` (plus one external thunk). There are **no symbols**, so an inferred
name/purpose is **unknown** for almost every function; the subsystem attribution
in `03-architecture.md` and the subsystem pages is anchored to observed *string*
addresses, not to recovered function names (string pointers load from literal
pools and the string→function link was not retained). This page therefore gives:
the authoritative per-function list location, the exact coverage per section, the
size distribution, and the largest functions per section.

**Address spaces** (from `decompiled/<section>/decompile-index.json`, Ghidra
raw-binary mapping): application addresses are **0x4000-based** (file offset +
0x4000; reset handler `0x1a050`); bootloader and wifi addresses are **0x0-based**
(bootloader reset `0xb28`, wifi entry seed `0x1a051`). The string offsets quoted
in the prose pages are *file offsets* and are rendered there as `file + 0x4000`
for the application.

## Authoritative per-function list

The complete table of **every** function — `address`, `name` (`FUN_<addr>`),
`status`, `relative_path` to its pseudocode `.c`, body `ranges` and
`non_contiguous` flag — is machine-readable in each section's index:

```bash
cd /workspaces/dexa-fix/firmware-files/wbs04_1751_stock
# every function of a section, address + size + status:
python3 -I -c 'import json,sys;d=json.load(open(sys.argv[1]));\
[print(f["address"], f["status"], \
 sum(int(r["end"],16)-int(r["start"],16) for r in (f.get("body") or {}).get("ranges") or [])) \
 for f in d["functions"]]' decompiled/application/decompile-index.json
```

Per-function pseudocode is at `decompiled/<section>/functions/0x<addr>.c`; the
per-function journal (including failures) is
`decompiled/<section>/decompile-journal.jsonl`.

## Coverage (observed, from the indices and journals)

| Section | Index entries | Decompiled (`written`) | Failed | External thunk | Code bytes¹ | Non-contiguous |
| --- | --- | --- | --- | --- | --- | --- |
| application | 2451 | 2450 | 0 | 1 (`EXTERNAL:0x1`, `EXT_FUN_1fff07e0`) | 310584 | 187 |
| wifi (Broadcom blob) | 1412 | 1411 | 1 (`0x19a98`) | 0 | 227181 | 84 |
| bootloader | 82 | 82 | 0 | 0 | 6536 | 7 |
| bluetooth (Broadcom blob) | — | not decompiled (radio blob) | — | — | — | — |

¹ Code bytes = sum of decompiled function body ranges; sum equals the union of
ranges in every section (no overlapping/duplicated ranges), so this is the exact
decompiled code footprint. Provider: **Ghidra 12.2** (every journal header).

- The **one** failed function is `wifi/0x19a98` — non-contiguous, exceeded
  Ghidra's native-payload cap (journal `status":"failed"`). It is radio-firmware
  internal code, out of scope for the scale's behaviour (`05-wifi-radio.md`).
- The `application` external entry `EXTERNAL:0x1` (`EXT_FUN_1fff07e0`) is a thunk
  to an address outside the mapped section (0x1fff07e0, a ROM/SRAM target); it has
  no body to decompile. Its target `0x1fff07e0` lies in the 0x1fff_xxxx window
  (likely an on-chip ROM routine) — **unknown** which routine (no symbol).

## Size distribution (bodied functions, observed)

| Size bucket | application | wifi | bootloader |
| --- | --- | --- | --- |
| < 16 B (thunks/veneers) | 435 | 230 | 18 |
| 16–63 B | 898 | 446 | 35 |
| 64–255 B | 857 | 507 | 23 |
| 256–1023 B | 226 | 208 | 6 |
| ≥ 1024 B | 35 | 21 | 0 |

The large tail of < 16 B functions is typical of ARM Thumb veneers and small
literal-pool/return stubs. The bootloader has no function ≥ 1 KiB (it is a 16 KiB
loader).

## Largest application functions (app-space addresses, observed sizes)

Purpose is **unknown** for all of these (stripped); size and range count are
observed. The largest is a highly fragmented routine (12 ranges) — consistent
with a big dispatcher/state machine, but not confirmed.

| Address | Size (B) | Ranges | Note |
| --- | --- | --- | --- |
| `0x7a80` | 5312 | 12 | largest; heavily non-contiguous (dispatcher?) — unknown |
| `0x4918c` | 3562 | 4 | unknown |
| `0x5018` | 3445 | 5 | unknown |
| `0x90f0` | 2928 | 6 | unknown |
| `0x42690` | 2604 | 4 | unknown |
| `0x14eb0` | 2366 | 8 | unknown |
| `0x1fe5c` | 2319 | 5 | unknown |
| `0x15870` | 2094 | 6 | unknown |
| `0x60e8` | 2089 | 3 | unknown |
| `0x229e4` | 2061 | 5 | unknown |
| `0x69b8` | 2043 | 3 | unknown |
| `0x594d6` | 1866 | 8 | unknown |
| `0x1f314` | 1728 | 4 | unknown |
| `0x25da0` | 1726 | 14 | most-fragmented top function — unknown |
| `0x321f4` | 1644 | 4 | unknown |

Entry/reset: the application reset handler is `0x1a050` (initial SP `0x20010000`,
`02-memory-and-boot.md`).

## Largest wifi (Broadcom radio) functions (0x0-based, observed sizes)

Radio-firmware internals; not Withings/scale logic.

| Address | Size (B) | Ranges |
| --- | --- | --- |
| `0x3b184` | 10306 | 18 |
| `0x9e7c` | 4428 | 6 |
| `0x14bfc` | 3383 | 5 |
| `0xdb50` | 2273 | 3 |
| `0xe448` | 2267 | 3 |
| `0x11d24` | 2216 | 2 |
| `0xcc84` | 2130 | 2 |
| `0x419e8` | 1981 | 3 |
| `0x1155c` | 1964 | 2 |
| `0x32422` | 1713 | 1 |

## Largest bootloader functions (0x0-based, observed sizes)

| Address | Size (B) | Ranges | Note |
| --- | --- | --- | --- |
| `0x820` | 605 | 5 | unknown |
| `0x18c8` | 465 | 1 | unknown |
| `0xfba` | 297 | 3 | unknown |
| `0xfc4` | 297 | 1 | unknown |
| `0x1c10` | 275 | 1 | unknown |
| `0x1170` | 262 | 4 | unknown |

Bootloader reset handler is `0xb28`. The bootloader holds no readable ASCII
strings (`strings` on `bootloader.bin` returns only short byte-runs), so none of
its 82 functions can be named from evidence — all **unknown**
(`04-boot-and-firmware-update.md`).

## Call graph

A single whole-program call-graph artifact was not retained by the central bulk
run. Per-function callers/callees can be re-derived on demand with REA
(`procedure_callers` / `procedure_callees` / `get_call_graph`) against a section
opened as a raw binary with its `assumed_base` and entry from `sections.json`
(see the brief's "Deeper REA" helper). This was **not** run here — the task is a
finish/verify pass on the existing artefacts, and the call graph is not needed for
the subsystem findings, which are string-anchored.
