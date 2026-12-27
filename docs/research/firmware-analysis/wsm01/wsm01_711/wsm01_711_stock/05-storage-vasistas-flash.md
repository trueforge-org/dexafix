# 05 — Storage: DBLIB banks, VASISTAS log, external flash (wsm01_711_stock)

Static analysis. Offsets are `application.bin` offsets; VA = offset + `0x4000`.
Roles are **inferred** from log strings; byte layouts of the on-flash structures
are **not** reconstructed (no symbols). (observed strings / inferred structure)

## DBLIB — dual-bank persistent store (observed)

A key/value-style persistent database kept in redundant banks, validated and
self-healing at boot:

| Offset | String |
| --- | --- |
| `0x329DF` | `[INITDBLIB] default bank valid` / `… invalid` |
| `0x32A1F` | `[INITDBLIB] bank1 valid` / `bank1 invalid` |
| `0x32A51` | `[INITDBLIB] bank2 valid` / `bank2 invalid` |
| `0x32ABD` | `[INITDBLIB] Copying Bank2 on Bank1` |
| `0x32B16` | `[INITDBLIB] Copying Bank1 on Bank2` |
| `0x32AE0` | `[INITDBLIB] Emptying Bank1` / `Emptying Bank2` |
| `0x32B39` | `[INITDBLIB] Bank courante: %d, Addresse: 0x%x, taille 0x%x` |
| `0x32961` | `[DBLIB] Recover ROM from Bank%d` |
| `0x32C3C` | `[DBLIB][ERASEBANK] Bank %d` |
| `0x32DFA` | `<bank> : curbank=-1, rom=DBLIB_BANK_DEFAULT, bank1=DBLIB_BANK_FL1, bank2=DBLIB_BANK_FL2` |

So there are three logical banks — a **default/ROM** bank plus **FL1** and **FL2**
flash banks — with copy/recover/erase operations for wear and corruption
recovery. User settings and the user profile live here (`[USER] Get user from
dblib`, offset `0x2D2E2`; `erase_all_settings`, offset `0x2DA56`). (observed)

## VASISTAS — time-series sensor log (observed)

"VASISTAS" is Withings' generic measurement-record format. The device stores
per-epoch records and serves ranges over WPP:

| Offset | String |
| --- | --- |
| `0x2C2BA` | `Computing Vasistas` |
| `0x2DE9A` | `[WPP] VASISTAS_GET : Start_time %d Max %d` |
| `0x2DF2A` | `[WPP] vasistas get: from <%lu> max %d` |
| `0x31556` | `wpp_unpack_wsm_vasistas_get` |

Record variants appear in the WPP `packsize` asserts (offsets `0x2E37A`+):
`wam_vasistas_get/head/duration/awake/walk/run/sleep/sleep_dbg/met_cal`,
`wsm_vasistas_get`, `wsm_vasistas_general` / `…_general_v2`. These are the
sleep/activity record kinds the mat emits. (observed; field layout unknown)

## External SPI flash and the `fwblk` table (observed)

Firmware images and the bootloader copy live in an off-chip SPI flash indexed by
a `fwblk` table:

| Offset | String |
| --- | --- |
| `0x33627` | `[FLASHBL] Can't open spi flash` |
| `0x334FD` | `[FLASHBL] Can't read ext. table` |
| `0x33815` | `%sversion=%d` / `%swifi_address=0x%08X` / `%swifi_size=0x%08X` |
| `0x31F6B` | `[LWBT] fwblk_init error (take current_bank)` |
| `0x31F97` | `[LWBT] FWBLK_IE_BT not found (take current_bank)` |

The `wifi_address` / `wifi_size` keys are how the **wifi coprocessor image** is
located and loaded (see `08-wifi-coprocessor.md`); `FWBLK_IE_BT` locates the
**bluetooth** image. The `[FLASHBL]` paths read/verify/erase/write this flash for
bootloader updates (see `07-firmware-update-and-bootloader.md`). (observed)

## Not reconstructed (unknown)

- The on-flash record and bank header byte layouts.
- SPI flash part, capacity and sector size.
- Whether any stored data is encrypted (no crypto strings in the application;
  `user_secret` / `wpakey` WPP fields exist but their storage form is unknown).
