# Boot and firmware update

Offsets are relative to the named section unless noted otherwise.
The link-base assumptions are discussed in [CPU and boot](02-memory-and-boot.md).

## Bootloader

The 16,384-byte bootloader has section version `12` (container record at
`0x44`; see [container](01-container.md)). Its reset word points to a
candidate Thumb entry at bootloader offset `0xA48` if linked at zero.
The build banner at bootloader offset `0x300A` reads
`2023-06-05 13:20:05+02:00 on bbrac-Precision-M4600`.

The observed mode names and diagnostics are:

| Mode | Name offset | Observed diagnostics |
| --- | --- | --- |
| `NORMAL_BOOT` | `0x31eb` | Named boot mode. |
| `DEFAULT_BOOT` | `0x31f8` | Named boot mode. |
| `UPDATE_BOOT_1` | `0x31c2` | `UPDATE BOOT 1` banner at `0x3069`. |
| `UPDATE_BOOT_2` | `0x31d1` | `UPDATE BOOT 2` banner at `0x308a`. |
| `GOLD_BOOT` | `0x31e0` | `GOLD BOOT` banner at `0x313c`. |

The update diagnostics include `UPDATE BOOT - CRC failed` (`0x30ab`),
`UPDATE BOOT - Erasing internal flash` (`0x30c5`), `UPDATE BOOT - Flashing
firmware` (`0x30eb`) and `UPDATE BOOT - Ready to boot` (`0x311f`). These
establish a CRC check and an internal-flash write path, not which CRC
fields each stage checks or the order of every transition.

## Application banks and factory recovery

The application logs `current_fw = BANK_1` and `current_fw = BANK_2`
(application `0xa9e62` and `0xa9e7d`; see
[storage and flash](05-storage-and-flash.md)). Together with the two
update modes, these support an A/B firmware-bank interpretation. The
mode names alone do not show whether an update visits both modes in a
fixed sequence or selects one based on the bank.

The bootloader logs `[GET GOLD] Getting firmwares info` (`0x2ee3`),
`[GET GOLD] Can't open ext. flash` (`0x2f06`) and `[GET GOLD] Choosing
firmware` (`0x2f28`). It has separate `No gold Update boot 2` and
`No gold Update boot 1` messages (`0x2f7a` and `0x2f9c`). `GOLD BOOT`
has its own erase, flash and ready messages (`0x3159`, `0x317d` and
`0x319c`). The evidence supports a factory-recovery image selected from
external flash and written to internal flash. The selection rule,
physical bank layout and exact transitions into `GOLD_BOOT` were not
traced. Nothing here establishes a separate third physical bank.

## Application-side update

The Connection Manager (CM) reports `[CM] Do update` (`0xabf2b`) and
`[CM] Reboot needed for update, reset now!` (`0xabead`). The application
names `WIFI update` (`0xa94ac`) and `Bluetooth update` (`0xa94dc`);
`[BT_UP] Update started` (`0xaa498`) is a separate Bluetooth diagnostic.
`[CM] Battery too low for update!` (`0xab714`) shows a battery gate. Its
threshold was not determined.

The session login templates send `currentfw` (`0xba039`, `0xba0b9`);
the latter also sends `httpslink=2`. These are request fields. The
application has separate offer diagnostics `[WS] FW update needed at
<%s>` (`0xb9f41`) and `[WS] FW checksum set to <%s>` (`0xb9f23`). The
request and reply strings do not establish which URL scheme a server
will offer or which scheme the downloader requires.

## Download and post-update state

`[CHUNKED_UPDATE] Start` (`0xb4c82`), `chksum ok` (`0xb4d00`) and
`chksum error` (`0xb4d1b`) show chunked transfer and digest checking.
The WPP diagnostics mention a different `sha1` than the installed or
current image (`0xb4e1d`, `0xb4e5a`). These strings do not establish the
full download-to-boot handoff or a firmware signature policy.

`[FLASH CACHE] Post Update` (`0xadf7e`) and `[CFS][WARN] Post update
erase needed` (`0xab693`) show post-update flash maintenance.
`[SCALE] Flash cache erased, invalidate last update ts` (`0xa3213`)
identifies the state invalidated when the cache is erased. None of
these paths was exercised on hardware for this write-up.
