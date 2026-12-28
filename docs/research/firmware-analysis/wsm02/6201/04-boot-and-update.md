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
