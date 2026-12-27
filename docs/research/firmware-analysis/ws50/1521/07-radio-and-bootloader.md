# 07 — Radio blobs and bootloader (ws50_1521_stock)

These three sections are **not** WS-50 application code. They are shared
companion images, byte-identical to the WBS02 recipe's pinned resources and to
`ws30_921_stock` (see `evidence/wifi/copied-from.txt`,
`evidence/bluetooth/copied-from.txt`).

## wifi section — Broadcom BCM4330 WLAN firmware — observed

- Container record: start `0x68bb0`, size 201124, CRC `0x370fee50`, version 0.
- SHA-256 `132e643b6d6f64a9f864b3d8fe7601f25ca9aa946da9ebed8486921ae2b666f3`
  — matches WBS02 recipe resource index 1 exactly.
- Identity strings (`sections/wifi.bin`):
  `4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC: d93cb1ab Date:
  Mon 2012-08-27 22:14:27 PDT FWID 01-99870f48`; `Broadcom BCM%04x 802.11
  Wireless Controller`; `Broadcom SDPCMD CDC driver`; `wl_rte_iovars`.
- **Role (observed):** the WLAN firmware for a **Broadcom BCM4330 rev b2**,
  loaded over **SDIO** by the application's DHD driver. Vendor radio firmware,
  not Withings code.
- REA decompiled 637 functions from it as armv7-m/Thumb (`decompiled/wifi/`),
  but this is a **vendor radio blob**; the reset-vector read reports
  `initial_stack_pointer: 0x0`, i.e. there is no genuine Cortex-M vector table
  at offset 0. Treat the decompiled bodies as Broadcom RTOS firmware
  (out of scope under the "own + unidentifiable" rule — this is identifiable
  third-party code). **Not further analysed.**

## bluetooth section — Broadcom BCM4330 BT controller image — observed

- Container record: start `0x99d54`, size 54202, CRC `0x7e3910e6`, version 0
  (CRC includes 2 pad bytes — see `01-container.md`).
- SHA-256 `0e4ae32ecf9da25611d8fd0e4735e74c24e9100f716a322958782dbbeecf0709`
  — matches WBS02 recipe resource index 2 exactly.
- Architecture scan (`evidence/bluetooth/002…json`): ARM **Thumb** code (341
  instruction-census hits; no ELF, no uImage, no Cortex-M vector table).
- **Role (inferred):** the **Bluetooth controller firmware / patch image** for
  the BCM4330 combo chip, uploaded alongside the WLAN image (the application
  logs `[DHD_RTOS] ERROR BT FW KO` if it fails). WS-50 uses BT **Classic**; the
  host-side protocol stack (lwbt, L2CAP, iAP, WPP) runs on the MCU in the
  application, not here.
- **No decompile directory exists** for this section — it was treated as a
  data/radio blob (expected per the brief). Only entropy/strings/arch evidence
  is present.

## bootloader section — Withings MCU bootloader — observed

- Container record: start `0xa7110`, size 16384, CRC `0x283accd1`, version 12
  (last u32 of the section = `0x0000000c`).
- SHA-256 `2f30a8eb833034b7ae52b79fa94effd7728be6876e51d3a42f095a500b0a7338`
  — matches WBS02 recipe resource index 3 (version 12) exactly, and the WS-50
  profile `Bootloader: 12`.
- ARMv7-M/Thumb, base `0x0`, SP `0x20010000`, reset `0xfc4`
  (`evidence/bootloader/003…json`); 88 functions decompiled
  (`decompiled/bootloader/`).
- Effectively **stripped**: the 190 "strings" reported are code false-positives
  (no readable identifiers), so the update-verification logic could not be
  named from strings. **Role (observed):** first-stage boot at flash `0x0`,
  hands off to the application at `0x4000`.
- **Open question:** how the bootloader authenticates a staged firmware image
  (signature vs. CRC-only). Not determined from the available evidence.
