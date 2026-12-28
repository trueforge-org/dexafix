# Function coverage

Each written file was checked against its SHA-256 in the corresponding
REA decompilation journal. All **4,033** matched. Journal headers are not
functions. These counts describe the recovered graph, not all executable
bytes or runtime coverage.

| Section | Entry | Discovered | Written | External | Failed |
| --- | --- | ---: | ---: | ---: | ---: |
| Application | `0xde9c` | 2,513 | 2,512 | 1 | 0 |
| Bootloader | `0x9d8` | 111 | 110 | 1 | 0 |
| Wi-Fi | `0x2084` | 1,412 | 1,411 | 0 | 1 |

The external destinations `0x1fff0d78` and `0x1fff080c` are outside the
application and bootloader respectively. The [radio analysis](09-wifi-bluetooth-coprocessors.md)
accounts for the Wi-Fi failure and the separate Bluetooth record stream.

## Application inventory

| Start address range | Written functions |
| --- | ---: |
| `0x4000–0xffff` | 254 |
| `0x10000–0x1ffff` | 351 |
| `0x20000–0x2ffff` | 350 |
| `0x30000–0x3ffff` | 291 |
| `0x40000–0x4ffff` | 478 |
| `0x50000–0x5ffff` | 788 |

Do not infer subsystem boundaries from these buckets. For example, the
[numeric processing chain](08-measurement-display-power.md) crosses three
of them. See also [the update handler](04-boot-and-update.md).

## Local REA evidence

The `008-decompile_all.json` records in the local evidence directories
identify the exports. The two radio sections were reused by exact hash.

| Section | Evidence ID |
| --- | --- |
| Application | `ev_400731b08314cd17ddde5b36575b4fc9a79737a457279deee216e286f5ad4c33` |
| Bootloader | `ev_d99479c6d3058c6301bfeab67e7c99ece4671f37cb0e8a6ddc5663085e3d66d8` |
| Wi-Fi | `ev_8cb9404c4b9462ff66a031b270b1d3412570f0e5b21039af56d4d7c1fbea83d6` |
