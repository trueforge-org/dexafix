# 02 — CPU, memory map and boot (WBS13 stock 1311)

## CPU and ISA (observed + inferred)

- **ARM Cortex-M, Thumb-2.** The instruction-signature census over the
  application scores `arm-thumb-le` 4,757 hits vs 461 for A32 and 0 for every
  other family (`evidence/application/002-…architecture_candidates.json`);
  `thumb_push_lr` (2,325), `thumb_pop_pc` (1,699), `thumb_bx_lr` (733). This is
  unambiguously a 32-bit ARM M-profile Thumb image.
- **ISA variant: analysed as `armv8-m.main`** (the value the central run set and
  `sections.json` records). This is an **assumption**, not proven from the
  bytes: the Ghidra decoder "does not refuse instructions that this profile
  lacks" (journal limitation), and the vector-table detector only establishes
  "an M-profile" with base and reset, not the exact profile. The MMIO map
  (below) and the dual-core wireless design point at the STM32WB / STM32WBA
  family; an ARMv8-M main core would make it a Cortex-M33 part (STM32WBA-class).
  **The exact silicon is unknown** from the image alone.

## Load map (observed from the vector tables)

`inspect_firmware_vector_table` on each carved section:

| Section | base (load addr) | initial SP | reset handler | source |
| --- | --- | --- | --- | --- |
| bootloader | `0x08000000` | `0x20030000` | `0x08000C34` | `evidence/bootloader/003` |
| application | `0x08008000` | `0x20030000` | `0x0801495C` | `evidence/application/003` |

- **Flash window `0x08000000`.** The bootloader occupies the first 32 KiB
  (`0x08000000`–`0x08008000`); the application is linked to run at
  `0x08008000` (confirmed independently by `pkg/yow/patch/wbs13.go`'s
  `wbs13Base = 0x08008000`). The application's own reset vector `0x0801495C`
  (odd Thumb bit set in the raw word `0x0801495D`) lies inside the application
  span `0x08008000`–`0x080AA850`.
- **SRAM top `0x20030000`.** Both images set the initial stack pointer to
  `0x20030000`, i.e. the top of a 192 KiB (`0x30000`) SRAM region based at
  `0x20000000`. The WBS13 parser checks this exact value (`p.StackPointer`).
- The application vector table has 222 active ARM exception/IRQ entries (211
  external IRQ slots), consistent with a large microcontroller; no SVD profile
  was supplied, so individual IRQ handlers are not named (**unknown**).

## Peripheral (MMIO) map — points at STM32WB/WBA

`inspect_firmware_mmio` resolved 947 MMIO address materialisations through the
literal pool. The busiest peripheral windows (all `cortex_m_peripheral` by the
address-map convention) are:

| Base | Likely block (inferred) |
| --- | --- |
| `0xE000E000` | ARM System Control Space (NVIC / SysTick / SCB) — confirms Cortex-M |
| `0x40002000` | APB1 (TIM2/TIM3 or RTC region) |
| `0x40007000`, `0x40008000` | APB1 peripherals |
| `0x40012000`–`0x40014000` | APB2 peripherals (SPI/USART/timers) |
| `0x58000000`, `0x58001000` | **AHB4 — RCC / PWR / GPIO (distinctive of STM32WB/WBA)** |
| `0x5B000000` | STM32WB/WBA extended peripheral region |
| `0x40668000`, `0x50040000` | vendor/analog peripheral windows |

The `0x58000000`/`0x5B000000` peripheral bases together with `0xE000E000` SCS
are characteristic of ST's STM32WB / STM32WBA wireless-MCU family (a dual-core
part: an application core plus a radio coprocessor). This is consistent with the
separate **wireless** section being an STM32 radio-stack blob updated through
FUS (see `04-boot-and-firmware-update.md`). Marked **inferred**: no part number
string was found in the image.

## Boot and update path (summary; detail in `04-…`)

1. **Bootloader** at `0x08000000` runs first (reset `0x08000C34`). Strings
   `BOOTHELLO`, `FIRST_BOOT`, `[Withings] Bootloader version : %d`, `Rebooting
   to mode <%s>`, `[BL] WRONG BOOT MODE`.
2. It validates and, when a new image is staged, flashes the **application**,
   the **wireless coprocessor** (`[WCO] …`) and the **bootloader** itself
   (`[BL] Flashing`), each CRC-checked (`[CRC] FWBLK%d CRC %s`, `[BL] CRC
   OK/NOK`), staging from an **external flash** (`Can't open ext. flash`).
3. On a good image it jumps to the **application** at `0x08008000` (reset
   `0x0801495C`), which brings up the RTOS, Wi-Fi host driver, the BLE/WPAN
   stack and the measurement subsystem (see `03-architecture.md`).

Entropy is code-like (file entropy 7.2254); two small high-entropy runs inside
the application payload (section offsets `0x72400`, 1 KiB, and `0x788C0`,
4 KiB) are compact packed/encrypted blobs or tables (**unknown contents**; not
the TLS CA, which is plaintext DER at section offset `0xA1BF7`).
