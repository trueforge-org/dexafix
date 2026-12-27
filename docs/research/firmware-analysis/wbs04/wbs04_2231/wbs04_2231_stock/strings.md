# Notable strings

All offsets are **section-relative** (i.e. relative to the start of `sections/<name>.bin`), from
directly re-reading each raw section file (`strings -n 4..6` plus explicit byte search), not from
the noisy raw `evidence/*/007-list_strings.json` collection (that collection also decodes many
in-code immediate/branch byte sequences as "strings" inside executable regions — see note at the
end). Add the section's `start` from `01-container.md` to get the whole-file offset.

## application.bin (start `0x84` in the container)

| Section offset | Whole-file offset | String | Subsystem doc |
| --- | --- | --- | --- |
| `0x746fe` | `0x74782` | `fat_mass=%d, muscle_mass=%d, bone_mass=%d, hydration=%d, sum=%d, weight=%d` | `08-measurement-display-power.md` |
| `0x74d43` | `0x74dc7` | `LCD_ST7567A` | `08-measurement-display-power.md` |
| `0x74d4f` | `0x74dd3` | `LCD_UC1601` | `08-measurement-display-power.md` |
| `0x75670` | `0x756f4` | `WPP_CMD_ACCOUNT_SECRET_SET` | `07-bluetooth-wpp.md` |
| `0x77ca5` | `0x77d29` | `CM_ERROR_BATTERY` | `08-measurement-display-power.md`, `04-boot-and-update.md` |
| `0x78235` | `0x782b9` | `[verify_cert] rootca only CA` | `06-tls.md` |
| `0x7e04c` | `0x7e0d0` | `shell>` | `03-architecture.md`, `08-measurement-display-power.md` |
| `0x7eba1` | `0x7ec25` | `go in VLLS standby mode for X seconds` | `08-measurement-display-power.md` (NXP Kinetis power-mode name clue) |
| `0x82a52` | `0x82ad6` | `ws.withings.net` | `05-network-protocol.md` |
| `0x83050` | `0x830d4` | `[WS] __WsLib_Once` | `05-network-protocol.md` (login/"once" hash) |
| `0x830aa` | `0x8312e` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1` | `05-network-protocol.md` |
| `0x84a60` | `0x84ae4` | `TLS 1.3, client CertificateVerify` | `06-tls.md` |

Additional strings referenced by multiple docs, each already quoted with surrounding context
there, are not re-tabulated here to avoid duplication: the full `WPP_CMD_*` set
(`07-bluetooth-wpp.md`), the `action=`/`[WS]`/`Https_client` set (`05-network-protocol.md`), the
bootloader/update strings reused from the application side (`CHUNKED_UPDATE`, `FLASH FIRMWARE`,
`update bootloader_from_external`, `04-boot-and-update.md`), and the shell help-text command
list (`03-architecture.md`, `08-measurement-display-power.md`).

Build stamp: `"2021-09-24 10:43:02+02:00 on gcolin-laptop"` — application build timestamp and
builder host name (a developer's laptop name, left in by the compiler/build script; not a secret,
recorded here only as a dating clue, matching firmware version 2231).

## wifi.bin (start `0x880bc`)

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x58c52` | `0xe0d0e` | `43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart` |
| `0x58caf` | `0xe0d6b` | `Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915` |
| `0x49565` | `0xd1621` | `GSPI Dword Mode enabled` |

See `09-wifi-bluetooth-coprocessors.md` for interpretation; the rest of this section's visible
strings are Broadcom driver IOVar names shared with the application's own Wi-Fi strings
(`05-network-protocol.md`) and are not re-listed.

## bluetooth.bin (start `0xe0ddc`)

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x63` | `0xe0e3f` | `0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119` |

This is essentially the only plaintext string in the section (see `09-wifi-bluetooth-coprocessors.md`).

## bootloader.bin (start `0xe9998`)

| Section offset | Whole-file offset | String |
| --- | --- | --- |
| `0x2a60` | `0xec3f8` | `BOOTHELLO` |
| `0x2a88` | `0xec420` | `[Withings] Bootloader version : %d` |
| `0x2aac` | `0xec444` | `[Withings] Compile info : 2018-11-27 17:31:50+01:00 on laptop-GCO` |
| `0x2c59` | `0xec5f1` | `UPDATE_BOOT_1` |
| `0x2c77` | `0xec60f` | `GOLD_BOOT` |

See `04-boot-and-update.md` for the full boot-state-machine string set.

## Note on `evidence/*/007-list_strings.json` / `001-inspect_file_strings.json`

Those files enumerate every ≥4-byte run of printable bytes found anywhere in each section,
**including inside executable Thumb code** (immediate operands, branch displacements, and literal
pool constants that happen to decode as ASCII) — for example the `application` evidence lists
thousands of 4–7-byte "strings" like `F0F9FR`, `"2KR`, `BF9F` that are Thumb instruction bytes,
not text. The curated table above was produced by re-reading the raw section files with a longer
minimum length and manual filtering for recognisable words, which is why its offsets (and some of
its content) do not appear verbatim in those JSON files' `strings` arrays — the underlying bytes
are the same artifact, just filtered differently. Anything quoted in this document or the
subsystem pages was independently re-confirmed by finding its literal byte sequence at the stated
offset in `sections/<name>.bin`, not merely copied from the JSON.

## Prompt-injection note

No embedded string in any section asked the reviewer to take any action (run/fetch/install/send);
none were found that even superficially resemble such an instruction. Nothing to report under the
brief's "treat as data" rule beyond this confirmation.
