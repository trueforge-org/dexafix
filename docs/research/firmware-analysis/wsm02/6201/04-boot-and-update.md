# Boot and firmware update

16,384-byte bootloader section, 110/111 functions decompiled (one RAM target, see
`functions.md`). SHA-256 `c67c877d4c2fbc3bd7538237bbc381fc47f8f5e8d223b8d0d85e841f0d028cfa`;
declared version `6` (at the container record's `detail` field and independently at the section's
own last 4 bytes, both confirmed in `01-container.md`).

Compared with WBS04 2231, 11,605 of the 16,384 bootloader bytes differ
despite both reporting version 6. The version is not a content identifier.

## Boot states, from console/debug strings (`evidence/bootloader/bundle.json`)

| State string | Evidence | Role (inferred from the string and the surrounding `[GET GOLD]`/flash-erase/CRC strings) |
| --- | --- | --- |
| `FIRST_BOOT` | `"******** FIRST BOOT ********"` | First boot after a blank/erased application slot |
| `GOLD_BOOT` | `"******** GOLD BOOT ********"`, `"GOLD BOOT - Erasing internal flash"`, `"GOLD BOOT - Flashing firmware"`, `"GOLD BOOT - Ready to boot"` | Factory-recovery path: restore a known-good ("gold") firmware image from external flash when the normal application is missing/corrupt |
| `UPDATE_BOOT_1` | `"******** UPDATE BOOT 1 ********"`, `"[GET GOLD] Update boot 1"` / `"[GET GOLD] No gold Update boot 1"` | First of two update-staging steps |
| `UPDATE_BOOT_2` | `"******** UPDATE BOOT 2 ********"`, `"[GET GOLD] Update boot 2"` / `"[GET GOLD] No gold Update boot 2"`, `"UPDATE BOOT - CRC failed"`, `"UPDATE BOOT - Erasing internal flash"`, `"UPDATE BOOT - Flashing firmware"`, `"UPDATE BOOT - Ready to boot"` | Second update-staging step: CRC-check the staged image, then erase and flash internal flash from it |
| (implicit) normal boot | Not named by a banner string in what this pass searched; the default path when none of the above triggers | Use the vector table at `0x4000`; reset code begins at `0xde9c` |

This is the same shape as `WBS04`'s bootloader state machine (`04-boot-and-update.md` there): a
small set of named states driven by flags checked at boot, reading a staged update image from
**external flash** (`"[FLASH FIRMWARE] Can't open ext. flash"`, `"[GET GOLD] Can't open ext.
flash"` — the same external SPI flash chip named in `02-memory-and-boot.md`'s console strings),
verifying it with a CRC check (`"UPDATE BOOT - CRC failed"`), then erasing and reprogramming
internal flash (`"INTERNAL FLASH COMPARING error"`, `"INTERNAL FLASH WRITING error"`).

## What the application checks before reboot

The chunked update handler at `0x29380` calls `0x2916c`. The latter
accumulates a 256-byte block and feeds it and subsequent reads of up to
256 bytes into a digest calculation. It finalizes the digest and compares
20 bytes. The two diagnostics at `0x71e37` and `0x71e52` distinguish a
matching checksum from an error. On a match the handler records a boot
mode. This check is separate from the bootloader CRC diagnostics above
and the [container CRCs](01-container.md).

`WSLIB_SIGNATURE_ERROR` at `0x7518f` is a label in the general WsLib
status formatter (`0x31578`, bit 4), which has several callers. The
formatter prints a status; it does not verify firmware. The earlier
attribution of that label to update authentication was not justified.
These observations establish a digest comparison, not whether the complete
update chain also authenticates a digital signature.

## Native service update path

The application's WsLib session reply can carry two update fields:
`syp.blc` (the download URL) and `syp.sha1` (a 40-character hexadecimal
digest). The JSON handlers store them at response offsets `0xb8` and
`0xbc`; `0x31e64` passes the pair to `0x32584` after a successful session
reply.

- `0x32584` allocates a 20-byte digest and decodes the 40 hex characters
  with `0x4dc06`. If the string is not exactly `0x28` characters, it
  leaves the previous value alone. It also duplicates the URL string.
- `0x325ec` calls the download routine at `0x32558`; on failure it calls
  it once more before taking the failure path. The diagnostics are
  `"Dl OK, use the new fw"`, `"WsLib_FirmwareUpdateChunked retry"` and
  `"Dl failed, reboot to FIRST BOOT"`.
- The HTTP client uses `HEAD` and `GET` with `Range: bytes=%d-%d` or
  `Range: bytes=%d-` request headers. The update state machine at
  `0x29380` processes chunks of `0x100` bytes and stages up to `0xfa000`
  bytes (1,024,000) of candidate image data.
- The digest fed to `0x2916c` is identified as SHA-1 by the public
  SLEEP.md analysis of the same 6201 image; the application compares
  the resulting 20 bytes. The container CRC-32s and this digest are
  separate checks.

The `CHKD` magic (`0x43484b44`, stored little-endian as `44 4b 48 43`)
appears at `0x28fd8` and `0x294e8` in the chunked-update code. The public
SLEEP.md analysis sees `CHKD` as the marker of a chunked-update stream
framing distinct from the flat on-disk image, but the complete wire
envelope between the HTTP response and the `0x29380` parser has not been
reconstructed from the image. A server offering an update must therefore
be tested against a captured or live download; serving the flat `.bin`
from a range-capable route is not yet proven sufficient.

The application also has explicit paths for no offered URL (`NO FW
UPDATE URL`), retaining the current image, and for a successful or failed
download. The bootloader states and its external-flash CRC/install path
are described above. The application's SHA-1/CRC checks do not establish
a firmware signature; the Ed25519 symbols in 6201 are for picotls TLS
client-certificate support, as noted in [TLS](06-tls.md).
