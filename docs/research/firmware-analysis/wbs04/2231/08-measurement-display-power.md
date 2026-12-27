# Subsystem: measurement, display, power, console

**Observed** from `strings` on `sections/application.bin` unless marked otherwise.

## Measurement & body composition

- `fat_mass=%d, muscle_mass=%d, bone_mass=%d, hydration=%d, sum=%d, weight=%d` and
  `fat_mass=%d\twater_mass=%d\tmuscle_mass=%d\tbone_mass=%d\tsum=%d\tweight=%d` — two log-line
  variants of the same computed set: fat mass, muscle mass, bone mass, hydration/water mass,
  their sum, and weight. Matches `AGENTS.md`'s description of what a Withings scale computes
  (fat-free mass, fat, muscle, bone, water) vs. what it measures (weight, impedance): this is the
  **on-device** computation of the same family of derived values the DexaFix body service later
  re-derives/corrects server-side (`pkg/estimate`), not a new code path to document further here.
- `weight_kg[%d]=` / `weight_kg[%d]=%d.%.3d` — per-slot (multi-user?) weight storage with 3
  decimal places.
- `shell calc <sex> <mod_z> <weight> <size> <age> <mode> <version>` — a debug shell command that
  runs the body-composition formula directly from the console with explicit sex/weight/height
  (size)/age/mode/version inputs, i.e. the formula is parameterised by a `mode` and `version`
  (consistent with Withings changing the formula between firmware/algorithm versions, which is
  exactly what DexaFix's own Withings-model-fit feature (`AGENTS.md` table) tries to reconstruct
  from the outside).
- `battery_cal`, `bcg_ph [%lu]=%d.%03d`, `bridge_left_dac/_z`, `bridge_right_dac/_z` — low-level
  analog front-end (impedance bridge) calibration debug values; `bcg` likely abbreviates a
  bioimpedance/"body composition" measurement channel. Exact formula/units not decoded further.
- `CALIBRATION` / `error getting MCU temp calibration` / `success getting MCU temp calibration` /
  `cal <point_nb> <temp_ref (mdegC)> [<version>]` — the scale calibrates against **MCU
  temperature**, per calibration point, versioned — i.e. temperature compensation is part of the
  weight/impedance calibration, not merely informational.

## Display / screens

- Two LCD controller drivers are named with an explicit fallback: `LCD_ST7567A`, `LCD_UC1601`,
  and `"[LCD] fallback to old one uc1601"` — the firmware supports (at least) two LCD controller
  ICs and falls back to the UC1601 driver when the newer one's init fails
  (`"[LCD] ERROR : lcd_get_display_driver == NULL"`, `"[LCD] ERROR : lcd_start_cb == NULL"`).
- `backlight` is a separate subsystem with its own init/release pair and shell commands
  (`"init : initialize the backlight system"`, `"release : uninitialize the backlight system"`,
  `"[BACKLIGHT] set backlight value to %d"`).
- `"[SCREEN] AnimTask task created"` / `"[SCREEN] Fail to create AnimTask task"` /
  `"[SCREEN] Can't create more task !"` — screens are driven by a small per-screen animation task
  pool with a fixed capacity; `screen_device_setup: display screen id=%d` dispatches by numeric
  screen id. `POST_SETUP_SCREENS_FINISHED` marks the end of the first-time setup UI flow.

## Power

- `5: battery charger` (a numbered subsystem/test id), `charger\tset_param <target%> <hyst%>
  [mv]` — charger has a configurable target/hysteresis percentage and optional millivolt
  override.
- `CM_ERROR_BATTERY` / `"[err][CM] Battery too low for update!"` — a "CM" (charge manager?)
  component blocks firmware updates below a battery threshold, directly relevant to
  `04-boot-and-update.md`'s update path (a safety gate before flashing).
- `"go in VLLS standby mode for X seconds"` — **VLLS** (Very-Low-Leakage Stop) is an NXP Kinetis
  Cortex-M power-mode name; this is the strongest single clue toward the MCU family
  (**inferred**, not confirmed by a part-number string) — worth folding back into
  `02-memory-and-boot.md`'s "unknown MCU" question if corroborated further.
- `standby`, `standby=ok`, `standby_delay=%d` — shell-controllable standby entry/delay.

## Console / UART

- `shell>` / `shell>%s` prompt, `"*****************UART IS CONNECTED***************"` banner —
  a live interactive debug shell exists over UART with a large command surface (Wi-Fi, Bluetooth,
  LCD, backlight, battery, flash cache, boot trace, calibration — effectively every subsystem
  above has a shell command, which is how most of this document's evidence was found).
- `"back to shell"`, argument-error messages (`"bad address"`, `"bad secret"`, `"bad mac"`, …) —
  a shared argument-parsing/error-reporting convention across shell commands.

## Open questions

- Exact numeric units/scale of the bioimpedance (`bcg_ph`, bridge DAC/Z) debug values.
- Whether VLLS is corroborated by any other Kinetis-specific peripheral address (not checked
  against an NXP Kinetis SVD in this pass — no SVD was supplied to REA).
