# 05 — Storage: external SPI flash, `fwblk` table, VASISTAS log

Static analysis. Strings observed; layout inferred from them. VAs cited where a
string's offset was resolved (`0x4000` + file offset in `application.bin`).

## Media

An **external SPI flash** part is the main non-volatile store (the internal MCU
flash holds the bootloader + application banks). Evidence (observed):

- `[DBLIB_PORT] Can't open External Flash`, `[FWBLK] Can't open ext. flash`,
  `[FLASHBL] Can't open spi flash`, `Err open flash`, `Cannot open flash`.
- `Erasing content on flash`, `erase flash error`, `Erase firmware section`.

## `dblib` — key/value "information element" (IE) store (observed)

A Withings `dblib` database keyed by numeric IE ids lives in flash:

- Console: `<offset> = 0xAB 123 dblib_0/1/2 fw_0/1 raw_data`, `<id> : IE id,
  decimal`, `<size> : data size, bytes, decimal`, `<datahex> : data, hexadecimal`,
  `byte_write <address> <byte>`.
- `DBLIB_IE_WSM_PRIVATE_MODE` (`No DBLIB_IE_WSM_PRIVATE_MODE, private mode OFF`) —
  a private-mode flag stored as an IE.
- `Element size mismatch id : %d`, `[FWBLK] IE %d not found`,
  `[FWBLK] IE %d size=%d, expected %d`.

So named device settings (serial, keys, private mode, calibration, feature mask)
are IE records. The firmware-block table shares this IE namespace
(`FWBLK_IE_BT`). (inferred)

## `fwblk` — firmware-block table (observed)

A CRC-and-version-checked table in external flash describes the firmware images:

- `[FWBLK] bad ext. table size %d (max %d)`,
  `[FWBLK] ext. table corrupted (crc computed=0x%lx, extracted=0x%lx)`,
  `[FWBLK] Fixed table crc mismatch, or old table`,
  `[FWBLK] unsupported ext. table ver=%d`, `[FWBLK] ext. table not found`.
- Consumed by the bootloader-update (`[FLASHBL]`) and bank-select (`[LWBT]`)
  logic — see `07-firmware-update-and-bootloader.md`.

## VASISTAS — the time-series sample log (observed)

Sleep epoch records (the structure in `04-sensor-and-sleep.md`) are stored in a
sector-based ring in external flash. Diagnostics at VA `0x371FE`–`0x37xxx`:

- Init / geometry: `[VASISTAS] Init, vasistas_size : %d`,
  `[VASISTAS] Nb vasistas = %d, nb/sector: %d`,
  `[VASISTAS] Wasting %d in each sector` (records do not straddle sectors; the
  remainder of each sector is wasted),
  `[VASISTAS][ERR] Rest (%d) > sector_size (%d) !`.
- Ring pointers: `[VASISTAS] Oldest idx %d t %d : Newest idx %d t %d`,
  `[VASISTAS] get_newest-bug 1/2`.
- Iteration/readout: `[VASISTAS_ITER] Sector founded idx %d, timestamp %d`,
  `[VASISTAS_ITER] Whole flash has been checked - No vasistas`,
  `[VASISTAS_ITER] OOR address` / `Adress OOR` (out-of-range guards),
  `[VASISTAS_ITER] Update cache failed`.
- Dump (console): `[VASISTAS] dumping %d vasistas`,
  `[VASISTAS][R] Vasistas %d: idx %d (%p)`, `[VASISTAS] vasistas empty`.

Layout (inferred): a flat array of fixed-size records packed per erase-sector, with
oldest/newest indices forming a wrap-around log; a RAM cache accelerates lookups by
timestamp (`VASISTAS_ITER`). The samples are later uploaded by the Wi-Fi
coprocessor (this MCU has no network path). (inferred)

## Addresses

The code that touches the external flash clusters in the `0x22000`–`0x26000` and
`0x2B000`–`0x2D000` regions of the application (near the `[FWBLK]`, `dblib` and
`[VASISTAS]` string blocks). Specific function addresses are in `functions.md`;
exact per-function roles are **unknown** (stripped). (inferred)
