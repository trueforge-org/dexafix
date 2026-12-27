# Display, proximity and power — `sct01_1401_stock`

Observed from application + bootloader strings; mechanism **inferred**.

## Display / GUI

- A dedicated display animation task `AnimTask` and a `[GUI]` / `[LCD]`
  subsystem: `[LCD] Can't malloc`, `[GUI] DISP_*` screen IDs.
- Observed screens: `DISP_GO_TO_THERMO` ("Go To thermo.withings.com" — the setup
  prompt), `DISP_MEASURE_START` / `DISP_MEASURE_PROCESS` / `DISP_MEASURE_ERROR`,
  Wi-Fi setup screens (`setup <id> [<msg>] : display wifi setup screen <id>`).
- The Thermo has a dot-matrix/segment display showing the temperature and status;
  exact controller is **unknown** (no controller part string found).

## Proximity / touch — Azoteq IQS213 (observed)

- Driver: `iqs213_read`, `iqs213_write`, `iqs213 :`, `[IQS213] P: %d - V: %d`.
- Init/health: `[MAIN] Init iqs213 failed` / `failed 2 times` / `init
  recovered`, `Nb tries to initialize IQS213: %d`, `[IQS213] Failed to configure
  OTP register`, `/!\ IQS213 INVALID PRODUCT NUMBER /!\`, `[IQS213] /!\ I2C Bus
  Error /!\`, `RDY is not low and Handhshake failed`.
- The IQS213 is a capacitive proximity/touch controller on **I2C**; here it
  detects the device being brought to the temple / a button touch and wakes the
  measurement flow (**inferred**; ties to `on_body`/`HPE_CB_body` in
  `09-temperature-measurement.md`).

## Power / battery

- `bat_measure` (also initialised in the bootloader), `[CM] Battery stored !`,
  `[CM] Battery too low !!`, `batterylvl=%d` in the firmware-check request
  (`04-boot-and-update.md`).
- **Inferred**: battery-powered (the Thermo uses AAA cells); the firmware gates
  updates and cloud sync on battery level and reports it to the backend.

## Console / UART

A debug/console command surface is present (the `calib`, `device_setup`, `get`,
`set`, `setup`, `reset board`, `test board screen`, `Version`, `dblib commands`,
`bt`, `WiFi Update` strings in `strings.md`). Likely a UART shell used in
manufacturing/calibration. The transport (UART) is **inferred**; no banner such
as `shell>` was seen, but the help-text style ("`: start scale setup ...`")
indicates an interactive command table.

## Unknowns

- Display controller part and resolution.
- UART console pinout / baud (not derivable statically).
- IQS213 exact role split between presence detection and button input.
