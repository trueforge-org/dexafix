# Boot and firmware update

Application addresses use base `0x08008000`; bootloader addresses use
`0x08000000`.

## Bootloader

The 32,768-byte bootloader has reset `0x08000C34` and section version
`2` ([container](01-container.md)). Its strings show the following
mechanisms; the state machine itself was not traced instruction by
instruction:

- Boot selection: `BOOTHELLO`, `FIRST_BOOT`, `Rebooting to mode <%s>`,
  `WRONG BOOT MODE` and `Bootloader version : %d`.
- CRC/version gates: `[CRC] FWBLK%d CRC %s`, `CRC OK`, `CRC NOK`,
  `FWBLK%d: %s`, `Version mismatch (ext.table=%u, bin=%u)`, `Version
  OK`, `Flashing`, `INTERNAL FLASH WRITING error`, `INTERNAL FLASH
  COMPARING error`, `UPDATE BOOT CRC Failed` and `Fw not updated,
  reboot`.
- Staging and wireless/FUS: `Can't open ext. flash`, `FUS version
  %d.%d.%d`, `Wireless Firmware version %d.%d.%d`, `Wireless Firmware
  build %d` and `!!! INCOMPATIBLE FUS VERSION 0x%08x !!!`.

The `[BL]`, `[FW]` and `[WCO]` log prefixes are in this bootloader
section; the application does not contain those prefixes. Images are
staged in external flash and copied to internal flash after CRC checks
(strings only; no external flash dump was made).

## Application-side update

The cloud client receives an update offer in a session reply. The two
reply handlers at `0x08047A90` and `0x08047A68` are real Thumb
functions in the application but are not in Ghidra's function index:

- `0x08047A90` logs `[WS] FW update needed at <%s>` and stores the URL
  in the session object at `+0x204`.
- `0x08047A68` logs `[WS] FW checksum set to <%s>` and stores the
  SHA-1 text at `+0x208`.

In `FUN_08047568` (the block at `0x080476BA`), when `+0x204` is
non-null, the URL and checksum are passed to `FUN_08048048`, then freed
and the eight-byte slot is cleared. `FUN_08048048` requires the SHA-1
text to be exactly 40 characters (`0x28`), allocates 20 bytes and
hex-decodes it; it duplicates a non-empty URL. It performs no host
check.

## Download and verification

`FUN_0804801C` takes the stored URL and SHA-1 and calls `FUN_0802C79C`,
which parses the URL and sends a `HEAD %.*s?%.*s HTTP/1.1` request with
`Host`, `User-Agent: Mozilla/4.0` and `Content-Type: application/json;
charset=utf-8`. It then loops over the response using `FUN_0803943C`/
`FUN_08039520` and `FUN_0802C67C`. `FUN_080480BC` calls `FUN_0804801C`,
retries once on failure and clears state bits if it still fails.

Strings in this path include `[CHUNKED_UPDATE]` (`wrong feed`, `init
failed`, `chksum ok`, `chksum error`, `not aligned`, `sha ctx malloc
error when verifying`), `FirmwareUpdateChunked retry`, `[WPP] Chunked
update different sha1 than installed, restart` / `...than current,
reinit`, `Firmware downloaded`, `[CFS][WARN] Post update erase needed`
and `Post Update`. These establish chunked download and digest
checking; they do not establish a firmware signature policy.

## URL scheme and transport

`FUN_0802C338` parses the offered URL. It accepts only the lowercase
scheme strings `http` and `https`:

- `http` sets the scheme flag to 0 and defaults the port to `0x50` (80).
- `https` sets it to 1 and defaults the port to `0x1BB` (443).
- A parse failure returns `-16` (`0xFFFFFFF0`); a missing scheme returns
  `-17` (`0xFFFFFFEF`, logged as `Schema not found`); another scheme
  returns `-18` (`0xFFFFFFEE`, logged as `Bad protocol`). The parser
  records pointers to the host, path and query and the chosen port.

`FUN_0805EC50` parses the URL, reuses an existing socket when scheme,
host and port match, and otherwise calls `FUN_0805E670` with the scheme
flag (`0` for plain HTTP, nonzero for TLS) and connects. There is no
forced HTTPS and no fallback from HTTPS to HTTP. For HTTPS,
`FUN_0805E670` installs the stock verifier and client identity
described in [TLS](09-tls.md); a server certificate that fails the
embedded CA check stops the handshake before the HTTP request.

The HTTP/TLS split is a code fact. What scheme Withings issues in a
current offer, and whether a given scale is offered an update, remain
server-side observations. See
[capturing a WBS13 firmware URL](../../../../developer/36-capturing-wbs13-firmware-url.md).

## Application banks and update state

Application strings show two banks with validity/dirty flags and
recovery markers:

- `[INITDBLIB] default bank valid/invalid`, `bank1 valid/dirty/invalid`,
  `bank2 valid/dirty/invalid`.
- `fw_1_corrupted=%d, fw_info_1.is_gold=%d, fw_info_1.fw_version=%d`
  and the `fw_2_...` equivalent; separate `is_gold=%d` strings for
  `fw_info_1` and `fw_info_2`.

`is_gold` names a golden/recovery bank by inference from the name.
`New bootloader version = %d` is an application string; `FUN_080166A0`
reads DBLIB item `0x58` (two bytes) and logs it when its low byte
differs from `FUN_08016598()`, writing the new byte back. The exact
bootloader-update flow was not traced.

The `device_setup btconnect <reason>` help text lists
`firmware_update=0x03`; the console help also lists
`session [fwupdate=0]`. These are documented command strings, not an
observed update session.

## Relevance to DexaFix

A DexaFix/YOW server that leaves `syp.blc`/`syp.sha1` empty offers no
update, so this path stays dormant there. Offline patching in DexaFix
must recompute the section and header CRCs and keep the triple-stored
application version equal ([container](01-container.md)).
