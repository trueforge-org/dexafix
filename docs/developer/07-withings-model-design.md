# Withings model design

Status: proposed, not implemented. This note is a plan for reverse-engineering the formulas a
Withings scale uses for body composition, so that DexaFix can correct the scale at the root instead
of field by field. Nothing here describes how the app behaves today; for that, see
[Estimation details](03-estimation-details.md).

## Why

Today each field is corrected on its own: on a DEXA day the offset (DEXA minus scale) is recorded
for body fat % and bone mass, and blended between scans with a smoothstep curve. That has limits:

- The fields are corrected separately, so they can drift apart from what the scale's own formulas
  would give for the same body.
- The offset is fixed between scans, but the scale's error depends on the body: the backtest in
  `pkg/estimate/backtest_test.go` already assumes an error that follows lean mass (`errorLaw`).
- When Withings changes its formulas, an old offset is applied to new numbers that no longer match
  it.

If we know how Withings gets from its measurement to the numbers it reports, a scan only has to
correct one personal parameter of that model. Every other field then follows from the model, stays
consistent with the others and scales with the body.

## What Withings gives us

The scale measures weight and electrical impedance. Raw impedance is never in the API. Everything
else is calculated by Withings. These are the values a getmeas group returns that matter here (codes
from `pkg/models/measuretypes.go`):

| Code | Key | Kind |
| --- | --- | --- |
| 1 | `weight_kg` | measured |
| 77 | `hydration_kg` | derived from impedance (total body water) |
| 168 | `extracellular_water_kg` | derived from impedance |
| 169 | `intracellular_water_kg` | derived from impedance |
| 5 | `fat_free_mass_kg` | derived |
| 6 | `fat_ratio_pct` | derived |
| 8 | `fat_mass_kg` | derived |
| 76 | `muscle_mass_kg` | derived |
| 88 | `bone_mass_kg` | derived |
| 170 | `visceral_fat_index` | derived |
| 173 to 175 | segmental fat-free, fat and muscle mass | derived |
| 226, 227 | basal metabolic rate, metabolic age | derived |

The water values are the closest we get to the impedance, so they are the inputs of the model.
Withings also knows the height, sex, age and athlete mode of the person. DexaFix stores the height,
the birth date (from it, the age on the day of each reading), the sex (male, female or intersex) and
an athlete-mode flag per reading.

## What the data already shows

A check on one real export (933 Withings readings over four years, athlete mode off, aggregates
only):

| Relation | Mean | SD | Reading |
| --- | --- | --- | --- |
| fat-free mass + fat mass − weight | −0.0001 kg | 0.002 | FM = W − FFM, up to rounding |
| bone / fat-free mass | 0.0502 | 0.0002 | bone is a fixed 5.0 % of FFM |
| muscle + bone − fat-free mass | −0.01 kg | 0.009 | muscle = FFM − bone, up to rounding |
| hydration / fat-free mass | 0.701 | 0.009 | not constant, so water is an input of its own |
| hydration / weight | 0.619 | 0.017 | |

So the derived values form a chain:

```text
impedance ──> water (TBW, ECW, ICW) ──> FFM ──> FM = W − FFM
                                          ├──> bone = 0.05 × FFM
                                          └──> muscle = FFM − bone
```

The unknown step is how FFM follows from the water values, weight, height, age, sex and athlete mode.

Split by year, the same export hints that the formulas changed. Bone / FFM goes 0.0500, 0.0501,
0.0502, 0.0504, and its spread triples from 2025 (SD 0.0001 to 0.0003). Hydration / FFM goes 0.702,
0.707, 0.701, 0.693, and its spread nearly triples in 2026 (SD 0.005 to 0.014). A ratio that was
fixed and starts to vary looks like a change of formula, not a change of body.

## Candidate forms

From simplest to richest, for the step from water to FFM:

1. `FFM = TBW / h`, with a hydration fraction `h` that depends on the water split:
   `h = a + b × ECW / TBW`.
2. A linear regression in the style of published BIA equations:
   `FFM = c0 + c1 × TBW + c2 × W + c3 × H + c4 × age + c5 × sex`.
3. Form 2 with a second set of coefficients for athlete mode.
4. Withings calculates FFM and TBW each straight from impedance, as linear functions of `H² / Z`.
   Then the pair of them gives a hidden `H² / Z` for every reading, and that becomes the input.

A form is accepted when its residuals are at the level of the API's rounding.

## Method

### Step 1: identities

Check each exact relation above per reading, with the rounding of the API units as the tolerance.
Record which ones hold, per device model where the stored raw group (`Raw` of a measurement) names
one.

### Step 2: fit the model on the scale's own readings

We reproduce Withings, not the truth, so no DEXA scan is needed: every reading is a data point. Fit
the candidate forms with robust least squares (Huber loss, so a guest's or an odd reading does not
pull the fit). Compare them by residual SD and BIC.

### Step 3: algorithm changes over time

Withings changes its formulas with firmware and app updates. The history is treated as several
**eras**, each with its own model, not as one.

- **Find the boundaries.** Fit the model in rolling windows (for example 30 readings) and run
  change-point detection (PELT or binary segmentation, BIC penalty) on the residuals and on the
  ratios that should be constant. A step in bone / FFM, hydration / FFM or a coefficient marks a
  boundary. A change of `model` or `deviceid` in the raw group confirms one.
- **Tell a formula change from a body change.** A body change moves the inputs (water, weight) and
  the outputs together, along the same model. A formula change moves the outputs while the inputs
  stay. So: apply the previous era's model to the new readings. A step in the residuals without a
  step in the inputs is a formula change.
- **One model per era.** Each era gets an id, a start and end date, a form and coefficients. Eras
  whose coefficients agree within the rounding noise are merged, so a change that is undone later is
  recognised.
- **Rewritten history.** Withings sometimes recalculates old values. A re-import that changes stored
  readings (counted as updates by `pkg/backend/body/reconcile.go`) is itself a signal, logged per era.
- **Test it.** The backtest gets a made-up history with a formula switch half-way, to show that the
  switch is found and the estimate does not jump.

### Step 4: constants and personal inputs

Coefficients that are the same for every user are Withings' constants. Those that differ are
personal inputs (age, sex, athlete mode). This needs the data of several users (see
[Admin view](#withings-model-admin-view)).

### Step 5: calibrate to DEXA

With the model of an era known, ask which single personal parameter (the hydration fraction `h`, or
the FFM intercept) makes the scale agree with a DEXA scan. Blend *that* parameter between scans, the
way the offsets are blended today, and calculate every field through the model.

Calibration is per era. A scan calibrates the parameter in the era it falls in. Across an era
boundary the parameter is carried over through the model (same body, new formula), not the old
offset. A new era without a scan uses the carried-over parameter and is marked as less certain.

### Step 6: backtest and decide

Add the model as a new `method` in `pkg/estimate/backtest_test.go`, next to `time`, and run it on the
three tiers there (made up, real, real with made-up scans). It replaces the offsets only if it does
better. If a fit is poor (residuals well above the rounding), the offsets stay in use.

## Athlete mode

Athlete mode is a setting of the person in the Withings app that switches the fat and muscle
formulas. It takes effect after two or three weigh-ins or 24 hours. Today every Withings import gets
the user's default athlete mode in DexaFix, not the mode the scale used.

The public API does not say which mode a reading was taken in: no field of a getmeas group or measure
is documented for it, and no user or device call returns the setting. Each measure does carry the
undocumented fields `algo`, `fm` and `fw`, which client libraries mark as deprecated. They might
encode the formula. DexaFix already keeps them, in the raw group of each measurement.

So, in this order:

1. **Experiment.** A user switches athlete mode on for a few days, then off, and imports again. An
   aggregate check of `algo`, `fm` and `fw` per day shows whether any of them follows the mode.
2. **If one does,** the Withings worker reads it and sets the athlete mode of each imported reading.
   The user's default is then used only when the field is missing.
3. **If none does,** the mode is inferred: athlete readings fit a second set of coefficients (form 3
   above), so each reading can be assigned to the model it fits.

## Admin view {#withings-model-admin-view}

The model is fitted on **all users' Withings readings**, so it gets better with every user and a
formula change is seen across the whole server. A "Withings model" section on the
[Admin page](../admin/09-the-admin-page.md) shows:

- **The current model:** the form, the coefficients with confidence intervals, the identities (bone
  / FFM, muscle + bone = FFM), the residual SD against the rounding, how many readings and users it
  is fitted on, and when it was last fitted.
- **A table of deviation over time:** one row per month and one per era, with readings, users, each
  coefficient and ratio, the residual SD, and the deviation from the previous row and from the
  overall model. A deviation beyond the noise is highlighted. Era boundaries are marked with the
  evidence, for example "bone / FFM step +0.0003, inputs unchanged".
- **Agreement with DEXA** where scans exist: the mean error after model calibration against the mean
  error of the offsets, so the administrator can see whether the model is worth switching on.
- **The share of readings per athlete mode,** when it can be read or inferred.

Privacy: the view shows aggregates only, never one user's values. A row with fewer than a minimum
number of users (for example 3) is not broken out, because one user's row would be their health
data. A user's personal parameters are shown only on their own estimates page.

How it fits the architecture:

- The body service computes the fit, because it holds the readings. The main backend calls it with
  an admin token for subject 0, the existing way to read totals across users (`ScopeAdmin` in
  `pkg/shared/bodyapi`). The backend checks the admin role, as for every admin page.
- Fitting every user is expensive, so it runs as a scheduled job in the existing job queue, and the
  latest result is stored in a new table (a new migration). The page only reads it; a "Refit now"
  button queues the job.
- The model itself lives in `pkg/estimate` as pure maths without I/O, next to `Compute`.

## Tools for the investigation

An offline analysis, as a Go test behind `-export` like the backtest, reads a DexaFix export and logs
aggregates only, so no personal data is committed. It needs an export that includes the measurements
(the water split, ECW and ICW), which older exports do not have.

## Risks and limits

- An era that is too short has too few readings for a model of its own until more data arrives.
- Different scale models may use different formulas.
- The API rounds its values, which limits how precisely coefficients can be recovered.
- A fitted model reproduces the outputs; it is not necessarily the formula Withings uses.
- We only fit values we legitimately receive. No app or firmware is decompiled.

## Milestones

1. Identity checks and a first change-point scan on a real export.
2. Fit per era: FFM from the water values, weight, height and age, per user.
3. Constants across users.
4. Calibration to DEXA through the model parameter.
5. The admin view on all users' data.
6. Backtest, and if the model does better, an option on the settings page.

## Open questions

- The minimum number of users per row in the admin view, and whether a user can opt out of the
  shared fit.
- Store the detected eras in a table, or recompute them on every fit.
- Store the sex of a user as well.
- Separate models per scale model.
- The threshold below which a fit is too poor and the offsets stay.
