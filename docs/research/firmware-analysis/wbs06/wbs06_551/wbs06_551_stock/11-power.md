# Power management

Status: inferred from strings only.

## MCU family hint: NXP/Freescale Kinetis terminology

`'go in VLLS standby mode for X seconds : <nb_seconds> <acc_threshold>
(if 0 no acc_it) <button> (0:no it, 1:it)'` (offset `0x6397e`) uses **VLLS**
("Very Low Leakage Stop") — a named low-power mode specific to NXP/Freescale
**Kinetis** Cortex-M MCUs, not a generic term. Combined with the MMIO
evidence showing accesses clustered at `0xE000E000` (the standard Cortex-M
System Control Space) and at `0x40047000`-class addresses (the Cortex-M
peripheral bus region Kinetis parts use for GPIO/clock/power peripherals,
`evidence/application/004-inspect_firmware_mmio.json`), this is strong
(but not SVD-confirmed — no peripheral names were resolved) evidence the
scale's host MCU is an **NXP Kinetis** Cortex-M part. This is **inferred**,
not a part-number match.

The same command also references an accelerometer wake interrupt
(`acc_threshold`, `no acc_it`/`it` = "interrupt") and a button wake —
i.e. the scale can be woken from VLLS standby either by motion (stepping
onto it) or a button press, which matches a battery-powered bathroom scale
with no always-on display.

## Power rail control (named, enumerable rails)

Console group: `'power on|off <pwr>'`, `'power request|release <pwr>'`,
`'power list'`, `'power up|down <pwr>'`, printed state `'power[%i]=%s'`,
`'power %s %s'` — a generic named-rail abstraction with both a direct
on/off control and a reference-counted request/release control (so more
than one subsystem can share a rail and it only powers down once every
requester releases it). The actual rail names (what `<pwr>` values exist)
were not recovered as strings — likely printed from a small static table
indexed numerically, or passed through verbatim from the console argument
without a name table.

## Standby / low-power modes

- `standby_delay=%d`, `standby=ok`, bare `standby` command, and the VLLS
  command above — confirms at least one deep-sleep mode with a
  configurable entry delay.
- `'lp <on|off> : switch between high performance mode and low power mode
  (MX25R1635F only)'` — the **external SPI flash's own** low-power mode
  (`04-storage-and-flash.md`) is a separate, independently toggled setting
  from the MCU's own VLLS standby.
- `'Entering lowpower'` (Wi-Fi-related, near `qtxpower`/`TxPower` strings)
  — the Wi-Fi coprocessor has its own low-power/TX-power state separate
  from the two above.

## Battery

- `'charger'` console command, `'set_param <target%> <hyst%> [mv]'` (a
  charge-control setpoint with hysteresis, optionally in millivolts),
  `'No charging param stored'`, `'voltage_mv=%d'`.
- `'get_battery [adc]:'` / `'get [adc] battery level'` — battery level is
  read through the same ADC subsystem the weighing bridges use
  (`08-measurement.md`), not a dedicated fuel-gauge IC (**inferred** from
  the shared `adc`-prefixed command naming; no fuel-gauge part name was
  found in strings).
- `'[CM] Battery too low !!!'` / `CM_ERROR_BATTERY` — the Connection
  Manager state machine (`03-architecture.md`) can abort a Wi-Fi
  session specifically because of low battery, and the cloud `new`-session
  action itself carries `batterylvl=%d` (`07-cloud-protocol-and-tls.md`),
  so battery level is reported to the cloud on every login, not just
  checked locally.
- `'battery_cal'` console command — a separate calibration routine for the
  battery ADC path, distinct from the weight-bridge `parallel`/`[AFFINE]`
  calibration (`08-measurement.md`).

## Open questions

- No specific MCU part number was identified (Kinetis family only,
  inferred from terminology and address ranges).
- The named power-rail table (`<pwr>` values) was not recovered.
- Whether a dedicated fuel-gauge/charger IC exists (vs. a simple resistive
  divider read by the MCU's own ADC) is unknown.
