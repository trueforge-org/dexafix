# 10 — Measurement, body composition and Body-Cardio (PWV / heart rate)

WBS04 is the **Withings Body Cardio** (string `Body Cardio` @app 0x70dd7). It
measures weight, bio-impedance, heart rate and pulse-wave velocity. App addresses
= file offset + 0x4000; all strings **observed**, algorithm internals
**inferred/unknown** (stripped).

## Analog front-end (AFE)

A Withings/TI-style **AFE4300** body-composition + an impedance/cardio AFE
(strings @app ~0x70e25–0x70f96):

- `en_afe4300` (@0x70cf8), `afe_test`, `afe_mux=0x%08x`, `afe sat., use alt. mux`.
- Impedance mux states: `Z_AFE_MUX_FEET`, `Z_AFE_MUX_FEET_I`, `Z_AFE_MUX_FEET_1X1I`,
  `Z_AFE_MUX_CAL_RLOW`, `Z_AFE_MUX_CAL_RHIGH` (calibration resistors).
- Cardio mux states: `CARDIO_AFE_MUX_HR_RGHT[_I]`, `CARDIO_AFE_MUX_HR_LEFT[_I]`,
  `en_bcg` — right/left-foot heart-rate and ballistocardiogram channels.

## Body-composition `calc` (observed interface)

A console/engine entry `calc` (@0x6983f):

```text
calc <sex> <mod_z> <weight> <size> <age> <mode> <version>
sex=%d, mod_z=%d, weight=%d, size=%d, age=%d, mode=%d, version=%d
→ fat_mass=%d  water_mass=%d  muscle_mass=%d  bone_mass=%d  sum=%d  weight=%d
```

Inputs: **sex**, **mod_z** (measured bio-impedance modulus), **weight**, **size**
(height), **age**, a **mode** and an algorithm **version**. Outputs: **fat /
water / muscle / bone mass** (tag `body_comp` @0x6992d). A second variant logs
`sex, size, age, mod_z → fat_mass, muscle_mass, bone_mass, hydration, sum, weight`
(@0x6ea0d/0x6ea30). This is the on-device body-composition model (the "Withings
model" the host repo discusses runs cloud-side; this is the firmware's own
estimate). The `mode` input is where **athlete mode / fat method** would enter —
but no `fm`/`fat_method` label is present (see `07-cloud-protocol.md`). Gender
constants: `WSCST_USER_GENDER_FEMALE`, `USER_GENDER_MEN` (@0x74b42).

## Impedance / IPG-BCG transfer function

`measure ipg/bcg transfer function` (@0x69946) with command `ipgbcg <period1_us>
[<period2_us> …]` sweeps stimulus periods and logs complex magnitude/phase per bin:
`ipg_mag/ph/err[%lu]`, `bcg_mag/ph/err[%lu]`, `nb_sample_per_stimulus_period`
(@0x69a1e+). IPG = impedance plethysmography; BCG = ballistocardiogram — the inputs
to pulse-wave timing.

## Pulse-wave velocity (PWV) and heart rate — the Cardio feature

- `PWV#0`, `PWV#%ld` (@0x730ee/0x730ff) — pulse-wave-velocity result(s).
- `measure [<duration> [<hr_conv_time> [<afe_mux>]]] (time in sec)` (@0x73118) —
  the cardio measurement command.
- `Heart_rate = %ld` (@0x73194), `heart_rate`, `second_pulse:%u`, `heartrate:%u`.
- Quality metrics: `snr_weight=%d`, `snr_impe=%d`, `hr_weight=%d`,
  `hr_rght_i / hr_left_i` ADC readouts.

PWV is the basis of the Body Cardio "vascular age" metric. The exact PWV→vascular-
age mapping is computed cloud-side and is **not in this firmware** (unknown); the
firmware produces the raw PWV, heart rate and impedance.

## Weight measurement and assignment

- `Start weight`, `WEIGHT BOOT %d`, `detect_weight`, `bridge_weight`,
  `Nobody on the scale`, corner/full weight verification (`full weight verif`,
  `corner weight verif`).
- `[WEIGHT MEASUREMENT] Compute BMI`, multi-user handling (see
  `12-user-recognition.md`).

## Self-test / raw data

Measurements are buffered as `raw_data` (DBLIB) with a reader/writer self-test
(`[RAW DATA][SELFTEST][READER/WRITER] …` @0x76c77+) and a header format
`[RAW] CB header type %d, size %d, offset %d` (@0x77112). `tare`/`timer_tare`
and `battery_cal` strings cover zeroing and calibration.
