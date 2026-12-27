# Notable strings

All offsets are **section-relative** (i.e. relative to the start of `sections/<name>.bin`), from
directly re-reading each raw section file (`strings -n 6` plus explicit Python byte search), not
from the noisy raw `evidence/*/007-list_strings.json`/`001-inspect_file_strings.json` collections
(those decode many in-code immediate/branch byte sequences as "strings" inside executable
regions too). Add the section's `start` from `01-container.md` to get the whole-file offset.

## application.bin (start `0x84` in the container)

| Section offset | Whole-file offset | String | Subsystem doc |
| --- | --- | --- | --- |
| `0x64984` | `0x64a08` | `LCD_ST7567A` | `08-measurement-display-power.md` |
| `0x64990` | `0x64a14` | `LCD_UC1601` | `08-measurement-display-power.md` |
| `0x6527d` | `0x65301` | `WPP_CMD_ACCOUNT_SECRET_SET` | `07-bluetooth-wpp.md` |
| `0x679ce` | `0x67a52` | `[verify_cert] rootca only CA` | `06-tls.md` |
| `0x6bdf1` | `0x6be75` | `muscle` (single, isolated hit — see `08-measurement-display-power.md`) | `08-measurement-display-power.md` |
| `0x6c1f6` | `0x6c27a` | `CALIBRATION` | `08-measurement-display-power.md` |
| `0x6c23f` | `0x6c2c3` | `CALIB 100 TM` | `08-measurement-display-power.md` |
| `0x6c45b` | `0x6c4df` | `shell>` | `03-architecture.md`, `08-measurement-display-power.md` |
| `0x6cbb2` | `0x6cc36` | `weight_kg[%d]=` | `08-measurement-display-power.md` |
| `0x6ceb8` | `0x6cf3c` | `go in VLLS standby mode for X seconds : ...` | `08-measurement-display-power.md` (NXP Kinetis power-mode name clue) |
| `0x70706` | `0x7078a` | `ws.withings.net` | `05-network-protocol.md` |
| `0x70ab3` | `0x70b37` | `[WS] __WsLib_Once` | `05-network-protocol.md` (login/"once" hash) |
| `0x70b0d` | `0x70b91` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1` | `05-network-protocol.md` |
| `0x7248c` | `0x72510` | `TLS 1.3, client CertificateVerify` | `06-tls.md` |

Additional strings referenced by multiple docs, each already quoted with surrounding context
there, are not re-tabulated here to avoid duplication: the full `WPP_CMD_*` set
(`07-bluetooth-wpp.md`), the `action=`/`[WS]`/`HTTPS_CLIENT` set (`05-network-protocol.md`), the
bootloader/update strings reused from the application side (`CHUNKED_UPDATE`, `FLASH FIRMWARE`,
`04-boot-and-update.md`), and the shell help-text command list (`03-architecture.md`,
`08-measurement-display-power.md`).

**Absent compared to `wbs04_2231_stock`** (checked verbatim, not found): `fat_mass=%d,
muscle_mass=%d, bone_mass=%d, hydration=%d, sum=%d, weight=%d` and the `calc <sex> <mod_z>
<weight> <size> <age> <mode> <version>` shell command — see `03-architecture.md` and
`08-measurement-display-power.md` for the "weight-only model" interpretation.

Build stamp: `"2021-09-24 10:47:31+02:00 on gcolin-laptop"` — application build timestamp and
builder host name (a developer's laptop name, left in by the compiler/build script; not a secret,
recorded here only as a dating clue, matching firmware version 1181). Note this is the same build
host, and nearly the same timestamp, as `wbs04_2231_stock`'s application build stamp
(`"2021-09-24 10:43:02+02:00 on gcolin-laptop"`, 4 minutes 29 seconds earlier) — strong evidence
both firmwares were built back-to-back from the same source tree in one release/build session.

## wifi.bin (start `0x757b4`) — byte-identical to `wbs04_2231_stock/wifi.bin`

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x58c52` | `0xce406` | `43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart` |
| `0x58caf` | `0xce463` | `Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915` |
| `0x49565` | `0xbed19` | `GSPI Dword Mode enabled` |

See `09-wifi-bluetooth-coprocessors.md` for interpretation; the rest of this section's visible
strings are Broadcom driver IOVar names shared with the application's own Wi-Fi strings
(`05-network-protocol.md`) and are not re-listed.

## bluetooth.bin (start `0xce4d4`) — byte-identical to `wbs04_2231_stock/bluetooth.bin`

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x62` | `0xce536` | `0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119` |

This is essentially the only plaintext string in the section (see
`09-wifi-bluetooth-coprocessors.md`). Note the `WSM02` board id names a different Withings scale
model (WS-50) — this blob is a shared/vendored artifact, not WBS06-specific.

## bootloader.bin (start `0xd7090`)

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x29b0` | `0xd9a40` | `BOOTHELLO` |
| `0x29d8` | `0xd9a68` | `[Withings] Bootloader version : %d` |
| `0x29fc` | `0xd9a8c` | `[Withings] Compile info : 2018-11-27 17:51:39+01:00 on laptop-GCO` |

The states `DEFAULT_BOOT`, `NORMAL_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2` and their
banner/error strings (`"GOLD BOOT - Erasing internal flash"`, `"UPDATE BOOT - CRC failed"`, …) are
already quoted in full in `04-boot-and-update.md` and not re-tabulated here. This bootloader's
build (`2018-11-27 17:51:39+01:00`) is 20 minutes after `wbs04_2231_stock`'s bootloader build
(`2018-11-27 17:31:50+01:00`), same build host (`laptop-GCO`) — same release batch.
