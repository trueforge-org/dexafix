# Function coverage

Each written function file was checked against its SHA-256 in the
corresponding REA decompilation journal. All **4,636** matched. Journal
headers are not functions. These counts describe the recovered graph,
not all executable bytes or runtime coverage.

| Section | Entry | Discovered | Written | External | Failed |
| --- | --- | ---: | ---: | ---: | ---: |
| Application | `0x08008000` | 2,922 | 2,922 | 0 | 0 |
| Bootloader | `0x08000000` | 191 | 184 | 7 | 0 |
| Wi-Fi | `0x0` (assumed) | 1,531 | 1,530 | 0 | 1 |

The bootloader's seven external destinations are `0x20000014`,
`0x20000044`, `0x20000080`, `0x20000090`, `0x200000C0`, `0x20000280`
and `0x20000288`, outside the bootloader image. The one failed function
is Wi-Fi `FUN_000200E0`; its journal reports a `b.w 0x8477F0` target
outside the image ([Wi-Fi](06-wifi.md)).

The Ghidra indices are not complete code coverage: some real application
functions are absent from the index (for example the update-offer
handlers and the TLS verify wrapper/body split described in
[boot and update](04-boot-and-firmware-update.md) and
[TLS](09-tls.md)), and 269 indexed application bodies have
non-contiguous ranges. Address buckets below use the indexed entry.

## Application inventory

| Entry range | Written functions |
| --- | ---: |
| `0x08008000–0x08017FFF` | 271 |
| `0x08018000–0x08027FFF` | 370 |
| `0x08028000–0x08037FFF` | 307 |
| `0x08038000–0x08047FFF` | 293 |
| `0x08048000–0x08057FFF` | 261 |
| `0x08058000–0x08067FFF` | 307 |
| `0x08068000–0x08077FFF` | 970 |
| `0x08078000–0x08087FFF` | 143 |

Do not infer subsystem boundaries from these buckets. The median
indexed body is 56 bytes, 41 bodies exceed 1 KiB, and the largest is
`FUN_08050444` at 5,214 bytes. See also [architecture](03-architecture.md).

## Local REA evidence

The `008-decompile_all.json` records in the local evidence directories
identify the exports.

| Section | Evidence ID |
| --- | --- |
| Application | `ev_8c9b1ee6cb0843b5efa2708a50db1bf6dfdbbb20e62c1cf696ce714ba37959c9` |
| Bootloader | `ev_cc9efcd9a60362a9fae664d9c6cbabd04a426233bac1c54531b48fc25684f629` |
| Wi-Fi | `ev_80f557242d1c7cd601ee265f17bdeca2aba4076aa5b8e770c0cc97e65c697fa6` |
