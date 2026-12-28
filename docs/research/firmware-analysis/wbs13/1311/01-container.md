# Container format and integrity

Source: `wbs13_1311_stock.bin`, 1,213,984 bytes, SHA-256
`e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217`.
Offsets are file offsets; multi-byte fields are little-endian.

## Header

The WBS13 container is a TLV layout. The header is 88 bytes:

| Offset | Size | Value | Meaning |
| --- | ---: | --- | --- |
| `0x00` | 2 | `1` | first header word |
| `0x02` | 2 | `80` (`0x50`) | second header word |
| `0x04` | 80 | four records | four 20-byte section records |
| `0x54` | 4 | `0xD0168DE2` | CRC-32 of bytes `[0x00, 0x54)`; recomputed match |

Each section record is 20 bytes: `<kind:u16, length:u16, start:u32,
size:u32, crc32:u32, version:u32>`, with `length = 16` in all four.
The records start at `0x04`, `0x18`, `0x2C` and `0x40`.

| # | Kind | Section | Start | Size | Version | CRC-32 | SHA-256 (section) |
| --- | ---: | --- | --- | ---: | --- | --- | --- |
| 1 | 1 | application | `0x58` | 665,680 | 1311 | `0x5B40B042` | `941734a2a1dbbae93240fc2df0ebd9faeef2f96ac059d1d0373a11d2025af968` |
| 2 | 4 | bootloader | `0xA28A8` | 32,768 | 2 | `0x227FB5E4` | `bdc54d494c162c4d020656ed889d361651b99f51c5a61833f41ac45293f388de` |
| 3 | 12 | wireless | `0xAA8A8` | 78,052 | `0x010E0E01` | `0xBDE7C6D0` | `2a9cc390273b3a37c058c9f49961f12e9955e69e69361877a787ac4e9509d8c9` |
| 4 | 13 | wifi | `0xBD98C` | 437,396 | 0 | `0x2ABEEC19` | `7287a09540c78713879d91f976b7b5f69b7202ce0eeac9432ecdd862eb56eca3` |

Every per-section CRC-32 was recomputed over the declared `start` and
`size` and matches. The accounting is exact:

```text
88 + 665680 + 32768 + 78052 + 437396 = 1213984
```

There are no gaps, padding bytes or trailing bytes. The
`crc_matches_with_padding_bytes` field in the local `sections.json` lists
`[0, 1, 2, 3]` for the wifi section because wifi is last: the local
extraction script sliced past EOF, so those extra lengths repeated the
same bytes. The zero-padding match is the real one.

The container has a header CRC and one CRC per section. It has no
whole-file trailer CRC.

## Version words and parser checks

The application version appears three times: the section record's
`version` field (1311), the fixed `runtimeVersionOffset` word inside the
application, and the last word of the application. DexaFix's parser
(`pkg/yow/patch/wbs13.go`) requires all three to agree, checks the header
words and CRC, the four record kinds, contiguous starts, nonzero sizes
divisible by four and CRCs, and the application stack pointer and reset
vector thumb bit. It also pins the bootloader, wireless and wifi
sections to their expected size, version and SHA-256. Running
`go run ./tools/yowfirmware inspect --model WBS13` on this image reports
WBS13 1311, bootloader 2 and `known_stock`.

The other `version` fields are described by their section roles:

- **application `1311`** — the firmware version; strings
  `[WBS13] Firmware version = %d` and
  `%cappliver=%d&appname=WBS13&apppfm=device` use it.
- **bootloader `2`** — the bootloader version compared with the
  bootloader's own version log, `Bootloader version : %d`.
- **wireless `0x010E0E01`** — stored bytes `01 0E 0E 01`; the bootloader
  logs `Wireless Firmware version %d.%d.%d` and `FUS version %d.%d.%d`.
  A type/version split (for example `1.14.14.1`) is an inference; the
  exact packing is not established.
- **wifi `0`** — no version word in the record. The WLAN image carries
  its own banner, `7.45.96_TOB` ([Wi-Fi](06-wifi.md)).

Any payload change requires recomputing that section's CRC; any record
or header change requires recomputing the header CRC. The triple-stored
application version must stay equal as well.
