# Memory map and boot — WBS06 (Withings Body), firmware 1181

Status markers: **observed** (read directly from bytes/evidence), **inferred** (reasoned from
evidence but not directly read), **unknown**.

## CPU / ISA

All four sections are **ARMv7-M, Thumb-only** (`assumed_variant: armv7-m` in `evidence/sections.json`,
confirmed per-section):

| Section | `cortex-m-vector-table` detector | Reset code addr | Initial SP | `assumed_base` | Verdict |
| --- | --- | --- | --- | --- | --- |
| application | matched at offset 0 | `0x175c0` | `0x20010000` | `0x4000` | **observed** real Cortex-M vector table at the section start; base `0x4000` confirmed (see below). |
| wifi | matched at offset 0 | `0x2084` | `0x0` | `0x0` | Byte-identical to `wbs04_2231_stock/wifi` (same SHA-256) — **not** a main-MCU boot image, see below. |
| bootloader | matched at offset 0 | `0x9d8` | `0x20010000` | `0x0` | **observed**; base 0 is a REA default, **not independently confirmed** the way the application's base was — see below. |
| bluetooth | `cortex-m-vector-table`: **no_match** | n/a | n/a | n/a | Byte-identical to `wbs04_2231_stock/bluetooth` (same SHA-256); confirmed **not** a Cortex-M image (see `09-wifi-bluetooth-coprocessors.md`). |

### Application: base `0x4000`, entry `0x175c0` — confirmed

- Container header offset `0x84` (= start of the application section, decimal 132) holds the
  section's own first vector-table word, SP = `0x20010000` (**observed**, read directly from the
  whole-file bytes at `0x84:0x88` = `00 00 01 20` little-endian = `0x20010000`).
- The second word at `0x88` = `c1 75 01 00` = `0x000175c1` (**observed**), i.e. reset handler
  `0x175c0` with the Thumb bit set — exactly the `reset_code_address` REA's vector-table detector
  reports for the application section when opened at `assumed_base = 0x4000`
  (`evidence/application/003-inspect_firmware_vector_table.json`). This closes the loop: loading
  the application's first byte at **flash address `0x4000`** reproduces the reset vector Ghidra
  found, so `assumed_base = 0x4000` is **confirmed**, not merely assumed (same confirmation method
  used for `wbs04_2231_stock`).
- `0x20010000` as initial SP is the same SRAM-top value seen on `wbs04_2231_stock`'s application
  and bootloader, and on this image's own bootloader (below) — a plausible Cortex-M SRAM top
  (64 KiB SRAM ending at `0x2001_0000` if SRAM starts at `0x2000_0000`). The exact SRAM size/base
  is **inferred**, not read from an SVD/memory-map file (none was supplied to REA).
- `evidence/application/004-inspect_firmware_mmio.json` shows **620** MMIO/peripheral address
  materializations across **284** peripheral-register groups, including 34+17 accesses to
  `0xe000e000`-based addresses architecturally identified as Cortex-M **SCB** and **NVIC** (the
  `architecture_manual` basis is exact — those two blocks are fixed at that address on every
  Cortex-M). The leading non-core peripheral groups by access count are `0x40047000` (41),
  `0x4003e000` (30), `0x40036000` (11) — the **same three base addresses** seen leading
  `wbs04_2231_stock`'s application MMIO census, which, combined with the identical radio/BLE/shell
  string surface (see `03-architecture.md`), is strong corroborating evidence that `wbs04` and
  `wbs06` share the same main-MCU part and peripheral map, not merely the same source tree.
  `peripheral_name` is `null` everywhere: no SVD profile was supplied, so no named peripheral
  (UART, SPI, ADC, flash controller, …) is confirmed — only the SCB/NVIC pair is named, because
  those two are architecturally fixed on any Cortex-M3/M4.
- `0x4000` as the load base (rather than `0x0`) is the classic layout of a part whose first
  16 KiB of flash is reserved for a separate bootloader image — consistent with the bootloader
  section existing as a *separate* 16384-byte (`0x4000`-byte) image in the same container, which
  would occupy exactly `0x0000–0x3fff` if it is the thing that runs before the application. That
  mapping is **inferred** from the sizes matching, not from a byte in either image that names the
  other's address.

### Bootloader: `assumed_base = 0x0` is a REA default, not a confirmed load address

REA's raw-binary analysis defaults headerless sections to **file offset 0 → address
`assumed_base`**. For `bootloader.bin`, `evidence/sections.json` records `assumed_base: "0x0"`,
giving reset handler `0x9d8` (**observed**: bytes at section offset `0x04:0x08` = `d9 09 00 00` =
`0x000009d9`, reset `0x9d8` with Thumb bit set; SP at offset `0x00:0x04` = `0x20010000`). Internal-
flash bootloaders on this class of MCU conventionally load at address `0x0` (they run first, before
any VTOR relocation), so **`0x0` is plausible and is kept as the working hypothesis**, but —
unlike the application's `0x4000`, which was independently confirmed above by reproducing the exact
reset vector bytes against the section's own container offset `0x84` — nothing in this
repository's evidence cross-checks the bootloader's base against an external reference (no SVD, no
second copy of the bootloader elsewhere in the image, no symbol). Status: **inferred,
unconfirmed** — exactly the same caveat as `wbs04_2231_stock`'s bootloader.

Strings inside the bootloader section strongly support the *role* regardless of exact base:
`BOOTHELLO`, `DEFAULT_BOOT`, `GOLD_BOOT` / `"GOLD BOOT - Erasing internal flash"` /
`"GOLD BOOT - Flashing firmware"`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`, `"UPDATE BOOT - CRC failed"`,
`"[Withings] Bootloader version : %d"`, and `"[Withings] Compile info : 2018-11-27
17:51:39+01:00 on laptop-GCO"` (**observed**, `strings` on `sections/bootloader.bin`). This is a
classic **A/B + golden-image recovery bootloader** — see `04-boot-and-update.md`.
`evidence/sections.json`'s `version: 4` for this record matches the `%d` in `"[Withings]
Bootloader version : %d"`, and `pkg/yow/profile/profile.go`'s `Bootloader: 4` for the WBS06
profile independently confirms the same value (**observed**, two independent sources agree). The
build date `2018-11-27` is the *same day* as `wbs04_2231_stock`'s bootloader build
(`"2018-11-27 17:31:50+01:00 on laptop-GCO"`, 20 minutes apart, same build host `laptop-GCO`) —
strong evidence the two models' bootloaders were built from the same source tree in the same
release batch, differing only in their embedded version number (4 vs. 12) and whatever
per-model constant (if any) that number gates.

### wifi/bluetooth are not boot images for *this* MCU

- `wifi.bin` is byte-identical (SHA-256 `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af`)
  to `wbs04_2231_stock`'s `wifi.bin`. It has a Cortex-M-shaped vector table (SP would be `0x0`,
  not a real boot stack) and the strings `"43430a1-roml/sdio-g-pool-p2p-..."`, `"Version:
  7.45.45.17"`, `"Ucode Ver: 1043.2079"`, `"FWID: 01-f3ac5915"` (**observed**, re-read directly
  from `sections/wifi.bin`) — a **Broadcom/Cypress 43430-family WLAN co-processor ROM-extension
  (ucode) image**, firmware for the Wi-Fi chip's own internal ARM core, not code the scale's main
  MCU executes in place. See `09-wifi-bluetooth-coprocessors.md`.
- `bluetooth.bin` is byte-identical (SHA-256
  `6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74`) to `wbs04_2231_stock`'s
  `bluetooth.bin`. It has **no** matching Cortex-M vector table at all and carries the plaintext
  string `"0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119"` (**observed**, re-read directly) — a
  Broadcom BCM4343A1 Bluetooth firmware "patch" blob, loaded over UART/HCI into the combo chip's
  RAM at runtime. The `Withings WSM02` board/customer id baked into this blob names a *different*
  Withings scale model (the WS-50/WSM02 smart scale) — direct evidence that this radio patch
  image is shared, unmodified, across several Withings scale SKUs that use the same combo chip,
  not specific to WBS06.

## RAM / flash map (application MCU)

| Region | Evidence | Status |
| --- | --- | --- |
| Flash `0x0000–0x3fff` (16 KiB) | bootloader section size (16384 bytes) | inferred |
| Flash `0x4000–0x79730`ish | application section (481072 bytes from `0x4000`) | observed base, inferred extent beyond what the container stores |
| Flash ceiling | `legacy.go`'s `defaultFlashLimit = 0x80000` (512 KiB), used because the `WBS06.json` recipe sets no `flashLimit` override — the comment in that code names WBS06 directly as *"a 512 KB part"* | **observed** (from DexaFix's own code, which the device vendor's firmware update tooling implicitly agrees with by shipping an image that fits) |
| SRAM top `0x2001_0000` | initial SP of both application and bootloader | observed |
| SRAM base | not determined (no SVD) | unknown — commonly `0x2000_0000` for this address-map convention, but not confirmed here |
| Peripherals `0x4000_0000`–`0x4004_ffff` region | 284 MMIO groups seen by the application | observed addresses, unknown peripheral identities |
| Core peripherals `0xe000_e000` (SCB/NVIC) | 51 accesses | observed, architecturally certain |

No flash/RAM size or part number string (e.g. a Kinetis/STM32 part number) was found in any
section's strings; the exact MCU model is **unknown**, as with `wbs04_2231_stock`. The matching
MMIO base addresses (`0x40047000`, `0x4003e000`, `0x40036000`) and the shared bootloader build
date are evidence the two models use the same MCU part, even though neither image names it.

## Boot and firmware-update path (as far as static evidence shows)

1. Bootloader (version 4) runs first at reset, out of the first 16 KiB of flash. It can:
   - boot the existing application directly (`NORMAL_BOOT`, `DEFAULT_BOOT`),
   - run a first-boot path (`"******** FIRST BOOT ********"`),
   - apply a staged update in up to two steps (`UPDATE_BOOT_1`, `UPDATE_BOOT_2`), each erasing
     and reflashing internal flash and checking CRC before marking the new application good,
   - fall back to a "gold" (factory/recovery) image read from external flash if the update path
     fails (`"[GET GOLD] Can't open ext. flash"`, `"[GET GOLD] No gold Update boot 1/2"`).
   All **observed** from bootloader strings; the exact control flow between these states was not
   traced function-by-function at this review depth (94/95 functions decompiled in
   `decompiled/bootloader/`, available for a deeper pass).
2. Application boots at `0x4000`/`0x175c0` on the main MCU; it links lwIP (arp_table assertion
   strings observed in `application.bin`), a WPP BLE command dispatcher, a shell (`shell>`), and
   the Withings cloud client (see `03-architecture.md` and `05-network-protocol.md`).
3. The application in turn loads/attaches the Wi-Fi co-processor's ucode (`wifi` section) and the
   Bluetooth co-processor's patch (`bluetooth` section) into the Broadcom combo chip — no code path
   that performs this load was specifically located in this pass (same open question as
   `wbs04_2231_stock`).
4. Over-the-air/USB firmware updates arrive as a new **whole container** matching this same
   format (`CHUNKED_UPDATE` string seen in application strings). The `yow-patch` recipe's
   `expansionAt: 481204`/`expansionSize: 8192` fields describe where YOW's *patched* variant
   appends extra code after the stock application; the stock image analysed here has no such
   expansion area.

## Open questions

- Exact MCU part number/vendor (no SVD, no part string found; matches `wbs04_2231_stock`'s open
  question, with slightly more corroborating evidence here that the part is shared across models).
- Whether bootloader `assumed_base = 0x0` is the MCU's true address for that image (plausible,
  unconfirmed — see above).
- The function(s) that transfer `wifi.bin`/`bluetooth.bin` into the combo chip were not
  specifically located among the 2464 application functions in this pass.
