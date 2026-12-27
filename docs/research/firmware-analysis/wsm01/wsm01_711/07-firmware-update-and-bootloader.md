# 07 — Firmware update and bootloader (wsm01_711_stock)

Static analysis. Offsets are `application.bin` offsets; VA = offset + `0x4000`.
Flow is **inferred** from log strings. (observed strings / inferred flow)

## There is no bootloader *section* in the file

The `bootloader` entry in `sections.json` is a **mis-parse** (0-byte file, SHA-256
of empty input). The real boot/update logic lives inside the application code and
the external SPI flash. See `01-container.md` ("phantom bootloader section").

## Resident bootloader (not in this image)

The application is linked at VA `0x4000` (see `02-memory-and-boot.md`), leaving
VA `0x0`–`0x4000` for a resident/ROM bootloader that is **not contained in this
file**. Its contents and version are **unknown** from this image. The application
reports a bootloader version in its probe reply (`[Bbl_version=%d`, offset
`0x2D664`). (inferred)

## `[FLASHBL]` — internal-bootloader update from external flash (observed)

The application can reflash the internal bootloader from a copy stored in external
SPI flash, located via the `fwblk` table:

| Offset | String |
| --- | --- |
| `0x338F7` | `bootloader_from_external` |
| `0x33949` | `bootloader_from_external: update internal bootloader with the one in external flash` |
| `0x33547` | `[FLASHBL] Bootloader is up to date (fwblk=%lu, current=%d)` |
| `0x335B2` | `[FLASHBL] Update bootloader from version %d to %lu` |
| `0x33647` | `[FLASHBL] Bootloader CRC NOK` / `… CRC OK` |
| `0x33682` | `[FLASHBL] Bootloader version mismatch (ext.table=%lu, bin=%lu)` |
| `0x336C2` | `[FLASHBL] Erase flash error` / `Write flash error` |
| `0x33721` | `FLASHBL] Update failed, the bootloader is now dead :(` |
| `0x33757` | `[FLASHBL] ***** TRY %d *****` |

The update is **CRC-checked** before and after writing, versioned against the
`fwblk` external table, and retried. A failure can brick the device (the "dead"
message). (observed)

## Dual-bank application store (observed)

Separate from the bootloader, DBLIB keeps the application/settings in redundant
banks (ROM / FL1 / FL2) with validate-copy-recover at boot (`[INITDBLIB]`,
`[DBLIB] Recover ROM from Bank%d`). `bank_recover_cnt` (offset `0x2DB54`) counts
recoveries. See `05-storage-vasistas-flash.md`. (observed)

## New-firmware delivery (observed)

Application/coprocessor firmware arrives over the BLE/WPP link:

- `[WPP] Process fw update`, `[WPP] fw type = %d`, `[WPP] fw size = %lu`,
  `[WPP] Update not allowed` (offsets ~`0x2D…`).
- The `[LWBT]` / `FWBLK_IE_BT` machinery selects the current vs other bank for the
  **bluetooth** coprocessor image; `wifi_address` / `wifi_size` locate the
  **wifi** coprocessor image in the same external flash.

No cloud download or TLS is performed on-device; the host app (or the Wi-Fi
coprocessor) delivers the image and the MCU verifies CRCs. (observed / inferred)

## Patchability note (for DexaFix)

DexaFix cannot currently parse or patch this image: WSM01 is not a supported model
and the WSM container header offsets differ from `legacy.go` (see the parser
cross-check in `01-container.md`). A hypothetical WSM01 recipe would need: the
`0x70`-byte header, the three-record table at `0x30`, the application CRC at record
0 / header `0x14`, the wifi-with-2-pad-byte CRC rule, and the whole-file CRC
trailer in the last 4 bytes. (inferred from DexaFix code + these bytes)
