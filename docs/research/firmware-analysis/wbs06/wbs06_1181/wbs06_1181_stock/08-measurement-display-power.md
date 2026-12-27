# Subsystem: measurement, display, power, console

**Observed** from `strings` on `sections/application.bin` unless marked otherwise.

## Measurement (weight only — no on-device body-composition formula found)

Unlike `wbs04_2231_stock`, this image's strings contain **no** `fat_mass=`/`muscle_mass=`/
`bone_mass=`/`hydration=` log line, and **no** `calc <sex> <mod_z> <weight> <size> <age> <mode>
<version>` body-composition shell command (both searched for verbatim and absent). What *is*
present is the weight-measurement pipeline itself:

- `weight_kg[%d]=` / `weight_kg[%d]=%d.%.3d` — per-slot weight storage with 3 decimal places.
- `LOADCELL HS`, `bridge_weight`/`Bridge weight`, `detect_weight`, `first_weight_adc=%d`,
  `[AFFINE] %03.3f kg <-> %.1f adc` — a load-cell-based weight pipeline: raw ADC samples are
  converted to kilograms through an affine (linear) calibration mapping, not a bioimpedance
  bridge network.
- Shell/debug commands `1: full weight verif`, `7: corner weight verif`,
  `[WEIGHTCORNER] Create IE factory weight verif`, `[WEIGHTCORNER] Del and Create IE factory
  weight verif`, `[WEIGHTCORNER] Keep IE factory weight verif` — a **per-corner load-cell
  calibration/verification** procedure (consistent with a 4-corner load-cell weighing platform,
  the standard mechanical design for a bathroom scale), distinct from any impedance-based
  composition calibration.
- `cal_adc_zero:%d, cal_target:%d, cal_adc:%d`, `CALIB 100 TM`, `CALIB 150 TM`, `CALIB  50 TM`,
  `"calib failed at %d kg"`, `[CALIB] mem error`, `CALIBRATION` — weight calibration against
  known test masses (100/150/50 kg reference points, "TM" = test mass).
- `"error getting MCU temp calibration"` / `"success getting MCU temp calibration"` — the scale
  also calibrates against **MCU temperature**, i.e. temperature compensation is part of the
  weight calibration here too, as on `wbs04_2231_stock`.
- `{"meastime":%ld,"measures":[` — a JSON-shaped measurement record is built somewhere in the
  pipeline (ties to the `[WS] Json parse Error` note in `05-network-protocol.md`).
- A single `muscle` string exists in this image with no surrounding `fat`/`bone`/`hydration`
  context found; it was not resolved to a function or a format string in this pass and may be an
  unrelated identifier (e.g. a leftover symbol/constant name) rather than evidence of a hidden
  composition feature — see Open questions.

This is consistent with **WBS06 ("Withings Body") being a weight-and-BMI-only scale**: it keeps
the full load-cell/ADC/temperature calibration machinery (necessary for any precision scale) but
does not carry the fat/muscle/bone/water computation and reporting code that `wbs04_2231_stock`
("Withings Body Cardio") has.

## Display / screens

- Two LCD controller drivers are named with an explicit fallback: `LCD_ST7567A`, `LCD_UC1601`,
  and `"[LCD] fallback to old one uc1601"` — the firmware supports (at least) two LCD controller
  ICs and falls back to the UC1601 driver when the newer one's init fails
  (`"[LCD] ERROR : lcd_get_display_driver == NULL"`, `"[LCD] ERROR : lcd_start_cb == NULL"`) —
  identical to `wbs04_2231_stock`.
- `backlight` is a separate subsystem with its own init/release pair and shell commands
  (`"init : initialize the backlight system"`, `"release : uninitialize the backlight system"`,
  `"[BACKLIGHT] set backlight value to %d"`).
- `"[SCREEN] AnimTask task created"` / `"[SCREEN] Fail to create AnimTask task"` /
  `"[SCREEN] Can't create more task !"` — screens are driven by a small per-screen animation task
  pool with a fixed capacity; `screen_device_setup: display screen id=%d` dispatches by numeric
  screen id. `POST_SETUP_SCREENS_FINISHED` / `POST_SETUP_SYNCHRO_DONE` mark stages of the
  first-time setup UI flow.

## Power

- `5: battery charger` (a numbered subsystem/test id), `charger\tset_param <target%> <hyst%>
  [mv]` — charger has a configurable target/hysteresis percentage and optional millivolt
  override.
- `CM_ERROR_BATTERY` / `"[err][CM] Battery too low for update!"` — a "CM" (charge manager)
  component blocks firmware updates below a battery threshold, directly relevant to
  `04-boot-and-update.md`'s update path.
- `"go in VLLS standby mode for X seconds : <nb_seconds> <button> (0:no it, 1:it)"` — **VLLS**
  (Very-Low-Leakage Stop) is an NXP Kinetis Cortex-M power-mode name; this is the strongest single
  clue toward the MCU family (**inferred**, not confirmed by a part-number string), matching
  `wbs04_2231_stock`'s same finding and corroborating `02-memory-and-boot.md`'s hypothesis that
  the two models share an MCU part.
- `standby`, `standby=ok`, `standby_delay=%d` — shell-controllable standby entry/delay.

## Console / UART

- `shell>` / `shell>%s` prompt, `"*****************UART IS CONNECTED***************"` banner —
  a live interactive debug shell exists over UART with a large command surface (Wi-Fi, Bluetooth,
  LCD, backlight, battery, weight calibration, flash cache — effectively every subsystem above has
  a shell command, which is how most of this document's evidence was found).
- `"back to shell"`, argument-error messages (`"bad address"`, `"bad secret"`, `"bad mac"`, …) —
  a shared argument-parsing/error-reporting convention across shell commands, identical wording to
  `wbs04_2231_stock`.

## Open questions

- Whether the single `muscle` string is a dead/leftover identifier or evidence of a disabled
  composition code path was not resolved to a specific function or data reference in this pass.
- Exact units/scale of the load-cell ADC-to-kilogram affine mapping (`[AFFINE]` constants).
- Whether VLLS is corroborated by any other Kinetis-specific peripheral address (no SVD was
  supplied to REA, as with `wbs04_2231_stock`).
