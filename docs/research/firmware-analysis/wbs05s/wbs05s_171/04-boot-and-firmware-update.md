# Boot and firmware-update path

Status: **inferred from strings**; no function in the decompiled set could
be attributed to this logic (see the coverage-gap note in
`02-memory-and-boot.md` — every bootloader string quoted below sits above
the highest address Ghidra turned into a function, `0x8002d08`; the
bootloader section ends at `0x8004000`).

## Two-stage boot

1. **Bootloader** (`bl` container section, flash `0x8000000`–`0x8003FFF`,
   version `8` per both the container header and its own
   `[Withings] Bootloader version : %d` string) runs first, reset handler at
   `0x8000918` (see `02-memory-and-boot.md` for its seven-call init chain).
2. It decides a **boot mode** — the exact persisted values are `FIRST_BOOT`,
   `NORMAL_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`, `DEFAULT_BOOT`, printed
   through `'Rebooting to mode <%s>\n'` with `'UNKNOWN'` as a fallback label
   — and either continues straight into the application at `0x8004000`
   (**inferred**: nothing else is mapped there) or performs an update.

## Update sequence (inferred order, from the string set)

| Step | String evidence |
| --- | --- |
| Open the staging copy on external flash | `"[BL] Can't open ext. flash\n"` (`0x8002fa7`), `"[FW] Can't open ext. flash\n"` (`0x8003114`) |
| Compare staged vs. running version | `"[BL] Version mismatch (ext.table=%u, bin=%u)\n"` (`0x8002fc3`), `"[BL] Version OK\n"` (`0x8002ff1`), `"[FW] Same as internal\n"` (`0x8003033`) — i.e. a no-op path exists when the staged image is identical to what is already installed |
| CRC-verify the staged image | `"CRC OK\n"` (`0x8003007`), `"[BL] CRC NOK\n"` (`0x800300f`), `"[CRC] FWBLK%d CRC %s\n"` (`0x8003052`), `"[CRC] Internal vs FWBLK%d\n"` (`0x8003068`), `"[CRC] Match FWBLK%d: %s\n"` (`0x8003087`) |
| Check available space / boot mode sanity | `"[FW] WRONG BOOT MODE\n"` (`0x80030a3`), `"[FW] AVAILABLE APP SPACE TOO SMALL\n"` (`0x80030b9`) |
| Erase and flash internal flash | `"[FW] Erasing internal flash: %08x/%08x\n"` (`0x80030dd`), `"[FW] Flashing\n"` (`0x8003105`), `"[BL] Flashing\n"` (`0x8003197`) |
| Verify the write | `"[FW] INTERNAL FLASH WRITING error\n"` (`0x8003130`), `"[FW] INTERNAL FLASH COMPARING error\n"` (`0x8003153`), `"[FW] UPDATE BOOT CRC Failed\n"` (`0x800317a`) |
| External-table bookkeeping | `"[FWBLK] Can't open ext. flash\n"`, `"error: exttable_data is NULL\n"`, `"[FWBLK] ext. table corrupted (crc computed=0x%x, extracted=0x%x)\n"`, `"error: fwblk_ptr is NULL\n"`, `"[FWBLK] unsupported ext. table ver=%d\n"` (`0x800337a`–`0x8003413`) — a small external "FWBLK" table tracks one or more staged firmware blocks on the external flash chip, separately from the DbLib store in `application` (see `05-storage-and-flash.md`) |

This is **inferred** to mean: new firmware is downloaded by the application
over the cloud protocol (see `08-withings-cloud-protocol.md`, `mhd_download_firmware`,
`"Firmware downloaded"`) and staged on an external SPI/QSPI flash chip; on
the next reboot into an update boot mode, the bootloader reads a small
"ext. table" describing the staged block(s), checks versions and CRCs, and
only then erases and rewrites the internal flash holding `application`
(and/or `bl` itself — the bootloader's own version-mismatch check runs on
"ext.table" vs. "bin", so the bootloader can plausibly update itself too,
though this was not confirmed function-by-function).

## Connection-manager gating (application side, inferred)

The `application` section's Connection Manager shell command documents the
same idea from the application's point of view
(`'Connection Manager Shell Command\n\nUsage:\n  wifi <wifi_sync_flags>\n…'`,
`0x8068b48`): a sync with the cloud carries a bitmask of flags including
`0x01 (allow update)`, and separate `wifi_no_update`/`wifi_update`
sub-commands exist to force or suppress firmware updates independent of
that bitmask. A battery gate exists too: `"[CM] Battery too low for
update!\n"` (`0x8068577`) / `CM_ERROR_BATTERY` (`0x8068a25`).

## Fault handling (bootloader, observed)

Cortex-M hard-fault/NMI diagnostics are present and print the standard
fault-status registers: `UNHANDLED NMI EXCEPTION`, `default_isr entered
ICSR=0x%08x`, `[Hard fault handler: %p]`, `BFAR = %08x`, `CFSR = %08x`,
`HFSR = %08x`, `DFSR = %08x`, `AFSR = %08x`, `SP   = %08x`
(`0x8003258`–`0x80032fa`). **Inferred**: a genuine fault during boot is at
least logged (over UART, see `11-uart-console-and-power.md`) rather than
silently resetting, though whether it also forces a fallback boot mode was
not traced.

## Build provenance (observed)

The bootloader carries its own build-host string,
`"2023-01-17 15:27:09+01:00 on vhubert-Withings"` (`0x8003fb8`) — a literal
build timestamp and build machine name baked into the binary, matching the
kind of CI/build-host string vendors sometimes leave in firmware.

## Open questions

- *Unknown*: the exact boot-mode selection logic (which flash cell/DbLib
  item stores the current mode, and the precise state-transition rules
  between `FIRST_BOOT`/`NORMAL_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2`/
  `DEFAULT_BOOT`) — none of this is in the decompiled function set.
- *Unknown*: whether the bootloader can update itself (`bl`) as well as
  `application`, or only the latter; the version-mismatch string's wording
  ("ext.table=%u, bin=%u") is ambiguous between the two without the actual
  code.
- *Unknown*: the external flash chip's identity/interface (SPI vs QSPI,
  part number) — inferred only from "ext. flash" phrasing, not confirmed
  against any MMIO/pin evidence.
