# 04 — Boot and firmware update (WBS13 stock 1311)

Sources: the `bootloader` section (reset `0x08000C34`, base `0x08000000`), its
strings, and the application's `[FW]`/`[WCO]`/`[CHUNKED_UPDATE]`/`[CFS]` paths.
Addresses in the application are base `0x08008000`.

## Bootloader (section 2, 32 KiB, version 2)

The bootloader is a small CRC-verifying multi-image flasher. Observed strings
and inferred behaviour:

- **Boot mode dispatch.** `Rebooting to mode <%s>`, `[BL]/[FW]/[WCO] WRONG BOOT
  MODE`, `BOOTHELLO`, `FIRST_BOOT`. The bootloader is told (by a persisted flag)
  which job to do on this boot: run the app, flash the app (`[FW]`), or flash
  the wireless coprocessor (`[WCO]`).
- **Integrity before jump.** `[BL] Version mismatch (ext.table=%u, bin=%u)`,
  `[BL] Version OK`, `[CRC] FWBLK%d CRC %s`, `[CRC] Internal vs FWBLK%d`, `[CRC]
  Match FWBLK%d: %s`, `[BL] CRC OK` / `[BL] CRC NOK`. Firmware is handled in
  numbered blocks (`FWBLK%d`); the bootloader compares the internal flash
  against staged blocks by CRC before committing.
- **External flash staging.** `[BL]/[FW]/[WCO] Can't open ext. flash` — new
  images are staged in an **external (SPI) flash** and copied into internal
  flash: `[FW] Erasing internal flash: %08x/%08x`, `[FW] Flashing`, `[FW]
  INTERNAL FLASH WRITING error`, `[FW] INTERNAL FLASH COMPARING error`;
  equivalent `[WCO]` lines for the wireless coprocessor.
- **Wireless coprocessor + FUS.** `[WCO] Wireless fw version match FWBLK%d`,
  `[WCO] Fw not updated, reboot`, `!!! INCOMPATIBLE FUS VERSION 0x%08x !!!`. The
  STM32 radio stack (the `wireless` section) is updated through ST's Firmware
  Upgrade Services (FUS); the bootloader guards against an incompatible FUS.
- **Self-update.** `[BL] Flashing`, `[FW] UPDATE BOOT CRC Failed`, `New
  bootloader version = %d` (app-side string) — the bootloader can be reflashed
  too.

This is the dual-bank, CRC-gated scheme the other models share
(`docs/developer/23-yow-firmware-discovery.md` §2–3). The application tracks
two banks (`[INITDBLIB] bank1 valid` / `bank1 invalid` / `bank2 valid` /
`bank2 invalid`, `default bank valid/invalid`), and keeps per-bank update stats
(`fw_1_corrupted=%d, fw_info_1.is_gold=%d, fw_info_1.fw_version=%d` and the
`fw_2_*` twin). `is_gold` marks a golden/recovery image.

## Application-side update (how a new image arrives)

Stock firmware updates come from the **Withings cloud over the owner protocol**,
not over Bluetooth-only in normal use:

- **Chunked HTTP download + verify.** `[CHUNKED_UPDATE] …` (`init failed`,
  `%d / %d`, `chksum ok`, `chksum error`, `not aligned`, `sha ctx malloc error
  when verifying`). The update is streamed in chunks and its hash verified
  before install. `WsLib_FirmwareUpdateChunked retry`, `[WPP] Chunked update
  different sha1 than installed, restart` / `…than current, reinit` tie the
  download to a **SHA-1** image identity carried in the session (`syp.sha1`,
  the field YOW's server leaves empty so no update is ever offered — see
  `08-cloud-protocol.md`).
- **Gatekeeping.** `[CM] Battery too low for update!` / `CM_ERROR_BATTERY`,
  `Firmware downloaded`, `[CFS][WARN] Post update erase needed`, `[FLASH CACHE]
  Post Update`. After download the scale reboots into the bootloader's `[FW]`
  mode to flash.
- **Update-trigger flags** reach the firmware via the Bluetooth setup helper
  too (`device_setup btconnect <reason>` with `firmware_update=0x03`), and the
  console `session [fwupdate=0]` command can suppress it.

## Relevance to DexaFix

The DexaFix / YOW server **never offers an update** (`syp.blc`/`syp.sha1` left
empty), so this path stays dormant when a scale talks to a self-hosted server;
the firmware-image parsing and patching DexaFix does is entirely offline
(`pkg/yow/patch`). The bootloader's CRC/version gates and the triple-stored
application version word are exactly what a patcher must recompute
(`01-container.md`).
