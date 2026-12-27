# 04 — Bootloader and firmware update

Static analysis. Bootloader strings from `sections/bootloader.bin` (load base
`0x0`, 16 384 bytes, 90 functions all decompiled). Application update strings
from `sections/application.bin`.

## 1. Bootloader — observed

- Version `4` (header record-3 `detail`). Build date string
  `2017-06-21 16:24:45+02:00 on 8zk5k72-dvi` (file off ~`0x10` region of
  strings). (observed)
- Cortex-M fault dumper: `CFSR = %08x`, `BFAR = %08x`, `AFSR = %08x`,
  `%-5s= %08x` — prints fault registers on a hard fault. (observed)
- Boot banner `BOOTHELLO` (off `0x2730`), `DEFAULT_BOOT` (off `0x2960`).
- **Integrity gate before boot** (observed strings):
  - `[CRC] INTERNAL FW CHECKING` (off `0x2AF7`) — validates the application in
    internal flash.
  - `[CRC] EXTERNAL FW1 CHECKING` (off `0x2A80`), `[CRC] EXTERNAL FW2 CHECKING`,
    `[CRC] EXTERNAL FW UNSUPPORTED`, `[CRC] no external CRC !` — validates
    firmware image(s) staged in external flash.
  - Result strings: `CRC 1 OK` / `CRC 1 mismatch` / `CRC 1 invalid size`,
    `CRC 2 OK` / `CRC 2 mismatch` / `CRC 2 invalid size`, `CRC Ok`,
    `CRC Mismatch !`, `Blank/corrupted area`, `CRC total %x, crc_ok %d`.
  - `dc_dc` (power-rail control string) — the bootloader also touches a DC-DC
    regulator before jumping. (observed; purpose inferred)

Inference: on reset the bootloader CRC-checks the internal application; if an
external staged image is present and valid it is a pending update to install;
otherwise it `DEFAULT_BOOT`s the current application at `0x4000` → `0x1981C`
(`02-memory-and-boot.md`). The exact install/copy routine is in an unnamed
bootloader function. (inferred)

## 2. Update download path (application side) — observed

The application fetches and stages new firmware over Wi-Fi/HTTPS:

- State machine: `CM_STATE_WIFI_UPDATE`, `[CONNECTIVITY] DO_UPDATE START`,
  `[CONNECTIVITY] DO_UPDATE STOP`, `[CNLIB] Update Alarm Set`.
- Download: `Could not download firmware`, `Download_resource is aborted;
  terminating after %lu iterations`, `CRC total %x, crc_ok %d`.
- Reboot to apply: `DISCONNECT_AND_REBOOT_EVT`, `[EVT] Disconnect and reboot`,
  `[EVT] Reboot`, `[BT_UP] Disconnect and reboot!`.
- Reboot reason enum (observed): `<reason>: user_request=0x01,
  device_request=0x02, firmware_update=0x03`.

The downloaded image is the same legacy container validated in
`01-container.md` (whole-file CRC + per-section CRC). (inferred — the CRC
vocabulary matches the container scheme.)

## 3. Bluetooth co-processor update — observed

A dedicated path updates the BCM4343 BT firmware (the `bluetooth` blob):

- `bt_update`, `BT Update`, `[BT_UPDATE] Thread init` / `Thread done`,
  `[BT_UP] Update started %d`, `[BT_UP] Update already started`,
  `[DHD_RTOS] ERROR BT FW KO` (BT firmware load failure).

So the host streams the BT blob into the combo chip at boot/update; a mismatch
is logged as `BT FW KO`. (observed strings; flow inferred)

## 4. Factory / provisioning state — observed

Console commands for the manufacturing/setup state:

- `device_setup get_factory_state` / `set_factory_state <state>`,
  `factory_state get` — "return 0 if factory state OFF (already installed) or 1
  for factory state ON (not installed yet)". (observed)

These mark whether the device has completed first-install provisioning.
