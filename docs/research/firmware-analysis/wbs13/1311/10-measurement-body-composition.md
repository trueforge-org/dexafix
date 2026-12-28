# Weight, impedance and body composition

Application addresses use base `0x08008000`.

## Weight path

Strings show tare, step detection, filtering, calibration checks and
candidate selection:

- `[WEIGHT] wait for step down...`, `[WEIGHT] Timeout wait for step
  down, force tare`, `[WEIGHT] Aborted weight measure, redo tare`,
  `No weight detected, redo tare`, `New tare %u (previous %u)`.
- `Measured weight %lug`, `Found weight %d measured %dg`, `invalid,
  retry`, `weight = %i kg`, `Cap weight %dg -> %dg`, `Weight ko rc=%d`.
- `Missing wcal param`, `Check calibration failed`, `Local g %lu`;
  console test modes include `1: full weight verif` and `7: corner
  weight verif`.
- User selection strings `[WEIGHT] Choosing between:` and
  `[WEIGHT] user select :` (trailing space in the literal) appear in
  the weight code.

## Bio-impedance front end

The application contains a driver named for the Maxim MAX30009
(`[MAX30009]` log strings and a `BIOZ_*` register-name block beginning
at offset `0x8AB50`, including `BIOZ_VDRV_MAG`, `BIOZ_IDRV_RGE`,
`BIOZ_GAIN`, `BIOZ_I_EN`, `BIOZ_Q_EN`, `BIOZ_CLK_PHASE`,
`BIOZ_DAC_OSR`, `BIOZ_ADC_OSR`, `BIOZ_HI_THRESH` and
`BIOZ_LO_THRESH`). The bus and chip variant were not confirmed from
hardware.

Two measurement frequencies appear in console help and logs:

- The `suizei` help text says `suizei offline [phase 50 kHz] [mag 50
  kHz] [p 6.25 kHz] [m 6.25 kHz] [weight] [height] [age] [sex]`.
- The literal log formats say `At 6250 kHz, Z = %li dOhms, phase = %li
  cenideg.` and `At 50000 kHz, Z = %li dOhms, phase = %li cenideg.`;
  summary strings are `z6_25=%f phase6_25=%f z50=%f phase50=%f`,
  `Phase 50 = %f deg` and `Mag 6.25 = %i ohm`.
- Diagnostic strings include `[SCALE] BIA retry=%d (freq %d/%d)`,
  `[m max30009 do z freq=%d rc=%d modz=%d phase_z=%d`, `Factory verif
  freq=%d rc=%d modz=%ld phase_z=%ld`, `afe_mux=0x%08x`,
  `freq_id=%d, mux=bia_between_legs, mod=%d, phase=%d, rc=%d` and
  `[MAX30009] Invalid data tag: %x.`

The log labels `6250 kHz`/`50000 kHz` are literal; the console help
uses `6.25 kHz`/`50 kHz`. The unit label in the logs is not consistent
with the numeric value, so the actual values are recorded as shown.

Strings for heart-rate signals are `en_bcg`, `Nobody on the scale
(BCG)`, `heart_rate [<duration> <hr_conv_time> <afe_mux>
<fakemeas_userid> <exg_detect> <bcg_detect> <handle_detected>]` and
`%s{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":["`. They show a
BCG/IPG signal path and heart-rate feature; the algorithm was not
traced.

## BIA computation

The console help says `Runs the suizei BIA algorithm.` The function
`FUN_0801361C` is the computation path:

- It reads a structure containing impedance values, weight, height,
  age, sex and `body_mode`, logs `bia compute sex=%d body_mode=%d
  age=%f height=%f weight=%f` and `z6_25=%f phase6_25=%f z50=%f
  phase50=%f`, and uses the FPU conversions (for example the
  decompiled `VectorSignedToFloat` intrinsic).
- It calls `FUN_08013424`, which computes output fields through eight
  helper routines, returns a status mask, and logs `[BIA] ret=%d
  algo=%u` and `[BIA] fat=%d fatfree=%d water=%d muscle=%d bone=%d
  visceral_x10=%d bmr=%d mage=%d`.
- It emits measure records with the following Withings type codes
  observed in the pseudocode: `0xBD` (189), `0xC9` (201), `0xB1` (177),
  `0xCA` (202), `0xB2` (178), `0xCB` (203), `8`, `5`, `0x4D` (77),
  `0x58` (88), `0x4C` (76), `0xAA` (170), `0xE2` (226), `0xE3` (227)
  and `0xCF` (207). These match the design document's mapping: fat 8,
  fat-free 5, water 77, bone 88, muscle 76, visceral fat 170, BMR 226,
  metabolic age 227, status 207, impedance 177/178/189 and phase
  201–203. The firmware evidence is the presence of those codes in the
  emitted records; the human-readable names come from the design
  document.
- The console entry points are the help strings `suizei offline ...`
  and `suizei measure [weight] [height] [age] [sex]`; the help says all
  arguments are optional and default to "MBO's values". This is a
  diagnostic entry point, not evidence that readings are stored
  offline.

The firmware therefore measures weight and complex impedance and also
calculates body composition locally; DexaFix's server-side estimation
and calibration are separate from this implementation.
