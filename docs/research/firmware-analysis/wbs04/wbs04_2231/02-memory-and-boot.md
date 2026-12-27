# Memory map and boot — WBS04 (Withings Body Cardio), firmware 2231

Status markers: **observed** (read directly from bytes/evidence), **inferred** (reasoned from
evidence but not directly read), **unknown**.

## CPU / ISA

All four sections are **ARMv7-M, Thumb-only** (`assumed_variant: armv7-m` in `sections.json`,
confirmed per-section):

| Section | `cortex-m-vector-table` detector | Reset code addr | Initial SP | `assumed_base` | Verdict |
| --- | --- | --- | --- | --- | --- |
| application | matched at offset 0 | `0x1a9e4` | `0x20010000` | `0x4000` | **observed** real Cortex-M vector table at the section start; base 0x4000 confirmed (see below). |
| wifi | matched at offset 0 | `0x2084` | `0x0` | `0x0` | **observed** vector table, but SP=0 is not a plausible Cortex-M boot stack — see "wifi/bluetooth are not boot images for this MCU" below. |
| bootloader | matched at offset 0 | `0xa24` | `0x20010000` | `0x0` | **observed**; base 0 is **inferred wrong** — this is PC-relative position-independent-looking code / Ghidra's default raw-binary mapping, not re-derived from a real reset vector at file offset 0 for *this* MCU (bootloader runs at its own, separate base — see below). |
| bluetooth | `cortex-m-vector-table`: **no_match** | n/a | n/a | n/a | Confirmed **not** laid out as a Cortex-M image at all (see `03-architecture.md` / `09-wifi-bluetooth-coprocessors.md`). |

### Application: base `0x4000`, entry `0x1a9e4` — confirmed

- Container header offset `0x84` (= start of the application section, decimal 132) holds the
  section's own first vector-table word, SP = `0x20010000` (**observed**, read directly from the
  whole-file bytes at `0x84:0x88` = `00 00 01 20` little-endian = `0x20010000`).
- The second word at `0x88` = `e5 a9 01 00` = `0x0001a9e5` (**observed**), i.e. reset handler
  `0x1a9e4` with the Thumb bit set — exactly the `reset_code_address` REA's vector-table detector
  reports for the application section when opened at `assumed_base = 0x4000`. This closes the
  loop: loading the application's first byte at **flash address `0x4000`** reproduces the reset
  vector Ghidra found, so `assumed_base = 0x4000` is **confirmed**, not merely assumed.
- `0x20010000` as initial SP is a plausible Cortex-M SRAM top (64 KiB SRAM ending at
  `0x2001_0000` if SRAM starts at `0x2000_0000`), consistent with a Cortex-M0+/M3/M4 class MCU
  with ≤64 KiB RAM. The exact SRAM size/base below `0x2001_0000` is **inferred**, not read from an
  SVD/memory-map file (none was supplied to REA).
- `evidence/application/004-inspect_firmware_mmio.json` shows **733** MMIO/peripheral address
  materializations (literal-pool loads of constants whose top byte is `0x40`–`0x5f` or
  `0xe0`), including 37+17 accesses to `0xe000e000`-based addresses architecturally identified as
  Cortex-M **SCB** and **NVIC** (the `architecture_manual` basis is exact — those two blocks are
  fixed at that address on every Cortex-M). Application peripherals cluster below
  `0x4005_0000` (APB-style 0x4000_0000 range: `0x40047000`, `0x4003e000`, `0x40036000`,
  `0x4003d000`, 351 distinct peripheral-register "groups" in total) — **observed** addresses,
  but which named peripheral each belongs to (UART, SPI, ADC, flash controller, …) is
  **unknown**: no SVD profile was supplied, so REA reports `peripheral_name: null` everywhere;
  only the SCB/NVIC pair is named, because those two are the same on any Cortex-M3/M4.
- `0x4000` as the load base (rather than `0x0`) is the classic layout of a part whose first
  16 KiB of flash is reserved for a separate bootloader image — consistent with the bootloader
  section existing as a *separate* 16384-byte (`0x4000`-byte) image in the same container, which
  would occupy exactly `0x0000–0x3fff` if it is the thing that runs before the application.
  That mapping (bootloader at `0x0`, application at `0x4000`) is **inferred** from the sizes
  matching, not from a byte in either image that names the other's address (see next section —
  the bootloader's own vector table does not actually reuse address `0x0` as REA assumed it; see
  below).

### Bootloader: `assumed_base = 0x0` is a REA default, not a confirmed load address

REA's raw-binary analysis defaults headerless sections to **file offset 0 → address
`assumed_base`** (`inventory_limitations`: *"Headerless raw-binary analysis maps file offset 0 at
0x4000 and seeds the entry..."* — the per-section default is base+0 unless told otherwise). For
`bootloader.bin`, `sections.json` records `assumed_base: "0x0"`, giving reset handler `0xa24`.
Internal-flash bootloaders on this class of MCU conventionally load at address `0x0` (they run
first, before any VTOR relocation), so **`0x0` is plausible and is kept as the working
hypothesis**, but — unlike the application's `0x4000`, which was independently confirmed above by
reproducing the exact reset vector bytes against the section's own file offset `0x84` — nothing in
this repository's evidence cross-checks the bootloader's base against an external reference (no
SVD, no second copy of the bootloader elsewhere in the image, no symbol). Status: **inferred,
unconfirmed**.

Strings inside the bootloader section strongly support the *role* regardless of exact base:
`BOOTHELLO`, `DEFAULT_BOOT`, `GOLD_BOOT` / `"GOLD BOOT - Erasing internal flash"` /
`"GOLD BOOT - Flashing firmware"`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`,
`"UPDATE BOOT - CRC failed"`, `"[Withings] Bootloader version : %d"`, and
`"[Withings] Compile info : 2018-11-27 17:31:50+01:00 on laptop-GCO"` (**observed**, `strings` on
`sections/bootloader.bin`). This is a classic **A/B + golden-image recovery bootloader**: it can
flash a new application from a staging ("update boot 1/2") area, verify it by CRC
(`"UPDATE BOOT - CRC failed"`), and fall back to a "gold" factory image
(`"[GET GOLD] Update boot 1/2"`, `"GOLD BOOT - Ready to boot"`) if the update fails.
`sections.json`'s `detail: 12` for this record matches the `%d` in
`"[Withings] Bootloader version : %d"`, i.e. this bootloader self-identifies as **version 12**
(**observed**, `inspectLegacy` also separately checks this same value at the end of the
bootloader section and the tool classified the file as valid, corroborating it).

### wifi/bluetooth are not boot images for *this* MCU

- `wifi.bin` has a Cortex-M-shaped vector table (SP would be `0x0`, which is not a real boot
  stack) and the strings `"43430a1-roml/sdio-g-pool-p2p-..."`, `"Version: 7.45.45.17"`,
  `"Ucode Ver: 1043.2079"`, `"FWID: 01-f3ac5915"` (**observed**) — this is a **Broadcom/Cypress
  43430-family WLAN co-processor ROM-extension (ucode) image**, i.e. firmware for the Wi-Fi
  chip's *own* internal ARM core, not code the main MCU executes in place. Its `base_address: 0x0`
  and `reset_code_address: 0x2084` describe the Wi-Fi chip's own address space, not the scale
  MCU's. See `09-wifi-bluetooth-coprocessors.md`.
- `bluetooth.bin` has **no** matching Cortex-M vector table at all (`cortex-m-vector-table:
  no_match` in `evidence/bluetooth/002-...json`) and carries the plaintext string
  `"0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119"` (**observed**) — a Broadcom BCM4343A1
  Bluetooth firmware "patch" blob, loaded over UART/HCI into the combo chip's RAM at runtime, not
  a flash image with its own fixed vector table. This matches the brief's expectation that a
  data/radio blob has no `decompiled/` output.

## RAM / flash map (application MCU)

| Region | Evidence | Status |
| --- | --- | --- |
| Flash `0x0000–0x3fff` (16 KiB) | bootloader section size (16384 bytes) | inferred |
| Flash `0x4000–0x8c6bb`ish | application section (557112 bytes from `0x4000`) | observed base, inferred extent beyond what the container stores (the recipe's `flashLimit: 1048576` = 1 MiB caps how large the application may grow, i.e. flash is ≥1 MiB total) |
| SRAM top `0x2001_0000` | initial SP of both application and bootloader | observed |
| SRAM base | not determined (no SVD) | unknown — commonly `0x2000_0000` for this address-map convention, but not confirmed here |
| Peripherals `0x4000_0000`–`0x4004_ffff` region | 351 MMIO groups seen by the application | observed addresses, unknown peripheral identities |
| Core peripherals `0xe000_e000` (SCB/NVIC) | 54 accesses | observed, architecturally certain |

No flash/RAM size or part number string (e.g. a Kinetis/STM32 part number) was found in any
section's strings; the exact MCU model is **unknown**.

## Boot and firmware-update path (as far as static evidence shows)

1. Bootloader (version 12) runs first at reset, out of the first 16 KiB of flash. It can:
   - boot the existing application directly (`NORMAL_BOOT`, `DEFAULT_BOOT`),
   - run a first-boot path (`"******** FIRST BOOT ********"`),
   - apply a staged update in up to two steps (`UPDATE_BOOT_1`, `UPDATE_BOOT_2`), each erasing
     and reflashing internal flash and checking CRC before marking the new application good
     (`"UPDATE BOOT - Erasing internal flash"`, `"UPDATE BOOT - Flashing firmware"`,
     `"UPDATE BOOT - CRC failed"`),
   - fall back to a "gold" (factory/recovery) image read from external flash if the update path
     fails (`"[GET GOLD] Can't open ext. flash"`, `"[GET GOLD] No gold Update boot 1/2"`).
   All **observed** from bootloader strings; the exact control flow between these states was not
   traced function-by-function at this review depth (96 functions decompiled in
   `decompiled/bootloader/`, available for a deeper pass).
2. Application boots at `0x4000`/`0x1a9e4` on the main MCU; it links lwIP (arp_table assertion
   strings observed in `application.bin`), a WPP (Withings Proprietary Protocol?) BLE command
   dispatcher, a shell (`shell>`), and the Withings cloud client (see `03-architecture.md` and
   `05-network-protocol.md`).
3. The application in turn loads/attaches the Wi-Fi co-processor's ucode (`wifi` section) and
   the Bluetooth co-processor's patch (`bluetooth` section) into the Broadcom combo chip — this is
   the normal pattern for that chip family (host loads firmware into the radio chip's RAM over
   SDIO/UART at runtime); no code path that performs this load was specifically located in this
   pass (see open questions).
4. Over-the-air/USB firmware updates arrive as a new **whole container** matching this same
   format (`CHUNKED_UPDATE` string seen in application strings — chunked transfer into a staging
   area, then handed to the bootloader's update path above). The `yow-patch` recipe's
   `expansionAt`/`expansionSize` fields describe where YOW's *patched* variant appends extra code
   after the stock application; the stock image analysed here has no such expansion area.

## Open questions

- Exact MCU part number/vendor (no SVD, no part string found).
- Whether bootloader `assumed_base = 0x0` is the MCU's true address for that image (plausible,
  unconfirmed — see above).
- The function(s) that transfer `wifi.bin`/`bluetooth.bin` into the combo chip were not
  specifically located among the 2800 application functions in this pass.
