# BLE setup and WPP

The application contains **two possible GATT layouts**. In the layout
that includes WPPS, ordinary WPP and secure WPP have separate
characteristics. This is a property of the registration code, not a
claim that every mat advertises both or accepts simultaneous sessions.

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
