# Measurement, display and power

## Measurement: under-mattress pressure sensing, not body weight

**This is the central evidence for the product identification in `README.md`.** Unlike every
scale image already reviewed in this repository (`WS30`, `WBS04`, `WBS05`, `WBS06`, `WBS13`,
`WBS05S`), this application section has **no** load-cell, strain-gauge, HX711/ADC-weight,
impedance ("bioimpedance"), fat/muscle/bone-mass, or Withings measure-type-code (`measuretypes.go`
style: fat-free mass, fat %, hydration, …) strings anywhere. Instead, every raw-sensing string
names a **pressure** sensor sampled through the MCU's own ADC:

| Evidence | Role |
| --- | --- |
| `"[ACQUISITION] processing_q full (PROCESS_PRESSURE_DATA)"` | a queued acquisition pipeline whose job is literally named processing pressure data |
| `"Pressure ADC %d, mmHg(*100) %d -> "`, `"p_mean_adc = %d"`, `"Pressure: %d, sample : %d"` | raw ADC counts converted to pressure in **mmHg × 100** |
| `"[PRESSURE] Gain index: offset (mmHg), offset (ADC), calibration pt (ADC), calibration pt (mmHg)"`, `"[PRESSURE] Pressure calibration loaded"` / `"[PRESSURE] Load calibration fail"`, `"[PRESSURE] Calibration written "` / `"$%%%$%%%$%%%$%%%%[PRESSURE] error, calibration was not written "` | a two-point (gain/offset) ADC-to-mmHg calibration stored on-device, loaded and validated at boot |
| `"[DBLIB_RAM] Saving pressure logs"`, `"down_pressure"`, `"filtered_pressure %02ld,%ld"` | pressure-log buffering/filtering |
| `get_adc`, `"[MAIN] Fail to adc_request"`, `"(ADC request failed"` | the ADC driver surface the pressure pipeline sits on |

This is consistent with the Sleep Analyzer's known hardware: an under-mattress sensor **pad/mat**
using a pneumatic pressure sensor (not load cells), which detects body movement, respiration and
heartbeat as pressure oscillations, not weight.

## Derived sleep metrics

**Observed**, a rich set of sleep-specific signal-processing and output fields:

- Sleep staging/activity: `"[LIVE] sleep_stage=%d"`, `"ASLEEP"`/`"--- Begin of CSV for debug :
  ASLEEP ---"`, `deepsleepduration`, `lightsleepduration`, `remsleepduration`,
  `durationtosleep`, `"[LIVE ACTIVITY] User fall asleep (store_enable = %d / ongoing = %d)"`.
- Breathing/apnea: `apnea`, `apnea_hypopnea_index`, `apnea_activated`, `apnea_medical_result`,
  `apnea_medical_status`, `breathing_event_probability`, `breathing`.
- Movement: `mvt_score`, `mvt_score_avg`, `mvt_active_duration`, `"idx,p_mvt,p_mvt_mmHg(*100),
  p_resp"` (movement and respiration are both derived from the same pressure-ADC channel, by the
  `mmHg` unit reused here).
- Snoring: `"--- Begin of CSV for debug : SNORING ---"`, `snoring_episodes`,
  `&snoring_enabled=%d`.
- Heart/cardiac: `hrv_sdnn_1`, `hrv_rmssd`, `hrv_quality_score`, `afib_proba` (atrial-fibrillation
  probability) — all listed together in one CSV header string:
  `breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd,afib_proba,mvt_score,
  hrv_quality_score`.

The `pft_*` and `asleep_forest_proba` names suggest features and a
classifier output. They do not identify a particular model or establish
which stages the cloud recomputes.

## On-device numerical processing

Application addresses below are linked addresses. At `0x5923c` the
initializer passes a substructure to `0x44a54`, which installs ten pairs
of pointers in a 1,792-byte working area. The processing path at `0x49d8`
passes the same substructure to `0x44b38`, then `0x59522` starts a chain
of numerical stages. Each calls `0x46484`, which starts each output with
a 16-bit bias and accumulates products across a row of 16-bit weights.

| Stage | First matrix | Second matrix |
| --- | ---: | ---: |
| `0x59522` | 102 × 10 | 60 × 10 |
| `0x5946a` | 70 × 11 | 77 × 11 |
| `0x593b8` | 88 × 12 | 96 × 12 |
| `0x59302` | 108 × 13 | 117 × 13 |

For example, the 13 biases at application offset `0x5cde0` occupy 26
bytes, followed immediately by the 108 × 13 weights. The matrix ends at
`0x5d8f2`, the next bias array. The same arithmetic puts the end of the
88 × 12 matrix at `0x5ea62`. This explains two [entropy scan
results](06-tls.md). It establishes local computation, not a mapping of
these outputs to a particular clinical metric.

## User recognition

The user update path at `0x2878c` reports a zero user ID. The connectivity
path at `0x8d20` associates zero with an uninstalled or dissociated device.
The [sleep records](05-network-protocol.md) include a user ID, but neither
path establishes identification by pressure, side of the bed or comparison
against several sleepers. The left/right channel text concerns Wi-Fi.

## Display, power and diagnostics

`0x1a12c` compares names including `oled_consumption` and `oled_luminance`.
Those names and `light_sensor` are not evidence of a fitted OLED, a light
sensor or automatic dimming. Likewise, a battery field in a shared request
and a missing-level diagnostic do not establish the power circuitry.
The firmware includes UART and shell diagnostics. Their availability on
retail hardware was not tested.
