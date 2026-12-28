# Memory map and reset

Both sections start with little-endian Cortex-M vector tables. REA used
ARMv7-M Thumb for disassembly. That setting is not a chip identification.

| Image | Linked range (end excluded) | Initial stack | Reset word | Thumb entry |
| --- | --- | --- | --- | --- |
| Bootloader | `[0, 0x4000)` | `0x20010000` | `0x9d9` | `0x9d8` |
| Application | `[0x4000, 0x7da54)` | `0x20010000` | `0xde9d` | `0xde9c` |

## Why these bases fit

The bootloader uses absolute pointers. At offsets `0x94c`, `0x960` and
`0x964` the words `0x2ce4`, `0x2d83` and `0x2da4` point directly to the
first-boot and two update banners at those offsets in the bootloader.
This supports a zero **link base** independently of REA's import settings.
The physical address or alias selected by the chip at reset is a separate
question.

The loader's `0x71c` routine uses a region starting at `0x4000` with
length `0x7c000`. The application's own pointers agree: for example,
`0x1a284` points to `0x6d88e`, where the string at section offset
`0x6988e` lands. The application occupies `0x79a54` bytes, leaving
`0x25ac` bytes to the end of that region at `0x80000`. A reset address
falling within the image would not, by itself, prove this mapping.

## What the raw import misses

The loader's reset routine copies initialized words into
`[0x1fff0800, 0x1fff08f8)` and clears `[0x1fff0904, 0x1fff0d84)`.
The literals for the copy appear at `0xa44–0xa4c`. Application reset
calls `0xe278`, which copies from linked address `0x7d25c` into
`[0x1fff06a8, 0x1fff0e60)`. The next routine, `0xe2a0`, clears
`[0x1fff0e68, 0x1fff5c64)`.

Both destinations marked external in the [function journal](functions.md)
fall in the respective initialized RAM ranges. The raw imports did not
map those copies. An external entry here does not mean missing boot ROM.

## Hardware attribution

The flash configuration field at bootloader offset `0x400`, RAM spanning
the `0x20000000` boundary and peripheral references including `0x40048000`
and `0x4003e000` are consistent with a Kinetis-family MCU. This is a
family-level inference, not an exact part number. No chip ID was read.
SPI flash diagnostics refer to storage outside this linked address map.
Neither [radio section](09-wifi-bluetooth-coprocessors.md) is mapped as
an extension of the application.
