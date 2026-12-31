# Container format and integrity

Source: `wbs08_3201_stock.bin`, 1,325,892 bytes, SHA-256
`35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784`.
Offsets are relative to the container unless a section is named.
Multi-byte fields are little-endian.

## Header

The WBS08 container adds a 44-byte outer preamble before the inner
WBS13-style TLV header. The observed preamble fields are:

| Offset | Size | Value | Meaning |
| --- | ---: | --- | --- |
| `0x00` | 4 | `0x00143B44` | total file size (1,325,892) |
| `0x04` | 4 | `1` | meaning unknown |
| `0x08` | 4 | `3201` | application version |
| `0x0C` | 4 | `0x84` | application start |
| `0x10` | 4 | `824052` | application size |
| `0x14` | 4 | `0xEDB2BD4E` | application CRC-32 |
| `0x18` | 16 | zero bytes | meaning unknown |
| `0x28` | 4 | `0x045F8AEB` | CRC-32 of bytes `[0x00, 0x28)` |

The 88-byte inner header starts at `0x2C`:

| Offset | Size | Value | Meaning |
| --- | ---: | --- | --- |
| `0x2C` | 2 | `1` | first header word |
| `0x2E` | 2 | `80` (`0x50`) | second header word |
| `0x30` | 80 | four records | four 20-byte section records |
| `0x80` | 4 | `0xA838C894` | CRC-32 of bytes `[0x2C, 0x80)` |

Each section record is 20 bytes: `<kind:u16, length:u16, start:u32,
size:u32, crc32:u32, version:u32>`, with `length = 16` in all four.
The records start at `0x30`, `0x44`, `0x58` and `0x6C`.

<!-- markdownlint-disable MD013 -->

| # | Kind | Section | Start | Size | Version | CRC-32 | SHA-256 (section) |
| --- | ---: | --- | --- | ---: | --- | --- | --- |
| 1 | 1 | application | `0x84` | 824,052 | 3201 | `0xEDB2BD4E` | `b17a5435560e1ab21dc8805b13c75fedbcddba63639da797aee1e38e3b0fcc98` |
| 2 | 4 | bootloader | `0xC9378` | 16,384 | 12 | `0x506648C7` | `4d326ccc3f0a293f4a3f63030dd5c382ba5175c0b264beb1b018ab8ac6a6cb26` |
| 3 | 13 | wifi | `0xCD378` | 437,396 | 0 | `0x2ABEEC19` | `7287a09540c78713879d91f976b7b5f69b7202ce0eeac9432ecdd862eb56eca3` |
| 4 | 14 | bluetooth | `0x13800C` | 47,924 | 0 | `0x90FF630A` | `515167f6ffd202316640bb7bf857aed8911f5cb4d459f4052bd9553f1091c429` |

<!-- markdownlint-enable MD013 -->

All four section CRCs, including the application and bootloader CRCs,
were independently recomputed over their declared ranges and match.
The preamble, inner header and trailer CRCs were independently
recomputed and match too. The trailer word at `0x143B40` is `0x4651E4D7`,
the CRC-32 of bytes `[0x00, 0x143B40)`. The accounting is exact:

```text
44 + 88 + 824052 + 16384 + 437396 + 47924 = 0x143b40
0x143b40 + 4 = 1,325,892
```

The sections are contiguous; the four bytes after Bluetooth are the
trailer itself, not a gap. The added preamble and whole-file trailer
CRC make this a new variant of the
[WBS13 container](../../wbs13/1311/01-container.md).

DexaFix's `df2` recipe inserts 4096 bytes at the end of the application
(file `0xC9378`), updates the sizes, starts, version and CRCs, and places
its module there ([stock TLS
verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

## Version words and parser checks

The application version `3201` appears in the outer preamble and the
application record. The preamble also repeats the record's start, size
and CRC-32. The bootloader record contains version `12`; the bootloader
contains a `Bootloader version : %d` log at bootloader offset `0x2FE6`.

The two radio record versions are both zero:

- **wifi** — the WLAN image carries its own banner, `7.45.96_TOB`
  (section offset `0x42598`); see [Wi-Fi](06-wifi.md).
- **bluetooth** — kind `14` is new relative to WBS13's kind `12`.
  The section contains `BRCMcfgS` at `0x07` and the short banner
  `BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]` at `0x63`.
  The internal packing of the banner version is not established.

Running `go run ./tools/yowfirmware inspect --model WBS08` on this image
reports version 3201, bootloader 12 and the classification
`known_stock`. DexaFix has one recipe for it, the
[`WBS08/3201/df1`](09-tls.md) TLS bypass, which is not tested on
hardware.
