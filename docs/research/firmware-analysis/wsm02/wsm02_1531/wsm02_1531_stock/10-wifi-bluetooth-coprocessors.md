# 10 — Wi-Fi and Bluetooth co-processor blobs

Static analysis. These two sections are **radio-firmware data blobs** for a
Broadcom/Cypress combo chip, streamed to the radio at boot by the host MCU's DHD
driver (`03-architecture.md`). They are not Cortex-M host code, though Ghidra
did decompile the wifi blob as Thumb (1412 functions) — those are the WLAN
firmware's own routines, **third-party Broadcom code**, not WSM02 code.

## 1. wifi section — observed

- Size 363 805 bytes, kind `0x100002`, record version `0`,
  SHA-256 `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af`.
- Identity string (`sections/wifi.bin`):
  `43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart
  Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver:
  1043.2079 FWID: 01-f3ac5915`.
- → **Broadcom BCM43430A1 WLAN firmware**, SDIO interface, v7.45.45.17 (2016).
  Also `RTE (…) on BCM%s`, `Broadcom SDPCMD CDC driver`, `wl%d: Broadcom BCM%s
  802.11 Wireless Controller`. (observed)
- **Provenance:** `evidence/wifi/copied-from.txt` records "identical section,
  analysed as sct01_1401_stock/wifi" — the evidence/decompile was reused from an
  identical section in another image. Confirmed byte-identical: this blob's
  SHA-256 equals the `wsm02_6201_stock/sections/wifi.bin` SHA-256 (verified
  here), so the same WLAN blob is shared across WSM02 firmware revisions and
  across Withings products. (observed)

## 2. bluetooth section — observed

- Size 17 405 bytes, kind `0x100003`, record version `0`,
  SHA-256 `62eeee983b310807f30cada80192891e0e17b98b2cd5ae2f4e26d47fd2348a64`.
- No `decompiled/bluetooth/` directory — correctly treated as a non-code data
  blob (expected per the brief).
- Identity string (`sections/bluetooth.bin`): `BCM4343A1 UART 26 MHz
  wlbga_ref`, with `BRCMcfgS` / `BRCMcfgD` markers — **Broadcom BCM4343A1
  Bluetooth patch/config RAM blob**, UART HCI transport, 26 MHz reference clock.
  (observed)
- **Provenance:** `evidence/bluetooth/copied-from.txt` = "identical section,
  analysed as sct01_1401_stock/bluetooth". **Differs** from the 6201 sibling
  (6201 BT blob = 35 769 bytes, SHA `652005…f36b74`), so the BT blob version is
  tied to the firmware revision, unlike the WLAN blob. (observed)

## 3. Combo chip — inferred

BCM43430 (WLAN, SDIO) + BCM4343 (BT, UART) = a **Cypress/Broadcom BCM4343W-class
combo module**. The host Cortex-M (`02-memory-and-boot.md`) talks WLAN over SDIO
(DHD/SDPCMD CDC) and BT over UART HCI. (inferred from the two blob identity
strings + the host-side `DHD_RTOS`/`BT FW` strings.)

## 4. Analysis scope note

Per the task's "own + unidentifiable" guidance, these are **identified
third-party vendor blobs**, so they are documented at the identity/role level
rather than function-by-function. The 1412 Ghidra-decompiled wifi functions
(`decompiled/wifi/`) are Broadcom WLAN firmware internals and are out of scope
for WSM02-specific reconstruction; they are retained as produced.
