# Subsystem: boot & firmware update

See `02-memory-and-boot.md` for the base/entry confirmation; this page collects the
update-specific evidence.

## Bootloader (observed, from `sections/bootloader.bin` strings)

States named directly in the image: `DEFAULT_BOOT`, `NORMAL_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`,
`UPDATE_BOOT_2`, plus a `"******** FIRST BOOT ********"` path. Each prints a banner
(`"******** GOLD BOOT ********"` etc.) and the general version banner
`"[Withings] Bootloader version : %d"` (= 12, matches `sections.json`'s `version` for this
record and the recipe's pinned `bootloader: 12`).

Update flow (**observed** strings, control flow between them not traced instruction-by-instruction
in this pass):

1. `UPDATE_BOOT_1`/`UPDATE_BOOT_2` — two-phase update: erase internal flash
   (`"UPDATE BOOT - Erasing internal flash"`), write the new application
   (`"UPDATE BOOT - Flashing firmware"`), verify (`"UPDATE BOOT - CRC failed"` on failure), then
   mark ready (`"UPDATE BOOT - Ready to boot"`).
2. On failure, `GOLD_BOOT` restores a factory/recovery image, itself read from **external**
   flash (`"[GET GOLD] Can't open ext. flash"`, `"[GET GOLD] No gold Update boot 1"`,
   `"[GET GOLD] No gold Update boot 2"`) — i.e. the golden image is not baked into the bootloader
   section itself but lives in a separate (external SPI?) flash part.
3. `FLASH FIRMWARE` / `"Add to ROM bank error %d"` strings in the application section
   (`"[FLASH FIRMWARE]"`, `"[FLASH FIRMWARE] Can't open ext. flash"`) show the **application**
   also participates in staging an update into external flash before handing off to the
   bootloader — i.e. the application receives/writes the new image (likely over Wi-Fi from the
   cloud, see `05-network-protocol.md`'s `"[WS] Dl failed, reboot to FIRST BOOT"` /
   `"[WS] Dl OK, use the new fw"`), and the bootloader performs the actual internal-flash
   replace+verify.
4. Shell commands `update bootloader_from_external` (*"update internal bootloader with the one in
   external flash"*) and `update state` (*"check external flash firmware block status"*) exist in
   the application for manual/debug control of this same path (**observed**, shell help strings).
5. `CHUNKED_UPDATE` (`"[CHUNKED_UPDATE] malloc error when verifying"`) names the transfer
   mechanism for receiving the new container over the network in pieces.

## Container validity at update time

The container format in `01-container.md` is exactly what `pkg/yow/patch/legacy.go` parses for
*any* WBS04 image, stock or patched; nothing in the static evidence here contradicts that the
scale checks the same header/record CRCs and the whole-file trailer CRC before accepting an
update (the trailer CRC existing at all strongly implies an end-to-end integrity check before the
bootloader trusts a staged image — consistent with `"UPDATE BOOT - CRC failed"`). This is
**inferred** from the container's own self-describing checks, not from a decompiled comparison
instruction at a specific address in this pass.

## Open questions

- Which component (application vs. bootloader) actually walks the CRC fields during an update,
  and at which address, was not pinned down function-by-function.
- Location/format of the external-flash "gold" image and the firmware-block status structures.
