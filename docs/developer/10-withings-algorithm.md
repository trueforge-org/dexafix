# Withings algorithm findings

Status: findings from **one account**, fitted on that account's own readings. Nothing here was confirmed
by Withings, and no app or firmware was inspected. This page answers one question: **how does a
Withings scale most likely get from the values that come from the impedance (the water values) to the
body-composition numbers it reports?** It is part of the Withings model topic, so it uses no DEXA scans
and no offsets, and it never pools users. How the model is fitted and shown is in
[Withings model design](07-withings-model-design.md); which fields the API returns and what is only
observed is in [Withings API notes](09-withings-api-notes.md).

## Summary

- The scale measures weight and impedance. The API never gives the impedance, so the **water values**
  are the nearest thing to an input. On the Body Scan they come as extracellular water (ECW) and
  intracellular water (ICW); total water is exactly their sum.
- **Fat-free mass (FFM) is the one step that is not plain arithmetic.** It is close to linear in ECW,
  ICW and weight, with a *negative* weight term, but no formula we tried reaches the rounding of the
  API. The remaining error is 0.04 to 0.08 kg (rounding alone would give 0.003 kg), so Withings very
  likely uses an input that we cannot see, or a curved form.
- **Everything else follows from FFM and weight with simple rules, to the rounding of the API:** fat
  mass is weight minus FFM, fat % is fat mass over weight, bone is a straight line in FFM, muscle is FFM
  minus bone, the segments add up to the whole body, and the visceral fat index is a straight line in
  fat mass. The basal metabolic rate (BMR) and the metabolic age are also close to linear in these
  values, but with more error.
- **The update of the Body Scan algorithm from 13.3.0.0 to 13.3.1.0 left no clear mark** on FFM and
  bone, and a small one on BMR.
- The `fm` field changes in long runs, not at random. It selects a body-fat calculation (see
  [the API notes](09-withings-api-notes.md#fm)); it is not the fat mass. The export does not show
  whether the cloud's values follow it: it has almost only 3 and 131, which are the same calculation.

## What the values mean

What the scale reports. One weigh-in is one *reading*.

| Term | Meaning |
| --- | --- |
| W | body weight in kg, the only value the scale measures directly (type 1) |
| impedance (Z) | the resistance of the body to a small current. This is what the scale senses. The API never returns it |
| TBW | total body water in kg (`hydration_kg`, type 77), derived from the impedance |
| ECW | extracellular water, the water outside the cells, in kg (type 168). Body Scan only |
| ICW | intracellular water, the water inside the cells, in kg (type 169). Body Scan only |
| FFM | fat-free mass in kg (type 5): everything that is not fat (water, protein, minerals) |
| fat mass | the mass of fat in kg (type 8). Always written out on this page, never shortened |
| fat % | fat mass as a percentage of weight (type 6) |
| bone | bone mass in kg (type 88) |
| muscle | muscle mass in kg (type 76) |
| BMR | basal metabolic rate: the energy the body uses at rest per day, in kcal (type 226; the API gives no unit). Body Scan only |
| metabolic age | the age whose typical BMR matches this body, in years (type 227). Body Scan only |
| visceral fat index | a score without a unit for the fat around the organs (type 170). Body Scan only |
| segments | FFM, fat mass and muscle per arm, per leg and for the trunk (types 173 to 175). Body Scan only |
| H²/Z | height squared divided by the impedance, the usual input of published impedance equations. It is a hypothesis for what Withings computes inside, not something we see |

The context of a reading:

| Term | Meaning |
| --- | --- |
| scale | the device model, Body+ or Body Scan, from the raw group |
| algo version | the undocumented `algo` field read as a version, for example 13.3.1.0: the version of the algorithm that calculated the value ([API notes](09-withings-api-notes.md#algo-a-version-number-in-four-bytes)) |
| `fm` | an undocumented field on each measure with the values 3, 131, 4 and 0 ([API notes](09-withings-api-notes.md#fm)). **Its meaning is unknown.** It is not fat mass. This page only uses it to name runs of readings that share a value |
| combination | one pair of scale and algo version. Every formula is fitted per combination |
| rounding step | the precision of the API: 0.01 for masses in kg, 0.1 for fat % and the visceral fat index, 1 for BMR and metabolic age. No formula can be checked more finely |
| noise floor | the error that rounding alone causes: the rounding step divided by √12, which is 0.0029 for masses, 0.029 for fat % and the visceral index and 0.29 for BMR and metabolic age. A value that is a sum or difference of k rounded numbers has a floor of √k times that |
| yrs | years since 1 January 2023. It stands in for the age of the person, which changes with time. The two cannot be told apart in one account |

The statistics in the tables:

| Term | Meaning |
| --- | --- |
| OLS | ordinary least squares: the coefficients that make the squared differences between formula and reading smallest |
| coefficient | the number in front of an input. "4.578·ECW" means that each extra kg of ECW adds 4.578 kg to the result while the other inputs stay the same. The last number, without an input, is the constant |
| SE | standard error of a coefficient: how far it can be off because of noise. Two coefficients that are more than about 2 SE apart differ |
| error | the reading minus what the formula gives for it |
| SD | the typical size of the error (its standard deviation) |
| P95 | 95 % of the errors are smaller than this |
| max | the largest error, ignoring its sign |
| within 1 step | the share of readings the formula gets right to within one rounding step, which is as exact as we can see |
| in-sample | measured on the readings that the formula was fitted on. This flatters the formula |
| held-out | the formula is fitted on the earlier half of the readings in time and measured on the later half. RMSE (root mean square error) is the typical error, like an SD around zero. This tests whether the formula keeps working when the body has moved to other values |
| CV | 5-fold cross validation: the readings are cut into five groups, each group is predicted from a fit on the other four, and the RMSE is taken over all predictions. This tests the formula inside the range of values it was fitted on |
| likelihood | our graded judgement that the formula is the one Withings uses; see [How the likelihood is graded](#withings-algorithm-grades) |

## The data and the method

The numbers come from the export of one account (aggregates only, from 14 December 2026). The
export has 951 weigh-ins with weight, water and FFM. Nothing else about the person is used.

| Scale | Algo version | Readings | First day | Last day |
| --- | --- | --- | --- | --- |
| Body+ | 0.0.0.3 | 635 | 2023-02-28 | 2025-07-20 |
| Body Scan | 13.3.0.0 | 87 | 2025-07-20 | 2026-01-23 |
| Body Scan | 13.3.1.0 | 211 | 2026-01-25 | 2026-12-14 |

Readings without an algo version (typed in by hand) are left out. The Body+ sends no ECW, ICW, BMR,
visceral fat index, segments or metabolic age, so those are only fitted for the Body Scan.

The range of the values in each combination matters, because a formula is only known inside it:

| Combination | W (kg) | Fat mass (kg) | FFM (kg) | TBW (kg) | ECW (kg) | ICW (kg) |
| --- | --- | --- | --- | --- | --- | --- |
| Body+ 0.0.0.3 | 58.7 to 73.0 | 4.8 to 12.8 | 53.5 to 60.9 | 37.4 to 42.9 | none | none |
| Body Scan 13.3.0.0 | 62.9 to 70.1 | 6.7 to 11.6 | 55.5 to 59.5 | 39.1 to 41.1 | 16.4 to 17.6 | 22.2 to 24.4 |
| Body Scan 13.3.1.0 | 59.3 to 76.8 | 4.4 to 14.3 | 54.4 to 68.0 | 38.3 to 44.7 | 16.0 to 19.4 | 22.0 to 26.1 |

The method, so that anyone can redo it:

1. Take the readings of one combination, sorted by time. Where it is named, take only a run of one `fm`
   value.
2. Fit a straight line with OLS, with the inputs named in the table and a constant. The standard errors
   come from the usual formula for OLS.
3. In-sample: the error of every reading, from which SD, P95, max, within 1 step.
4. Held-out: fit on the first half of the readings (by time), predict the second half.
5. CV: group `i mod 5`, five fits.
6. Identities (no fitted constant) are measured directly: the error is the reading minus the rule.

The height of this person does not change, and the sex is one value, so no fit can say how the
height or the sex enter. The age enters only through `yrs`.

## How the likelihood is graded {#withings-algorithm-grades}

The admin [Withings model page](07-withings-model-design.md#withings-model-admin-view) applies these
criteria to each user's own readings, per scale and algorithm version.

The likelihood is a judgement from fixed criteria, not a statistical probability. The percentages are
how sure we are that the **form** is the one Withings uses, given one account. Constants are
approximate in every case, and one account cannot tell a missing input from a different formula.

| Grade | Criteria |
| --- | --- |
| Near certain (above 95 %) | In-sample SD at most 1.5 times the noise floor, max at most 2 steps, and (for a fitted formula) held-out RMSE at most 1.5 times the floor |
| Likely (70 to 90 %) | CV RMSE and held-out RMSE both at most 5 times the floor |
| Plausible (40 to 60 %) | CV RMSE at most 35 times the floor and held-out RMSE at most 70 times the floor (0.10 kg and 0.20 kg for masses). The ingredients are probably right, but an input is missing or the form curves |
| Speculative (below 30 %) | Worse than that |

A grade is capped at Plausible when the formula needs an input that the account cannot identify (the
age, the height or the sex, which vary too little or not at all).

## The likely chain

```text
impedance ──> ECW, ICW  (TBW = ECW + ICW, exactly)
                 │
                 └──> FFM  ≈  a·ECW + b·ICW − c·W + d   (not exact; an input is missing or it curves)
                        ├──> fat mass = W − FFM ──> fat % = 100 × fat mass / W
                        ├──> bone = 0.046·FFM + 0.26 ──> muscle = FFM − bone
                        ├──> the five segments add up to FFM, fat mass and muscle
                        ├──> BMR ≈ 30·FFM + 1.4·fat mass − 80 (+ an age term)
                        ├──> visceral fat index ≈ 0.145·fat mass + 0.29
                        └──> metabolic age ≈ a − 0.03·BMR + 0.8·W + ...
```

On the Body+ there is no water split: the same chain starts at TBW and W, and stops at muscle.

## Exact rules (identities)

These hold to the rounding of the API, so the formula is as good as certain. The error is the reading
minus the rule, in kg unless stated.

| Rule | Combination | n | Mean | SD | P95 | Max | Within 1 step | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| fat mass = W − FFM | Body+ | 635 | 0.0000 | 0.0000 | 0.0000 | 0.0000 | 100 % | Near certain |
| fat mass = W − FFM | Body Scan 13.3.0.0 | 87 | −0.0005 | 0.0039 | 0.0070 | 0.0090 | 100 % | Near certain |
| fat mass = W − FFM | Body Scan 13.3.1.0 | 211 | −0.0002 | 0.0042 | 0.0080 | 0.0090 | 100 % | Near certain |
| fat % = 100 × fat mass / W (% points) | all three | 635, 87, 211 | 0.0000 | 0.0003 | 0.0005 | 0.0005 | 100 % | Near certain |
| TBW = ECW + ICW | Body Scan 13.3.0.0 | 87 | −0.0002 | 0.0052 | 0.0100 | 0.0100 | 100 % | Near certain |
| TBW = ECW + ICW | Body Scan 13.3.1.0 | 211 | +0.0006 | 0.0052 | 0.0100 | 0.0100 | 100 % | Near certain |
| muscle = FFM − bone | Body Scan 13.3.0.0 | 87 | +0.0005 | 0.0043 | 0.0100 | 0.0100 | 100 % | Near certain |
| muscle = FFM − bone | Body Scan 13.3.1.0 | 211 | +0.0004 | 0.0048 | 0.0100 | 0.0100 | 100 % | Near certain |
| muscle = FFM − bone | Body+ | 635 | −0.0152 | 0.0051 | 0.0240 | 0.0300 | 16.2 % | does not hold |
| muscle = FFM − bone − 0.015 | Body+ | 635 | −0.0002 | 0.0051 | 0.0100 | 0.0150 | 96.5 % | Near certain, but why 0.015 is unknown |
| the five FFM segments add up to FFM | Body Scan 13.3.0.0 | 86 | −0.0014 | 0.0070 | 0.0100 | 0.0200 | 97.7 % | Near certain |
| the five FFM segments add up to FFM | Body Scan 13.3.1.0 | 210 | −0.0005 | 0.0072 | 0.0100 | 0.0200 | 99.0 % | Near certain |
| the five fat mass segments add up to fat mass | Body Scan 13.3.0.0 | 86 | +0.0003 | 0.0071 | 0.0100 | 0.0100 | 100 % | Near certain |
| the five fat mass segments add up to fat mass | Body Scan 13.3.1.0 | 210 | +0.0001 | 0.0071 | 0.0100 | 0.0200 | 97.6 % | Near certain |
| the five muscle segments add up to muscle | Body Scan 13.3.0.0 | 86 | +0.0001 | 0.0066 | 0.0100 | 0.0100 | 100 % | Near certain |
| the five muscle segments add up to muscle | Body Scan 13.3.1.0 | 210 | −0.0004 | 0.0072 | 0.0100 | 0.0200 | 98.6 % | Near certain |

The five segments are the two arms, the two legs and the trunk (positions 2, 3, 10, 11 and 12). The
errors match what rounding of three to five terms gives (0.005 to 0.0065), so nothing is left over.

On the Body+, muscle is **0.015 kg below** FFM minus bone, in every year (−0.0153 in 2023, −0.0152 in
2024, −0.0147 in 2025). We do not know why. It is a constant, not a ratio, and the Body Scan does not
have it.

## Fitted formulas

All fitted rows are straight lines in the inputs named. The *error* columns are in the unit of the
output (kg, kcal, years, or index points).

### Bone

| Combination | Formula | n | SD | Max | Within 1 step | Held-out RMSE | CV RMSE | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Body Scan 13.3.0.0 | 0.04596·FFM + 0.2635 | 87 | 0.0028 | 0.0062 | 100 % | 0.0033 | 0.0029 | Near certain |
| Body Scan 13.3.1.0 | 0.04604·FFM + 0.2591 | 211 | 0.0030 | 0.0067 | 100 % | 0.0033 | 0.0030 | Near certain |
| Body+ 0.0.0.3 | 0.0454·FFM + 0.2651 | 635 | 0.0043 | 0.0137 | 98.1 % | 0.0049 | 0.0043 | Likely |

The SD equals the noise floor, so bone is a straight line in FFM to the precision of the API, and the
two Body Scan versions have the same line. Bone is therefore **not** a fixed share of FFM: the ratio is
about 5.0 % to 5.1 % only because FFM stays between 54 and 68 kg (the constant 0.26 kg weighs less as
FFM grows). The older note "bone is a fixed 5 % of FFM" in the Withings model design is an
approximation of this line.

### Fat-free mass from the water values

This is the step that matters, and the one that does not reach the rounding.

| Combination | Formula | n | SD | Max | Within 1 step | Held-out RMSE | CV RMSE | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Body Scan 13.3.0.0 | 4.895·ECW + 1.307·ICW − 0.440·W − 26.90 | 87 | 0.0438 | 0.2243 | 25.3 % | 0.0436 | 0.0460 | Plausible |
| Body Scan 13.3.1.0, all | 4.578·ECW + 1.283·ICW − 0.4041·W − 23.31 | 211 | 0.0740 | 0.1794 | 11.8 % | 0.1979 | 0.0745 | Plausible |
| Body Scan 13.3.1.0, `fm` 131 run | 4.602·ECW + 1.270·ICW − 0.4072·W − 23.23 | 183 | 0.0755 | 0.1805 | 8.7 % | 0.1883 | 0.0759 | Plausible |
| Body Scan 13.3.1.0, `fm` 3 run | 4.677·ECW + 1.450·ICW − 0.4432·W − 26.42 | 28 | 0.0278 | 0.0605 | 21.4 % | 0.0644 | 0.0324 | Plausible (few readings) |
| Body+ 0.0.0.3, all | 0.7154·TBW + 0.2648·W + 11.21 | 635 | 0.0818 | 0.5151 | 8.5 % | 0.0899 | 0.0821 | Plausible |
| Body+ 0.0.0.3, `fm` 3 run | 0.7175·TBW + 0.2565·W + 11.66 | 357 | 0.0893 | 0.4474 | 8.4 % | 0.0981 | 0.0898 | Plausible |
| Body+ 0.0.0.3, `fm` 131 run | 0.6835·TBW + 0.2929·W + 10.69 | 274 | 0.0473 | 0.2546 | 15.7 % | 0.1275 | 0.0489 | Plausible |
| Body Scan 13.3.0.0, only TBW and W | 0.5123·TBW + 0.3161·W + 16.02 | 87 | 0.6507 | 1.3106 | 3.4 % | 0.7686 | 0.6576 | Speculative |
| Body Scan 13.3.1.0, only TBW and W | 2.603·TBW − 0.389·W − 21.36 | 211 | 0.9131 | 2.4554 | 0.5 % | 2.1845 | 0.9188 | Speculative |

What this says:

- **On the Body Scan the split matters.** With only TBW and W the error is ten times larger (0.65 to
  0.91 kg against 0.04 to 0.07 kg). So Withings does not compute FFM from the total water: ECW and ICW
  carry different weights (about 4.6 against 1.3 kg per kg). ECW is about 42 % of TBW (0.423 ± 0.007).
- **The weight term is negative** (about −0.40 to −0.44 per kg). A heavier person with the same water
  gets a *lower* FFM. This looks odd, but ECW and ICW already contain weight, so the term corrects for
  it.
- **The error is not rounding.** Rounding alone gives 0.003 kg; the fits give 0.04 to 0.08 kg and a
  max of up to 0.2 kg on the Body Scan. The error has no trend over the months (the monthly mean error
  of 13.3.1.0 moves between −0.06 and +0.06 kg without a direction).
- **The form curves a little.** On 13.3.1.0, adding the squares of ECW and ICW lowers the in-sample SD
  from 0.074 to 0.038 kg (CV 0.039), and so does adding ECW×W and ICW×W (0.039). But the held-out
  error of the squares fit is worse (0.236 kg), because the second half of the readings has other
  values. So we see a bend, not a formula, and the squares fit is not graded.
- **Age adds almost nothing.** Adding `yrs` moves the SD from 0.0740 to 0.0731 kg on 13.3.1.0 (+0.07
  kg per year, SE 0.03) and not at all on 13.3.0.0.
- The coefficients of the two water values move between fits (ECW 4.58 to 4.90) because the two
  columns are strongly related. Compare the *predictions*, not the coefficients, which is what the
  last section does.

This is consistent with FFM being a linear equation in the unseen H²/Z (as in published impedance
equations) with W, age, sex and height as further terms, where ECW and ICW are themselves nonlinear
functions of the impedance at two frequencies. We cannot show that: with one body and one height the
inputs are not identifiable.

### Basal metabolic rate

| Combination | Formula | n | SD | Max | Within 1 step | Held-out RMSE | CV RMSE | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Body Scan 13.3.0.0 | 29.89·FFM + 1.378·fat mass − 69.58 | 87 | 0.3915 | 0.9376 | 100 % | 0.6208 | 0.3991 | Likely |
| Body Scan 13.3.1.0 | 30.07·FFM + 1.435·fat mass − 82.19 | 211 | 0.5742 | 1.5794 | 94.8 % | 1.0129 | 0.5774 | Likely |
| Body Scan 13.3.0.0, with `yrs` | 29.90·FFM + 1.463·fat mass − 2.123·yrs − 65.41 | 87 | 0.3192 | 0.7525 | 100 % | 1.8069 | 0.3331 | Plausible |
| Body Scan 13.3.1.0, with `yrs` | 30.14·FFM + 1.475·fat mass − 1.634·yrs − 80.63 | 211 | 0.4898 | 1.4428 | 96.2 % | 2.1371 | 0.4950 | Plausible |

- BMR is close to 30 kcal per kg of FFM plus 1.4 kcal per kg of fat mass. With FFM alone the SD is
  1.5 to 3.1 kcal and only 17 % to 49 % of readings are within one step.
- **It is not Katch–McArdle or Cunningham.** Against 370 + 21.6·FFM the reading is higher by 50 kcal on
  average on 13.3.0.0 (SD 8.6) and by 66 kcal on 13.3.1.0 (SD 30); against 500 + 22·FFM it is lower by
  103 kcal (SD 8.2) and 88 kcal (SD 29). No reading is within one step of either.
- **An age term helps inside the data** (−1.6 to −2.1 kcal per year, in-sample SD down to 0.32 and 0.49)
  **but fails the held-out test** (1.8 and 2.1 kcal), because `yrs` is the same as time. Its grade is
  capped at Plausible.

### Visceral fat index

| Combination | Formula | n | SD | Max | Within 1 step | Held-out RMSE | CV RMSE | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Body Scan 13.3.0.0 | 0.1513·fat mass + 0.2026 | 87 | 0.0291 | 0.0717 | 100 % | 0.0301 | 0.0298 | Near certain |
| Body Scan 13.3.1.0 | 0.1447·fat mass + 0.2901 | 211 | 0.0300 | 0.0788 | 100 % | 0.0377 | 0.0302 | Near certain |

The SD equals the noise floor, and adding W changes nothing (its coefficient is within 1.5 SE of zero).
The slope and the constant differ a little between the versions (2 SE), but the two lines agree at
usual values of fat mass (2.23 on both at 13.4 kg). Fat mass only covers 4.4 to 14.3 kg here, so we
cannot tell a straight line from a gentle curve.

### Metabolic age

| Combination | Formula | n | SD | Max | Within 1 step | Held-out RMSE | CV RMSE | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Body Scan 13.3.0.0 | −0.02831·BMR + 0.7467·W + 0.2403·yrs + 24.51 | 87 | 0.3136 | 0.6533 | 100 % | 0.6412 | 0.3259 | Plausible |
| Body Scan 13.3.1.0 | −0.03228·BMR + 0.8161·W + 0.6354·yrs + 25.48 | 211 | 0.4013 | 0.9564 | 100 % | 0.8188 | 0.4082 | Plausible |

This fits to the rounding, but the `yrs` coefficient is not stable (0.24 ± 0.32 and 0.64 ± 0.15; 0.05
± 0.31 when only the `fm` 131 run is used) and the rule needs the real age, the height and the sex, so
the grade is capped. The signs make sense: a higher BMR gives a lower metabolic age, a higher weight
at the same BMR gives a higher one.

## How far off: the summary

For each combination, the best formula against the reading, in-sample. The units are the rounding units
of each output.

| Output | Combination | Formula | SD | P95 | Max | Within 1 step | Likelihood |
| --- | --- | --- | --- | --- | --- | --- | --- |
| fat mass (kg) | all | W − FFM | 0.0000 to 0.0042 | 0.0000 to 0.0080 | 0.0000 to 0.0090 | 100 % | Near certain |
| fat % | all | 100 × fat mass / W | 0.0003 | 0.0005 | 0.0005 | 100 % | Near certain |
| bone (kg) | Body Scan | 0.046·FFM + 0.26 | 0.0028 to 0.0030 | 0.0049 to 0.0054 | 0.0062 to 0.0067 | 100 % | Near certain |
| bone (kg) | Body+ | 0.0454·FFM + 0.2651 | 0.0043 | 0.0084 | 0.0137 | 98.1 % | Likely |
| muscle (kg) | Body Scan | FFM − bone | 0.0043 to 0.0048 | 0.0100 | 0.0100 | 100 % | Near certain |
| muscle (kg) | Body+ | FFM − bone − 0.015 | 0.0051 | 0.0100 | 0.0150 | 96.5 % | Near certain |
| FFM (kg) | Body Scan 13.3.0.0 | 4.895·ECW + 1.307·ICW − 0.440·W − 26.90 | 0.0438 | 0.0722 | 0.2243 | 25.3 % | Plausible |
| FFM (kg) | Body Scan 13.3.1.0 | 4.578·ECW + 1.283·ICW − 0.4041·W − 23.31 | 0.0740 | 0.1472 | 0.1794 | 11.8 % | Plausible |
| FFM (kg) | Body+ | 0.7154·TBW + 0.2648·W + 11.21 | 0.0818 | 0.1487 | 0.5151 | 8.5 % | Plausible |
| BMR (kcal) | Body Scan 13.3.0.0 | 29.89·FFM + 1.378·fat mass − 69.58 | 0.3915 | 0.7792 | 0.9376 | 100 % | Likely |
| BMR (kcal) | Body Scan 13.3.1.0 | 30.07·FFM + 1.435·fat mass − 82.19 | 0.5742 | 1.0438 | 1.5794 | 94.8 % | Likely |
| visceral fat index | Body Scan 13.3.0.0 | 0.1513·fat mass + 0.2026 | 0.0291 | 0.0493 | 0.0717 | 100 % | Near certain |
| visceral fat index | Body Scan 13.3.1.0 | 0.1447·fat mass + 0.2901 | 0.0300 | 0.0550 | 0.0788 | 100 % | Near certain |
| metabolic age (years) | Body Scan 13.3.0.0 | −0.02831·BMR + 0.7467·W + 0.2403·yrs + 24.51 | 0.3136 | 0.6101 | 0.6533 | 100 % | Plausible |
| metabolic age (years) | Body Scan 13.3.1.0 | −0.03228·BMR + 0.8161·W + 0.6354·yrs + 25.48 | 0.4013 | 0.7322 | 0.9564 | 100 % | Plausible |

Read it like this: the FFM row says that for a typical reading the formula is off by about 0.07 kg
(one SD), and 5 % of readings are off by more than 0.15 kg. Everything computed *from* FFM is then
exact in terms of the FFM that Withings reports, because those rules use the reported FFM, not ours.

## What changed with the algorithm version, and with `fm`

**The update from 13.3.0.0 to 13.3.1.0** (between 2026-01-23 and 2026-01-25). A formula fitted on
13.3.1.0 and applied to the 87 readings of 13.3.0.0 gives these errors (reading minus prediction):

| Output | Mean | SD | Max |
| --- | --- | --- | --- |
| FFM (kg), from the `fm` 131 run | +0.0078 | 0.0689 | 0.2359 |
| bone (kg) | −0.0003 | 0.0028 | 0.0058 |
| BMR (kcal) | +1.39 | 0.44 | 2.58 |
| visceral fat index | −0.030 | 0.030 | 0.096 |
| metabolic age (years) | −0.47 | 0.32 | 1.16 |

FFM and bone are predicted as well as by their own fit (0.044 kg and 0.0028 kg), so **the update left
no visible mark on them**, although the single coefficients differ. BMR moves by one to two steps and
the other two by less than half a step, which could be a small change or the effect of fitting on a wider
range. The 13.3.0.0 values lie inside the range of 13.3.1.0, but not the other way round, so the
other direction (a 13.3.0.0 fit applied to 13.3.1.0) is worse (FFM mean −0.092 kg, SD 0.184) and says
nothing about a change.

**The `fm` field.** It changes in long runs:

| Scale | `fm` | First reading | Last reading | Readings |
| --- | --- | --- | --- | --- |
| Body+ | 3 | 2023-02-28 | 2024-06-19 | 357 (two unbroken runs of 193 and 164) |
| Body+ | 4 | | | 4, one short run |
| Body+ | 131 | 2024-06-20 | 2025-07-20 | 274 |
| Body Scan | 131 | 2025-07-20 | 2026-08-26 | 269 in one unbroken run, and 1 more in November 2026 |
| Body Scan | 3 | 2026-11-06 | 2026-12-14 | 28 (25 in an unbroken run from 2026-11-11) |

There are no Body Scan readings between 2026-08-26 and 2026-11-06. Whether the formulas differ between
runs of `fm` is only weakly visible. A formula fitted on the `fm` 131 run of 13.3.1.0 predicts the
28 readings of the `fm` 3 run with a mean error of +0.048 kg for FFM, −1.2 kcal for BMR and +0.041 for the
visceral fat index (bone: −0.0019 kg). On the Body+, the FFM formula of the `fm` 3 run predicts the
`fm` 131 run to +0.017 kg (SD 0.077) and the reverse is −0.034 kg (SD 0.122). Those shifts are as large as
the fit error itself, and the runs are also stretches of time and body, so **we cannot say that `fm`
changes anything**. What `fm` is stays an open question.

## Limits

- One person, one height, one sex. The formulas in this page are local approximations, valid inside the
  ranges in [the data](#the-data-and-the-method), and say nothing about other bodies.
- The age cannot be separated from time, so any term in `yrs` is an assumption.
- The ECW and ICW columns are strongly related. Their coefficients move between fits, even when the
  predictions do not.
- The API rounds every value, so constants smaller than the rounding cannot be recovered.
- A fit that reproduces the outputs is not necessarily the formula Withings uses. Two different
  formulas can agree inside one range.

## Open questions

- Which unseen input makes FFM leave the rounding: the impedance itself (H²/Z), age, height, or a
  curve in ECW and ICW?
- Why the Body+ muscle is exactly 0.015 kg below FFM minus bone.
- Whether BMR depends on the age, and with which slope.
- What `fm` is, and whether it changes anything. A user with a second account of the same scale family
  could say whether runs of `fm` line up with anything they changed.
- Whether other accounts give the same constants for bone (0.046 and 0.26) and the visceral fat index.
  If they do, those constants belong to Withings, not to this person.
