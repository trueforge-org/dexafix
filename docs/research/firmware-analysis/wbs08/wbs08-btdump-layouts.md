# WBS08 field layouts and timelines

Use the [stream index](wbs08-btdump-decoded.md) for absolute header offsets
and the firmware filename search. Here `+n` is a decimal byte offset from
the **payload** or the indicated row. Numbers are little-endian. `u16` and
`u32` are unsigned integers, `i16` signed, and `f32` IEEE 754 single precision.
Times are candidate Unix seconds in UTC. Labels describe this capture only.

## Evidence for an update from 3021 to 3201

`0x0152` contains two times 31 seconds apart, two version-like words, then
265 (`0x109`). Another record, `0x00f6`, has a time 24 seconds later, zero,
and 3201. The [probe](bluetooth-debug-dump.md) independently reported 3201.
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

### Five 72-byte rows in `0x00ce`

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

## Language and possible country code

`0x0007` holds `en_EN` and a terminating zero at file `0x0e7d`. The
four bytes of `0x0016` read `4e 4c 00 00`: as a number, 19534; as text,
`NL` followed by two zeros. This is the only four-byte record containing
two ASCII letters followed by two zeros. `NL` is the ISO country code for
the Netherlands, consistent with the offset and transition below. It does
not establish the device's location. Language and country need not agree.

## Time zone, clock and possible forecast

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

## Eight dated codes in `0x007d`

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

## Four matching calibration points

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

## Board records and engineering arrays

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

### The 568 bytes of `0x0165`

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

## Roster joins without personal values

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

### Inside a populated slot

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

## The 18 records of `0x013a`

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

## Cross-model limits

The [WBS13 v1311 analysis](https://github.com/yourownweigh/YourOwnWeigh/blob/main/firmware/wbs13/v1311/README.md)
is a comparison, not the firmware for this device. The stream framing and
roles of items 1, 2 and 5 fit. Its eight 382-byte roster slots would occupy
3,056 bytes and displace the second name by four bytes on this model.
The probe values, record contents and inferred field names are different
kinds of evidence. A second capture after one known setting changes would
be needed to distinguish stable constants from live settings or counters.
