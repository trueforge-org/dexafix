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

## Why one mat returns identity and the other a challenge

The [two mats](11-bridge-research.md#macos-results-for-both-workflows)
run the same 6201 and differ only in association, yet one answered the
`0x0101` request with identity and the other with challenge `0x0128`.
The WPP command handler `0x2de78` and the probe builder `0x2da4c`
explain the choice without assuming association alone decides it.

`0x2da4c` builds the probe reply. It returns identity (`0x0101`) when
**either** the per-session authenticated byte at `0x1fff47b0` equals 2,
**or** `0xe4ec()` returns 0. Otherwise it runs the authentication build
(`0x24058`, `0x53b02`) and replies with challenge `0x0128`.

- `0xe4ec()` reads the account-secret-present flag at `0x1fff093c`. It
  is set by `0x1f9e4` from a stored record read through `0x4e87c`: 0
  when none is stored, 1 when one is. A factory/unassociated mat has no
  stored secret, so the handler skips the challenge and returns identity.
- The byte at `0x1fff47b0` is the session state. The "Successful
  authentication process" path (`0x2d9b4`, string at `0x2da44`) sets it
  to 2, and `0x2d358` verifies the host's `0x0123` response against the
  stored records. A fresh connection to an associated mat has not yet
  reached 2, so the first `0x0101` request draws a challenge.

This matches the observation: the unassociated mat has no stored secret
and answered identity; the associated mat has one and answered challenge
on a fresh link. It is still a two-device comparison, and the first
predicate (`0x1fff093c`) is storage state, not a proof of cloud account
ownership. The challenge verifier is not exercised here, and nothing in
this path sends a credential.

This account-secret flag (`0x1fff093c`) is distinct from the cached
factory-state value (`0x206f4`, TLV `0x012c`) that both mats reported as
1, and from the SMP link bond in the upstream 6251 trace. Keep the three
separate. The diagnostic CLI never answers the challenge: it reports
`authentication-required` and stops.

## What the three read-only characteristics return

The shared layout has three readable characteristics in addition to
WPP and WPPS. The [two-mat comparison](11-bridge-research.md#macos-results-for-both-workflows)
recorded lengths, not the contents. Firmware analysis explains those
lengths without assuming the two account states determine every read.

### Bonding (06): a successful empty read

In `0x192a0` the registration for 06 uses a zeroed value pointer and
length. Unlike 07 and 08 it takes the static value path in `0x19098`.
The dynamic read dispatcher at `0x19784` compares only the 07 and 08
value handles. This explains why both successful reads had zero bytes.
This is not a Boolean value of zero. It does not say whether the OS has
a Bluetooth bond or the mat has an account. The reason for exposing the
empty attribute is not established by this registration alone.

### Semaphore (07): a one-byte signal

`0x19784` calls `0x19aa4` for 07. It supplies the address of a single
byte at `0x1fff0d72` and sets the read length to one. The following
operations reference the same byte:

| Application address | Observed operation |
| --- | --- |
| `0x197c4` → `0x19ab4` | The 07 cleanup path clears the value pointer, length and signal byte. |
| `0x19ac4` | Sets the byte to 1. Sends a one-byte notification if bit 0 of the subscription state is set. |
| `0x1c4d4` | Calls `0x19ac4` on a conditional path with the diagnostic `[BLE_WPPS] Close ok`. |
| `0x50c32` → `0x19b00` | Sets the byte to 1 without the notification logic. |

Treat this as a transient signal, not a persistent association flag.
The exact meaning of 0 and 1 to an app, and whether every read is
followed by cleanup, remain unknown. A read may therefore affect the
signal. The inspector reads it once without subscribing or polling.

### Service data (08): two identifier formats

`0x197aa` calls `0x19b78` to build the GATT response. The advertising
builder `0x19d64` calls the same function at `0x19d9c` and supplies the
short service UUID `0xfd77` separately. That UUID is **not** a prefix to
strip from the characteristic read. The first two bytes are fixed. The
remaining fields use the single-byte header from `0x19b40`: high nibble
is type, low nibble is length. This is not the WPP command TLV format.

| Offset | Meaning | 9-byte form | 11-byte form |
| --- | --- | --- | --- |
| 0–1 | Fixed prefix and model 63 | `10 3f` | `10 3f` |
| 2 | Type 1, one byte | `11` | `11` |
| 3 | Flags | `01` or `03` | `00` or `02` |
| 4 | Identifier field header | `34` (type 3, four bytes) | `26` (type 2, six bytes) |
| 5 onward | Identifier, omitted from diagnostics | Four-byte hash | Six-byte MAC address |

The firmware labels these branches `Advertise hash` and `Advertise mac`
(strings at `0x6d6c2` and `0x6d685`). The length difference is entirely
in the identifier: `2 + 2 + 1 + 4 = 9` versus `2 + 2 + 1 + 6 = 11`.
There is no extra two-byte field in the longer record.

- Bit 0 selects the hash form. The MAC form requires both `0xe4d4()`
  and the cached factory-state value from `0x206f4()` to be nonzero.
  The latter is checked through `0x535a4`; it is also serialized in
  the identity reply as TLV `0x012c` (`0x2d9b4`, `0x53ee0`). Either
  failed condition gives the hash form. The first predicate is not
  identified here. Do not equate the hash form with a bound account.
- Bit 1 is set when `0x15b6c()` returns 2, 3 or 10. Its product meaning
  is unresolved. It changes neither identifier type nor length.
- A's 9 bytes and B's 11 bytes match the two branches. The original
  reports cannot validate the headers, bit 1 or actual semaphore values.
  Inspect the structural fields only. Do not export the identifier or
  treat either form as authorization to configure a mat.

### Evidence and reproduction boundary

These are application virtual addresses with base `0x4000`, not offsets
into the four-section package. The application section SHA-256 is
`479714a1b190ec89948a9c05abccce99dee33daf38e6824731b25eb061c8608c`.
The saved REA/Ghidra 12.2 application export (analysis profile
`d72718b28edae5a15ebfde161a2ff48cfb4198e1b748f5f60915b873ad9a223c`)
contains the registration, signal setters and service-data builder.
A separate Capstone 5.0.9 Thumb/M-class decode checked the missing
read/cleanup routines (`0x19784`, `0x197c4`, `0x19ab4`), their branches
from `0x509ee` and `0x50a46`, and the factory-state serializer. The
registration literals at `0x19a94`, `0x19a8c` and `0x19a9c` resolve to
handle storage at `0x1fff58ca`, `0x1fff58d2` and `0x1fff58ce` for 06,
07 and 08 respectively. These are RAM addresses, not ATT handles.

The [upstream Sleep study](../../../withings-ble-protocol-study/docs/SLEEP.md)
sections 5.4 and 12 describe a live **6251** setup with cached handles.
They do not supply the 6201 characteristic values above. The SMP bonding
exchange in that trace is not the value of 06. Likewise the WPP TLV
`0x012c` and a persistent record with that number belong to different
namespaces. See sections 5.1 and 8 for the transport distinctions.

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

## Ending set-up

In the stock 6201 application, `SETUP_OK_EVT` takes the Bluetooth set-up state
machine through `0x1f7b8` into state 8 with a 60-second timer. The handler at
`0x1f856` handles Bluetooth disconnect, link down and set-up timeout. The
`0x0151` reboot handler at `0x2d584` acknowledges the command and queues
`REBOOT_EVT`; state 8 does not handle that event. A restart acknowledgment
therefore does not prove that the mat will close Bluetooth. The stock 6251
capture below ends instead with a host-requested disconnect after set-up
completion.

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
