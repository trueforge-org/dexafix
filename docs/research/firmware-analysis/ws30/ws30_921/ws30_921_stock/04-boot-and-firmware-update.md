# Boot and firmware update

All strings in this page are from `evidence/bootloader/bundle.json` and
`evidence/application/bundle.json` (observed); the state-machine shape is
**inferred** from the strings' names and the surrounding CRC-check phrasing,
not traced through decompiled control flow (bootloader functions are all
`FUN_<addr>`, no symbols).

## Bootloader identity

`"[Withings] Bootloader version "` precedes the version number at runtime;
`"[Withings] Compile date : Wed Aug 13 18:10:43 CEST 2014 on
bbrac-Precision-M4600"` is a build-machine stamp baked into the bootloader
image (`sections.json`: bootloader `version: 15`). This is roughly three
years older than the application's own compile stamp (`"[Withings] Compile
date : Thu Sep 7 15:44:02 CEST 2017 on gfa-laptop"`, in `application.bin`),
consistent with a bootloader that is rarely revised relative to the
application.

## Observed boot-mode strings (bootloader)

| Mode | Strings |
| --- | --- |
| `NORMAL_BOOT` | `"NORMAL_BOOT"` |
| `GOLD_BOOT` | `"GOLD_BOOT"`, `"******** GOLD BOOT ********"`, `"GOLD BOOT - Erasing internal flash"`, `"GOLD BOOT - Flashing firmware"`, `"GOLD BOOT - Ready to boot"` |
| `UPDATE_BOOT_1` / `UPDATE_BOOT_2` | `"UPDATE_BOOT_1"`/`"UPDATE_BOOT_2"`, `"******** UPDATE BOOT 1 ********"`/`"…2…"`, `"UPDATE BOOT - CRC failed"`, `"UPDATE BOOT - Erasing internal flash"`, `"UPDATE BOOT - Flashing firmware"`, `"UPDATE BOOT - Ready to boot"` |
| `DEFAULT_BOOT` | `"DEFAULT_BOOT"` |
| First-boot marker | `"******** FIRST BOOT ********"` |
| Generic hello/trace | `"BOOTHELLO"` |

**Inferred boot decision flow** (from the strings' own vocabulary, not from
traced branches):

1. On reset, the bootloader logs `BOOTHELLO` and determines which mode to
   run (`NORMAL_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`, or
   `DEFAULT_BOOT`), evidently from some persisted boot-request state — the
   mechanism that stores this request (a flash flag, a backup register, an
   RTC scratch word) was **not identified**.
2. `UPDATE_BOOT_1`/`UPDATE_BOOT_2` each correspond to one of **two**
   externally-staged firmware images; the bootloader calls them "smallest
   fw" and "biggest fw" (`"CRC 1 mismatch (smallest fw)"`, `"CRC 1 Ok
   (smallest fw)"`, `"CRC 2 mismatch (biggset fw)"` [sic — a vendor typo
   preserved verbatim], `"CRC 2 OK (biggest firmware)"`) and checks each
   independently (`"[CRC EXTERNAL FW1 CHECKING] "`, `"[CRC EXTERNAL FW2
   CHECKING] "`, `"[CRC EXTERNAL FW CHECKING] unsupported"`,
   `"@[CRC INTERNAL FW CHECKING]"`) before erasing and flashing internal
   flash (`"INTERNAL FLASH WRITING error"`, `"INTERNAL FLASH COMPARING
   error"`).
3. `GOLD_BOOT` is a separate, factory-recovery path: `"[GET GOLD] Getting
   firmwares info"`, `"[GET GOLD] Choosing firmware"`, `"[GET GOLD] Update
   boot 1"`/`"Update boot 2"`, `"[GET GOLD] No gold Update boot 1"`/`"2"` —
   i.e. the gold path can itself choose between the two update slots, or
   report that neither is a valid "gold" (factory baseline) image.
4. Explicit error/edge strings: `"FIRMWARE ISSUE"`, `"INVALID FW SIZE"`,
   `"Blank/corrupted area"`, `"Cannot open flash"`, `"CRC not calculated, no
   external CRC !"`, `"skip CRC 1 (smallest fw), invalid size"`, `"skip CRC
   1 (biggest fw), invalid size)"` (note: `"biggset"`/stray `)` are the
   vendor's own typos, preserved verbatim as **data**, not corrected).
5. `Unknown mode` is the fallback when none of the above apply.

## Application-side firmware staging (separate from the bootloader's two slots)

`application.bin` carries its own, apparently independent firmware-update
machinery, named around a "firmware block" (`FWBLK`) table read from
external flash:

- `"update_state: check external flash firmware block status"`
- `"bootloader_from_external: update internal bootloader with the one in
  external flash"`
- `"[FWBLK] ext. table not found"`, `"[FWBLK] ext. table corrupted (crc
  computed=0x%lx, extracted=0x%lx)"`, `"[FWBLK] bad ext. table size %d (max
  %d)"`, `"[FWBLK] unsupported ext. table ver=%d"`, `"[FWBLK] IE %d not
  found"`, `"[FWBLK] Error: IE %d size=%d, expected %d"`, `"[FWBLK] Fixed
  table crc mismatch, or old table (crc computed=0x%lx, extracted=0x%lx)"`
- `"[DHD_RTOS] Firmware block %x : OK "` / `"CORRUPTED"`, `"[DHD_RTOS]
  FWBLK_IE_WIFI not found (take current_bank)"` / `"(take other_bank)"`,
  `"[DHD_RTOS] fwblk_init error (take current_bank)"` / `"(take
  other_bank)"`
- `"[CNLIB] Firmware uptodate"` — a connectivity-library check that
  evidently decides whether a sync is also a firmware-check opportunity

This "IE" (information-element) table with a `FWBLK_IE_WIFI` entry and a
current/other "bank" concept reads as the mechanism that stages the
**Wi-Fi radio's own firmware** (`sections/wifi.bin`'s payload) for
re-flashing from external flash, independent of the bootloader's two
"smallest fw"/"biggest fw" slots, which more likely hold **candidate whole
application images**. **Whether these are the same two external-flash
regions described from two different code paths, or genuinely separate
storage, was not confirmed** — recorded as an open question in
[`README.md`](README.md).

## Relationship to the container's own update path

None of this bootloader/application machinery is the same thing as the
*delivery* mechanism DexaFix's own `pkg/yow/patch`/`tools/yowfirmware`
exercises: that is the **container-file** format checked in
[`01-container.md`](01-container.md), which Withings serves as a whole new
`.bin` over HTTP from a CDN (`pkg/yow/profile/firmware.go`:
`http://cdnfw.withings.net/wbs03/wbs03_921_dR7wKb.bin`) during the device's
own `/once` → `/session` sync exchange (`docs/developer/23-yow-firmware-discovery.md`
§"Fetch the image from the model's CDN URL"). What this page documents is
what the **scale itself** does once it has that new container image in hand
— split it back into application/radio/bootloader pieces and stage them
through the mechanisms above.
