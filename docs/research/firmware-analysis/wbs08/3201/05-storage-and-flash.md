# Storage, DBLIB and credentials

Offsets are relative to the application section unless noted otherwise.

## DBLIB item store

The firmware contains diagnostics naming DBLIB (`DbLib_init already done`,
`0xAC86F`). Its duplicate-id and size-mismatch messages at `0xAC7BE`
and `0xAC7E1` refer to item identifiers and sizes, but do not establish
the item-record format or storage semantics. The application names
these item tags:

| Item or data | Observed diagnostic use |
| --- | --- |
| `DBLIB_IE_FACTORY_MODE` | The GUI logs that the item was deleted (`0xA2872`). |
| `DBLIB_IE_USERS` | The cloud client reports changes and additions (`0xB9E3E`, `0xB9E98`); the application also logs `No users in dblib.` (`0xA2CAC`). |
| `DBLIB_IE_TLS_CLIENT_KEYS` | Named at `0xB3362`; see [client identity](12-client-identity-extraction.md). Its stored contents are not part of the public image. |

`[INITDBLIB]` distinguishes default-bank validity (`0xAC887`,
`0xAC8A6`) and bank 1 or bank 2 states (`0xAC8C7`–`0xAC941`). It also
has copy diagnostics (`0xAC995`, `0xACA5D`). `[DBLIB_PORT] Can't open
External Flash` (`0xACBBD`) names an external-flash path. These strings
do not establish physical layout, exact item lengths or record encoding.

The Stock image does not name item ids `0x1f0` or `0x1f1`. DexaFix's
`df2` owner-host extension stores its owner host record in item `0x1f0`
and its staged-write record in `0x1f1`; the ids are assumed free, not
confirmed on a device ([stock TLS verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

## Flash cache and CFS

The CFS diagnostics are consistent with a Coffee-style flash filesystem.
They report a corrupt element by block and offset and distinguish
post-update erasure from a forced erase during initialization:

- `0xab6df`: `[CFS][WARN] Corrupted el blk=%lu off=%lu (skipping)`.
- `0xab693`: `[CFS][WARN] Post update erase needed`.
- `0xab6b8`: `[CFS][WARN] Init force erase type=%hu`.

The flash cache logs `Post Update` (`0xadf7e`). The scale reports that
cache erasure invalidates the last-update timestamp (`0xa3213`). These
are observed diagnostics; the cache record format and how it relates to
individual CFS elements were not traced.

## Internal flash and firmware banks

The IFLASH writer distinguishes a firmware-section erase from a
forbidden bootloader erase and from a request outside the MCU flash
range:

- `0xa8fb9`: `[IFLASH] Erase firmware section`.
- `0xa8f9d`: `[IFLASH] BL erase forbidden`.
- `0xa8f75`: `[IFLASH] Offset + size > MCU_FLASH_SIZE`.

The application emits `[LWBT] current_fw = BANK_1` and `BANK_2`
(`0xa9e62`, `0xa9e7d`). The Wi-Fi firmware code has matching
`[WIFIMFW]` messages (`0xb7b1d`, `0xb7b3b`). These are evidence for A/B
firmware banks, distinct from the DBLIB validity diagnostics above.
The physical placement of the banks and the exact MCU flash size were
not determined; see [boot and update](04-boot-and-firmware-update.md).

## Credentials in the image

The only certificate identified in the public image is the public
model CA. Diagnostics name a DBLIB item for client keys, but the stock
image does not supply a per-device client certificate or private key.

| Kind | Application section offset | Size | SHA-256 |
| --- | --- | ---: | --- |
| Self-signed Ed25519 model CA (`CN=WBS08`, `CA:TRUE`), DER | `0xC84BA` | 230 B | `03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6` |

The model CA verifies the server, not the scale. See [TLS](09-tls.md)
and [client identity](12-client-identity-extraction.md) for the roles
of the trust anchor and the per-device pair.
