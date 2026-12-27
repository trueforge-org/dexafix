# UART / debug console

Status: inferred from strings only.

## Detection and prompt

- `'*****************UART IS CONNECTED***************'` — the firmware
  detects when a debug UART cable/adapter is attached (printed as a banner)
  rather than assuming it is always present; this is consistent with a
  production device that normally ships with the console disabled/unused.
- A classic line-oriented shell: prompt `shell>%s` / `shell>`, `'shell echo
  <on | off>'` (local-echo toggle), `'exit shell'`, `'back to shell'`
  (sub-command-mode escape), `'unrecognized name, type -h for help'`.

## Command surface (observed, collected across `strings.md`)

The console exposes essentially every subsystem documented on the other
pages as its own command group, each with its own `-h`-style help text.
Representative groups already cited elsewhere:

| Group | Subsystem page |
| --- | --- |
| `iflash`, `mcuflash`, `write`, `get_size`, `spiflash` | `04-storage-and-flash.md` |
| `wifi`, `wifi_update`, `wifi_bt`, `set_ssid`/`get_ssid`/`del_ssid`, `join`, `ap_start`, `connect` | `05-wifi.md` |
| `hcicmd`, `hcicmd2`, `up <mode>` | `06-bluetooth.md` |
| `lcd`, `contrast`, `showtest`, `img` | `09-display.md` |
| `adc`, `multi_adc`, `get_adc`, `battery_cal`, `parallel` (weight calibration) | `08-measurement.md` |
| `power on\|off <pwr>`, `power request\|release <pwr>`, `power list`, `power up\|down <pwr>`, `standby`, `lp <on\|off>` | `11-power.md` |
| `reset`, `reset board`, `reset board to factory settings`, `factory_reset`, `boot_trace`, `update bootmode <int>`, `bootmode`, `bootloader_from_external` | `02-memory-and-boot.md` |
| `probe: Query device info (firmware version, mac address, ...)` | general device identity |

Other standalone commands with help text: `'Enable/disable power-on
timelimit'`, `'Enable/disable debug traces'`, `'- dump (?all) : dump all
reset ctx'`, `'- erase : erase all reset ctx'` (a reset-context/crash-log
record, printed with `reset_timestamp`, `fw version`, `reset reason`).

## Debug mask

`'[DBG_MASK] Change IE_DEBUG_MASK to %x'` — a runtime bitmask (again named
as an "IE", the same small key/value convention seen in
`04-storage-and-flash.md`/`08-measurement.md`) controls which subsystem's
log lines are printed, changeable from the console; no mapping of bit
positions to subsystem was recovered from strings.

## Open questions

- The console's baud rate, framing, and physical UART peripheral were not
  determined (no MMIO/peripheral register was named without an SVD
  profile — `evidence/application/004-inspect_firmware_mmio.json`).
- Whether the console is reachable in shipped production units or only in
  a factory/debug build variant was not determined from this image alone.
