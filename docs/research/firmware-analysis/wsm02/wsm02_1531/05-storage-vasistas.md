# 05 — Storage: external flash and the VASISTAS time-series DB

Static analysis. Strings from `sections/application.bin`.

## 1. Storage medium — observed

- **External (off-chip) flash** holds the measurement database. Strings:
  `[DBLIB_PORT] Can't open External Flash`, `du (flash disk usage)`,
  `1 = FLASH`. (observed)
- Internal flash holds bootloader + application only (`02-memory-and-boot.md`).

## 2. VASISTAS store — observed

"VASISTAS" is Withings' name for its on-device time-series records (seen across
Withings firmware). This image stores sensor/sleep data as VASISTAS entries in a
**banked** database (`DBLIB`):

- Banks: `[dbg][LIVE] Go for move vasistas to MAIN bank.`,
  `Moving vasistas from TMP bank to MAIN bank, starting at %d`,
  `Finished moving vasistas from TMP to MAIN successfully!`,
  `Error while moving vasistas from TMP to MAIN: %d`,
  `%d vasistas in bank %d`, `[DBLIB][ERASEBANK] Bank %d`.
- Two-stage write: data is first pushed to a **TMP** bank, then committed to the
  **MAIN** bank. A per-record queue exists: `vasistas queue full`,
  `trying to push an empty vasistas`, `no vasistas stored : q still not fully
  initialized`. (observed)
- Timestamps: `vasistas timestamp = %d`, `Last vasistas in main bank was created
  at %d: %dh%dm%ds ago`, `Last sleep vas ts = %ld`, `Last raw sleep vas ts =
  %ld`. (observed)
- Debug / console: `dump [block] [ts] [max]: dumps <max> vasistas of <block>
  from timestamp <ts>`, `Computing Vasistas` (off `0x5baac`),
  `[dbg][CM] Pressure events stored!`, `[dbg][CM] Last vasistas sent ts
  stored!`. (observed)

## 3. Erase / maintenance — observed

Console/erase vocabulary: `erase <fw|bl|all>`, `erase_all: erase all vasistas`,
`erase all/firm`, `[DBLIB][ERASEBANK] Bank %d`. So a maintenance command can
wipe the VASISTAS banks or firmware regions. (observed)

## 4. What is stored — observed

The VASISTAS records carry the sleep pipeline output (see `09-sensor-sleep.md`):
pressure events, sleep stage transitions, heart-rate and HRV summaries. Upload to
the cloud consumes the MAIN bank (`[CNLIB] New measures !`, `action=store…data=`;
see `06-network-protocol.md`), and the "last sent timestamp" is persisted so only
new records are uploaded (`Last vasistas sent ts stored!`). (observed strings;
exact record struct layout **unknown** — would require decompiling the DBLIB
read/write functions.)
