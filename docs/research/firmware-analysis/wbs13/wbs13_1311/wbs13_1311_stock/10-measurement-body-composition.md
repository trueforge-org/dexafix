# 10 — Weight, impedance and body composition (WBS13 stock 1311)

The WBS13 Body Smart measures **weight** (load cells) and **bio-impedance**
(a Maxim MAX30009 BioZ analog front end), and computes body composition on the
STM32 with a floating-point algorithm the firmware calls **"suizei"**. This maps
onto the Withings measure types the scale uploads (`docs/developer/12-yow-design.md`
§6). Addresses are application VAs (base `0x08008000`); everything is **observed**
from strings unless marked.

## Weight path (`[WEIGHT]`, `[SCALE]`, `[m …]`)

- Tare + step detection: `[WEIGHT] wait for step down...`, `[WEIGHT] Timeout
  wait for step down, force tare`, `[WEIGHT] Aborted weight measure, redo tare`,
  `[m No weight detected, redo tare`, `New tare %u (previous %u)`.
- Measure + validity: `[m Measured weight %lug`, `[m Found weight %d measured
  %dg`, `[m %dg invalid, retry`, `weight = %i kg`, `[SCALE] Cap weight %dg ->
  %dg`, `[SCALE] Weight ko rc=%d`.
- Calibration: `[WEIGHT] Missing wcal param`, `[WEIGHT] Check calibration
  failed`, `[WEIGHT INIT] Local g %lu`, console mode `1: full weight verif`,
  `7: corner weight verif`.
- Multi-user disambiguation when several candidates match: `[WEIGHT] Choosing
  between:`, `[WEIGHT] user select :` (user recognition from the recognition
  weight sent in the session roster; `11-…`).

## Bio-impedance front end — Maxim MAX30009 (`[MAX30009]`, `BIOZ_*`)

A dedicated SPI-attached BioZ/IPG sensor measured by a large driver (console:
`init`, `release`, `basic`, `vref_en`, `calib_on_electrode`). It exposes dozens
of registers (`BIOZ_VDRV_MAG`, `BIOZ_IDRV_RGE`, `BIOZ_GAIN`, `BIOZ_I_EN`,
`BIOZ_Q_EN`, `BIOZ_I_CLK_PHASE`, `BIOZ_Q_CLK_PHASE`, `BIOZ_DAC_OSR`,
`BIOZ_ADC_OSR`, `BIOZ_HI_THRESH`/`BIOZ_LO_THRESH`, …).

- **Two-frequency impedance.** The scale drives a current and measures complex
  impedance at **6.25 kHz and 50 kHz**: `At 6250 kHz, Z = %li dOhms, phase = %li
  cenideg.`, `At 50000 kHz, Z = %li dOhms, phase = %li cenideg.`, summarised as
  `z6_25=%f phase6_25=%f z50=%f phase50=%f` and `Phase 50 = %f deg`, `Mag 6.25 =
  %i ohm`. Factory/diagnostic: `[m max30009 do z freq=%d rc=%d modz=%d
  phase_z=%d`, `[m Factory verif freq=%d rc=%d modz=%ld phase_z=%ld`.
- **Electrode routing.** `afe_mux=0x%08x`, `mux=bia_between_legs`,
  `freq_id=%d, mux=…, mod=%d, phase=%d` — the AFE is multiplexed across
  electrodes (leg-to-leg for a scale).
- **Heart rate / BCG+IPG.** `en_bcg`, `Nobody on the scale (BCG)`, `bcg [time
  (s)]`, `heart_rate [<duration> <hr_conv_time> <afe_mux> …]`, and the uploaded
  signal `{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":[…` — a
  ballistocardiogram (BCG, from the load cells) combined with an impedance
  plethysmogram (IPG, from the AFE) to derive heart rate.

## The "suizei" BIA algorithm — `FUN_0801361C`

Confirmed by pseudocode. Inputs: the measured `z6_25/phase6_25/z50/phase50`,
plus `weight`, `height`, `age`, `sex` and `body_mode` (athlete/standard). It logs
`bia compute sex=%d body_mode=%d age=%f height=%f weight=%f` (uses the FPU:
`VectorSignedToFloat`, float constants), calls `FUN_08013424` for the fit, and
produces the composition set:

```text
[BIA] fat=%d fatfree=%d water=%d muscle=%d bone=%d visceral_x10=%d bmr=%d mage=%d
Fat mass = %f, muscle mass = %f, water mass = %f, bone_mass = %f
```

Console entry points: `suizei measure [weight] [height] [age] [sex]` and
`suizei offline [phase 50 kHz] [mag 50 kHz] [p 6.25 kHz] [m 6.25 kHz] [weight]
[height] [age] [sex]`.

## Mapping to the Withings cloud measure types

The scale uploads these as a `measuregrps` batch (`08-cloud-protocol.md`,
`/measure action=batchstore`). The raw impedance magnitude/phase at the two
frequencies and the AFE status are the "impedance path" `docs/developer/12-yow-design.md`
§6 names — the raw inputs (Withings types **177/178/189**, phases **201–203**,
status **207**) that only a WBS13 on YOW-capable firmware exposes, alongside the
calculated composition (fat 8, fat-free 5, water 77/168/169, muscle 76, bone 88,
visceral 170, BMR/metabolic age 226/227) and the weight (type 1). The firmware
therefore both **measures** (weight, two-frequency complex impedance) and
**calculates** (the suizei composition), exactly the measured-vs-calculated
split DexaFix relies on. The actual DexaFix estimation/calibration is done
server-side from these raw values; this firmware is the source of them.
