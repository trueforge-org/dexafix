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
  hrv_quality_score`. A Forbes-style "prior"/model-fit naming convention (`pft_mvt_dsp`,
  `pft_mvt_zcr`, `pft_pressure_var`) and `asleep_forest_proba` (a random-forest-style probability
  name) suggest an on-device ML/statistical sleep-staging model, not traced to specific decompiled
  functions in this pass.
- A `light_sensor` string is present — an ambient-light sensor, separate from the pressure
  pipeline, plausibly for automatic screen dimming (see Display below) or detecting whether the
  room is dark (bedtime context).

None of this is traced to specific function addresses in this pass (2,512 un-symbolised functions
in the application section; see `functions.md`); the strings establish the subsystem's existence
and shape, not a per-function map.

## User recognition

**Observed**: `"[CONNECTIVITY] User ID = 0, not installed or dissociated?"` shows the device has a
per-session user-ID concept and a specific "not yet associated" state (`User ID = 0`). Unlike a
scale (which recognises a user by comparing a new weight+impedance reading against each household
member's known values), **no per-user signature-matching string** (weight range, impedance
fingerprint, etc.) was found for this device — **inferred, not confirmed**: a sleep mat has no
obvious equivalent signal to recognise *which* household member is lying on it from pressure
alone, so user assignment plausibly happens by side-of-bed/session context or app-side selection
rather than on-device recognition, consistent with `docs/developer/21-more-withings-devices-plan.md`'s
own note (section 4, cited for this product) that the model needs "a per-side (not per-user)
recognition rule" if ever supported. This pass found no string contradicting that plan, and no
string confirming exactly how user assignment works either — left **unknown**.

## Display

**Observed**: `oled_luminance`, `oled_consumption` name an **OLED** display (not the dual-LCD
controller documented for `WBS04`), consistent with the Sleep Analyzer's simple status-light-style
indicator rather than a scale's numeric weight display. No further display-driver detail (specific
controller chip, resolution) was found in this image's strings.

## Power

**Observed**: unlike `WBS04`'s review (which found a battery-charger/gate subsystem with charging
state strings), this image has no charging/`VBAT`/charger-gate string, and — specifically —
`"[WSLIB] Battery level not found"` names the **expected-failure** case of looking up a battery
level and not finding one. The only other battery-shaped strings are `CM_ERROR_BATTERY` (a generic
error-code name from the shared "Connectivity Manager" library, not evidence a battery exists on
this product) and the `batterylvl=%d` field in the shared cloud-enrolment query template
(`05-network-protocol.md`), again part of a library shared across Withings' product line.
**Inferred**: taken together, this points to a mains/USB-powered device with no battery hardware
at all, matching the Sleep Analyzer's known form factor (a mattress sensor connected by cable to a
wall adapter) — the explicit "not found" string is stronger evidence for this than a mere absence
of battery strings would be, though it does not by itself rule out some minor coin-cell/backup
battery that this pass's string search did not surface.

## UART / console shell

**Observed**: the same interactive debug-shell pattern as `WBS04`
(`"\rshell>%s"`, `"shell>"`, `"[SHELL] Shell task creation failed"`), plus
`"***************** UART IS CONNECTED *****************"` and `"UART_RX_DMA_SRC not handled"`
(DMA-driven UART RX). The `spiflash erase all -y` destructive command (`02-memory-and-boot.md`)
lives in this same shell surface. Not individually walked command-by-command in this pass (same
caveat as `WBS04`'s review).

## Open questions

- Whether sleep-stage classification runs fully on-device or only light pre-processing happens
  on-device with the cloud doing the heavier model inference (the `pft_*`/`asleep_forest_proba`
  naming suggests on-device, not confirmed).
- Exact OLED controller part.
- How (or whether) side-of-bed/user assignment is actually determined.
