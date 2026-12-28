# Body Scan (WBS08) Bluetooth debug dump

This page records a real debug-dump capture from a Withings Body Scan (WBS08)
over Bluetooth LE and the structure recovered from its raw bytes.

Status: **one capture observed on macOS**. The WPP framing, container layout,
record accounting and many records were checked and decoded. Exact byte
values are distinguished from interpretations and candidate meanings; most
are not confirmed against WBS08 firmware, and the capture is not
cryptographically authenticated. No stock WBS08 firmware image is involved;
see the [model notes](README.md) for what is known about WBS08 firmware itself.

This page consolidates the capture procedure, decoded values and field
layouts. The capture holds `wbs08-ws.withings.net`, language `en_EN`, two
board labels, three populated roster slots and the version numbers `3021` and
`3201`. The latter matches the firmware reported by the probe. It contains no
readable firmware download URL.

The capture is a record stream, not a firmware image or a network trace.
The [capture summary](#capture-summary) and
[complete stream in storage order](#complete-stream-in-storage-order) cover its
structure; the sections below decode the hostnames, dates, calibration data,
board records and roster joins.

## Capture summary

- Device: Withings Body Scan (WBS08).
- Probed identity: name `Body Scan`, bootloader `12`, firmware `3201`.
- Probed factory state: `0`. The WBS08 profile reports this field but does not
  require factory state `1`; that requirement is WBS13-specific.
- Transport: Bluetooth LE, Withings WPP service and characteristic, using the
  TinyGo/CoreBluetooth WPP connection in `dexafix-scale-diag` on macOS.
- Capture method: `dump` command, identity probe first, then debug-mask write
  and read-all, with `--raw-output` and `--reset-mask`.
- Raw capture: `wbs08-btdump.bin` kept locally in this directory. It is ignored
  by `*/*btdump.bin` and is not committed.
- Raw size: `8445` bytes.
- SHA-256: `39900fc45073339c4ac5c7e423224a6cbac1ce71797a947ed9c63faa305596d3`.
- MD5: `117ad997c2611988f5aed890c1532b6e`.

Hashes identify this local file; they do not prove authenticity.

## WPP procedure observed

The tool follows the documented WBS13 debug-dump procedure and applies the
same procedure to WBS08. The [firmware-analysis catalog](../README.md) links
the WBS13 reference; the tool's own plan is
[plan](../../../developer/35-scale-bluetooth-diagnostics-plan.md).

The uint32 values in the table are big-endian.

| Step | Command | TLV | Value | Observed |
| --- | --- | --- | --- | --- |
| Identity probe | `0x0101` | `0x012a` | `01 01 00 00 00 01` | Reply |
| Enable debug mask | `0x0117` | `0x011e` | uint32 `1` | Acknowledged |
| Read all records | `0x0118` | `0x0962` | uint32 `0` | One section |
| Reset debug mask | `0x0117` | `0x011e` | uint32 `0` | Acknowledged |

The identity probe is read-only and leaves the mask unchanged. The enable and
reset mask writes were acknowledged by command `0x0117`; the read returned one
`8429`-byte section.

The reset is sent only when `--reset-mask` is given. It runs on the same
connection after the dump attempt, including after a rejected or failed dump
once the mask request was sent, with a fresh 5-second timeout. Its
acknowledgement only means the zero mask was accepted; the original debug state
is not read back or verified.

The dump reply stream uses WPP command `0x0118` and these TLVs:

- `0x011f`: section header, 8-byte big-endian value: type `3`, then byte size.
- `0x011d`: chunk, first byte is data length (maximum 64), followed by data.
- `0x0100`: empty end marker.
- WPP error frame: command `0x0100`, TLV `0x0110`, 6-byte value: rejected
  command as a 16-bit big-endian number, then a signed 32-bit code.

The accepted run reported:

- `Dump accepted: profile=WBS08`
- `sections=1 bytes=8429 chunks=133 records=84 bankMarkers=2`
- `debug-state=mask-reset`
- `reset: zero-mask acknowledged (original debug state not verified)`

An earlier run before the WBS08 profile was added produced the same dump after
the WBS13-prerequisite prompt was answered manually; that run left the mask at
`debug-state=mask-request-sent`. The later profile-matched run reset it.

## Raw capture container (`DXFDUMP1`)

The tool writes only reassembled section bytes, never the WPP frames:

```text
offset  size  field
0       8     ASCII magic "DXFDUMP1"
8       4     section count, big-endian uint32
12+     4     section length, big-endian uint32 (repeated per section)
16+     n     section bytes
```

The observed file has one section:

- magic: `DXFDUMP1`
- section count: `1`
- section length: `8429` bytes
- file size: `8 + 4 + 4 + 8429 = 8445` bytes
- trailing bytes after the section: `0`

## Section layout and exact accounting

The `8429`-byte section is a sequence of binary records interrupted by two
bank markers. Each normal record has a 4-byte header followed by its payload:

```text
offset  size  field
0       2     record type / ID, little-endian uint16
2       2     payload length, little-endian uint16
4       n     payload
```

A bank marker is 8 bytes and begins with `ff ff`. The two observed markers:

| Section offset | Bytes | Payload after `ff ff` |
| ---: | --- | --- |
| `0x0bd7` (3031) | `ffff00000000d370` | `00000000d370` |
| `0x1f5f` (8031) | `ffff5f20000077c3` | `5f20000077c3` |

The markers split the stream into three segments:

| Segment | Section range | Bytes | Records |
| ---: | --- | ---: | ---: |
| 0 | `0x0000`–`0x0bdf` | 3039 | 17 |
| 1 | `0x0bdf`–`0x1f67` | 5000 | 46 |
| 2 | `0x1f67`–`0x20ed` | 390 | 21 |

The whole section accounts exactly:

| Part | Calculation | Bytes |
| --- | --- | ---: |
| Record headers | `84 × 4` | 336 |
| Record payloads | reported by headers | 8077 |
| Bank markers | `2 × 8` | 16 |
| **Total** | `336 + 8077 + 16` | **8429** |
| Unparsed remainder | section length minus total | 0 |

There are `84` records but only `66` unique record IDs:

- `0x00e3` appears twice, both 22-byte payloads.
- `0x013a` appears 18 times, every payload 16 bytes.
- Every other ID appears once.

## Checks and boundaries

The `DXFDUMP1` envelope uses big-endian section counts and lengths. Inside,
`countDumpRecords` in `bridge/cmd/dexafix-scale-diag/dump.go` treats `ffff`
as a marker before reading a length. The independent walk gives 17, 46 and
21 records. The marker interiors read as little-endian `u32, u16` pairs
`(0, 0x70d3)` and `(8287, 0xc377)`; their functions are unknown.

The 16-byte envelope, 336 bytes of headers, 8,077 bytes of payloads and
16 marker bytes account for all 8,445 bytes. REA `inspect_byte_entropy`
independently matched the [capture hash](#capture-summary) and found
2.2345 bits per byte. Of 33 blocks of 256 bytes (last partial), the runs
at or below 1 bit per byte cover file ranges `[256,2048)` and `[5888,7936)`.
These fall inside the sparse code/time table and roster respectively.
Entropy alone does not identify a format or prove encryption.

REA evidence: `ev_8980d632aa3669e110064e3939606c8cbeceecc868aadfe93b01d55011ec2a1b`.

## Evidence that this is a debug dump

The raw file is a record stream, not a normal WPP identity probe reply:

- The file contains no ASCII string `Body Scan` or `Body Smart`. The normal
  probe reply carries the scale name in its identity blob; this dump instead
  contains `84` typed DBLIB records across two bank markers.
- The record accounting closes exactly to the reported section size with no
  remainder.
- Record `0x005b` is a 4-byte little-endian value `1`, matching the requested
  debug-mask state.
- The dump contains the device MAC, cloud hostname, session secret, encoding
  salt, language, board/config strings and personal roster data that are not
  part of the small identity probe reply.
- The IDs in the upstream WBS13 dump exclusion table are absent:
  `0x0018`, `0x0098`, `0x012b`, `0x012c`, `0x012d`, `0x0142`, `0x0009` and
  `0x0126`. The upstream WBS13 notes identify `0x012b` as the TLS
  client-certificate record; neither it nor `0x012c` occurs in this capture.
- The client does not apply a record-selection filter itself (`0x7fff` is not
  sent as a client field). The observed absence of the excluded IDs is in the
  scale's dump output / handler behaviour.

This is structural evidence, not proof of authenticity. A successful framing
check also does not prove that every record payload has the meaning implied by
its ID.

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

## Field layouts and timelines

Use the [complete stream in storage order](#complete-stream-in-storage-order)
for absolute header offsets. Here `+n` is a decimal byte offset from
the **payload** or the indicated row. Numbers are little-endian. `u16` and
`u32` are unsigned integers, `i16` signed, and `f32` IEEE 754 single precision.
Times are candidate Unix seconds in UTC. Labels describe this capture only.

### Evidence for an update from 3021 to 3201

`0x0152` contains two times 31 seconds apart, two version-like words, then
265 (`0x109`). Another record, `0x00f6`, has a time 24 seconds later, zero,
and 3201. The [probe](#capture-summary) independently reported 3201.
Together these suggest an update on 24 January 2026. The capture cannot tell
whether a time means download, installation, reboot or another event.

| Record | Offset | Decimal | Interpretation |
| --- | --- | --- | --- |
| `0x0152` | +0 | 1769215553 | 2026-01-24 00:45:53 |
| `0x0152` | +4 | 1769215584 | 2026-01-24 00:46:24 |
| `0x0152` | +8 | 3021 | Possible previous version |
| `0x0152` | +12 | 3201 | Probed version |
| `0x0152` | +16 | 265 | Bits 0, 3, 8 set; meaning unknown |
| `0x00f6` | +0 | 1769215608 | 2026-01-24 00:46:48 |
| `0x00f6` | +4 | 0 | Unknown |
| `0x00f6` | +8 | 3201 | Probed version |

#### Five 72-byte rows in `0x00ce`

The unaligned version at +51 repeats at exactly 72-byte intervals. Searching
all byte alignments for little-endian `u32` gives 3201 at file `0x0bfb`,
`0x0d37`, `0x0d7f`, `0x12ba` and 3021 at `0x0dc7`, `0x12b6`. These are all
the hits, including the two records above.

| Row start | +0 | +1 to +6 | +7 to +16 | +17 | +18 to +49 | +50 | +51 | +55 to +58 | +59 to +71 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | 0 | A | zeros | 16 | Block A | 0 | 3201 | 4, 2, 0, 1 | zeros |
| 72 | 1 | B | zeros | 16 | Block B | 0 | 3201 | 4, 2, 0, 1 | zeros |
| 144 | 1 | C | zeros | 16 | Block C | 0 | 3021 | 4, 2, 0, 1 | zeros |
| 216 | 0 | zeros | zeros | 0 | zeros | 0 | 0 | zeros | zeros |
| 288 | 0 | zeros | zeros | 0 | zeros | 0 | 0 | zeros | zeros |

A, B and C denote distinct values within each column, not decoded identities.
The first row proves that +0 alone is not an occupancy test. None of the
six-byte fields matches `0x0121`. The 32-byte blocks are opaque; the value
16 before them is not enough to call them strings or to assign a format.

### Language and possible country code

`0x0007` holds `en_EN` and a terminating zero at file `0x0e7d`. The
four bytes of `0x0016` read `4e 4c 00 00`: as a number, 19534; as text,
`NL` followed by two zeros. This is the only four-byte record containing
two ASCII letters followed by two zeros. `NL` is the ISO country code for
the Netherlands, consistent with the offset and transition below. It does
not establish the device's location. Language and country need not agree.

### Time zone, clock and possible forecast

`0x0004` fits the `ctp` triplet in [the scale protocol](../../../developer/12-yow-design.md#63-login-session-actionnew):
3,600 seconds east of UTC, transition at 1806195600 (2027-03-28 01:00 UTC),
then 7,200 seconds east. The local clock would jump from 01:59:59 to 03:00.
This matches a European spring change but does not identify a location.

`0x007e` is four parallel arrays of eight entries. Read `u32` at +0,
`u16` at +32, `u16` at +48 and a byte at +64, advancing each by its own
width. The final row is zero except for `255`. The populated times alternate
between 12:00 and 06:00 using the candidate winter offset. A forecast cache
would fit this pattern; units and weather codes are **not** established.
The dates extend beyond the capture day, so this is not a reliable activity log.

| Index | Seconds | UTC | A | B | Code |
| --- | --- | --- | --- | --- | --- |
| 0 | 1798369200 | 2026-12-27 11:00:00 | 7 | 23 | 3 |
| 1 | 1798434000 | 2026-12-28 05:00:00 | 9 | 27 | 0 |
| 2 | 1798455600 | 2026-12-28 11:00:00 | 10 | 30 | 0 |
| 3 | 1798520400 | 2026-12-29 05:00:00 | 6 | 27 | 3 |
| 4 | 1798542000 | 2026-12-29 11:00:00 | 8 | 32 | 3 |
| 5 | 1798606800 | 2026-12-30 05:00:00 | 9 | 25 | 0 |
| 6 | 1798628400 | 2026-12-30 11:00:00 | 10 | 28 | 0 |
| 7 | 0 | empty | 0 | 0 | 255 |

Other candidate clock values:

| Record | Offset | Seconds | UTC |
| --- | --- | --- | --- |
| `0x000f` | 0 | 1743033733 | 2025-03-27 00:02:13 |
| `0x000e` | 0 | 1798418261 | 2026-12-28 00:37:41 |
| `0x000e` | 4 | 1798418259 | 2026-12-28 00:37:39 |
| `0x000e` | 16 | 1796730621 | 2026-12-08 11:50:21 |
| `0x0139` | 0 | 1798461495 | 2026-12-28 12:38:15 |
| `0x0139` | 4 | 1798459357 | 2026-12-28 12:02:37 |

The first two words of `0x000e` differ by two seconds. `0x0139` spans
2,138 seconds (35 min 38 s), later time first. The ASCII-like sequences
inside both `0x0139` and `0x007e` fit integer timestamps better than names.

### Eight dated codes in `0x007d`

Read 256 pairs of `u32` values from file `0x0075`. Exactly 40 bytes are
nonzero: the first byte of each code and all four bytes of each timestamp.
Rows 8–255 (payload `[64,2048)`) are entirely zero. Both columns increase,
but the insertion of 61 between 60 and 70 argues against a fixed step of ten.
`0x000f` predates the row for 61 by 1,162 seconds. No event names are known.

| Offset | Code | Seconds | UTC | Gap (s) |
| --- | --- | --- | --- | --- |
| 0 | 10 | 1742546992 | 2025-03-21 08:49:52 | — |
| 8 | 20 | 1742547217 | 2025-03-21 08:53:37 | 225 |
| 16 | 30 | 1742547414 | 2025-03-21 08:56:54 | 197 |
| 24 | 40 | 1742547536 | 2025-03-21 08:58:56 | 122 |
| 32 | 50 | 1742996247 | 2025-03-26 13:37:27 | 448711 |
| 40 | 60 | 1742997250 | 2025-03-26 13:54:10 | 1003 |
| 48 | 61 | 1743034895 | 2025-03-27 00:21:35 | 37645 |
| 56 | 70 | 1743035735 | 2025-03-27 00:35:35 | 840 |

### Four matching calibration points

The same sequence occurs as integers and floats. `0x0014` gives nearby,
not identical, values. Four targets, four increasing counts and the value 4
in three records support a calibration interpretation. Kilograms are plausible
for a scale, but no unit or indication of which direction to correct is stored
in these fields. The difference below is simply `0x0014` minus target.

| Index | Target | Counts | Near-target f32 | Difference | Second series |
| --- | --- | --- | --- | --- | --- |
| 0 | 50 | 3575 | 50.069675 | +0.069675 | 0.20 |
| 1 | 100 | 7163 | 100.138397 | +0.138397 | 0.20 |
| 2 | 150 | 10776 | 150.124313 | +0.124313 | 0.30 |
| 3 | 200 | 14396 | 200.179565 | +0.179565 | 0.40 |

| Record | Layout in payload order |
| --- | --- |
| `0x000c` | +0 `u32` 97880; +4 `u32` 1366527345; +8 eight `u16` targets; +24 eight `u16` counts; +40 `u32` 4 |
| `0x0021` | +0 `u32` 97880; +4 eight `f32` targets; +36 `u16` 4; +38 `f32` 20; +42 `f32` 3500 |
| `0x0026` | +0 `u16` 4; +2 eight `f32` targets; +34 eight `f32` second-series entries |
| `0x0014` | +0 four `f32` near-targets; +16 through +59 zero |

All eight-element vectors have four trailing zeros. Reading `0x0026` only
on four-byte boundaries misses both series. Likewise, the four printable
bytes at the start of `0x0014` encode the first float in context.

The common 97880 divided by 10000 gives 9.7880. `0x0008` starts with
98128 (9.8128 on that scale), followed by 1, 0, 0. Both resemble the
protocol's gravity setting `g` (default 98067 on other models). This is a
scale-factor hypothesis, not proof of local gravity or a measured location.

### Board records and engineering arrays

Both `0x00e3` records are 22 bytes. `handle_board` ends at the NUL at +12;
`usb_board` ends at +9. The latter has three more bytes before +13, so
the shared tail should not be read immediately after the first NUL.

| Label | +13 to +15 | +16 as u16 | +18 to +19 | +20 as u16 |
| --- | --- | --- | --- | --- |
| `handle_board` | `a0 ff 1f` | 2 | `00 6e` | 18917 (`0x49e5`) |
| `usb_board` | `a0 ff 1f` | 2 | `00 6e` | 13462 (`0x3496`) |

These are comparison boundaries, not verified version or checksum fields.
`0x004c` is 2981, not the current firmware version. `0x000b` is 2523377;
the WBS13 manufacturer-ID mapping is a candidate, not independently verified.

#### The 568 bytes of `0x0165`

Four `u16` values (6, 3, 10, 7) precede two runs of 28 `i16` values.
The first run is all positive, the second all negative. The remaining
448 bytes fit four sets of 28 `u32` values, most with only the low byte
set. The table aligns them by index for comparison, not because a channel
assignment is known. Offsets in the header are column starts. For index
`k`, add `2k` in A/B and `4k` in C–F.

| k | A +8 | B +64 | C +120 | D +232 | E +344 | F +456 |
| --- | --- | --- | --- | --- | --- | --- |
| 0 | 12067 | -2659 | 5 | 8 | 4 | 4 |
| 1 | 10349 | -1281 | 21 | 23 | 72 | 72 |
| 2 | 4713 | -148 | 7 | 23 | 8 | 26 |
| 3 | 4906 | -2593 | 9 | 34 | 8 | 28 |
| 4 | 12530 | -1527 | 8 | 26 | 16 | 51 |
| 5 | 4664 | -116 | 10 | 19 | 1 | 18 |
| 6 | 7151 | -2644 | 14 | 30 | 33 | 11 |
| 7 | 10893 | -898 | 11 | 26 | 0 | 70 |
| 8 | 9982 | -877 | 9 | 30 | 3 | 33 |
| 9 | 4555 | -1175 | 12 | 55 | 11 | 58 |
| 10 | 4486 | -516 | 19 | 65 | 6 | 48 |
| 11 | 12052 | -935 | 30 | 106 | 38 | 13 |
| 12 | 4610 | -1111 | 28 | 54 | 4 | 20 |
| 13 | 6450 | -862 | 71 | 180 | 94 | 0 |
| 14 | 11157 | -3553 | 10 | 15 | 21 | 2 |
| 15 | 9347 | -3038 | 13 | 38 | 30 | 77 |
| 16 | 3838 | -4151 | 25 | 59 | 25 | 44 |
| 17 | 5056 | -1907 | 24 | 55 | 25 | 34 |
| 18 | 10991 | -3632 | 19 | 44 | 12 | 69 |
| 19 | 3791 | -4755 | 15 | 43 | 4 | 10 |
| 20 | 6447 | -3108 | 12 | 28 | 8 | 23 |
| 21 | 11668 | -2202 | 11 | 11 | 44 | 9 |
| 22 | 10334 | -1016 | 5 | 9 | 2 | 4 |
| 23 | 4716 | -150 | 9 | 19 | 7 | 13 |
| 24 | 4746 | -2128 | 14 | 27 | 17 | 4 |
| 25 | 12366 | -1266 | 6 | 19 | 23 | 23 |
| 26 | 4666 | -136 | 15 | 42 | 8 | 26 |
| 27 | 6935 | -2193 | 14 | 24 | 29 | 36 |

### Roster joins without personal values

The 3,024-byte `0x0005` starts at file `0x132e`. Three distinct nonzero
`u32` IDs at +0, +378 and +756 precede names at +4, +382 and +760.
The remaining five 378-byte slots are zero. The same three IDs recur in
other records, in different orders. Numbering below starts at one.

| Slot | `0x0005` ID | `0x006e` ID | `0x013b` ID | Next word in `0x013b` | `0x013e` ID |
| --- | --- | --- | --- | --- | --- |
| 1 | +0 | +4 | +216 | 27 | — |
| 2 | +378 | +16 | +288 | 27 | — |
| 3 | +756 | +28 | +252 | 0 | +4 |

- `0x006e` fits a leading 1 and eight 12-byte rows: ID, zero, possible
  timestamp. Only the first two have a nonzero timestamp.
- `0x013b` fits nine 36-byte rows. Row zero has 79 at +4, rows 1–5
  are empty and rows 6–8 hold the three IDs. All other words are zero.
  This is not a one-to-one list of the 18 records below.
- `0x013e` starts with 261, then the third ID, two zeros and 2. A zero-based
  slot index would fit the last word; one example cannot establish it.
- `0x0031` contains three different, increasing words at +32, +36, +40.
  Relative to the first, the differences are 0, 454 and 90,683. `0x004f`
  repeats the first exactly. None matches a roster ID. The other nonzero
  words are 5, 1, 3 at +0, +4, +8 and 300 at +64.

#### Inside a populated slot

Use `0x132e + 378 × (slot − 1)` as the file base. These fields are packed:
rounding the offsets up to four-byte boundaries loses the float triplet.

| Relative bytes | Interpretation | Evidence or limit |
| --- | --- | --- |
| 0–3 | `u32` ID | Exact joins above |
| 4–20 | Name and space before the time | NUL-terminated text begins at +4 in all three |
| 21–24 | `u32` reference time | Consistent with age; event unknown |
| 25–28 | Two `u16` candidates | Settings not identified |
| 29, 33, 37 | Three `f32` values | Consistent with height in metres, age in years and mass in kg |
| 41–136 | Twelve pairs of `u32` words | 6, 7 and 12 nonempty pairs respectively; ordering unknown |
| 169–176 | Four `u16` candidates | Unlabelled |
| 177–192 | Eight `u16` candidates | Possible measurement series; units uncertain |
| 257–304 | Three groups of eight `u16` | Grouping by width, not confirmed channels |
| 305–310, 315–316 | Three `u16` and one `u16` | Unlabelled |
| 318–321 | Candidate birth epoch | Independently consistent with the age float |
| 322–325 | Another time candidate | No event label established |
| 326–377 | Tail | Nonzero in the first two slots, zero in the third |

The strongest check is independent of the names. Subtract the word at +318
from the word at +21 and divide by 31,557,600 seconds (365.25 days).
**All three** results agree with the float at +33 to within 0.1 year.
This supports the date and age interpretation more strongly than a plausible
range alone. It does not show whether +21 is a weigh-in or a roster update.
Offsets not listed remain unassigned.

### The 18 records of `0x013a`

Each record has four `u32` words. The first is `0x20000000` plus a distinct
small number, strictly increasing in file order. The last is always 165093
(`0x000284e5`). The second is 0 in 13 rows, 1 in four rows and 1810 once.
The third is 0 four times, 1 three times, 2 once and 32767 ten times.
That last value (`0x7fff`) may be a sentinel. It also occurs beside a
nonzero second word. There is no evidence that these are 18 people,
measurements or timestamps. `0x0139` and `0x010c` (1024) precede the run;
`0x014a` (3889, 5482) follows it.

| Copy | First word | Low ID | +4 | +8 | +12 |
| --- | --- | --- | --- | --- | --- |
| 1 | `0x20000001` | 1 | 1810 | 1 | 165093 |
| 2 | `0x20000004` | 4 | 0 | 32767 | 165093 |
| 3 | `0x20000009` | 9 | 1 | 2 | 165093 |
| 4 | `0x20000012` | 18 | 1 | 1 | 165093 |
| 5 | `0x2000001a` | 26 | 0 | 32767 | 165093 |
| 6 | `0x2000001b` | 27 | 0 | 32767 | 165093 |
| 7 | `0x2000001f` | 31 | 0 | 0 | 165093 |
| 8 | `0x20000021` | 33 | 0 | 0 | 165093 |
| 9 | `0x20000023` | 35 | 0 | 32767 | 165093 |
| 10 | `0x20000024` | 36 | 0 | 32767 | 165093 |
| 11 | `0x20000025` | 37 | 0 | 0 | 165093 |
| 12 | `0x20000026` | 38 | 1 | 32767 | 165093 |
| 13 | `0x20000033` | 51 | 0 | 32767 | 165093 |
| 14 | `0x20000034` | 52 | 0 | 32767 | 165093 |
| 15 | `0x20000038` | 56 | 0 | 32767 | 165093 |
| 16 | `0x2000003a` | 58 | 0 | 32767 | 165093 |
| 17 | `0x20000045` | 69 | 1 | 1 | 165093 |
| 18 | `0x20000046` | 70 | 0 | 0 | 165093 |

### Cross-model limits

The [WBS13 v1311 analysis](https://github.com/yourownweigh/YourOwnWeigh/blob/main/firmware/wbs13/v1311/README.md)
is a comparison, not the firmware for this device. The stream framing and
roles of items 1, 2 and 5 fit. Its eight 382-byte roster slots would occupy
3,056 bytes and displace the second name by four bytes on this model.
The probe values, record contents and inferred field names are different
kinds of evidence. A second capture after one known setting changes would
be needed to distinguish stable constants from live settings or counters.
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
| 0 | `0871` | `0881` | `0x00e3` | 1 | 22 | `handle_board` + NUL; see board records below |
| 0 | `088b` | `089b` | `0x00b8` | 1 | 4 | 1 (`0x00000001`); bits 0 |
| 0 | `0893` | `08a3` | `0x0021` | 1 | 46 | 97880; four float targets; count 4; 20, 3500 |
| 0 | `08c5` | `08d5` | `0x0026` | 1 | 66 | 4; targets and second float series |
| 0 | `090b` | `091b` | `0x000c` | 1 | 44 | 97880; 1366527345; targets and counts |
| 0 | `093b` | `094b` | `0x00e3` | 2 | 22 | `usb_board` + NUL; see board records below |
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
| 1 | `124e` | `125e` | `0x007e` | 1 | 72 | Seven dated entries, one empty; see time zone and forecast |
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

## Unknowns and next steps

- Map the remaining record IDs and their internal layouts to WBS08 firmware
  code. The container and record headers can be parsed without any firmware;
  many fields remain opaque or only candidate meanings.
- Check whether other WBS08 bootloader/firmware versions accept the same
  profile and produce the same record set.
- Confirm whether a WBS08 certificate export uses `0x012b` or another record.
  This capture has neither `0x012b` nor `0x012c`, so it does not establish a
  certificate-export path.
- Add a parser for the known identity/configuration records only after their
  layouts are checked against firmware or repeatable captures. Do not display
  raw secret or roster values by default.
- A WBS08 release manifest or observed update URL would settle the firmware
  filename suffix; this capture contains no candidate.

## Privacy of the raw capture

The raw capture is sensitive device data. It contains at least the scale MAC
address, cloud hostname, 16-character session secret, encoding salt, language
and roster/personal display names, plus other opaque device configuration.
Keep `wbs08-btdump.bin` outside git (or rely on the existing `*/*btdump.bin`
rule) and do not paste its raw bytes into public issues or docs. This tracked
page intentionally omits the session secret, salt and roster names; the
non-sensitive identity strings and record inventory above are enough to
reproduce and check the structure.

## How to repeat with `dexafix-scale-diag`

Use a Mac with Bluetooth access, put the scale in Bluetooth lookup mode and make
sure no other bridge or Bluetooth central is connected to it. The terminal or
app may need macOS Bluetooth permission. The diagnostic tool lives in the
separate `bridge` Go module.

Build it on macOS:

```bash
CGO_ENABLED=1 go -C bridge build \
  -o /tmp/dexafix-scale-diag ./cmd/dexafix-scale-diag
```

Optional discovery scan (does not connect or read the scale):

```bash
/tmp/dexafix-scale-diag scan --duration=5s --json
```

Capture a new raw dump to a **new** file and reset the debug mask afterward:

```bash
/tmp/dexafix-scale-diag dump \
  --target=prompt --allow-os-pairing --duration=5s \
  --raw-output /tmp/wbs08-dump.bin --reset-mask
```

Then select the scale candidate number when prompted. `--target=prompt` and
`--allow-os-pairing` are required for the interactive flow; scan duration is
1 to 15 seconds. Put the scale in lookup mode before running either command.

What to expect:

- `dump` first sends the read-only identity probe. A recognized **WBS08**
  profile matches `Body Scan`, bootloader `12`, firmware `3201`; factory state
  is reported but not required. A matching profile continues without a prompt.
- A WBS13 match requires name `Body Smart`, bootloader `2`, firmware `1311` and
  factory state `1`. Any mismatch, missing profile or probe problem prints the
  observed fields and asks `Continue anyway? [y/N]` (default No). Declining
  stops before the mask request and exits successfully with a skipped result.
- A successful run reports `Dump accepted: profile=WBS08 ...`. `--raw-output`
  writes only an accepted capture, as a new owner-only file; it refuses to
  overwrite an existing path. The raw file is never printed to stdout.
- `--reset-mask` sends the zero mask on the same connection after the attempt
  and exits nonzero if the reset is not acknowledged. Without it, the summary
  reports `debug-state=mask-request-sent` and the debug state may remain set.
- The saved file uses the `DXFDUMP1` container described above. To capture
  another run, choose a fresh output path or remove the old local copy first.

The same binary and procedure implement the WBS13 profile; the WBS08 profile
uses the observed identity values above. Report only framing and counts; the
tool does not claim that a dump is authentic or interpret unknown records.

[Back to the WBS08 model notes](README.md) ·
[Back to the firmware catalog](../README.md)
