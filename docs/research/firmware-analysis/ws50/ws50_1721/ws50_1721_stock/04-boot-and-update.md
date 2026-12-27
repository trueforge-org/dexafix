# Boot and firmware update — `ws50_1721_stock`

Subsystem: `bootloader` section (16,384 bytes, base `0x0`, 88 functions
decompiled, 0 failures). Byte-identical to `ws50_1701_stock/bootloader`
(`evidence/bootloader/copied-from.txt`). All findings **observed** from its
59 strings and reset vector unless marked otherwise.

## Identity

- `"[Withings] Bootloader version "` + a version print, and `"[Withings]
  Compile date : Wed Aug 13 18:09:21 CEST 2014 on bbrac-Precision-M4600\n"` —
  a Withings-internal build, compiled 2014-08-13, on a named internal build
  host (`bbrac-Precision-M4600`). Bootloader version word (from the
  container record and from the bootloader's own trailer word) is `12`.
- Reset vector `0xfc4`, initial SP `0x20010000` (see `02-memory-and-boot.md`).
- `"BOOTHELLO"` and `"******** FIRST BOOT ********\n"` suggest a
  first-boot/provisioning marker distinct from a normal reboot.

## Boot-mode state machine

The bootloader prints one of several named modes, strongly suggesting a
mode selector read from some persisted state (e.g. a flag in flash/EEPROM;
not identified by address here):

- `"******** UPDATE BOOT 1 ********\n"` / `"******** UPDATE BOOT 2 ********\n"`
  — two alternating "staged update" slots (`UPDATE_BOOT_1`, `UPDATE_BOOT_2`
  are also printed as the mode name, `"Reboot to "` + mode).
- `"******** GOLD BOOT ********\n"` (mode name `GOLD_BOOT`) — a recovery/
  factory-image boot path.
- `NORMAL_BOOT`, `DEFAULT_BOOT`, and a fallback `"Unknown mode\n"`.

### Update path (`UPDATE BOOT 1`/`2`)

```
UPDATE BOOT - CRC failed              (validation of the staged image)
UPDATE BOOT - Erasing internal flash
UPDATE BOOT - Flashing firmware
UPDATE BOOT - Ready to boot
```

i.e.: validate the staged image's CRC first, and only on success erase the
internal (application) flash region and write the new image, then boot it.
**inferred** ordering, from the strings' apparent sequence; not independently
confirmed by tracing the bootloader's control flow function-by-function in
this pass.

### Recovery path (`GOLD BOOT`)

```
GOLD BOOT - Erasing internal flash
GOLD BOOT - Flashing firmware
GOLD BOOT - Ready to boot
```

Same shape as the update path but reads its source from a "gold"
(factory-recovery) image rather than a staged update. The `"[GET GOLD]
Getting firmwares info\n"` / `"[GET GOLD] Choosing firmware\n"` strings,
together with `"[GET GOLD] Update boot 2\n"`, `"...Update boot 1\n"`,
`"No gold Update boot 2\n"`, `"No gold Update boot 1\n"`, show the bootloader
distinguishing which of the two update slots (if either) holds a valid gold
image before choosing one. **observed** strings; **inferred** logic shape.

### External-flash CRC checking

A distinct CRC-check phase against **external** flash (as opposed to the
internal MCU flash the application runs from) is also printed:

```
@[CRC INTERNAL FW CHECKING]
CRC not calculated, no external CRC !
CRC 1 Ok (smallest fw) / CRC 1 mismatch (smallest fw) / skip CRC 1 (smallest fw), invalid size
CRC 2 OK (biggest firmware) / CRC 2 mismatch (biggset fw) [sic] / skip CRC 1 (biggest fw), invalid size) [sic]
CRC Mismatch !
[CRC EXTERNAL FW1 CHECKING]  / [CRC EXTERNAL FW2 CHECKING]  / [CRC EXTERNAL FW CHECKING] unsupported
Blank/corrupted area
CRC Ok
```

This names two candidate firmware images on external flash by size class
("smallest"/"biggest"), checked independently, with the ability to skip a
check when the image size looks invalid, and a terminal "blank/corrupted
area" detection distinct from an outright CRC mismatch (i.e. the bootloader
tells apart "nothing written here" from "written but wrong"). **observed**
strings only; which of `UPDATE_BOOT_1`/`UPDATE_BOOT_2`/`GOLD_BOOT` this CRC
phase belongs to, and the exact relationship between "external flash" here
and the `application`/`wifi`/`bluetooth` sections of this same container,
was **not** traced function-by-function — **open question**.

### Flash I/O error strings

`"Cannot open flash\n"`, `"[FLASH FIRMWARE]\n"`, `"[FLASH FIRMWARE] Can't
open ext. flash\n"`, `"FIRMWARE ISSUE\n"`, `"INVALID FW SIZE\n"`, `"INTERNAL
FLASH WRITING error\n"`, `"INTERNAL FLASH COMPARING error\n"` — the write
path reads back and compares what it wrote (a verify-after-write step),
rather than trusting the write to succeed silently. **observed**.

## Relationship to this container's `application` section

The bootloader's job, by this evidence, is to choose a boot mode, validate a
candidate image's CRC (internal or external, staged or gold), erase and
reprogram internal flash, and then jump into it — which is exactly the
`application` section's role in this same container (reset vector `0x1461c`,
confirmed in `01-container.md`/`02-memory-and-boot.md`). **inferred**: the
"internal flash" the bootloader programs and later boots is the same flash
region the `application` section occupies once this image has been written
to the scale (base `0x4000`); the container's three non-bootloader sections
(`application`, `wifi`, `bluetooth`) are everything that one combined
firmware update replaces at once, with the bootloader itself updated
separately (it is not one of the four sections' *content* that changes
version here — record 3 **is** the bootloader itself, carried in the same
container for delivery, but this image's own bootloader is identical to the
1701 image's, i.e. this particular update did not change the bootloader).

## Console-triggered update (from `application`)

The `application` section's UART console (`07-uart-console.md`) exposes a
`session` command whose help text is `"session [fwupdate=0]\n"`, alongside
`assoc_v2 <token>` and `send_raw_data` — i.e. a firmware update can be
requested as part of the same cloud "session" exchange that normally
fetches forecast/weather data, gated by a `fwupdate` flag. The application
also prints `"FW UPDATE URL INVALID"` and `"FW UPDATE URL %s\n"`, meaning the
cloud session response can carry a URL the application downloads a new
firmware image from over HTTP(S) before handing off to the bootloader's
update path. **observed** strings; the exact trigger mechanism from
"session reply contains fwupdate URL" through "bootloader enters `UPDATE
BOOT`" was not traced through decompiled code in this pass — **open
question**.
