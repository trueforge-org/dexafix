# 09 — Sensing and sleep analytics (the WSM02 core)

Static analysis. Strings from `sections/application.bin`. This is the subsystem
that identifies WSM02 as a **Sleep Analyzer mat**, not a scale.

## 1. Sensing approach — observed: PNEUMATIC (inflatable pressure pad)

The device senses through an **air-filled cushion** with a **pump** and **valve**,
reading an **analog pressure** (mmHg) sensor — i.e. ballistocardiographic /
respiratory sensing under the mattress, the same pneumatic approach as its
predecessor WSM01, **not** radar or a load cell. Evidence:

- Pump/valve actuation: `Inflate cushion` (off `0x5c9d4`), `INFLATE`
  (off `0x5c913`), `inflate <pres_target> <inflationtimeout> <pump_cmd>`,
  `pump_cmd = %d/255`, `[MAIN] Valve Opened`, `[MAIN] Valve Closed`,
  `down_pressure <pres_target>`, `PUMPING for too long`, `Time elapsed : %d,
  PUMPING`. (observed)
- Pressure read-out: `Pressure ADC %d, mmHg(*100) %d ->`, `Pressure: %d, sample
  : %d`, `error pushing raw pressure`, `MESSAGE_PROCESSING_PRESSURE`,
  `get_raw_agc <inflate>` (AGC = automatic gain control on the raw signal).
- Calibration: `calib_pressure`, `[PRESSURE] Calibration written`,
  `[PRESSURE] %d : Offset <%d> AnOffset <%d>`, `[control_pressure] CALL w
  state%d, inbed%d, p_mmhg%d, time%d`, `[control_pressure] return state = %d`.
  A separate MCU temperature calibration exists (`mcu_temp cal 0 25400`).

The pressure controller is a closed loop that targets a set-point by driving the
pump and valve and reading the mmHg ADC. (observed strings; loop function
unnamed.)

## 2. Sleep / physiological analytics — observed

From the raw pressure signal the firmware derives sleep state and cardiac/
respiratory metrics:

- Heart rate: acquisition task `[ACQUISITION] Leaving RR HR task event` (RR =
  R-R interval), reported as `"hr_average":%d`, `"hr_min":%d`, `"hr_max":%d`
  (JSON upload fields). (observed)
- Sleep staging: `[dbg][LIVE] sleep_stage=%d`, `live_event_update_w_sleep_stage`,
  `[dbg][LIVE ACTIVITY] Updating in state %s with sleep stage %d`,
  `User fall asleep (store_enable=%d / ongoing=%d)`,
  `User away for long: complete activity`, `Rewriting vasistas … to AWAKE`,
  `log ASLEEP`, `"durationtosleep":%d`. (observed)
- Debug CSV markers: `--- Begin of CSV for debug : ASLEEP ---` /
  `--- End of CSV for debug : ASLEEP ---`. (observed)
- Upload categories (cloud debug POSTs): `[WSLIB_WSM02_DBG] POST ASLEEP dbg`,
  `POST HRV dbg`, `POST PRESENCE dbg` — i.e. three analytic streams: **sleep
  (ASLEEP)**, **heart-rate variability (HRV)**, **presence** (in-bed/out-of-bed).
  (observed)

Results are written to the VASISTAS banks (`05-storage-vasistas.md`) and
uploaded via the WS `store`/`storewamhf` actions (`06-network-protocol.md`).

## 3. Power — observed (partial)

- Battery level is reported to the cloud (`action=new&…&batterylvl=%d`,
  `06-network-protocol.md`). (observed)
- The bootloader toggles a `dc_dc` regulator rail (`04-boot-and-update.md`).
- No fuel-gauge or charger chip string was positively identified; detailed power
  management is **unknown**. (The device is believed mains-powered via USB;
  `batterylvl` may be a backup cell — **inferred/unknown**.)

## 4. Scale-only subsystems — explicitly ABSENT (observed negative evidence)

A targeted string scan of `sections/application.bin` found **no** occurrence of
any of: `impedance`, `bioimp`, `fat_mass`, `muscle`, `bone`, `hydration`,
`load cell`, `strain`, `weigh`, body-composition, or a weight/kg reading field.
There is **no display/screen** subsystem and **no user-on-scale recognition**
subsystem. This confirms, from the image's own content, that WSM02 is a sleep
mat and not a weighing scale or body-composition device — consistent with the
sibling `wsm02_6201_stock` analysis and with `pkg/withings/model/firmware.go`
labelling WSM02 "Sleep Analyzer".

## 5. UART / console — observed

A rich debug console is present (the `inflate`, `dump`, `erase`, `l2ping`,
`ping`, `up <mode>`, `mcu_temp cal`, `device_setup`, `factory_state` verbs
quoted across these pages). It exposes GPIO control
(`<mode> is either OUTPP/OUTOD/OUTHD/IN/INPU/INPD/HIGHZ`), pressure control, DB
dump/erase, and networking test commands. (observed; it is a development/service
console, reachable over UART — the transport pin mapping is unknown.)
