# Function coverage

Each written function file was checked against its SHA-256 in the
corresponding REA
decompilation journal. **All 2,446 matched** (2,328 application + 118
bootloader). Journal
headers are not functions. These counts describe the recovered graph, not all
executable bytes
or runtime coverage.

| Section | Entry | Discovered | Written | External | Failed |
| --- | --- | ---: | ---: | ---: | ---: |
| Application | `0x15c98` | 2,331 | 2,328 | 1 | 2 |
| Bootloader | `0xa48` | 119 | 118 | 1 | 0 |

- The application's one external destination is `EXT_FUN_1fff0e08` and the
  bootloader's is
  `EXT_FUN_1fff0810`. Both lie in the `0x1fff0000` window, outside the mapped
  image — the NXP
  Kinetis boot-ROM region (see [memory and boot](02-memory-and-boot.md)).
- The two failed application functions are `FUN_00018228` (`0x18228`) and
  `FUN_000557b0`
  (`0x557b0`); the native decompiler exceeded its payload allowance on both, as
  it does on the
  largest functions of the WBS06 and WBS13 images. Their bytes are present and
  were not decoded
  to pseudocode.
- The `wifi` and `bluetooth` sections have no decompile directory: they are
  opaque vendored radio
  blobs ([Wi-Fi](06-wifi.md), [Bluetooth/WPP](07-bluetooth-wpp.md)).

## Application inventory

Written application functions grouped by the `0x10000` window of their indexed
entry address.

| Entry range | Written functions |
| --- | ---: |
| `0x00000000–0x0000FFFF` | 98 |
| `0x00010000–0x0001FFFF` | 172 |
| `0x00020000–0x0002FFFF` | 230 |
| `0x00030000–0x0003FFFF` | 137 |
| `0x00040000–0x0004FFFF` | 190 |
| `0x00050000–0x0005FFFF` | 232 |
| `0x00060000–0x0006FFFF` | 173 |
| `0x00070000–0x0007FFFF` | 589 |
| `0x00080000–0x0008FFFF` | 507 |

Do not infer subsystem boundaries from these buckets. The median indexed body
is 63 bytes and
104 bodies exceed 1 KiB. One indexed body has a very large non-contiguous
range; such ranges are
a known Ghidra artifact on this image and are not evidence of a single large
function.

## Coverage notes

The Ghidra indices are not complete code coverage. Code the decompiler
disassembled without
creating a function is absent from the index, and some real functions named
from strings in the
other pages (for example the `/once`/`/session` hash assembly and the picotls
chain verifier) are
not pinned to a single indexed entry here; they are attributed from strings
and surrounding code,
not from a symbol table. This image has **no symbol table**: every function is
`FUN_<addr>` and all
subsystem attribution in this document set comes from strings, not symbols.

## Local REA evidence

The decompilation was produced with REA (Ghidra 12.2) against the extracted
section images, load
base `0x0`. The per-function pseudocode and the journals are kept locally under
`decompiled/application/` and `decompiled/bootloader/` (ignored by git, as for
every other entry);
the deterministic REA evidence bundle is at `evidence/rea-evidence-bundle.json`.

| Section | Target SHA-256 |
| --- | --- |
| Application | `b17a5435560e1ab21dc8805b13c75fedbcddba63639da797aee1e38e3b0fcc98` |
| Bootloader | `4d326ccc3f0a293f4a3f63030dd5c382ba5175c0b264beb1b018ab8ac6a6cb26` |
