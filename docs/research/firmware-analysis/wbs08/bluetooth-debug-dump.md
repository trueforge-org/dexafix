# Body Scan (WBS08) Bluetooth debug dump

This page records a real debug-dump capture from a Withings Body Scan (WBS08)
over Bluetooth LE and the structure recovered from its raw bytes.

Status: **one capture observed on macOS**. The WPP framing, container layout,
record accounting and known identity records were checked. Record meanings
beyond those identity fields are not mapped to WBS08 firmware, and the capture
is not cryptographically authenticated. No stock WBS08 firmware image is
involved; see the [model notes](README.md) for what is known about WBS08
firmware itself.

For the second pass, see [decoded values and the firmware URL search](wbs08-btdump-decoded.md)
and [field layouts and timelines](wbs08-btdump-layouts.md). The inventory
below describes the first pass; the follow-up distinguishes exact byte
matches from interpretations based on this single capture.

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

## Record inventory

The table lists every unique record ID in this capture. Payloads are raw bytes,
so most small configuration records are left as opaque binary here. Sensitive
string values are deliberately omitted from this tracked page.

| ID | Count | Payload bytes | Notes |
| --- | ---: | --- | --- |
| `0x0001` | 1 | 18 | MAC address ASCII + NUL (redacted) |
| `0x0002` | 1 | 22 | cloud hostname ASCII + NUL (`wbs08-ws.withings.net`) |
| `0x0003` | 1 | 17 | 16 ASCII hex + NUL (session secret omitted) |
| `0x0004` | 1 | 12 | opaque binary |
| `0x0005` | 1 | 3024 | roster data; display names omitted |
| `0x0007` | 1 | 6 | language ASCII + NUL (`en_EN`) |
| `0x0008` | 1 | 16 | opaque binary |
| `0x000a` | 1 | 16 | opaque binary |
| `0x000b` | 1 | 4 | opaque binary |
| `0x000c` | 1 | 44 | opaque binary |
| `0x000e` | 1 | 36 | opaque binary |
| `0x000f` | 1 | 4 | opaque binary |
| `0x0010` | 1 | 52 | opaque binary |
| `0x0014` | 1 | 60 | contains printable ASCII (value omitted) |
| `0x0016` | 1 | 4 | opaque binary |
| `0x0019` | 1 | 8 | opaque binary |
| `0x001b` | 1 | 4 | opaque binary |
| `0x0020` | 1 | 1 | opaque binary |
| `0x0021` | 1 | 46 | opaque binary |
| `0x0026` | 1 | 66 | opaque binary |
| `0x0027` | 1 | 28 | contains printable ASCII (value omitted) |
| `0x0031` | 1 | 96 | opaque binary |
| `0x0044` | 1 | 4 | opaque binary |
| `0x004c` | 1 | 4 | opaque binary |
| `0x004f` | 1 | 4 | opaque binary |
| `0x0057` | 1 | 20 | opaque binary |
| `0x0058` | 1 | 2 | opaque binary |
| `0x005b` | 1 | 4 | little-endian uint32 `1`; matches debug state |
| `0x006e` | 1 | 100 | binary |
| `0x0079` | 1 | 34 | contains printable ASCII (value omitted) |
| `0x007d` | 1 | 2048 | eight code/time pairs, then zeros |
| `0x007e` | 1 | 72 | contains printable ASCII (value omitted) |
| `0x0099` | 1 | 8 | 8 ASCII hex characters (encoding salt; value omitted) |
| `0x00a1` | 1 | 16 | opaque binary |
| `0x00a2` | 1 | 1 | opaque binary |
| `0x00a9` | 1 | 2 | opaque binary |
| `0x00b5` | 1 | 8 | opaque binary |
| `0x00b8` | 1 | 4 | opaque binary |
| `0x00c1` | 1 | 4 | opaque binary |
| `0x00ce` | 1 | 360 | binary |
| `0x00cf` | 1 | 304 | binary |
| `0x00e3` | 2 | 44 (22 each) | strings `handle_board`, `usb_board` |
| `0x00e4` | 1 | 1 | opaque binary |
| `0x00ed` | 1 | 4 | opaque binary |
| `0x00f6` | 1 | 12 | opaque binary |
| `0x00ff` | 1 | 4 | opaque binary |
| `0x0102` | 1 | 72 | opaque binary |
| `0x0103` | 1 | 4 | opaque binary |
| `0x0106` | 1 | 10 | opaque binary |
| `0x0107` | 1 | 4 | opaque binary |
| `0x010c` | 1 | 2 | opaque binary |
| `0x011f` | 1 | 1 | opaque binary |
| `0x0121` | 1 | 6 | opaque binary |
| `0x0122` | 1 | 1 | opaque binary |
| `0x0124` | 1 | 4 | opaque binary |
| `0x012e` | 1 | 4 | opaque binary |
| `0x0139` | 1 | 8 | contains printable ASCII (value omitted) |
| `0x013a` | 18 | 288 (16 each) | repeated fixed-size binary records |
| `0x013b` | 1 | 324 | binary |
| `0x013e` | 1 | 20 | opaque binary |
| `0x0141` | 1 | 80 | three NUL-padded service names |
| `0x014a` | 1 | 8 | opaque binary |
| `0x0150` | 1 | 1 | opaque binary |
| `0x0152` | 1 | 20 | opaque binary |
| `0x0165` | 1 | 568 | binary |
| `0x0178` | 1 | 4 | opaque binary |

Large records of note:

- `0x0005` (3024 bytes) contains multiple NUL-terminated display names and
  structured person/roster-like data. Its string values are not repeated here.
- `0x007d` (2048 bytes) is second in size to the roster. Its first 64 bytes
  hold eight code/time pairs; the other 1984 bytes are zero.
- `0x00e3` (two 22-byte records) starts with NUL-terminated ASCII
  `handle_board` and `usb_board`, each followed by a binary suffix.
- `0x0141` (80 bytes) contains NUL-padded ASCII slots `withings.net`,
  `wbs08-ws` and `wbs08-wpp`.
- `0x0165` (568 bytes), `0x00ce` (360 bytes), `0x013b` (324 bytes) and
  `0x00cf` (304 bytes) are the next largest opaque binary records.

## Unknowns and next steps

- Map the remaining record IDs and their internal layouts to WBS08 firmware
  code. The container and record headers can be parsed without it; the meaning
  of opaque payloads cannot.
- Check whether other WBS08 bootloader/firmware versions accept the same
  profile and produce the same record set.
- Confirm whether a WBS08 certificate export uses `0x012b` or another record.
  This capture has neither `0x012b` nor `0x012c`, so it does not establish a
  certificate-export path.
- Add a parser for the known identity/configuration records only after their
  layouts are checked against firmware or repeatable captures. Do not display
  raw secret or roster values by default.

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
