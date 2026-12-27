# Boot, storage and firmware update — `sct01_1401_stock`

Observed from bootloader + application strings; mechanism **inferred**.

## Bootloader (section 3, 16 KiB, version 10)

See `02-memory-and-boot.md` for the boot-mode state machine (`FIRST/UPDATE/GOLD/
NORMAL/DEFAULT_BOOT`). The bootloader:

- Validates and jumps to the application at `0x4000` on a normal boot.
- On update: selects an external-flash bank, CRC-checks the staged image
  (`UPDATE BOOT - CRC failed`), erases and reflashes internal flash
  (`UPDATE BOOT - Erasing internal flash` / `Flashing firmware`), then boots.
- `GOLD BOOT` reflashes a factory "gold" image (recovery).
- Reads/repairs `mfgid` (`mfgid corrupted`, `mfgid write error`) — the per-unit
  manufacturing identity.
- Brings up `iqs213`, `tpa_ldo`, `bat_measure` early (minimal UI / battery gate
  before the app).

External-flash CRC note: the bootloader string `[CRC] EXTERNAL FW UNSUPPORTED`
and `[FWBLK] unsupported ext. table ver=%d` show the staged-image container
("fwblk" / external table) is versioned and validated before flashing.

## Storage layout — external SPI flash (`DBLIB`)

Observed console help and `DBLIB` strings (`strings.md`):

- Banks: `curbank=-1, rom=0, bank1=1, bank2=2` and firmware slots `fw_0`, `fw_1`
  — an **A/B firmware bank** scheme plus a `rom` (gold) slot.
- Databases: `dblib_0`, `dblib_1`, `dblib_2`, and `raw_data`.
- Operations: `COPYBANKTOBANK`, `ERASEBANK`, bounds checks (`Addr OOR`),
  recovery (`[DBLIB] Recover error`, `bank_recover_cnt`, `Dblib corrupted`).

**Inferred**: the external flash holds the staged firmware image(s) for the
bootloader's A/B update, plus a small on-device database of stored
measurements/backups (`[CM] ... stored !` for measures, battery, boot-trace, RAM
backup) that are uploaded to the cloud when connectivity is available.

## Firmware-update check (cloud side)

Observed application strings tie the update flow to the Withings cloud:

- Firmware-check request template:
  `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t`
  — sends the current firmware version (`currentfw`), the per-unit `mfgid`, an
  auth hash and the battery level, asks the backend what to do.
- `[CNLIB] Firmware uptodate`, `Could not download firmware`,
  `get_firmware_version=%d`, `bl_version=%d`, `FIRMWARE 1: ` / `FIRMWARE 2: `.
- A version-compatibility guard: `Version mismatch, please upgrade. Got %d,
  expected %d or 1`.

**Inferred** flow: the app checks in with the backend (over HTTPS, see
`05-cloud-protocol.md`), downloads a new image to an external-flash bank if one
is offered, then reboots into the bootloader's `UPDATE_BOOT` path to apply it.
The backend-host side is the same `ws.withings.net` endpoint used for sync.

## Unknowns

- Exact external-flash offsets/sizes of each bank and database region.
- The `auth`/`hash` construction in the `action=new` firmware request (fields and
  salt) — not traced to a specific function.
- Whether firmware images are signed beyond the CRC/`fwblk` table check (no
  signature-verification string was found; **unknown**, not "unsigned").
