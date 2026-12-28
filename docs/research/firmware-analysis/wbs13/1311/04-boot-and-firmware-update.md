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

### Offer storage and download transport (stock 1311)

These points were traced through the application code as well as its strings.

- **The session stores the offer verbatim.** The handlers at `0x08047a90` and
  `0x08047a68` log `FW update needed at <%s>` and `FW checksum set to <%s>` and
  duplicate the reply's URL and SHA-1 into the session object at offsets
  `+0x204` and `+0x208`. After the session ends, `0x080476ba` takes those two
  values and passes them to the update setup (`0x08048048`); no host in the URL
  is checked there. The SHA-1 text must be 40 characters.
- **The scheme in the URL selects the transport.** The URL parser at
  `0x0802c338` accepts the lowercase schemes `http` and `https` only. It rejects
  any other with `Bad protocol` (`-17`), sets the default port to 80 or 443 when
  none is given, and records which scheme was used. Connection setup at
  `0x0805ec50` calls `0x0805e670` with that choice: zero leaves a plain HTTP
  connection, non-zero installs the TLS callbacks. There is no forced HTTPS and
  no fallback from an HTTPS URL to HTTP.
- **HTTPS uses the stock verifier and client identity.** In the non-zero branch,
  `0x0805e670` installs the WBS13 model-CA verifier and the factory client
  certificate described in [09](09-tls.md). A certificate that does not satisfy
  that CA fails the handshake before the HTTP request is sent.
- **The request carries the parsed URL.** The chunked-update client
  (`0x0802c79c`, entered through `0x08039760`) passes the URL to
  `0x0805ec50`, then builds a `HEAD %.*s?%.*s HTTP/1.1` request with its path and
  query and a `Host` header. The same code is reached from the update starter
  (`0x0804801c`) after `0x080476ba` has moved the stored URL and SHA-1 there.

The HTTP/TLS split is a code fact. What scheme Withings currently puts in an
offer, and whether a given scale is offered an update at all, are server-side
behaviour and remain to be observed.

## Relevance to DexaFix

The DexaFix / YOW server **never offers an update** (`syp.blc`/`syp.sha1` left
empty), so this path stays dormant when a scale talks to a self-hosted server;
the firmware-image parsing and patching DexaFix does is entirely offline
(`pkg/yow/patch`). The bootloader's CRC/version gates and the triple-stored
application version word are exactly what a patcher must recompute
(`01-container.md`).
