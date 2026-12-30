# Function coverage

The application was decompiled by REA (Ghidra 12.2) with the link base
`0x4000` that the reset word and string-pointer evidence support (see [CPU
and boot](02-memory-and-boot.md)). The bootloader was decompiled at the
assumed base `0x0`. Every written function file was checked against its
SHA-256 in the decompilation journal; all **3,437 matched** (3,319
application + 118 bootloader). Journal headers are not functions. These
counts describe the recovered graph, not all executable bytes or runtime
coverage.

| Section | Entry | Base | Discovered | Written | External | Failed |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| Application | `0x15c98` | `0x4000` | 3,320 | 3,319 | 1 | 0 |
| Bootloader | `0xa48` | `0x0` (assumed) | 119 | 118 | 1 | 0 |

- The application's one external destination is `EXT_FUN_1fff0e08` and
  the bootloader's is `EXT_FUN_1fff0810`. Both lie outside the mapped
  sections. Their meaning is not established (see [CPU and
  boot](02-memory-and-boot.md)).
- The earlier application pass ran at base `0x0` and is kept locally as
  `decompiled/application-zero-base/`. It decoded the reset word into the
  wrong place and is superseded by the `0x4000` pass; its counts (2,328
  written, 2 failed) are not coverage measures.
- The `wifi` and `bluetooth` sections have no decompile directory: they
  are opaque vendored radio blobs ([Wi-Fi](06-wifi.md),
  [Bluetooth/WPP](07-bluetooth-wpp.md)).

## Application inventory

Written application functions grouped by the `0x10000` window of their
entry address (`0x4000` base, so addresses are `0x4000` plus section
offsets).

| Entry range | Written functions |
| --- | ---: |
| `0x00000000–0x0000FFFF` | 108 |
| `0x00010000–0x0001FFFF` | 358 |
| `0x00020000–0x0002FFFF` | 320 |
| `0x00030000–0x0003FFFF` | 254 |
| `0x00040000–0x0004FFFF` | 302 |
| `0x00050000–0x0005FFFF` | 264 |
| `0x00060000–0x0006FFFF` | 255 |
| `0x00070000–0x0007FFFF` | 615 |
| `0x00080000–0x0008FFFF` | 843 |

Do not infer subsystem boundaries from these buckets. The median indexed
body is 59 bytes and 134 bodies exceed 1 KiB. Some ranges are
non-contiguous, a known Ghidra artifact where a terminal call ends the
flow model; the largest non-contiguous range is not evidence of one
large function.

## Coverage notes

The Ghidra indices are not complete code coverage. Code the decompiler
disassembled without creating a function is absent from the index, and
some functions named from strings in the other pages are attributed
from strings and surrounding code, not from a symbol table. This image
has **no symbol table**: every function is `FUN_<addr>` and all
subsystem attribution in this document set comes from strings, not
symbols.

## Local REA evidence

The per-function pseudocode and journals are kept locally under
`decompiled/application/` (base `0x4000`), `decompiled/bootloader/` and
the superseded `decompiled/application-zero-base/`, all ignored by git.
The decompile result of the `0x4000` pass is at
`evidence/decompile-application-4000.json`.

| Section | Target SHA-256 |
| --- | --- |
| Application | `b17a5435560e1ab21dc8805b13c75fedbcddba63639da797aee1e38e3b0fcc98` |
| Bootloader | `4d326ccc3f0a293f4a3f63030dd5c382ba5175c0b264beb1b018ab8ac6a6cb26` |
