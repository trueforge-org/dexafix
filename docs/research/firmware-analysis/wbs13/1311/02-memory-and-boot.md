# CPU, memory map and boot

## Vector tables

Both the bootloader and the application start with a little-endian
Cortex-M vector table. REA decoded 256 slots (1,024 bytes) at offset 0
in each section.

| Section | Base | Initial SP | Reset word | Reset code | Active ARM entries |
| --- | --- | --- | --- | --- | ---: |
| bootloader | `0x08000000` | `0x20030000` | `0x08000C35` | `0x08000C34` | 162 |
| application | `0x08008000` | `0x20030000` | `0x0801495D` | `0x0801495C` | 222 |
| wifi | `0x0` | `0x0` | — | `0x2258` | 219 |

The application base `0x08008000` agrees with
`pkg/yow/patch/wbs13.go` and the container layout: the application
occupies `[0x08008000, 0x080AA850)`, immediately after the 32 KiB
bootloader at `[0x08000000, 0x08008000)`. Both SP words are the same
value, `0x20030000`; that is a stack-pointer value, not proof of the
full RAM size. The reset vectors have the Thumb low bit set.

The instruction-signature census supports Thumb code: for the
application, `arm-thumb-le` scores 4,757 hits against 461 for the
runner-up. For the bootloader the top profile is also `arm-thumb-le`
(267 hits). The REA vector-table detector labels the bootloader and
application as an M-profile table; its `armv8-m.main` architecture label
is the decoder variant chosen for the run, not a chip identity. For the
wifi section the vector-table view shows reset `0x2258`, while the
architecture-candidate scanner did not count a 128-byte-aligned
Cortex-M table; its `armv7-m` and base-zero mapping are assumptions.
The exact MCU part is unknown.

## Peripheral address materializations

`inspect_firmware_mmio` resolved 947 literal-pool address
materializations through 478 four-kilobyte groups in the application
(12,702 candidate accesses in total). No SVD was supplied, so peripheral
names are not assigned. The busiest groups by address are:

| Base | Accesses |
| --- | ---: |
| `0x40002000` | 45 |
| `0x58000000` | 40 |
| `0x40668000` | 28 |
| `0x50040000` | 26 |
| `0xE000E000` | 16 |
| `0x40007000` | 14 |
| `0x5B000000` | 14 |
| `0x40008000` | 13 |
| `0x40012000` | 12 |
| `0x40013000` | 12 |
| `0x58001000` | 12 |
| `0x40014000` | 11 |

`0xE000E000` is the architectural Cortex-M private peripheral bus
(System Control Space); the evidence labels its blocks NVIC/SCB. The
other groups are recorded only as address groups. `0x58000000` and
`0x5B000000`, together with STM32 references in strings
(`unavailable on STM32`) and the FUS/wireless strings in the bootloader,
are consistent with an STM32-family wireless MCU; no part number string
was found in the application.

## Boot path

The bootloader reset is `0x08000C34`. Its strings include `BOOTHELLO`,
`FIRST_BOOT`, `Rebooting to mode <%s>`, `WRONG BOOT MODE`, CRC and
`FWBLK` messages, `Can't open ext. flash`, and FUS/wireless version
messages. It selects a boot mode, checks staged images and jumps to the
application at `0x08008000`. The exact state machine is not traced
here; see [boot and update](04-boot-and-firmware-update.md).

## Entropy windows

REA reports file entropy 7.2254 for the application and two high-entropy
windows relative to the application section:

- `0x72400`, 1,024 bytes: inside ordinary Thumb code. The window
  overlaps indexed functions `FUN_0807A39E` through `FUN_0807A5E8`;
  the bytes decode as instructions rather than a packed key.
- `0x788C0`, 4,096 bytes: the tail of four 1,024-byte AES lookup tables
  starting at `0x78820` and ending at `0x79820`. The window starts 160
  bytes into the first table and ends 160 bytes into the pointer/data
  table that follows at `0x79820`. `FUN_0804A0D4` uses the four tables
  and the S-box at `0x0809D96E`; see [TLS and tables](09-tls.md).

Neither window is evidence of a credential. The compiled-in model CA is
plaintext DER at application offset `0xA1BF7`.
