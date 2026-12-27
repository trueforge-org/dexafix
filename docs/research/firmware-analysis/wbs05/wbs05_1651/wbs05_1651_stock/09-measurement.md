# Measurement and body composition — `wbs05_1651_stock`

Scope: the bio-impedance measurement front-end, calibration console commands, and the on-device
body-composition output shape. All evidence **observed** from `sections/application.bin` strings.

## Bio-impedance front-end (ADC + multi-frequency)

```
calib <Rcal> <u_in> (V+ - V- in mV/10) <freq> (0:10K,1:20K,2:40K:3:50K,4:100K,5:200K) <ampli> (%)
measure <freq> (0:10K,1:20K,2:40K:3:50K,4:100K,5:200K) <ampli> (%) <nb_average>
parallel <samples> <raw_val> (0:dac 1:no_dac) [<algo_flag> <nb_bridge> <cal_enable> (ex:50000 for 50kg)]
[AFFINE] %03.3f kg <-> %.1f adc
measures_dac[0][%d]=%d.%.1d
measures_z[0][%d]=%d.%.1d
measures_z[1][%d]=%d.%.1d
tolerance_kg=%d.%.3d
```

These are developer **console commands** (see `11-uart-console.md` for the shell they are
registered on), not just log lines, which is strong evidence they are genuine engineering/factory
test hooks left in the production firmware. They expose:

- A **calibration routine** (`calib`) that takes a reference resistance (`Rcal`), input voltage,
  one of six fixed **excitation frequencies** (10 kHz, 20 kHz, 40 kHz, 50 kHz, 100 kHz, 200 kHz —
  the standard bio-impedance-analysis frequency set used to separate intra-/extracellular water),
  and an amplitude percentage.
- A **measure** command exposing the same frequency/amplitude choices plus an averaging count,
  i.e. the production measurement path is itself frequency-selectable and averages `nb_average`
  samples.
- A **parallel** command exposing raw sample count, DAC/no-DAC raw value mode, an algorithm flag,
  a bridge count, and a calibration-enable flag with an example target weight — consistent with
  the scale's analog front-end using a Wheatstone-bridge-style load-cell arrangement with
  multiple bridges (`nb_bridge`), each independently characterizable.
- `[AFFINE] %03.3f kg <-> %.1f adc` is the weight-channel ADC-to-kg affine calibration log line
  (slope/offset calibration, name "affine" matching a linear fit).
- `measures_dac[...]`/`measures_z[...]` log raw DAC and impedance ("Z", as in electrical
  impedance) measurement arrays for two channels/legs (`[0]`/`[1]`), consistent with a
  **two-electrode-pair (four-point) leg-to-leg bio-impedance measurement**, typical of a
  standing bathroom scale with two sets of foot electrodes.

## Weight calibration console commands and error paths

```
CALIB 100 TM
CALIB 150 TM
CALIB  50 TM
CALIB FAILED
calib failed at %d kg
[CALIB] mem error
CALIBRATION
[err][BAT] Failed to measure ADC
error getting MCU temp calibration
success getting MCU temp calibration
```

Fixed factory calibration points at 50 kg, 100 kg, and 150 kg (`CALIB %d TM` — "TM" meaning
unclear, possibly "test mode" or a factory-line abbreviation, **unknown**), each independently
loggable as failed (`calib failed at %d kg`). A separate MCU-internal **temperature calibration**
read (`"error/success getting MCU temp calibration"`) feeds temperature compensation into the
weight/impedance measurement, consistent with bio-impedance and strain-gauge measurements both
being temperature-sensitive.

## Body-composition output

```
{"meastime":%ld,"algo":%u,"measures":[
fat_mass=%d, muscle_mass=%d, bone_mass=%d, hydration=%d, sum=%d, weight=%d
```

The on-device body-composition result carries an explicit **algorithm version tag** (`"algo":%u`)
alongside the measurement timestamp — i.e. this firmware itself versions which calculation
variant produced a given result, echoing the same "algorithm version" concept DexaFix's own
Withings-model work already tracks server-side (`pkg/models/versions.go`,
`AGENTS.md`'s "Body composition" table; not independently re-derived here, only noted as
consistent). The debug summary line (`fat_mass=...muscle_mass=...bone_mass=...hydration=...
sum=...weight=...`) is a direct, on-device computation of the same quantities DexaFix's own
estimate pipeline consumes from the Withings cloud API (`pkg/models/measuretypes.go`'s codes 5/6/
8/76/77/88/168/169) — confirming (for this firmware revision) that fat/muscle/bone/hydration are
computed **on the scale itself**, not purely server-side, and then uploaded (see
`07-cloud-protocol.md`'s `measuregrps` upload).

## User identity tied to a measurement

```
timestamp=%ld, nbid=%d, user_id=%d
```

A single terse log line is the only direct evidence of per-measurement **user identification**
found in this image (see `10-display.md` for the broader "user recognition" caveat — evidence
here is thin). `nbid` (**unknown** meaning, possibly a candidate/neighbour count from an
auto-recognition algorithm that matches a new measurement to a known user by weight/body
signature) sits alongside a resolved `user_id`, consistent with some form of auto-user-matching
happening before or alongside assigning the measurement to a roster entry
(`DBLIB_IE_USERS`, `07-cloud-protocol.md`), but the matching algorithm itself was not located or
traced.

## Open questions

- The exact weight-detector task (`"Fail to create weight detector task"`,
  `03-architecture.md`) and body-composition algorithm functions were not individually located
  by address in `decompiled/application/` in this pass.
- `nbid`'s meaning and the user-matching algorithm are unresolved.
- Whether `"algo":%u` corresponds 1:1 with the algorithm-version scheme DexaFix already models
  server-side was not verified against this firmware's actual numeric value (no sample output was
  captured from a running device; this is static analysis only).
