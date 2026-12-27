# 05 — Wi-Fi radio section (Broadcom WLAN blob)

The provisional name "wifi" is **confirmed to be a Broadcom 802.11 radio firmware
image**, not host application code. It runs on the Broadcom combo-chip's own CPU
and is loaded by the host's WICED "WWD" driver (`03-architecture.md`). It was
still bulk-decompiled centrally (1411 functions, 1 failed), but its functions are
radio-firmware internals, not the scale's logic.

Identity (all **observed** strings; file offsets into `sections/wifi.bin`):

- `43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart
  Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT
  Ucode Ver: 1043.2079 FWID: 01-f3ac5915` (@0x58c52) — this is the **BCM43430A1**
  ("43430a1") SDIO WLAN firmware, build **7.45.45.17**, dated **2016-06-19**.
- `wl%d: Broadcom BCM%s 802.11 Wireless Controller %s` (@0x4a92a).
- `RTE (%s-%s%s%s) %s on BCM%s r%d @ …MHz` (@0x495c1) — Broadcom **RTE** (the
  radio's RTOS-like runtime).
- `%s: Broadcom SDPCMD CDC driver` (@0x4958f) — the SDIO SDPCM/CDC control path.
- `CLM DATA`, `ClmImport: 1.29.6`, `clmload`, `regrev` (@0x4c358…) — the Country
  Locale Matrix (regulatory) data blob embedded in the image.
- PHY/TSSI tuning tables: `tssiposslope%dg=%d`, `legofdmbw202gpo`, `mcsbw202gpo`,
  `deadman_to=0xffffffff`, etc.
- Security/association helpers: `bsscfg:wpa_auth`, `a_wpa`, WPA1/WPA2 AES/TKIP
  (`wpa2 aes`, `wpa1 tkip aes`).

## Role and relevance

- It implements the 802.11 MAC/PHY, WPA, and a SDIO SDPCM command interface; the
  **host** (application section) drives it via the WICED WWD driver and the `wl …`
  command set (`wl commands:`, IOCTL GET/SET, batching — strings @app 0x6b3f3+).
- It is **byte-identical** to the WBS04 v2231 baseline Wi-Fi resource
  (SHA-256 `a85fe6d9…c2a309af`, size 363805) — see `01-container.md` cross-check.
  So Withings did **not** re-spin the radio blob between v1751 and v2231.
- The identity string `43430a1` and `2016-06-19` date mean the **same BCM43430A1
  7.45.45.17 radio firmware** is shared; nothing WBS04-specific lives here beyond
  the CLM/regulatory data.

## Note

This section is **third-party Broadcom firmware**, not Withings code. One function
(`0x19a98`) failed to decompile — a Ghidra native-payload-cap limit, not a sign of
packing (the blob is a plain radio image). No further analysis of radio internals
was done; they are out of scope for the scale's interoperability behaviour.
