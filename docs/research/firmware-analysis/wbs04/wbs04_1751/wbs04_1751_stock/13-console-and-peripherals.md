# 13 — Console, UART and peripherals (ADC / RTC / charger / power / MFi)

A debug console (over UART) exposes a rich set of command groups; through them the
on-board peripherals are visible even without symbols. App addresses = file offset
+ 0x4000; all strings **observed**, behaviour **inferred** (stripped).

## Console / shell (observed)

- `*****************UART IS CONNECTED***************` (@0x6e8c2) — the UART debug
  console banner.
- Dispatcher errors: `unrecognized name, type -h for help` (@0x6afb5),
  `Invalid command name %s` (@0x6b897), `Too many arguments (%d) for command %s`
  (@0x6b3af), `back to shell` (@0x7601a).
- Command groups (each a `<name> <cmds>` help root): `adc`, `rtc command`,
  `charger`, `backlight`, `lcd`, `iflash <cmds>` (@0x71302), `dblib commands`
  (@0x73fac), `uslib <cmds>` (@0x7cd59), `raw_data <cmds>` (@0x76fa4), `power`,
  `gpio`, `bkp <cmd>` (@0x71c58), `boot_trace <cmd>` (@0x73001), `hcicmd`/`hcicmd2`
  (@0x72ea4/0x72eac), `wl commands:` (@0x6c3f3, the Wi-Fi/WWD IOCTL set).

## ADC (observed)

- `adc: Read adc` (@0x71051), `get <adc> <channel> <chan> [<samples>=1] : read
  adc mean value - (ex: adc get A0 A 0 100)` (@0x71060), `<adc> : A0 or A1`
  (@0x710c4) — two ADC blocks (A0/A1), channels A/B.
- `----- ADC0 Channel A -----` / `----- ADC0 Channel B -----` (@0x70fe2/0x70ffe).
- `ADC request failed` (@0x717b1). ADC feeds weight (strain gauges), battery
  voltage, temperature and the cardio channels (`10-measurement-body.md`:
  `hr_rght_i=%d adc`, `hr_left_i=%d adc`, `temp=%d (adc)` @0x7630f).

## RTC and backup domain (observed)

- `rtc command` (@0x717da) with `init`, `get_time`.
- `No valid Flag was set for RTC interrupt!` (@0x717b1 region).
- `bkp <cmd>` (@0x71c58) — backup-domain register access (survives reset).

## Battery / charger / power management (observed)

- Charger: `[CHGR] init (en. Ilow)` (@0x6e770), `[CHGR] enable` / `disable`
  (@0x6e7f8/0x6e761), `[CHGR] set I=%d` (@0x6e787), `charger set_param <target%>
  <hyst%> [mv]` (@0x71ba5), `get_battery [adc]` (@0x71bdb), `voltage_mv=%d`
  (@0x71c2b).
- Low-power / battery guards: `Entering lowpower` (@0x70e02), `[CM] Battery too
  low !!` (@0x732de), `[CM] Battery stored !` (@0x733fa).
- `power` command group: `power on|off <pwr>`, `power request|release <pwr>`,
  `power list`, `power up|down <pwr>` (@0x76573–0x765ba), `power[%i]=%s`
  (@0x765cf) — a named power-rail/domain manager.
- Reboot/reset events: `DISCONNECT_AND_REBOOT_EVT` (@0x743c4), `RESET_TIMEOUT_EVT`
  (@0x743e8), `[EVT] Reboot` / `reboot` (@0x73b84/0x73286), `factory_reset :%d`
  (@0x76a00), `reset reason : %d` (@0x76a13).
- GPIO/DAC: `gpio: Set/Reset GPIO of DAC` (@0x74910), ` RESETing DAC` (@0x74b08).

## Apple MFi authentication coprocessor — AC20B (observed)

The scale is an MFi accessory (`06-bluetooth-wpp.md`); an Apple **Authentication
Coprocessor** (`ac20` console group @0x70fa9) provides the iAP certificate:

- `[ACTEST] AC20B probe %s` (@0x75388), `AC20B self test %s` (@0x753a1),
  `AC20B autotest OK` (@0x75571), `Reset AC20 success!` (@0x754da),
  `Can't readback challenge register after reset` (@0x75476).
- Accessory identity registers surfaced to iAP: `Accessory_name`,
  `Accessory_fw_version`, `Accessory_hw_version`, `Accessory_manufacturer`,
  `Accessory_model_number`, `Accessory_serial_number`, `Accessory_rf_certification`
  (@0x75659–0x75700). `ERROR : Accessory resistor ID value` (@0x75936) reads the
  accessory-ID resistor.
- The iAP certificate errors (`ERROR : Certificate invalid` @0x75875) come from
  this coprocessor path as well as the TLS path (`08-tls.md`); both reuse the same
  log strings, so the two uses are **not distinguishable** from strings alone.

## HCI passthrough (observed)

`hcicmd <ogf> <ocf> [<byte1> ...]` (@0x72908) and `hcicmd2 <opcode> …` send raw HCI
commands to the BCM4343A1 BT controller (`06`); `monitor cmd complete: %02x %04x`
(@0x72303) logs the completion. This is a developer/bring-up facility.

## Note

All of the above are **debug-console** facilities; whether the console is enabled
on production units is **unknown** (the UART banner and command tables are present
in the image regardless). No peripheral base addresses beyond the generic
Cortex-M window (`02-memory-and-boot.md`) were resolved — the exact MCU/SoC part
is **unknown**.
