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

The earlier REA application analysis used a zero base. That mapping is
unreliable: the recorded comparison found 1,174 aligned pointer values
resolving to printable strings with a candidate base of `0x4000`, versus
39 at zero. This favors `0x4000` as the application link base but does
not independently verify the live memory map. The candidate reset
offset above is calculated from the vector word, not a result of a
corrected decompilation.

Use section-relative offsets for byte and string locations. Do not rely
on function boundaries, cross-references or call targets derived from
the zero-base application analysis. The application section covers
`[0x0, 0xC92F4)` in section offsets; it does not describe SRAM,
peripherals or the full flash layout.

## MCU clues

The application help string `go in VLLS standby mode` (section offset
`0xB3502`) uses terminology associated with NXP Kinetis. It does not
identify the MCU or its exact part number. The earlier analysis also
reported references outside the mapped sections. Their destination is
not established: the reported range can be SRAM on some Cortex-M parts
and is not evidence of boot ROM.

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
