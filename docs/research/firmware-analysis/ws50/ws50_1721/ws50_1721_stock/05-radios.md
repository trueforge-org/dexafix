# Wi-Fi and Bluetooth radio sections — `ws50_1721_stock`

Both `wifi` and `bluetooth` sections have **no `decompiled/` directory**
(expected per the brief: a data/radio blob, not Withings MCU code Ghidra
disassembled as such for this image) and are **byte-identical** to the
corresponding sections of `ws30_921_stock` (see `copied-from.txt` in each
evidence folder and the matching SHA-256 in `sections.json` vs. the sibling
image). This means: whatever is true of these two blobs was established once
for the WS30/WS50 shared radio module, not specifically for this firmware
version; findings below are **observed** from this image's own
`evidence/{wifi,bluetooth}/*.json` and the raw bytes, re-verified rather than
only trusted from the copy note.

## Identification: Broadcom BCM4330 combo Wi-Fi/Bluetooth chip

- `wifi.bin` (201,124 bytes) strings: `"wl%d: %s %s version %s FWID
  01-%x\n"`, `"wl%d: Broadcom BCM%04x 802.11 Wireless Controller %s\n"`,
  `"%s: Broadcom SDPCMD CDC driver\n"`, and a build-tag string
  `"4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC: d93cb1ab
  Date: Mon 2012-08-27 22:14:..."`. This is Broadcom's own WLAN firmware/ROM
  patch naming convention (the `-roml` suffix names a ROM-patch overlay
  build), for chip family `BCM4330` ("4330b2" = revision B2), downloaded by
  the host MCU over SDIO (`SDPCMD` = SDIO Protocol Command, Broadcom's
  WLAN-over-SDIO transport).
- `bluetooth.bin` (54,202 bytes) strings: the plain-text module string
  `"BCM4330B1 37.4 MHz Class 1.5 Mitsumi Module"` — the Bluetooth half of
  the same BCM4330 combo chip, in a Mitsumi-manufactured module, Class 1.5
  RF power, 37.4 MHz reference crystal. Most of the rest of this blob's 591
  strings are short, mostly non-printable runs (pattern/table data
  consistent with a compiled RF calibration or patch table rather than
  readable text).

## Load/entry status

- `wifi.bin`: the `cortex-m-vector-table` detector reports a *match*, but
  with `initial_stack_pointer: 0x0` (not a usable SRAM address) and
  `anomaly_count: 7`; this is weak/likely-spurious, not a confirmed Cortex-M
  reset entry for a standalone core. **inferred** (see `02-memory-and-boot.md`):
  this is Broadcom's own download-image header/structure, parsed by the
  BCM4330's internal processor or by the host's DHD driver, not a vector
  table the Withings MCU itself ever jumps into.
- `bluetooth.bin`: the same detector reports `no_match` outright — no base
  address or entry point was derived from bytes at all. **unknown**: the
  real load address/entry of the Bluetooth firmware/patch blob.
- Both report `arm-thumb-le` as their dominant instruction-signature profile
  (wifi: not explicitly re-checked here beyond the architecture-candidates
  JSON; bluetooth: 341 Thumb-instruction-signature hits), consistent with
  the BCM4330's internal ARM core, but this does not by itself establish a
  base address this container's "legacy" 4-section format assumes (`0x0`
  for both, per `sections.json`'s `assumed_base`) — that assumption is
  **not independently confirmed** for either radio section.

## How the application loads them

The `application` section's Broadcom DHD (Dongle Host Driver) layer is the
code that actually transfers these blobs onto the chip at runtime — see
`03-architecture.md` for the `[DHD_RTOS]` strings and SDIO command names
(`sdio_cmd52`, `sdio_cmd53`, `sdio_cmd53_dma`) found in `application`. This
report did not trace the DHD loader function-by-function to confirm which
byte ranges of `wifi.bin`/`bluetooth.bin` map to which chip-internal RAM
addresses at load time (that would need either a Broadcom firmware-image
format reference or deeper function-level RE of the DHD loader in
`application`) — **open question**.

## No per-version difference expected here

Because both radio sections are byte-for-byte identical to the WS30 image's
radio sections (different scale model, same chip/module), any WS50-specific
behaviour difference between firmware 1701 and 1721 must live entirely in
the `application` or `bootloader` sections, not in the radio firmware itself.
`bootloader` is also identical between 1701 and 1721 (see
`04-boot-and-update.md`), so **the entire 1701→1721 delta, if any, is
confined to the `application` section** — consistent with the container's
own version word (`1721`) being an `application`-section property (`detail`
field of record 0), not a property of the other three sections.
