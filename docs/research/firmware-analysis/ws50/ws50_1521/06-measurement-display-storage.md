# 06 — Measurement, display, storage, power, console (ws50_1521_stock)

Offsets are `application.bin` file offsets (load addr = `0x4000 + offset`).

## Measurement subsystem — observed

Anchor cluster around `FUN_0001e6b0` (`0x1e6b0`), referencing the measurement
debug strings.

- **Weight / load cells:** a dedicated RTOS task — `[SCALE] Weight detector
  task created` (`0x5a457`). Raw ADC → kg via an affine calibration:
  `[AFFINE] %03.3f kg <-> %.1f adc` (`0x5e96e`). Per-cell weights
  `weight_kg[%d]=%d.%.3d` (`0x5b80b`), stability `tolerance_kg[%d]=%d.%.3d`
  (`0x5b88c`). Calibration shell: `cal <dot> <avg_sample_nb> <imped> <voltage>`
  (`0x638e7`), `set_in_state <dot> <imped> <voltage>` (`0x6391f`).
- **Bioimpedance (body composition):** `measures_left_z[%d]` /
  `measures_right_z[%d]` (`0x5b854`/`0x5b95b`), DAC drive
  `measures_left_dac[%d]` / `measures_right_dac[%d]` (`0x5b982`/`0x5b9a1`),
  summary `adc max = %d - measures_left_z = … - measures_right_z = … -
  weight[0] = %d` (`0x5e883`). Impedance is measured left/right (segmental).
- **"CO2" measure path:** `* MEASURE CO2: OBTAINED *` (`0x5dc3f`),
  `[CO2] GET MEASURE COUNT` (`0x63bf4`) — an internal measure-type label (its
  exact physical meaning here is **unknown**; likely an internal channel name,
  not ambient CO₂).
- Measures are flushed to the cloud: `[USLIB] %d measure(s) flushed` (`0x5e106`),
  `[CNLIB] New measures !` (`0x5dec7`), via the `storehf`/`batchstore` actions
  in `04-cloud-protocol.md`. **Observed** behaviour; the fat/muscle maths is
  done server-side (no body-composition formulas found in this image).

## Display — observed

Segment/LCD driven by `ScreenTask` (`0x6171a`); `[LCD]` subsystem
(`0x5a074`+). Screens: weight display (`weight : display weight screen`,
`0x6211c`), Wi-Fi setup screen (`setup <id> [<msg>] : display wifi setup screen
<id>`, `0x62147`), test pictures / backlight (`lcd: Display test pictures…`,
`0x62251`; `showtest <id>`, `0x622df`). `BT_UP_SCREEN_EVT` (`0x5a0da`),
`WS50SCREEN` (`0x59bd6`). **Observed.**

## Storage — DbLib dual-bank — observed

Settings (SSIDs, keys, config, last-connection info) live in **DbLib**, a
redundant two-bank store in flash:

- Init/recovery: `[INITDBLIB] Emptying Bank1/Bank2` (`0x5e263`/`0x5e248`),
  `bank1 valid`/`bank2 valid` (`0x5e30e`/`0x5e27e`), `Internal default bank
  invalid, try to recover` (`0x5e2d4`), `Copying Bank2 on Bank1` (`0x5e326`),
  `Bank autre: %d, Addresse: 0x%x, taille 0x%x` (`0x5e363`).
- Maintenance: `Erasing DbLib 1 and DbLib 2` (`0x59c71`), `erase_all_settings`
  (`0x5b4df`), `[WPP] Sending dblib` (`0x5c477`).
- Connection state: `[CNLIB] No DBLIB_IE_LAST_CNX` (`0x5dea9`), `Has to flash`
  (`0x5dfb4`). **Observed.**

External flash additionally stages firmware images (`FIRMWARE 1:`/`FIRMWARE 2:`
banks, `0x62685`/`0x6262c`; see `02-memory-and-boot.md`).

## Power — observed (Kinetis VLLS)

`go in VLLS standby mode for X seconds` (`0x5ba56`), `standby=ok` (`0x5ba7d`),
`standby_delay=%d` (`0x5ba96`); battery level reported to cloud
(`batterylvl=%d` in `action=new`, `0x5d882`); `Battery level not found`
(`0x5e17f`); `[UPDATE BOOT TRACE] … Timer wakeup cause not known` (`0x59d31`).
The scale sleeps in Kinetis VLLS and wakes on load/timer. **Observed.**

## UART console / debug shell — observed

A serial maintenance shell: `*****************UART IS CONNECTED***************`
(`0x59acf`), `------> ENTERING MAINTASK <-------` (`0x59b2f`), prompt `shell>`
(`0x5ac53`), `list all commands` (`0x5adbd`). Commands include raw memory
`read <width> <addr>` / `write <width> <addr> <value>` (`0x5ae88`/`0x5ae9d`),
`bkp: backup registers commands` (`0x5ac79`), Wi-Fi `join`/`set_ssid`, power
`power up|down <pwr>` (`0x6292d`), measurement `cal`/`measure`. This is a
**debug console**; whether it is enabled on production hardware is **unknown**.
**Observed** (strings present).

## User recognition — inferred

No face/name recognition; the scale associates a weigh-in to a user id
server-side (`action=getbyuserid`, `action=create&…sessionidaccount`) and by
weight/impedance matching. No on-device recognition routine was isolated.
**Inferred.**
