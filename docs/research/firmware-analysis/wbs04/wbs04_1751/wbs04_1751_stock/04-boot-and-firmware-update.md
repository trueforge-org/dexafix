# 04 — Boot, firmware update and storage

App addresses = file offset + 0x4000. All strings **observed**; control flow
**inferred** (functions are stripped).

## Boot

1. Reset enters the **bootloader** at 0x0 (reset handler 0xB28, `02-memory-and-boot.md`).
2. The bootloader validates/sets VTOR and jumps to the **application** vector
   table at 0x4000; the application reset handler is 0x1A050.
3. The application starts FreeRTOS and `------> ENTERING MAINTASK <-------`
   (@app 0x6e835 region). `WEIGHT BOOT %d` (0x6e9c8) and `Start weight` mark the
   measurement subsystem coming up.

The bootloader (16 KiB, 82 functions) is tiny and holds no readable ASCII strings
(164 short byte-runs only). Its role (vector relocation + jump, possibly an update
applier) is **inferred** from size/placement; details were not traced.

## Internal flash (IFLASH)

Self-programming of internal flash is done by an `iflash` subsystem (strings @app
~0x6d302–0x6d4f2):

- `iflash <cmds>` — a console command group.
- `[IFLASH] Offset + length > MCU_FLASH_SIZE` / `Offset + size > MCU_FLASH_SIZE` —
  bounds checks against the (unknown-valued) `MCU_FLASH_SIZE`.
- `[IFLASH] BL erase forbidden` — the bootloader region is **write-protected**
  from the application.
- `[IFLASH] Erase firmware section`, `Erase internal flash error`, `First Write
  flash error -%d-`, `Successfuly writing 0x%x at 0x%x` — erase/write primitives.

## External flash + DBLIB key-value store (observed)

Persistent data lives in an **external flash** part behind a "DBLIB" layer
(strings @app ~0x78xxx and DBLIB_PORT region):

- `[DBLIB_PORT] Can't open External Flash` — external flash device.
- Banks: `dblib_0`, `dblib_1`, `dblib_2`, `fw_0`, `fw_1`, `raw_data`
  (`<offset> = 0xAB 123 dblib_0/1/2 fw_0/1 raw_data`).
- Bank operations: `[DBLIB][ERASEBANK] Bank %d`, `[DBLIB_PORT][COPYBANKTOBANK]`,
  `[DBLIB] Addr OOR during copy block`, `[DBLIB] Recover error %d`,
  `DbLib_init already done`.
- Record classes ("IE" = info element): `DBLIB_IE_USERS` (`[WS] Adding
  DBLIB_IE_USERS`, `[WS] Change in DBLIB_IE_USERS`), `DBLIB_IE_LAST_CNX`.

`fw_0`/`fw_1` are the two firmware **staging banks**; `dblib_0/1/2` hold config
and the user roster; `raw_data` buffers measurements.

## Firmware update flow (inferred)

Two delivery paths, both staging into external-flash `fw_*` banks and rebooting:

### Cloud (Wi-Fi) update

- The cloud login reports the running version: `action=new&auth=%s&hash=%s&mfgid=%d&
  currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t`
  (@app 0x7c61a) and `get_firmware_version=%d` (0x70de9).
- Resources (incl. firmware) are fetched with a `download_resource` routine:
  `Could not download firmware` (0x6a179), `Fatal error: download_resource doesn't
  exist / cannot load with invalid size / cannot allocate buffer`,
  `Download_resource is aborted; terminating after %lu iterations` (0x69f56…).
- `Version mismatch, please upgrade. Got %d, expected %d or 1` (0x672a6) gates
  acceptance.

### Bluetooth update

- `[BT_UP] Update started %d` (0x72862), `[BT_UP] Disconnect and reboot!`
  (0x72835) — an image pushed over the WPP/iAP BT link (the companion app),
  applied then rebooted.

### Bootloader self-update

A dedicated path updates the bootloader from external flash:
`bootloader_from_external` (@app 0x752c5) with help text `update
bootloader_from_external: update internal bootloader with the one in external
flash` (@0x750a0). So a new bootloader can be staged in external flash and written
into the protected 0x0–0x4000 region by a trusted routine (the app itself cannot
erase the BL region — `[IFLASH] BL erase forbidden`).

The code that verifies an update image's integrity before swap was **not traced**
(unknown). The container-level integrity scheme is the CRC-32 set in
`01-container.md`.
