# Body Scan 3201: what the Bluetooth dump contains

The scale stores **`wbs08-ws.withings.net`**, language `en_EN`, two board
labels and three populated roster slots. It also retains the numbers `3021`
and `3201` together. The latter matches the firmware reported by the probe.
There is no readable firmware download URL in this capture.

This is one [WBS08 capture](bluetooth-debug-dump.md), not a firmware image or
a network trace. See [field layouts and timelines](wbs08-btdump-layouts.md)
for the calibration tables, version history, time settings and roster joins.

## Hostnames and service labels

Offsets here point to the first character in the **file**, not the header.
The last column counts all zero bytes through the next slot boundary or end.

| Record | Payload offset | File offset | Literal | Characters | Zeros |
| --- | --- | --- | --- | --- | --- |
| `0x0002` | 0 | `0x004b` | `wbs08-ws.withings.net` | 21 | 1 |
| `0x0141` | 0 | `0x1f02` | `withings.net` | 12 | 20 |
| `0x0141` | 32 | `0x1f22` | `wbs08-ws` | 8 | 16 |
| `0x0141` | 56 | `0x1f3a` | `wbs08-wpp` | 9 | 15 |

Joining the second slot to the first with a dot reproduces `0x0002`
exactly. Doing the same with the third gives **`wbs08-wpp.withings.net`**.
That second hostname is constructed, not present as a string. The 32/24/24
split fits this sample. Neither the transport nor a connection to either
name follows from stored text.

The scan covered all 84 payloads separately, including text inside padded
or length-prefixed fields. It searched ASCII-compatible bytes (also the
ASCII subset of UTF-8) and both UTF-16 byte orders at both alignments.
No supported scheme, URL path, dotted IPv4 address, IPv6 endpoint or
explicit port emerged. Colon-digit matches are inside the MAC. The short
`/m` at `0x0165 +9` crosses two signed samples. No binary address or port
schema is established. No DNS or download request was made.

## Can the six-character firmware suffix be recovered?

**No candidate is supported by this file.** The first line below is the
WBS13 reference in `pkg/yow/profile/firmware.go`. The second is a proposed
pattern only, with the space before the version removed.

```text
http://cdnfw.withings.net/wbs13/wbs13_1311_lb2w93.bin
http://cdnfw.withings.net/wbs08/wbs08_3201_<suffix>.bin
```

All seven stock URLs in that profile use six alphanumeric characters.
Case matters: examples include `qrH14m`, `dR7wKb`, `XFUxfc` and `lb2w93`.
The profile does not establish that WBS08 uses this convention.

- No ASCII `cdnfw`, `/wbs08`, `wbs08_`, `.bin`, `lb2w93`, `://` or even
  decimal text `3201` occurs. There is no six-character alphanumeric run
  in the UTF-16 or UTF-32 views either (both byte orders, all alignments).
  No six alphanumerics follow a length byte of 6 with zero to three
  intervening zeros. The NUL-terminated matches are a name and the ends
  of longer strings, not separate filenames.
- Maximal `[A-Za-z0-9]{6,}` runs have exactly six characters only in
  `handle_board` (`handle`) and one roster name. Neither is a release tag.
  Longer runs are the two `withings` labels, two protected identity fields,
  two 32-character opaque strings and a seven-character coincidence across
  timestamps in `0x007e`. Taking arbitrary substrings would add false hits.
- The six-byte `0x0121` is not six ASCII alphanumerics. In `0x00ce`, two
  rows with the same version have different six-byte fields. All three
  populated rows have the same four bytes after the version, even across
  versions. Neither field identifies a release suffix.
- To check for a binary tag as well, compare each six-byte window at the
  same offset in the three 72-byte rows. Of 67 possible starts, only +50,
  +51 and +52 agree in both 3201 rows but differ in the 3021 row. All three
  overlap the version itself (`81 0c 00 00` versus `cd 0b 00 00` at +51).
  There is no independent six-byte release tag by that criterion.

This rules out a straightforward text recovery, not an encoded reference
or an offer supplied separately by a server. An actual WBS08 release
manifest or a recorded update URL would settle the filename.

## Complete stream in storage order

`S` is the stream segment, not a physical flash address. Offsets point
at **headers** in hex. Add four for a normal payload. Bytes exclude that
header; marker sizes include all eight bytes. The last column gives
little-endian unsigned words in decimal unless labelled otherwise.
A scalar also shows hex and set bit indices (bit zero is least significant).
These are readings of the bytes, not claims that each word is a flag or
counter. Sensitive values and unclassified credential-like strings are omitted.

| S | Section | File | ID | Copy | Bytes | Value or layout |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | `0000` | `0010` | `0x0001` | 1 | 18 | MAC, 17 characters + NUL (private) |
| 0 | `0016` | `0026` | `0x0099` | 1 | 8 | Salt omitted |
| 0 | `0022` | `0032` | `0x0003` | 1 | 17 | Session secret omitted |
| 0 | `0037` | `0047` | `0x0002` | 1 | 22 | `wbs08-ws.withings.net` + NUL |
| 0 | `0051` | `0061` | `0x000b` | 1 | 4 | 2523377 (`0x002680f1`); bits 0,4,5,6,7,15,17,18,21; possible manufacturer ID |
| 0 | `0059` | `0069` | `0x004c` | 1 | 4 | 2981 (`0x00000ba5`); bits 0,2,5,7,8,9,11 |
| 0 | `0061` | `0071` | `0x007d` | 1 | 2048 | 8 code/time pairs; 248 empty rows |
| 0 | `0865` | `0875` | `0x00b5` | 1 | 8 | 4359, 43235 |
| 0 | `0871` | `0881` | `0x00e3` | 1 | 22 | `handle_board` + NUL; suffix below in layouts |
| 0 | `088b` | `089b` | `0x00b8` | 1 | 4 | 1 (`0x00000001`); bits 0 |
| 0 | `0893` | `08a3` | `0x0021` | 1 | 46 | 97880; four float targets; count 4; 20, 3500 |
| 0 | `08c5` | `08d5` | `0x0026` | 1 | 66 | 4; targets and second float series |
| 0 | `090b` | `091b` | `0x000c` | 1 | 44 | 97880; 1366527345; targets and counts |
| 0 | `093b` | `094b` | `0x00e3` | 2 | 22 | `usb_board` + NUL; suffix below in layouts |
| 0 | `0955` | `0965` | `0x00a9` | 1 | 2 | 70 (`0x0046`); bits 1,2,6 |
| 0 | `095b` | `096b` | `0x0014` | 1 | 60 | Four near-target floats; 44 zeros |
| 0 | `099b` | `09ab` | `0x0165` | 1 | 568 | 6, 3, 10, 7; 56 signed samples; 112 words |
| 0 | `0bd7` | `0be7` | `0xffff` | 1 | 8 | Marker: `ffff00000000d370` |
| 1 | `0bdf` | `0bef` | `0x00f6` | 1 | 12 | 1769215608, 0, 3201 |
| 1 | `0bef` | `0bff` | `0x00a2` | 1 | 1 | 0 (`0x00`) |
| 1 | `0bf4` | `0c04` | `0x0150` | 1 | 1 | 3 (`0x03`); bits 0,1 |
| 1 | `0bf9` | `0c09` | `0x0178` | 1 | 4 | 1 (`0x00000001`); bits 0 |
| 1 | `0c01` | `0c11` | `0x0107` | 1 | 4 | 2 (`0x00000002`); bits 1 |
| 1 | `0c09` | `0c19` | `0x0124` | 1 | 4 | 1 (`0x00000001`); bits 0 |
| 1 | `0c11` | `0c21` | `0x0106` | 1 | 10 | u16: 257, 0, 0, 62336 (signed −3200), 24 |
| 1 | `0c1f` | `0c2f` | `0x0103` | 1 | 4 | 16 (`0x00000010`); bits 4 |
| 1 | `0c27` | `0c37` | `0x00ed` | 1 | 4 | 7 (`0x00000007`); bits 0,1,2 |
| 1 | `0c2f` | `0c3f` | `0x0102` | 1 | 72 | u16: 0, 64, 0, 64, 40, 0, 12, 200, 400; 54 zero bytes |
| 1 | `0c7b` | `0c8b` | `0x0058` | 1 | 2 | 20236 (`0x4f0c`); bits 2,3,8,9,10,11,14 |
| 1 | `0c81` | `0c91` | `0x00e4` | 1 | 1 | 0 (`0x00`) |
| 1 | `0c86` | `0c96` | `0x0057` | 1 | 20 | 2, 536807880, 3256883192, 0, 186157 |
| 1 | `0c9e` | `0cae` | `0x0019` | 1 | 8 | 247988268, 0 |
| 1 | `0caa` | `0cba` | `0x000e` | 1 | 36 | 1798418261, 1798418259, 0, 9989013, 1796730621, 0, 0, 0, 0 |
| 1 | `0cd2` | `0ce2` | `0x0121` | 1 | 6 | Six non-text bytes, purpose unknown |
| 1 | `0cdc` | `0cec` | `0x00a1` | 1 | 16 | 16 nonzero bytes, opaque |
| 1 | `0cf0` | `0d00` | `0x00ce` | 1 | 360 | 5 × 72; versions 3201, 3201, 3021, empty, empty |
| 1 | `0e5c` | `0e6c` | `0x0016` | 1 | 4 | 19534 (`0x00004c4e`); bits 1,2,3,6,10,11,14 |
| 1 | `0e64` | `0e74` | `0x0007` | 1 | 6 | `en_EN` + NUL |
| 1 | `0e6e` | `0e7e` | `0x012e` | 1 | 4 | 3 (`0x00000003`); bits 0,1 |
| 1 | `0e76` | `0e86` | `0x001b` | 1 | 4 | 0 (`0x00000000`) |
| 1 | `0e7e` | `0e8e` | `0x000a` | 1 | 16 | 0, 0, 0, 0 |
| 1 | `0e92` | `0ea2` | `0x00cf` | 1 | 304 | 4-byte prefix; 32 private characters; 268 zeros |
| 1 | `0fc6` | `0fd6` | `0x0079` | 1 | 34 | 32 private characters; two zeros |
| 1 | `0fec` | `0ffc` | `0x000f` | 1 | 4 | 1743033733 (`0x67e49585`); bits 0,2,7,8,10,12,15,18,21,22,23,24,25,26,29,30 |
| 1 | `0ff4` | `1004` | `0x0004` | 1 | 12 | 3600, 1806195600, 7200 |
| 1 | `1004` | `1014` | `0x0044` | 1 | 4 | 6 (`0x00000006`); bits 1,2 |
| 1 | `100c` | `101c` | `0x0020` | 1 | 1 | 0 (`0x00`) |
| 1 | `1011` | `1021` | `0x0008` | 1 | 16 | 98128, 1, 0, 0 |
| 1 | `1025` | `1035` | `0x005b` | 1 | 4 | 1 (`0x00000001`); bits 0; debug mask |
| 1 | `102d` | `103d` | `0x011f` | 1 | 1 | 0 (`0x00`) |
| 1 | `1032` | `1042` | `0x013b` | 1 | 324 | 9 × 36; roster slots 1, 3, 2 in last three rows |
| 1 | `117a` | `118a` | `0x00ff` | 1 | 4 | 4294967261 (`0xffffffdd`) signed −35 |
| 1 | `1182` | `1192` | `0x0010` | 1 | 52 | 1, 281, 596, 16327, 4, 0, 336, 0, 0, 19, 1, 0, 16045 |
| 1 | `11ba` | `11ca` | `0x0031` | 1 | 96 | 5, 1, 3; +32: three related values; +64: 300 |
| 1 | `121e` | `122e` | `0x0027` | 1 | 28 | 0, 26088000, 0, 2293760; 12 unclassified bytes |
| 1 | `123e` | `124e` | `0x004f` | 1 | 4 | Same word as 0x0031 +32 (possible identifier) |
| 1 | `1246` | `1256` | `0x00c1` | 1 | 4 | 7 (`0x00000007`); bits 0,1,2 |
| 1 | `124e` | `125e` | `0x007e` | 1 | 72 | Seven dated entries, one empty; see layouts |
| 1 | `129a` | `12aa` | `0x0152` | 1 | 20 | 1769215553, 1769215584, 3021, 3201, 265 |
| 1 | `12b2` | `12c2` | `0x006e` | 1 | 100 | 1; 8 × 12; roster slots 1, 2, 3 then empty |
| 1 | `131a` | `132a` | `0x0005` | 1 | 3024 | 8 × 378; slots 1–3 populated |
| 1 | `1eee` | `1efe` | `0x0141` | 1 | 80 | Domain and two service labels above |
| 1 | `1f42` | `1f52` | `0x0122` | 1 | 1 | 1 (`0x01`); bits 0 |
| 1 | `1f47` | `1f57` | `0x013e` | 1 | 20 | 261, slot 3 ID, 0, 0, 2 |
| 1 | `1f5f` | `1f6f` | `0xffff` | 2 | 8 | Marker: `ffff5f20000077c3` |
| 2 | `1f67` | `1f77` | `0x0139` | 1 | 8 | 1798461495, 1798459357 |
| 2 | `1f73` | `1f83` | `0x010c` | 1 | 2 | 1024 (`0x0400`); bits 10 |
| 2 | `1f79` | `1f89` | `0x013a` | 1 | 16 | 536870913, 1810, 1, 165093 |
| 2 | `1f8d` | `1f9d` | `0x013a` | 2 | 16 | 536870916, 0, 32767, 165093 |
| 2 | `1fa1` | `1fb1` | `0x013a` | 3 | 16 | 536870921, 1, 2, 165093 |
| 2 | `1fb5` | `1fc5` | `0x013a` | 4 | 16 | 536870930, 1, 1, 165093 |
| 2 | `1fc9` | `1fd9` | `0x013a` | 5 | 16 | 536870938, 0, 32767, 165093 |
| 2 | `1fdd` | `1fed` | `0x013a` | 6 | 16 | 536870939, 0, 32767, 165093 |
| 2 | `1ff1` | `2001` | `0x013a` | 7 | 16 | 536870943, 0, 0, 165093 |
| 2 | `2005` | `2015` | `0x013a` | 8 | 16 | 536870945, 0, 0, 165093 |
| 2 | `2019` | `2029` | `0x013a` | 9 | 16 | 536870947, 0, 32767, 165093 |
| 2 | `202d` | `203d` | `0x013a` | 10 | 16 | 536870948, 0, 32767, 165093 |
| 2 | `2041` | `2051` | `0x013a` | 11 | 16 | 536870949, 0, 0, 165093 |
| 2 | `2055` | `2065` | `0x013a` | 12 | 16 | 536870950, 1, 32767, 165093 |
| 2 | `2069` | `2079` | `0x013a` | 13 | 16 | 536870963, 0, 32767, 165093 |
| 2 | `207d` | `208d` | `0x013a` | 14 | 16 | 536870964, 0, 32767, 165093 |
| 2 | `2091` | `20a1` | `0x013a` | 15 | 16 | 536870968, 0, 32767, 165093 |
| 2 | `20a5` | `20b5` | `0x013a` | 16 | 16 | 536870970, 0, 32767, 165093 |
| 2 | `20b9` | `20c9` | `0x013a` | 17 | 16 | 536870981, 1, 1, 165093 |
| 2 | `20cd` | `20dd` | `0x013a` | 18 | 16 | 536870982, 0, 0, 165093 |
| 2 | `20e1` | `20f1` | `0x014a` | 1 | 8 | 3889, 5482 |

## Checks and boundaries

The `DXFDUMP1` envelope uses big-endian section counts and lengths. Inside,
`countDumpRecords` in `bridge/cmd/dexafix-scale-diag/dump.go` treats `ffff`
as a marker before reading a length. The independent walk gives 17, 46 and
21 records. The marker interiors read as little-endian `u32, u16` pairs
`(0, 0x70d3)` and `(8287, 0xc377)`; their functions are unknown.

The 16-byte envelope, 336 bytes of headers, 8,077 bytes of payloads and
16 marker bytes account for all 8,445 bytes. REA `inspect_byte_entropy`
independently matched the [capture hash](bluetooth-debug-dump.md) and found
2.2345 bits per byte. Of 33 blocks of 256 bytes (last partial), the runs
at or below 1 bit per byte cover file ranges `[256,2048)` and `[5888,7936)`.
These fall inside the sparse code/time table and roster respectively.
Entropy alone does not identify a format or prove encryption.

REA evidence: `ev_8980d632aa3669e110064e3939606c8cbeceecc868aadfe93b01d55011ec2a1b`.
