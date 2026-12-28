# BLE setup and WPP

The application contains **two possible GATT layouts**. In the layout
that includes WPPS, ordinary WPP and secure WPP have separate
characteristics. This is a property of the registration code, not a
claim that every mat advertises both or accepts simultaneous sessions.

## Observed on a mat reporting 6201

In the [macOS comparison](11-bridge-research.md#two-mat-comparison),
the unassociated unit exposed the nonzero layout. It answered both
identity requests on `00000004` with an 84-byte `0x0101` frame. The
CLI reported firmware 6201, bootloader 6 and factory state 1. The
associated unit exposed the same layout but returned `0x0128` instead.
The owner confirmed the associated unit also runs 6201. Only the
unassociated unit returned its version over WPP. Neither run tested
`00000005` or provisioning.

## Service and characteristic UUIDs

`0x192a0` branches on the result of `0x4de68`. Each path registers a
primary service and then its characteristics. The UUID serializer at
`0x50a4a` copies a 16-byte base and, for the descriptor type used here,
places the short identifier in bytes 12 and 13 in little-endian order.
The table uses canonical UUID text, with the byte order reversed from
that buffer. Replace the first eight digits of each base with the ID shown.

| Branch | UUID base | Primary service | WPP v3 RX/TX | WPPS |
| --- | --- | --- | --- | --- |
| Zero | `00000000-5749-5448-003f-000000000000` | `00000020` | `00000024` | Not registered on this path |
| Nonzero | `00000000-0000-5749-5448-494e47530000` | `00000000` | `00000004` | `00000005` |

The first base at `0x6d5ee` embeds `003f` (63), the WSM02 model number.
The second at `0x6d675` embeds the ASCII name WITHINGS. The latter path
also registers semaphore (`00000007`), bonding (`00000006`) and service
data (`00000008`). These IDs are not runtime attribute handles.

The two calls to `0x19158` for IDs 4 and 5 use the names at `0x6d5fe`
and `0x6d622` and distinct handle storage. Thus the WPPS characteristic
is `00000005-0000-5749-5448-494e47530000`, even though the full UUID is
not present as text. The condition selecting a layout on a retail unit
was not established.

## Setup and secure transport

The [command names](strings.md) cover probing, MTU exchange, connecting,
setup completion and WSM-specific settings. Pairing diagnostics and
save/restore routines for client characteristic configuration descriptors
indicate support for bonding and notification state. A PIN-related event
name does not establish a display on the mat.

BLE WPPS has its own thread, fragmentation, handshake and session events.
The diagnostics include TLS teardown and a handshake-success message at
`0x6e5b4`. Together with the characteristic registration, this supports
BLE secure transport in 6201. A concurrency diagnostic is not evidence
that two sessions work at once. No connection or pairing was attempted.
See [TLS evidence](06-tls.md) for what the library strings establish.

## Application-specific WPP command table

The WPP dispatcher has a table at `0x43a0` of eight registered commands
in addition to the generic WPP setup commands. Handlers are stored with
the Thumb bit set, so the table's odd addresses point to even entry
points.

| Command | Handler address | Name string |
| ---: | ---: | --- |
| `0x0134` | `0x10945` | `WPP_CMD_ACCOUNT_SECRET_SET` |
| `0x0123` | `0x20859` | `WPP_CMD_FACTORY_RESET` |
| `0x098c` | `0x234a9` | `WPP_CMD_BOOTSTRAP_REBOOT` |
| `0x098b` | `0x2339d` | `WPP_CMD_BOOTSTRAP_REDIRECT` |
| `0x0157` | `0x25745` | `WPP_CMD_RAW_DATA` |
| `0x0997` | `0x2f7cd` | `WPP_CMD_GATEWAY_MAC_GET` |
| `0x0156` | `0x2f775` | `WPP_CMD_WUP_DEVICE_SET` |
| `0x0155` | `0x2f6c5` | `WPP_CMD_MTU_EXCH` |

`WPP_CMD_*` strings outside this table name generic setup operations:
probe, account/user setup, Wi-Fi, WSM general settings, setup completion,
disconnect and reboot. The serial diagnostic shell and its command list
are separate from the BLE dispatcher.

## Bootstrap redirect over WPP

`0x2339c` is the `0x098b` bootstrap redirect handler. It first calls
`0x1cc4c`, which returns true only when the byte at the target's `+0x54c`
is `2`. The same byte is the WPPS TLS state in `0x1c830`: state 1 runs
the handshake, and a successful handshake sets state 2 with the diagnostic
`[WPPS] Handshake success`. If the state is not 2, the handler answers
error `-5`. **The command therefore appears gated on an established
WPPS/TLS session in this image; it is not accepted on the plain WPP
transport unless that same state has been reached another way.** On
finish the handler calls `0x1cc60`, which reads the current WPPS target's
default-target flag (`+0x5a8`), and passes it to `0x23328` with the
redirect mode and configuration.

The redirect payload uses TLV records:

- `0x09a3`: a four-byte value followed by three length-prefixed strings.
  The first string is retained as `ws` (24 bytes), the second as `wpp`
  (24 bytes), and the third as `domain` (32 bytes). The byte parser caps
  each string at 64 bytes and the retained fields have the same limits as
  the session-redirect fields in [the network page](05-network-protocol.md).
- `0x09a4`: one length-prefixed CA fragment. Multiple fragments append to
  the CA buffer; each fragment is parsed with the same 64-byte cap.
- `0x0100`: finish. The handler calls `0x23328` with the redirect mode,
  the current-target flag and the collected configuration. Success sends
  an acknowledgement carrying command `0x098b`; a failing redirect call
  sends error `-9`. Malformed TLVs use error `-8`.

The four-byte value in `0x09a3` is passed as the mode to `0x23328`; the
image's redirect routine recognizes `0x125`, `0xdf` and `0xcf`. Which
mode a setup tool must send, and whether a retail 6201 exposes the WPPS
characteristic in its active layout, have not been observed.

## What the public live capture adds

The vendored [SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md)
records a complete setup on a WSM02 reporting firmware **6251** and
bootloader 6 (its section 5.4). That capture is evidence for 6251, not
proof for 6201:

- The characteristic's CCCD write first failed with ATT `0x05`, triggering
  SMP legacy Just Works bonding. WPP then ran in plaintext over the
  link-encrypted GATT connection on handle `0x000c`, CCCD `0x000d`. No
  WPPS characteristic or TLS record appeared.
- The host used `0x0101`, `0x0111`, `0x0503`, `0x0104`, `0x0102`,
  `0x0103`, `0x0134`, `0x0502`, `0x0131` (which returned error `-3`),
  `0x010d` (a 542-byte JSON transfer), `0x0109`, `0x0113` and `0x0110`.
  It did not send `0x098b`, `0x0808`, `0x080b`, `0x09b2` or the regional
  feature-tag commands.
- The `0x010d` JSON confirms the Sleep session keys `mm`, `ps`, `apnea`,
  `highfreqsync` and `livezcr`, along with the status/session/device,
  users, ind, syp and ctp structures.

The local 6201 image contains both the plaintext WPP path and the WPPS/TLS
path; the public 6251 capture shows the plaintext path in use on that
unit. A bridge must not assume that `0x098b` works there, because its
TLS-state gate would fail when no WPPS session exists.
