# CPU, memory map and boot

## Vector tables

Both the bootloader and the application start with words consistent
with little-endian Cortex-M vector tables. The initial stack and reset
words are at section offsets `0x0` and `0x4`, respectively. Both reset
words have the Thumb bit set.

| Section | Initial stack word | Reset word | Candidate reset code (section offset) |
| --- | --- | --- | --- |
| Bootloader | `0x20030000` | `0x00000A49` | `0xA48` if linked at zero |
| Application | `0x20030000` | `0x00015C99` | `0x11C98` if linked at `0x4000` |

The stack word does not establish SRAM size. The bootloader link base
was assumed, not independently verified. The `armv7e-m` profile selected
for the earlier analysis does not identify the MCU.

## Application section and link-base evidence

The first REA application pass used a zero base; that mapping is kept
locally as superseded. A comparison of aligned pointer values resolving
to printable strings found 1,174 with a candidate base of `0x4000`,
versus 39 at zero. A full re-decompilation at `0x4000` then decoded the
reset word to Thumb code at offset `0x11C98` and produced 3,319 written
functions with no decompiler failures, against 2,328 with two failures
at zero. This strongly favors `0x4000` as the application link base, but
the live memory map is not independently verified.

Use section-relative offsets for byte and string locations; the
application REA pass at `0x4000` uses addresses equal to `0x4000` plus
the section offset. The application section covers `[0x0, 0xC92F4)` in
section offsets; it does not describe SRAM, peripherals or the full
flash layout.

## MCU clues

The application help string `go in VLLS standby mode` (section offset
`0xB3502`) uses terminology associated with NXP Kinetis. It does not
identify the MCU or its exact part number. Both decompilations also
report an external function target outside the mapped section:
`0x1fff0e08` in the application and `0x1fff0810` in the bootloader.
Their destination is not established: the range can be SRAM on some
Cortex-M parts and is not evidence of boot ROM.

## Boot path

The bootloader strings include `BOOTHELLO` at offset `0x2FBE`,
`UPDATE BOOT 1` and `UPDATE BOOT 2` at `0x3069` and `0x308A`, and
`GOLD BOOT` at `0x313C`. `NORMAL_BOOT` and `DEFAULT_BOOT` occur at
`0x31EB` and `0x31F8`. `UPDATE BOOT - CRC failed` at `0x30AB` and
`GOLD BOOT - Flashing firmware` at `0x317D` point to image checks and
rewrites. The state names and the application's `BANK_1` / `BANK_2`
logs are consistent with A/B firmware banks and a recovery path. Those
strings do not establish the physical placement of the banks; see
[boot and update](04-boot-and-firmware-update.md).
