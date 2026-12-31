# Weight, segmental impedance, ECG and vascular measurements

Offsets below are relative to the application section. This page
records static evidence. No measurement or console command was run.

## Weight path

Strings show tare, step detection, weight limiting and user selection:

| Application offset | Observed string |
| --- | --- |
| `0xB5D56` | `New tare %u (previous %u)` |
| `0xB2595`, `0xB25B2` | `[WEIGHT] wait for step down`, `[WEIGHT] Timeout wait for step down` |
| `0xA31F4` | `[SCALE] Cap weight %dg -> %dg` |
| `0xA30A3`, `0xA312B` | `[WEIGHT] Choosing between:`, `[WEIGHT] user select :` (trailing space in the second literal) |
| `0xAE4A8`, `0xAE508` | `1: full weight verif`, `7: corner weight verif` |
| `0xA317D` | `baby_mode_enable=%d, baby_id_to_save=%d` |
| `0xBB025`, `0xBB17C` | `<weighttrend> * CONFIG_MODULE_WSOBJECT_USERS_WEIGHTTREND`, `weighttrend:` |

The `weighttrend` and baby-mode strings name separate features; they
do not establish the trend window or the baby-weight calculation. See
[user recognition](11-display-recognition-console-power.md#user-recognition)
for the DBLIB roster evidence.

## Bio-impedance front end

`MAX30009 OK` at `0xA1730` names the MAX30009 analog front end in
the BIA path. The diagnostics label acquisition stages `BIA_START`
(`0xA2BBA`), `BIA VERIF STOP` (`0xA2BC4`) and `BIA_STOP` (`0xA2CA3`).

The segmental impedance magnitudes are logged as `meas.bia.mod_z[%d][%d]`
at `0xA14CE` and `meas->bia.mod_z[%d][%d]` at `0xA2C73`. The first
index is the frequency row and the second the body path; see [the
frequency sweep](#frequency-sweep). The value format is
`Z = %ld dOhm P = %ld centideg. ret=0x%x` at `0xA2BFE`. The labels
`dOhm` and `centideg` are literal. Reading those labels as deci-ohms
(tenths of an ohm) and hundredths of a degree is derived from the unit
prefixes, not a separate calibration check.

The string `bia segmental metrics not computable` at `0xA2A43` identifies
a segmental computation failure path. It is reached when one of the six
body paths has no value at 5, 50 or 250 kHz (`FUN_0001173C`). The
body-composition formulas were not traced for WBS08; the
[WBS13 BIA computation](../../wbs13/1311/10-measurement-body-composition.md)
is a comparison, not a mapping of the WBS08 outputs.

### Frequency sweep

`FUN_00012678` measures 11 frequencies over 7 body paths, but keeps the
results of four frequencies only:

| Row | Frequency | Magnitude type | Phase type | Used for body composition |
| ---: | --- | ---: | ---: | --- |
| 0 | 5 kHz | 176 | 200 | magnitude |
| 1 | 50 kHz | 177 | 202 | magnitude |
| 2 | 250 kHz | 178 | 203 | magnitude |
| 3 | 6.25 kHz | 189 | 201 | not seen in the traced functions |

The paths 0 to 6 are between the legs, right body, right arm, right leg,
left body, left arm and left leg. They are recorded with the `position`
values 6, 9, 2, 11, 8, 3 and 10.

The other seven (10, 20, 30, 40, 100, 150 and 200 kHz) end up only in a
raw record. The driver also knows 500 and 800 kHz, which the sweep does
not use. The tables, the code behind this and what it would take to
enable more frequencies are in the [comparison with the
WBS15](18-wbs15-comparison.md#how-the-wbs08-measures-impedance).

## Combined IPG, BCG and ECG acquisition

The console help at `0xA1647` describes a combined acquisition:

```text
ipgbcgecg <acq_time> <stab_time> <mux_id> <mux afe> <bcg_ipg_en> <ecg_short>
```

The status format at `0xA1695` labels the acquisition in seconds and
names `stab`, `mux_id`, `afe_mux`, `bcg_ipg_en` and `ecg_short_en`.
The header at `0xA16E9` is `idx, la_diff, ra_diff, ipg, bcg`. Together
these name IPG (impedance plethysmography), BCG (ballistocardiography)
and ECG (electrocardiography) in one acquisition. They do not establish
sampling rates or show that the MAX30009 supplies all three signals.

## ECG and atrial fibrillation

- `[ECG][DETECT] la=%d, ra=%d, ll=%d, duration=%d` at `0xA2B28` names
  the lead-detection path. Reading `la`, `ra` and `ll` as left arm,
  right arm and left leg is derived from standard ECG terminology; the
  physical electrode routing was not traced.
- `ecg_res` at `0xA15C5` and `Last ECG: %ld` at `0xA178A` name result
  diagnostics. `[ECG] Could not initialize QRS detection` at `0xAB12B`
  names the QRS detector. The table header at `0xB1DA7` names the P
  wave, QRS complex and T wave; the nearby `[ECG WAVE]` logs report PQ,
  QRS, QT and QTc in milliseconds (`0xB1FDF` through `0xB2025`).
- `afib=%d, hr=%d` at `0xAB614` identifies an atrial-fibrillation result
  alongside heart rate. The preceding classification log at `0xAB586`
  names `n_qrs`, `rmssd`, `pnn50` and `sdnn`. These strings do not
  establish the classification thresholds or the meaning of each label.

## Pulse wave velocity and vascular age

`[SCREEN] res_pwv OK %d %d %ld` at `0xA2A68`, `pwv_n_attr0 : %d` at
`0xA2D8A` and `[SCREEN] vascular_age something went wrong` at `0xA2A87`
name distinct PWV (pulse wave velocity) and vascular-age results. The
logs at `0xAB27D` and `0xAB2CF` name `pwv_vascular_age_centiles` and
`vascular_age_x10`, suggesting an age result based on PWV centiles.
The centile table and conversion were not traced.

The image contains strings for segmental impedance, combined cardio
acquisition, ECG/AFib and PWV/vascular age. BIA body-composition
paths are also named, but this inventory does not establish hardware
presence or identical algorithms across Withings models.

## Functions and upload

`FUN_00012678` runs a bioimpedance measurement (`BIA_START`,
`BIA VERIF STOP`, `BIA_STOP`), and `FUN_000128B8` is a
measurement/recognition dispatcher (`MEAS_SUDO`, `MEAS_CARDIO`,
`MEAS UNKNOWN`, `No users in dblib.`). Weigh-in results are uploaded
with the standard Withings `batchstore` request: `FUN_0004E160` appends
each `{"value":%d,"type":%d,"unit":%d,"position":%d}` entry (`0x4E18C`)
into the `{"measuregrps":[{"meastime":…,"algo":…,"measures":[…]}]}` body
built around the pointer table at `0x4E430`. The numeric type codes are
set by the measurement modules at runtime, so the full set this model
emits is not known; the impedance types are [listed
above](#frequency-sweep). See the [function
map](14-function-map.md) for the WBS13 pairing (the emitter sits inside
WBS13's `FUN_0801361C`).

**ECG results and signals go over two different requests, not
`batchstore`.** `FUN_00025688` is the combined ECG/PWV acquisition and
classification routine; its result reaches the cloud through
`/measure action=store`, and its raw signal through
`/v2/signal action=store`. Both requests, their exact field layouts,
the required reply shapes, and what makes a recording survive or be
deleted after an upload attempt (including a `503`) are traced in full,
with addresses, in [the ECG and signal protocol
page](17-ecg-signal-protocol.md).
