# Memory map and boot — `ws30_921_stock`

## ISA and load base, section by section

| Section | Cortex-M vector table found? | `assumed_variant`/`assumed_base` used for decompile | Confirmed base | Confirmed reset vector | Initial SP |
| --- | --- | --- | --- | --- | --- |
| `application` | **Yes** — architecture-candidate scanner: `cortex-m-vector-table: matched`, 1 candidate, 6 valid exception vectors | armv7-m / `0x4000` | `0x4000` (confirmed: matches the candidate's own `base_address`) | `0x11324` (Thumb; vector word `0x11325`) | `0x20010000` |
| `bootloader` | **Yes** — same detector, `matched`, 6 valid exception vectors | armv7-m / `0x0` | `0x0` (confirmed) | `0xfc4` (Thumb; vector word `0xfc5`) | `0x20010000` |
| `wifi` | **No** — `cortex-m-vector-table: no_match` ("No qualifying 128-byte aligned Cortex-M vector table found") | armv7-m / `0x0` (an **assumption**, not a confirmed base) | **not confirmed** | **not confirmed** — the `0x6178`/`"0x0"` values in `evidence/wifi/003-inspect_firmware_vector_table.json` are what a forced, assumption-based read of offset 0 produces (`initial_stack_pointer: "0x0"`), i.e. there is **no real vector table at file offset 0** | **not confirmed** |
| `bluetooth` | **No** — same detector, `no_match`; no vector-table evidence file exists at all for this section | — | — | — |

**Both application and bootloader are genuine, flash-resident Cortex-M
images** with the reset vector at offset 0 of their load window and a
plausible `initial SP` of `0x20010000` for both — a strong, independent
cross-check that the two run on the **same MCU** and share a RAM map (both
images agree the stack starts at the same address).

**`wifi.bin` and `bluetooth.bin` are not flash-boot Cortex-M images at
offset 0.** The strings in `wifi.bin` ("wl%d: Broadcom BCM%04x 802.11
Wireless Controller %s", "%s: Broadcom SDPCMD CDC driver", NVRAM-style text
with `boardtype`, `macaddr`, `sromrev`, …) identify this as **Broadcom Wi-Fi
chip firmware** (the kind downloaded over SDIO/SPI into the radio SoC's own
RAM at runtime, not executed in place from the host MCU's flash) — which is
exactly why it has no vector table at a fixed flash offset. `sections.json`'s
`assumed_variant: armv7-m, assumed_base: 0x0` for this section is a
**placeholder the central decompile pass used to get Ghidra to produce
pseudocode at all**, not a confirmed base address; the 637 "functions"
decompiled for this section should be read as **best-effort Thumb
disassembly of a Broadcom radio firmware blob**, not as mapped, running code
on the host MCU. The same caveat, even more so, applies to `bluetooth.bin`:
it has no `decompiled/` directory at all, consistent with the brief's
expectation for a data/radio blob.

## RAM/flash map (host MCU, from the two confirmed Cortex-M images)

| Region | Evidence |
| --- | --- |
| Flash base | `0x4000` (the application's load base; the first `0x4000` bytes of the host MCU's address space are not covered by this image — presumably the bootloader's own flash region, consistent with `bootloader.bin`'s own base of `0x0` being a *separate carved file*, not a literal claim that the bootloader runs at flash address `0x0` when installed; see the next paragraph) |
| Flash ceiling checked by the installer | `0x80000` (512 KiB) — `pkg/yow/patch/legacy.go`'s `defaultFlashLimit`, used because `WBS03.json` sets no model-specific `flashLimit` override |
| RAM / initial SP | `0x20010000` for both application and bootloader — standard Cortex-M `0x2000_0000`-based SRAM, with the stack starting `0x10000` (64 KiB) above the base, i.e. **at least 64 KiB of SRAM** is implied |
| MMIO (from `application.bin`'s literal-pool scan) | 388 distinct 4 KiB-page-grouped peripheral regions touched, e.g. `0x447a0000`, `0x40047000`, `0x4003e000`, `0x400b1000`, `0x40045000`, plus the standard Cortex-M `0xe000e000` block (**NVIC**, 21 accesses; **SCB**, 20 accesses) — see `evidence/application/004-inspect_firmware_mmio.json`. No SVD profile was supplied, so none of the non-architectural (`0x4xxxxxxx`) regions carry a peripheral name; they are **unknown** beyond their address |

The bootloader's own separately-carved base of `0x0` is how REA opened that
50-section file in isolation for analysis; it is **not** evidence that the
bootloader is mapped at host address `0x0` in the running system (it almost
certainly sits at the bottom of flash, with the application starting at
`0x4000` right above it — consistent with the bootloader's own 16,384-byte
(`0x4000`) size exactly matching the application's load base). This reading
is **inferred**, not independently confirmed by a memory-map string or
linker-script remnant.

## MCU identification

No part-number string was found in any section (searched for common vendor
name fragments). The one specific clue is `application.bin`'s power-mode
vocabulary:

- `"go in VLLS standby mode for X seconds"`
- `"[BOOT_TRACE] *** WARNING *** Early wakeup cause not known"` /
  `"[BOOT_TRACE] *** WARNING *** Timer wakeup cause not known"`

`VLLS` ("Very Low Leakage Stop") is NXP/Freescale **Kinetis**-specific power
terminology (it is not a generic ARM or vendor-neutral term). Combined with
the confirmed ARMv7-M ISA and the two independently-agreeing `0x20010000`
stack pointers, this is **inferred** (not proven) to be an NXP Kinetis K- or
KL/KE-series MCU with a Cortex-M3 or M4 core. This was not cross-checked
against a Kinetis memory map (no SVD profile was available), so the specific
peripheral identities in the MMIO table above remain unconfirmed.

## Boot path (bootloader)

The bootloader's own strings describe a four-mode state machine (see
[`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) for the
full flow): `NORMAL_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`,
with a `DEFAULT_BOOT` fallback and a `BOOTHELLO` marker. It checks two
staged external-flash firmware images independently by CRC (`"CRC 1 …
(smallest fw)"`, `"CRC 2 … (biggest firmware)"`) before flashing internal
flash, and keeps a "gold" (factory recovery) image it can fall back to
(`"[GET GOLD] …"`). Reset-cause diagnostics (`"Early wakeup cause not
known"`, `"Timer wakeup cause not known"`) suggest the bootloader also
inspects the Kinetis reset/wakeup-cause register on entry, though the exact
register and bit layout were not identified (no SVD profile, no symbol).

## Firmware-update boot path (application side)

`application.bin` carries its own update-adjacent strings: `"update_state:
check external flash firmware block status"`, `"bootloader_from_external:
update internal bootloader with the one in external flash"`, and a whole
`[FWBLK]`/`[DHD_RTOS]` family of "firmware block" messages (`"Firmware block
%x : OK"`, `"Firmware block %x : CORRUPTED"`, `"FWBLK_IE_WIFI not found"`)
that describe the Wi-Fi-chip firmware (and, per `"bootloader_from_external"`,
possibly its own bootloader) being staged and verified from an external
flash "IE" (information-element) table before being flashed into place —
this is a second, independent staging mechanism from the two "smallest
fw"/"biggest fw" slots the bootloader itself checks, and the two were not
confirmed to be the same mechanism. Recorded as an **open question**.
