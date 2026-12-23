# Withings model design

Status: the admin page and its monthly fit are implemented (see [Admin view](#withings-model-admin-view)).
The rest, such as reading the athlete mode and comparing users, is proposed. This note is about one
thing: **how a Withings scale turns what it measures into the body-composition numbers it reports,
and when that changes**. It uses the scale's own readings and nothing else. It has nothing to do with
DEXA scans or with correcting the scale; that is a separate topic, see
[Calibration ideas](08-calibration-ideas.md). How the estimates work today is in
[Estimation details](03-estimation-details.md).

## Why

If we know how Withings gets from its measurement to the numbers it reports, we can see:

- which of the reported values are measured and which are calculated from others (and so carry no
  new information);
- that Withings changed its formulas, and when. An old and a new number then do not mean the same
  thing, and a long history is really several histories;
- whether a setting of the person, such as athlete mode, changed what the scale reports.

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
the sex and the birth date of a user (from it, the age on the day of each reading) and an
athlete-mode flag per reading. That flag is the user's default, not what the scale used: the API does
not say (see [Athlete mode](#athlete-mode)).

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

The formulas we found for each step, per scale and algorithm version, with how far off they are, are in
[Withings algorithm findings](10-withings-algorithm.md). It also corrects the bone row above: bone is
a straight line in FFM (0.046 × FFM + 0.26 on the Body Scan), not a fixed share, and on the Body+
muscle is 0.015 kg below FFM minus bone.

So the derived values form a chain:

```text
impedance ──> water (TBW, ECW, ICW) ──> FFM ──> FM = W − FFM
                                          ├──> bone = 0.046 × FFM + 0.26
                                          └──> muscle = FFM − bone
```

The unknown step is how FFM follows from the water values, weight, height, age, sex and athlete mode.

Split by year, the same export hints that the formulas changed. Bone / FFM goes 0.0500, 0.0501,
0.0502, 0.0504, and its spread triples from 2025 (SD 0.0001 to 0.0003). Hydration / FFM goes 0.702,
0.707, 0.701, 0.693, and its spread nearly triples in 2026 (SD 0.005 to 0.014). A ratio that was
fixed and starts to vary looks like a change of formula, not a change of body.

## Why every user is fitted on their own

The formulas depend on settings of the person that the API does not show, athlete mode above all. If
readings of several users were fitted together, a user in athlete mode would pull the coefficients of
everyone else, and the result would be a formula that nobody's scale uses. So **every user is fitted
on their own readings and users are never pooled**. This also gives a way to see a change of mode: it
shows up in that user's own history as a change of formula, in the month the mode took effect.

What can still be compared between users is the result: whether the constants (such as bone being a
share of FFM) come out the same for everybody. That compares fitted values; it does not pool
readings.

## Candidate forms

From simplest to richest, for the step from water to FFM:

1. `FFM = TBW / h`, with a hydration fraction `h` that depends on the water split:
   `h = a + b × ECW / TBW`.
2. A linear regression in the style of published BIA equations:
   `FFM = c0 + c1 × TBW + c2 × W + c3 × H + c4 × age + c5 × sex`.
3. Form 2 with a second set of coefficients for athlete mode.
4. Withings calculates FFM and TBW each straight from impedance, as linear functions of `H² / Z`.
   Then the pair of them gives a hidden `H² / Z` for every reading, and that becomes the input.

A form is accepted when its residuals are at the level of the API's rounding. What is implemented is
form 2, with the ECW as one more column.

## Method

All steps work on one user's Withings readings: those taken by a device (manual entries are left out,
nothing calculated them) that have a weight and a water value. The maths is pure code in
`pkg/estimate/withingsmodel.go`.

### Step 1: the chain and the checks (implemented)

For every scale and algorithm version (`pkg/estimate/withingschain.go`) the chain of
[Withings algorithm findings](10-withings-algorithm.md) is measured on the user's own readings: the
exact rules (fat mass, fat %, total water, muscle, the three segment sums) and the fitted lines (FFM
from ECW, ICW and weight, or from TBW and weight on a Body+; bone from FFM; BMR from FFM and fat
mass; visceral fat index from fat mass; metabolic age from BMR, weight and age), each with its errors,
a held-out and a cross-validated error and a grade. A muscle rule that does not hold is also measured
with a constant.

Per calendar month (UTC) these are computed, each as a mean and a standard deviation over the
readings that have the values:

- ECW / total water and total water / weight (the input side),
- fat mass + FFM − weight, muscle + bone − FFM and ECW + ICW − total water, in kg (should be zero),
- the distance of the readings from the FFM, bone, BMR and visceral formulas of their own scale and
  version.

### Step 2: fit the model on the scale's own readings (implemented)

An ordinary least-squares fit of FFM on the ECW, the ICW and the weight when every reading has the
water split (a Body Scan), else on the total water and the weight, with a standard error for each
coefficient and the residual standard deviation. The height, the age and the sex are no inputs: one
person has one height and one sex, and an age is only time. A column that does not vary or that the
columns before it already explain (R² above 1 − 10⁻⁸) is left out. It is fitted per month and over
all months.
Robust fitting (Huber loss) and the comparison of the forms by BIC are not done yet.

### Step 3: algorithm changes over time (implemented)

Withings changes its formulas with firmware and app updates, and a person changes their mode. The
history is treated as several **eras**, each with its own fit.

- **Steps.** A value of a month is marked when it differs from the month before by more than 4
  combined standard errors. Both months need at least 5 readings. The standard deviation of a ratio
  is never taken below what the API's rounding allows, so a perfectly regular ratio does not make
  every wobble a step.
- **Boundaries.** A binary segmentation with a BIC-style penalty (9 + 2 ln m, over m months) runs on
  the monthly series of the mean distance from the bone line and from the FFM fit of the reading's own
  scale and algorithm version. Each
  month is weighted by its standard error. A segment is at least 2 months. Cuts of different series
  within a month of each other are one boundary.
- **Formula change or body change.** A body change moves the inputs and the outputs together, along
  the same model. A formula change moves the outputs while the inputs stay. So at each boundary the
  total water / weight ratio before and after is compared: if it stepped too, the boundary is a change
  of body and starts no era; if not, it is a change of formula.
- **Eras.** The formula boundaries cut the months into eras. Each has a start, an end, the reason it
  starts (the series that stepped, from what to what, and whether the inputs held) and a fit of its
  own.

- **Known changes.** Each reading carries its scale model and the version of the algorithm that
  calculated its composition (see [Withings API notes](09-withings-api-notes.md#algo-a-version-number-in-four-bytes)).
  The month in which the scale or the version with most readings differs from the month before
  starts an era whatever the numbers say, and the month rows show the scales, versions and `fm`
  values. Readings of two scales in one month are still fitted together: models per scale are not
  built.

Not done: merging eras whose coefficients agree again (a change that was undone). A re-import that
changes stored readings (counted as updates by `pkg/backend/body/reconcile.go`) is also a signal
that is not used yet.

### Step 4: validate the model (proposed)

A model is trusted when it reproduces the scale: the residual is at the level of the API's rounding
(1 g in kg units gives 0.01 kg of FFM), months held out of the fit are predicted at that level, and
a made-up history with a formula switch half-way is found (the unit tests do this). A poor fit is
reported as such. Measuring the residual per era against the rounding, and holding out months, is not
built yet.

## Athlete mode

Athlete mode is a setting of the person in the Withings app that switches the fat and muscle
formulas. It takes effect after two or three weigh-ins or 24 hours. Today every Withings import gets
the user's default athlete mode in DexaFix, not the mode the scale used.

The public API documents no field for the mode. Each measure does carry the undocumented fields `algo`
(the version of the algorithm, see [Withings API notes](09-withings-api-notes.md)) and `fm`, the fat
method: 4 is the athlete calculation, 3 and 131 the standard one. That reading comes from scale
firmware and YourOwnWeigh, and applying it to the cloud API is an inference (see
[`fm`](09-withings-api-notes.md#fm)). DexaFix keeps both with each value and names the method; a user
reads it on their [Withings details](../user/04-withings-and-strength-level.md#withings-details) page.

Proposed, not built, until the inference is checked:

1. **Experiment.** A user switches athlete mode on for a week or two, then off, and imports again. It
   shows whether `fm` becomes 4 and whether the fat values move.
2. **If both do,** an import sets the athlete mode of a reading with `fm` 4, so that DEXA calibration
   keeps it apart, and the model fits `fm` 4 and 5 separately from 3. Readings with 3 and 131 stay
   together. Until then nothing is separated: a wrong split would leave a calibration group with a
   handful of readings, and the athlete mode of a stored reading is the user's to keep.
3. **If they do not,** the mode is inferred from the user's own history: the eras of the admin page
   already separate the stretches with different formulas.

## Admin view {#withings-model-admin-view}

The **Withings model** page of the [Admin page](../admin/09-the-admin-page.md#withings-model-page)
shows the result, one user at a time.

Who is on it: a user who has the Withings details allowed by an administrator and switched on. Both
are needed, because the page shows that user's health data to the administrator; taking either away
removes the user at once.

What it shows for the chosen user:

- **The fit over all months:** `FFM = c0 + c1 × term + ...`, the residual standard deviation and the
  number of readings.
- **A table of months:** the readings, the six ratios (mean ± SD) and the residual standard deviation
  and every coefficient (± standard error) of that month's fit. A value that moved beyond its noise
  since the month before is highlighted.
- **A table of eras,** with the reason each starts.
- **A list of the boundaries** with their evidence, for example "bone line (kg) 0.05 → 0.054; inputs
  unchanged", marked as a change of formula or of body.

How it is built:

- The fit for one user is `estimate.FitWithingsModel`. The body service computes it, because it
  holds the readings: `POST /body/v1/withings-model` (admin scope, subject 0, `pkg/shared/bodyapi`)
  takes a list of users with their id, height, sex and birth date, and returns a model for each. It
  uses them for that call and stores none of them. The age is the age on the day of each reading.
- The main backend runs it from its maintenance loop once a day (`refitWithingsModelIfStale`) and on
  **Fit now**, for the users who are on the page. It is a plain maintenance task, not a worker job,
  because no outside service is involved. The latest result is one value among the sealed settings
  (`withings_model_fit`), so it needs no table of its own and can be made again at any time.
- The page only reads the stored value, and hides a user who is no longer on the page without a new
  fit.

## Risks and limits

- An era that is too short has too few readings for a model of its own until more data arrives. A
  month needs at least 4 readings for a fit and 5 for a step to be believed.
- Different scale models may use different formulas, and one user can have several scales. The raw
  group names the device model; the page does not separate them yet.
- The API rounds its values, which limits how precisely coefficients can be recovered.
- A fitted model reproduces the outputs; it is not necessarily the formula Withings uses. The water
  columns are close to collinear (ECW is about 38 % of the total water), so their coefficients carry
  wide standard errors.
- One user's weight and water move together, so a single person's fit is less sharply determined
  than a pooled one would be. That is the price of not pooling.
- We only fit values we legitimately receive. No app or firmware is decompiled.

## Next steps

1. Merge eras whose coefficients agree again.
2. Validate: the residual per era against the rounding, and months held out.
3. The athlete-mode experiment, then reading or inferring the mode.
4. Compare the fitted constants between users, without pooling their readings.
5. Separate models per scale model of one user.
