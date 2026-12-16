# Calibration ideas

This page collects ways the calibration of scale readings against DEXA scans
could be improved, with the research behind them. Some of them are built, some
only partly and some not at all; the table below says which, and each idea
starts with its own status. For how the app behaves today, see [Estimation
details](03-estimation-details.md). This page is only about correcting readings
with scans. How a Withings scale calculates its numbers, and when that changes,
is a different subject with its own page: [Withings model
design](07-withings-model-design.md). Some ideas below use what that page finds,
but the two are built and shown separately.

## The ideas at a glance {#calibration-ideas-summary}

| Idea | Status | Fixes | Effort | Needs | Expected gain |
| --- | --- | --- | --- | --- | --- |
| [1. Pair the scan with the nearest reading](#calibration-idea-pairing) | Implemented | wrong pair | small | nothing new | small, every user |
| [2. Morning readings first](#calibration-idea-standardise) | Implemented | noisy readings | small | nothing new | small to medium |
| [3. Offset and slope](#calibration-idea-slope) | Not implemented; tried as a slope per scale in the Kalman smoother, no net gain | proportional bias | medium | 2+ spread-out scans | large during big changes |
| [4. Hydration fraction](#calibration-idea-hydration) | Rejected: DEXA does not measure water, and a constant `h` is today's factor | wrong water assumption | medium | water from the scale | none |
| [5. Bone from DEXA](#calibration-idea-bone) | Implemented | made-up bone value | small | 1 scan | small, steadier lean mass |
| [6. Scan as a measurement](#calibration-idea-scan-error) | Implemented, as part of 7 (a setting) | DEXA noise | small to medium | nothing new | fewer spikes, honest changes |
| [7. Kalman smoother](#calibration-idea-kalman) | Implemented, the only method for the fat-free mass; the Forbes prior (idea 8) is an optional addition | most of the above | large | nothing new | large for a constant offset, none or negative for a strong lean-mass slope, plus uncertainty bands |
| [8. Forbes prior](#calibration-idea-forbes) | Implemented as an optional setting, off by default | impedance noise | medium, with 7 | weight series | 0.1 to 0.2 points while the weight moves steadily, none otherwise |
| [9. Error covariates](#calibration-idea-covariates) | Partly: outlier removal on by default; the regression is a setting, off by default | odd readings | medium | many readings | small to medium |
| [10. Population priors](#calibration-idea-population) | Not implemented | too few scans | large | several users, sex | large for new users |
| [11. Scan context](#calibration-idea-scan-context) | Partly: recorded and shown; no method uses it yet | scanner changes | small | user input | medium when a clinic changes |
| [12. Measure change](#calibration-idea-evaluation) | Implemented, in the backtest | blind spots of the backtest | small | nothing new | decides the rest |
| [13. VAT from android fat](#calibration-idea-vat) | Partly: the region fat mass estimate; no VAT estimate | scans without VAT | medium | android mass, scans with VAT | small, weak evidence |
| [14. Factor as a function of fat-free mass](#calibration-idea-ffm-fit) | Rejected (December 2026): it only changes the time method, which becomes the fallback, and its 3+-scan fit has the problem of idea 3; idea 15 took up what still held and was tried too | calendar-only ageing, last factor held (time method) | medium | 2 scans: linear path; 3+ scans: a fit | none that is worth the work |
| [15. The smoother's bias ages with the body](#calibration-idea-body-paced-bias) | Tried and not kept (December 2026): no gain on the level, the change between scans or the bands on the synthetic worlds; mixed on the real export, worse with the Forbes prior on | calendar-only ageing of the bias; bands too narrow when the error follows lean mass | medium, with 7 | nothing new | none that is worth the work |

A sensible order: 12 first, so every idea is judged on the same numbers. Then 1,
2 and 5, which are cheap and need nothing new. Then 7, with 6, as the method that
is meant to become the default once it has proved itself. New calibration work
therefore targets the smoother: 8 (built), and 9, 10 and 11 when there is enough data, and enough
users, to support them. 14 is rejected: it would change the time method only,
which will be the fallback; see its [re-review](#calibration-idea-ffm-fit-review).

Every idea keeps the rules of today's calibration: stored readings are never
changed, fields that DEXA does not measure are not corrected, and a method
replaces the factor only when the backtest shows it does better.

## Where we are {#where-we-are}

This describes the calibration without the optional Kalman smoother (idea 7).
Ideas 1, 2 and 9 changed which readings it compares and uses: see their
sections. A DEXA day records one factor for the fat-free mass per group: DEXA's
fat-free share of the weight over the scale's own. It is blended between scans
with a smoothstep curve, kept after the last scan, and applied to each daily
reading before the 7-day rolling average and the straight-line filling; fat
mass and body fat % are calculated from the corrected fat-free mass and the
scale's weight. (Before, a DEXA day recorded an offset on body fat %.) That is
simple and easy to explain, but it assumes four things that the literature says
are not true:

1. **The scale's error is a constant factor.** The factor already makes the
   correction proportional to the fat-free mass, which fits a wrong water share
   better than a constant offset. But consumer scales also show a bias that
   grows with weight, BMI or fat mass, and its direction can differ per device;
   one factor from one scan cannot show that (idea 3).
2. **The DEXA scan is the truth.** It is not exact either. A scan has a
   precision error of about 1 to 3 %, and its lean mass moves with hydration and
   glycogen.
3. **Time alone decides how far a factor still holds.** The error follows the
   body (lean mass, water), not the calendar. A scan from last month is worth
   little after a fast cut, and a scan from last year is still good when nothing
   changed. (The Kalman smoother of idea 7 still ages its bias by the calendar,
   by `q_b` per day; pacing it by the body was tried as [idea
   15](#calibration-idea-body-paced-bias) and did not help.)
4. **Every reading is worth the same.** It is not. Food, drink, exercise and
   skin temperature move bioimpedance, and the time of day is a proxy for most
   of them.

The ideas below each attack one of these. They are roughly ordered from cheap to
ambitious. The [table at the top](#calibration-ideas-summary) compares them.

## What the research says

### Smart scales against DEXA {#smart-scales-against-dexa}

- **Frija-Masson et al. (2021)** compared three smart scales (Téfal Body
  Partner, Terraillon DietPack and Withings Body Cardio) with a Lunar iDXA in
  153 outpatients of a Paris hospital, referred for a DEXA scan (mostly because
  of long-term steroids). Each person stood on one scale, once, so it compares
  people, not one person over time. Weight was accurate (median error 0 to 0.3
  kg). All three scales *underestimated* fat mass: the Withings by a median of
  −3.7 kg (IQR −8.0 to 0.3). The error depended on body weight for two of the
  scales, with opposite signs: −0.065 kg of fat-mass error per kg of body weight
  (Téfal, p = .03) and +0.18 (Terraillon, p < .001). **For the Withings it did
  not** (+0.079, p = .16), and no variable they tried (BMI, body fat, sex, age,
  height) explained its error. They did not test fat-free mass or hydration.
  Their conclusion: smart scales do not replace DEXA for body composition. The
  sign matches what the backtest assumes from a real export (the scale reads
  lower than DEXA), but the weight slopes say nothing about the scale DexaFix
  uses.
- **Samouda and Langlet (2022)** found a Tanita BC-532 read 9 to 10 points of
  body fat % below a Hologic DEXA in 197 young people with overweight, with
  individual errors up to 24 points and a correlation of only 0.62 to 0.65.
- A Clinical Nutrition ESPEN study from 2026 (PubMed 41662990, abstract only)
  found the *precision* of BIA close to DEXA (CV for body fat % 1.25 against
  1.17 %), but wide limits of agreement with proportional bias (BIA minus DEXA
  body fat % from −2.7 to +9.6 points). So the scale is *repeatable* but
  *biased*: exactly the situation a personal calibration is meant for.

### Calibration methods

- **de Góes Pacheco et al. (2026)**, "Error reduction as a calibration strategy
  for body composition measurements" (Clinical Nutrition ESPEN 71:102843, 61
  adults, abstract only): BIA had systematic errors against DEXA, worst for
  trunk and limb fat. A calibration by *percentile alignment* followed by
  ordinary least squares lowered the error in most BMI and sex subgroups. It did
  not help trunk and leg fat-free mass. The coefficients are not in the
  abstract.
- **Prado, Heymsfield et al. (2026)**, "Methodological standards for body
  composition assessment" (Am J Clin Nutr 123(5):101283, an expert guide, open
  access): BIA rests on the assumption that fat-free mass is 73.2 % water. When
  the real fraction is higher (about 76 % in some groups), BIA overestimates fat
  mass and underestimates fat-free mass. A skin temperature 6.5 °C higher gave a
  13 % lower fat mass on a multi-frequency device. DEXA's own precision (CV) is
  0.9 to 3 % for body fat % and 0.4 to 2.2 % for lean soft tissue, and it
  reports fat mass within about 0.4 to 0.6 kg (RMSE) of reference methods. The
  guide recommends cross-calibrating devices in vivo but gives no equations.

### Tracking change

- **Boykin et al. (2021)**, 29 American-football players over 7 weeks, InBody
  770 against a Hologic DEXA. DEXA saw fat mass fall by 0.45 kg; BIA saw it rise
  by 0.24 kg. The agreement on the *change* was poor (concordance 0.50 for fat
  mass, 0.49 for fat-free mass, against 0.96 for body mass), with a proportional
  bias in the fat-mass change.
- A study of postpartum women over 6 months (PMC11836777, abstract only) found
  BIA valid for change as long as the body's water distribution stayed the same;
  a change of hydration, not of BMI, caused the proportional bias.
- A 2024 study in children with obesity (abstract only) found no bias in the
  *change* of fat mass over a lifestyle programme, but wide limits of agreement:
  fine for groups, uncertain for one person.

The lesson for DexaFix: a scale tracks the *direction* of change better than the
level, but not well enough for one person over a few weeks. A personal
calibration that follows the body is the gap. We found no peer-reviewed study
that calibrates one person's consumer scale against their own series of DEXA
scans. The closest precedents are patents that anchor an impedance series to
calibration days with a Kalman filter.

### DEXA is not the truth

- The ISCD's 2013 positions on body composition set the least significant change
  (LSC) of a scan at 2.77 × its precision error. With the minimum acceptable
  precision (fat mass 3 %, lean mass 2 %, body fat % 2 %) that is about 8 % of
  fat mass between two scans before a change is real. A good scanner does better
  (iDXA fat mass precision about 0.8 %).
- DEXA assumes a fixed hydration of lean tissue. Extra extracellular water
  lowers DEXA's body fat % by about 2 points (St-Onge et al.). Glycogen loading
  raised DEXA lean mass by 2 to 3 %, and dehydration and rehydration moved it by
  about 2 kg within 48 hours (abstracts only).
- Scanners disagree. Two Hologic models differed by 5 % in fat mass and 1.5 % in
  lean mass in one cross-calibration, and Hologic and GE Lunar systems use
  different software (search summaries only, not checked in the primary papers).

### Factors that move a single reading

- The NIH technology assessment on BIA (1994) lists body position, hydration,
  food and drink, skin temperature and recent exercise. It concludes that BIA
  needs standardised conditions.
- Impedance fell 13 to 17 ohms 2 to 4 hours after a meal (Dixon et al.). A drink
  or meal raised body fat % by about 1 point (abstract only).
- The menstrual cycle had no significant effect on four BIA analysers (Dixon et
  al.), and passive dehydration only a small one (PMC11279509, abstract only).
  These are cheaper to ignore than meals and exercise.

## Ideas

### 1. Pair the scan with the nearest reading {#calibration-idea-pairing}

Status: implemented. A scan with a time (`taken_at`, an optional field on the
form and in the API) is compared with the group's reading nearest to it, within 3
hours; without a time, or with no reading in the window, with the group's morning
reading of the day (idea 2). The tip to weigh in just before the scan is on the
DEXA page. Below is the reasoning from before.

Today the factor is taken from the group's *day's average* of the readings that day. If the person
weighed in at 07:00 fasted and again at 19:00 after dinner, the evening reading
pulls the pair away from the conditions of the scan. A scan is usually done in
the morning, fasted.

- Use the reading nearest to the scan's time (`MeasuredAt` of both carries the
  time), within a window of a few hours, before falling back to the day's
  average.
- Better still, ask the user to weigh in just before the scan. The page for a
  new scan can show this as a tip.

Cost: small, inside `pkg/estimate`. Risk: almost none.

### 2. Standardise the readings: morning first {#calibration-idea-standardise}

Status: implemented, the first of the two options below, for every scale field:
per day, field and group the first reading at or after 04:00 is used, and a day
with none averages what it has. The per-user time-of-day effect is the
covariates of [idea 9](#calibration-idea-covariates). Below is the reasoning
from before.

Food, drink and exercise move bioimpedance by about a point of body fat %, and
they happen during the day. The day's average mixes conditions; a series of
morning readings does not.

- Prefer the first reading of the day (or readings before a set hour) for the
  composition fields, and use the others only on days without one. Weight is not
  affected and can keep using all readings.
- Or fit a per-user time-of-day effect (the residual of a reading against its
  day's average, by hour) and remove it before averaging. Two daily weigh-ins
  give enough data within weeks.

This lowers the day-to-day noise (0.45 points of body fat % on a real export,
per the backtest) and makes the calibration pair (idea 1) and the daily series
speak about the same conditions.

### 3. A proportional correction: offset and slope {#calibration-idea-slope}

Status: not implemented. The Kalman smoother of [idea 7](#calibration-idea-kalman) has one bias per scale and group, not a slope. A slope per scale in the smoother was tried twice (December 2026) and not kept: see [What was tried](#calibration-idea-slope-tried).

The literature's most consistent finding is proportional bias. With two or more
scans that differ enough in body composition, fit

```text
DEXA = a + b × scale
```

per user, field and group, instead of `DEXA = scale + offset`.

- Both sides are noisy, so ordinary least squares underestimates the slope. Use
  **Deming regression**, with the ratio of the two error variances taken from
  the scale's day-to-day noise and DEXA's precision.
- Two scans determine a line exactly, and with little spread in body fat the
  slope is mostly noise. So **shrink the slope toward 1**: a Bayesian prior on
  `b` around 1 whose weight drops as the spread of the scans grows. With one
  scan this is today's offset.
- Fit it in the space where the error lives. Frija-Masson found the error of
  two of three scales proportional to body *weight* in kg (not that of the
  Withings), which would favour fat *mass* (kg) over body fat %. The backtest's
  `errorLaw` assumes it follows lean mass. The backtest can decide between them.
- The form that fits the factor of today's calibration is a line in fat-free
  mass, [idea 14](#calibration-idea-ffm-fit) (rejected), for 3 scans or more.

This is the "state-aware method" the backtest was written for (`methods` in
`pkg/estimate/backtest_test.go`, and the test that shows the time method losing
accuracy when the error follows lean mass).

#### What was tried {#calibration-idea-slope-tried}

Both attempts added a slope `c` per scale group to the smoother's observation, in the unit of the share
and measured from the mean fat-free mass of the scans: `y = s + b + c × (fat-free mass − reference) +
noise`. A slope of −0.5 points of body fat % per kg of lean mass in the backtest is `c` = −0.005. The
prior of `c` was normal around 0 (0.3 points per kg). With fewer than two scans the slope was 0, so the
result was the smoother as it is. The method was the one that the backtest was written for: a change is
kept only when it beats the version before it on the synthetic worlds **and** on the real readings with
fake scans.

1. **The slope as a parameter of EM**, fitted with the noise and the drifts. The ridge of the prior is
   next to sums over every reading, which are thousands of kg², so the prior did not bind: halving it
   (0.3 to 0.15 points per kg) changed no number. In the bulk-then-cut world with a constant offset the
   error on the change between scans rose from 0.54 to 0.65 points, the smoother's error with a strong
   slope (−0.5, recomposition) fell only from 1.38 to 1.34 after scan 2, and on the real readings with
   three fake scans the error after scan 3 rose from 0.29 to 1.61 points.
2. **The slope from the scans alone**, before EM, and held fixed in it: a regression of the group's
   readings within 3 days of a scan, minus the scan, on the scan's fat-free mass, each point weighted by
   its variance (a scan about a point of body fat %, the mean of the readings by their noise over the
   square root of their number) and a ridge of the same unit. EM still fitted the noise and the drifts.
   Mean absolute error in points of body fat %, the smoother as it is against the smoother with this
   slope:

   | World, slope | After scan 2 | After scan 3 | A scan left out | Change between scans |
   | --- | --- | --- | --- | --- |
   | Recomposition, 0 | 0.59 / 0.58 | 0.47 / 0.49 | 0.50 / 0.50 | 0.22 / 0.21 |
   | Recomposition, −0.30 | 1.03 / 1.00 | 0.73 / 0.69 | 0.76 / 0.72 | 0.47 / **0.38** |
   | Recomposition, −0.50 | 1.38 / 1.36 | 0.95 / 0.92 | 0.98 / 0.93 | 0.64 / **0.52** |
   | Bulk then cut, 0 | 0.62 / 0.66 | 0.50 / 0.53 | 0.51 / 0.54 | 0.54 / **0.62** |
   | Bulk then cut, −0.15 | 0.69 / 0.72 | 0.54 / 0.57 | 0.53 / 0.56 | 0.38 / **0.53** |
   | Bulk then cut, −0.50 | 0.92 / 1.03 | 0.65 / 0.75 | 0.75 / 0.76 | 0.41 / 0.44 |
   | Flat, any | 0.41 / 0.41 | 0.41 / 0.41 | 0.39 / 0.40 | 0.11 / 0.11 |
   | Real readings, 1 real and 3 fake scans | 0.29 / **0.60** | 0.29 / 0.32 | 0.58 / **0.80** | 0.36 / 0.24 |

   The 68 % band held the truth 44 % of the time in the recomposition with a −0.30 slope and two known
   scans, and 51 % with the slope; in the bulk-then-cut it fell from 72 % to 65 %.

What this says: **a personal slope is hardly identifiable from the 2 to 4 scans a person has.** Two scans
that differ by 3.5 kg of lean mass and carry a point of error each fix a slope to about ±0.4 points per
kg (a back-of-the-envelope figure, not a measured one), which is the size of the effect looked for, so the prior has to be tight or the slope is mostly
noise, and a tight prior leaves little to gain. It gained on the change between scans in the
recomposition (up to 0.12 points) and cost in the bulk then cut and in the level on the real readings, so
it was reverted. What would change this: more scans with a wider lean-mass spread (the slope is then
identified), a population prior on the slope ([idea 10](#calibration-idea-population)), or the scale's
formulas from the [Withings model](07-withings-model-design.md) telling the model which part of the
error follows the lean mass. The 3-scan-or-more fit of [idea 14](#calibration-idea-ffm-fit) meets the
same problem from another side and was rejected for it (see its
[re-review](#calibration-idea-ffm-fit-review)); [idea 15](#calibration-idea-body-paced-bias) was a form
without a slope, tried and not kept.

### 4. Correct the water assumption, not the fat {#calibration-idea-hydration}

Status: rejected (December 2026). It will not be built.

Why it was rejected:

- **DEXA does not measure water.** Its lean mass assumes a fixed hydration of
  lean tissue (see [DEXA is not the truth](#dexa-is-not-the-truth)). An `h`
  taken from a scan is therefore derived from the fat-free mass and carries
  DEXA's own assumption about water; it is not a measurement of the person's
  hydration.
- **The scale's water values are the closest it gets to what it measures.**
  Withings calculates them from the impedance, and they are its most direct
  output. Correcting them with a value derived from DEXA does not make them more
  accurate.
- **With a constant `h` it is today's factor.** The scale's fat-free mass is its
  water divided by a fixed share, so dividing the water by a fitted `h` gives the
  same fat-free mass as the constant factor on the fat-free mass that the
  calibration applies now. Only the water-split form (`h = h0 + k × ECW / TBW`)
  would be new. It needs several spread-out scans and is fitted on noisy values
  that Withings calculates; most users have zero, one or two scans.

The water values are still used where they explain noise in a reading, not as a
correction: see [idea 9](#calibration-idea-covariates).

The proposal as it was written, kept so the reasoning is not lost:

A scale measures water and assumes fat-free mass is a fixed share of it (73.2 %,
or about 70 % on the Withings export). Most of its error is a wrong share for
this person. So instead of an offset on body fat %, calibrate the person's
**hydration fraction of fat-free mass**:

```text
h = TBW / FFM_DEXA        (on a scan day, with TBW from the scale)
FFM = TBW / h             (on every other day)
FM  = weight − FFM
```

One parameter then corrects fat-free mass, fat mass and body fat % together and
keeps them consistent. The correction scales with the body by construction: a
gain of 2 kg of fat-free mass carries its share of the correction with it, where
an offset in body fat % does not.

The water split (`extracellular_water_kg`, `intracellular_water_kg`) can make
`h` itself a function (`h = h0 + k × ECW / TBW`), which matches the finding that
a change in water *distribution* causes the proportional bias in change studies.
This is form 1 of the [Withings model design](07-withings-model-design.md), so it
can start before the rest of that design exists.

If the Withings model finds that the scale's formulas changed (an **era** of its
own), the calibration is kept per era:

- A scan calibrates the parameter (`h`, or the intercept of the fat-free mass fit)
  in the era it falls in.
- Across an era boundary the parameter is carried over through the model (same
  body, new formula), not as the old offset.
- A new era without a scan uses the carried-over parameter and is marked as less
  certain.

It replaces the offsets only when the backtest shows it does better; with a poor
fit the offsets stay.

### 5. Hold bone mass from DEXA, not from the scale {#calibration-idea-bone}

**Implemented.** The Withings bone mass is a straight line in fat-free mass,
`0.046·FFM + 0.26` (about 5 % of it; see [the Withings
algorithm](10-withings-algorithm.md#bone)). It is not a measurement of bone, so
it swings with the water in FFM: 0.5 to 1.5 kg of FFM noise gives 0.02 to 0.07 kg
of bone noise, and 5 kg more FFM gives 0.23 kg more bone, which does not happen.
DEXA measures bone mineral content well (whole-body precision about 1 %, so a
change must be about 80 g to be real), and an adult's bone changes by about 0 to
−1 % per year (up to 2 to 3 % for a few years after menopause).

So the estimates carry the DEXA bone mass instead of correcting the scale's bone
value with an offset: the scan's value on a scan day, a straight line between two
scans, and the nearest scan's value before the first and after the last. The
scale's bone value is used only for a user with no scan that has bone mass. Lean
mass (fat-free mass − bone) follows fat-free mass one for one as a result. The
rule is in [the estimation details](03-estimation-details.md).

The bone mass also has a standard deviation, with or without the smoother
(`boneAt`, `boneFormulaSD`): a scan reads bone with a precision of about 1 %
(`boneScanNoise`), true bone drifts by about 1 % a year as a random walk
(`boneDrift`), so the band is 1 % on a scan day, wider between two scans and
growing with the days since the last one. For a user with no scan that has bone
mass, the scale's formula misses a person's real bone by an assumed 10 %
(`boneFormulaNoise`); this is a guess, to be measured as the gap between the
scale's bone and the scan's on scan days (a pooled number is fine here, since it
is calibration, not the Withings model). The lean mass combines its error with
the fat-free mass's only while the smoother is on.

### 6. The scan is a measurement, not the truth {#calibration-idea-scan-error}

Status: built into the Kalman smoother of [idea 7](#calibration-idea-kalman),
which is the method now: a scan is an observation with an error of about one
point of body fat %, and on a scan day the estimate is the model's value, with the
scan's own next to it. (A scan with no readings around it still wins its day.) Two scans
on one day are still merged per field before the model sees them, and the least
significant change is not shown. Below is the reasoning from before.

Today a DEXA value is used as it is on its own day, and the factor of each scan
is taken at full weight. A scan has a precision error of 1 to 3 % and a
hydration and glycogen effect on lean mass of about 2 %.

- Give each scan a weight from its precision. Two scans on one day, or within a
  few days of each other, are averaged rather than the later one winning.
- Do not snap the series to the scan on the scan day. Blend the scan and the
  corrected scale value by their variances, so a scan done after a
  carbohydrate-loaded weekend does not put a spike in the chart.
- Use the LSC to tell the user whether a change between two scans is real: "fat
  mass −1.1 kg, within the scan's least significant change of 1.4 kg".

### 7. A state-space model with a Kalman smoother {#calibration-idea-kalman}

Status: implemented, and the only method for the fat-free mass, with two
differences from the sketch below. The **weight is not a state**: it is precise and
stays the basis, and the state is the fat-free share (fat-free mass over weight)
with one bias per scale group, so the fat mass is never smoothed by itself and the
weight needs no noise term. The Forbes prior of idea 8 is an optional addition, off by default. The
noise and drift are fitted per user with EM, as proposed. What was built, what it
replaces and what it does not, and how it did in the backtest (better than the time
method for a constant offset, worse when the error follows the lean mass strongly)
are on [The Kalman smoother](11-kalman-smoother.md). Below is the reasoning from
before.

Ideas 3, 4 and 6 fit together in one model, which also replaces the rolling
average, the interpolation and the smoothstep with a single principled step:

```text
state per day:    FM, FFM, scale bias β (one per group)
process:          FM and FFM move slowly (random walk, or idea 8)
                  β drifts slowly (random walk with a small variance)
scale reading:    scale_FM = FM + β + noise (noise by time of day, idea 2)
weight reading:   W = FM + FFM + small noise
DEXA scan:        dexa_FM = FM + noise_dexa (small), dexa_FFM likewise
```

A Rauch–Tung–Striebel smoother (a Kalman filter run forward and backward) gives
the best estimate of each day from *all* readings and scans, before and after
it.

What this brings:

- **Calibration ages by information, not by the calendar.** The variance of the
  bias drift says how fast an offset loses its value. After a scan the estimate
  follows DEXA; far from any scan it follows the scale plus its last known bias,
  with a growing uncertainty.
- **Uncertainty bands.** Every estimate has a standard deviation, which the
  chart can draw. It grows between scans and shrinks at each one.
- **Missing days need no special case.** A day without a reading just gets no
  observation.
- **Weight constrains composition.** Weight is precise, so a change of fat mass
  must be matched by a change of fat-free mass of the opposite sign or by a
  change of weight.

The few parameters (noise of each source, drift of the bias and of the body) can
be estimated per user from their own data by maximum likelihood (the EM
algorithm), with defaults from the numbers above for users with little data.

It is pure maths without I/O, so it fits in `pkg/estimate` next to `Compute`,
and the backtest can compare it with the time method on the same worlds. It
costs one pass over the history forward and one backward, which is no more than
today.

### 8. A prior on how weight change splits {#calibration-idea-forbes}

Status: implemented as an administrator's setting for the Kalman smoother, **off by default** (see
[the Forbes prior](11-kalman-smoother.md#kalman-forbes) for the model and
[the admin page](../admin/09-the-admin-page.md#admin-forbes)). It helps where the weight moves steadily, does nothing
where it does not, and is a tie on the one real export, so it stays optional.

When a person gains or loses weight, how much of it is fat is not arbitrary.
**Forbes' rule**, in the form used in the body weight models of Chow and Hall
(2008), says that a small change of weight splits as

```text
ΔFFM / ΔW = C / (C + FM),   C ≈ 10.4 kg
```

so a lean person loses relatively more lean mass, and a person with much fat
loses mostly fat.

The smoother of idea 7 has a prior of its own for a weight change, and it is a poor one. Its share of fat-free
mass in the weight is a random walk, so a change of weight is predicted to be lean in proportion to that share,
about 80 %, where Forbes says 35 to 55 % at typical fat masses. The rule therefore replaces an assumption that is
clearly wrong for tissue changes; it does not add one to a neutral model.

Weight is the one thing the scale measures well. Used as the process model of
idea 7, this rule gives the filter an estimate of the fat change from weight
alone, independent of impedance. The impedance-based reading then only has to
pull the estimate away from the rule when there is a reason (training, a
strength programme).

#### What was built, and what was tried and left out

The strength λ of the rule (0 is the plain smoother, 1 the full rule) is fitted per user with EM on their own
data, with a prior of 0.5, and the weight change is a 28-day centred average of the weight. Variants were
compared on 16 simulated histories per world (`pkg/estimate/backtest_forbes_test.go`, and a version with every
variant is in the history of the repository):

- **A fixed strength** (0.5 or 1) was harmful where the weight is steady or noisy: up to 1.5 points of body fat %
  worse on a bulk and cut with water noise. A strength fitted per user is what makes the prior safe: it falls to
  about 0 when the data show no effect.
- **The weight change from the day's weight** was harmful with a fixed strength (0.4 to 2.7 points worse) because a
  day's water is noise, not change. A 7-day average was safe only because the fit then switched the prior off; a
  28-day average and a local linear trend of the weight were about equally good, so the simpler 28-day average is used.
- **Extra process noise for the rule's own error**, **a cap on the fraction** (0.7) and **the fraction averaged over
  the uncertainty of the share** made no difference with the 28-day trend, or hurt slightly, and were left out. The
  cap and the averaging could not be tested properly: the leanest simulated body had 4.9 kg of fat, a fraction of
  0.68, below the cap.
- A raw-weight variant with the extra noise looked like the best of all, but an ablation with the strength fixed at 0
  (no Forbes) gave the same gain: it came from extra process noise of the share alone, which helps a body that
  trends. That is a finding about the smoother's fitted drift (EM may fit it too small when the body really
  trends), not about this rule, and it is not used.
- **Training data.** An earlier version of this idea suggested using the Strength Level data to loosen the prior
  when a user trains. DexaFix only sends bodyweight to Strength Level; it imports no workouts, so there is
  nothing to use. The fitted strength is what adapts the prior to a person.

#### How well it works

Mean absolute error of the body fat % in points, 16 histories per world, after scan 2 (change = between scans),
today's smoother against the smoother with the prior, scale error slope 0 / −0.3 (a few hundredths is noise):

| World | After scan 2: today / with | Change between scans: today / with | Fitted strength |
| --- | --- | --- | --- |
| Flat, recomposition, two-week water dips | same | same | 0 to 0.35 |
| Bulk, then cut | 0.62 / **0.50**, 0.78 / **0.59** | 0.54 / **0.41**, 0.36 / 0.35 | 1.0 |
| Trained cut (−6 kg, lean mass +1 kg) | 0.66 / **0.52**, 0.77 / **0.61** | 0.26 / **0.22**, 0.33 / **0.27** | 1.0 |
| Typical cut (the rule holds) | 0.50 / **0.40**, 0.41 / 0.46 | 0.17 / 0.12, 0.12 / 0.17 | 0.7 to 0.8 |
| Lean cut, athlete (30 % of the loss lean) | 0.48 / 0.43, 0.43 / 0.40 | 0.15 / 0.13, 0.11 / 0.12 | 0.7 |
| Lean cut, untrained (60 % lean) | 0.43 / 0.40, 0.43 / 0.44 | 0.12 / 0.11, 0.13 / 0.15 | 0.5 to 0.6 |
| Bulk and cut with water noise (0.7 kg) | 0.60 / 0.59, 0.75 / 0.74 | 0.53 / **0.41**, 0.37 / 0.39 | 0.8 to 1.0 |

- Where the weight moves steadily the estimates are 0.1 to 0.2 points closer after the second scan, and the 68 %
  band holds the truth more often (69 to 80 % on a bulk and cut with a scale error that follows the lean mass, 68
  to 79 % on a trained cut).
- Where the weight is steady nothing changes, so the prior costs nothing there.
- It was not better everywhere: the typical cut with a scale error that follows the lean mass was 0.05 worse, and a scan
  left out in a bulk and cut with that error was 0.04 worse.
- The fitted strength reached 1 (the top) on the bulk and cut and on the trained cut. That means the data wanted an
  even smaller lean share than Forbes gives; allowing a strength above 1 is not built.
- **Trained people did not lose.** The worry was that the prior pulls the lean mass down for someone who trains. In the
  simulation the smoother's own 80 % lean assumption was worse than Forbes' 35 to 55 % even for a lean gain on a cut.
- **One real export** (1 real scan and 3 fake ones added, one person, aggregate numbers only): after scan 2 0.32
  against 0.29 for today's smoother, after scan 3 0.31 against 0.29, a scan left out 0.59 against 0.58, the change
  between scans 0.31 against 0.36, fitted strength 0.99. A tie, within what one person can show.

### 9. Covariates of the scale's error {#calibration-idea-covariates}

Status: implemented in part. The robust loss is on by default as outlier
removal (a reading far from its neighbours, in weight or fat-free share, is left
out). The regression on the hour, the weekend and the water is an
administrator's setting, off by default (see [Covariates](03-estimation-details.md#covariates));
on the synthetic evening-bias world of the backtest it halves the error. Next
to the Kalman smoother (idea 7) it still helps there (0.18 to 0.10 pp) but less,
and on one real export it is neutral to slightly better (leave-one-out error 0.58
to 0.52 pp); see [Covariates next to the Kalman smoother](03-estimation-details.md#covariates-and-smoother).
It moves the latest readings most when they were taken at midday, not in the morning. With the Forbes prior (idea 8) on as well, the
two do not get in each other's way and mostly add up; one case where the covariates hurt is in
[the covariates and the Forbes prior together](11-kalman-smoother.md#kalman-additions-together). Of the list below, days since an athlete-mode
change or a Withings era are not used: that would tie this page to the Withings
model, which is a separate topic.

With enough readings, the residual of each reading against the smoothed estimate
can be explained by what is known about the moment it was taken:

- hour of day and day of week (a proxy for meals, drinks and exercise);
- the water split, `ECW / TBW` from the Withings import;
- the hydration fraction `hydration_kg / weight_kg` against the person's own
  normal;
- days since the person changed athlete mode, or since a detected Withings era
  started.

A small per-user regression on these (with strong shrinkage) removes part of the
day-to-day noise and flags readings taken under odd conditions. A reading far
outside its prediction (a guest on the scale, a wrong user assignment) is
down-weighted with a robust loss instead of being averaged in.

### 10. Population priors for few scans {#calibration-idea-population}

Status: not implemented.


Most users will have zero, one or two scans. A slope (idea 3) cannot be fitted
from that. But on a server with several
users, the pairs of all of them can be pooled:

- A **hierarchical model**: each user's calibration parameters are drawn from a
  population distribution that depends on BMI, age, sex and athlete mode. A user
  with many scans gets their own values; a user with one scan gets the
  population slope with their own offset; a user with no scan gets the
  population's correction as a first guess, clearly marked as such.
- The **percentile alignment** of de Góes Pacheco et al. fits here: map the
  distribution of the scale's values to the distribution of DEXA values across
  users. It needs many pairs, so it is a population tool, not a personal one.

This touches privacy: the fit uses other users' health data. It needs its own
rules, which are not those of the Withings model page (that page fits every user
on their own readings and never pools them): only aggregates leave the fit, never
one user's values; a minimum number of users per group, so that a group is never
one person; a way to opt out; and the computation in the body service, which
holds the data. The sex of a user is stored now (it is in the profile), which a
population model needs.

### 11. Record how and where the scan was done {#calibration-idea-scan-context}

Status: the fields are recorded (`facility`, `scanner`, `fasted`,
`loaded_last_day`, `phase` and the time `taken_at`), in the scan's sealed document, so
without a migration. The conditions (`fasted`, `loaded_last_day`, `phase`) are
also recorded on scale readings, because the scale is read under the same
conditions. The phase is one of `fasting`, `psmf` and `steroid_bulk`
(`models.Phases`): a fast, a protein-sparing modified fast and a bulk on
steroids move water, glycogen and lean mass in ways a normal day does not. No
method uses the scanner, the fasting, the loading or the phase yet: they are
there for ideas 6 and 7, for example to widen the noise of a scan or a reading
taken in a phase. The time is used by [idea 1](#calibration-idea-pairing).

Scanners disagree by up to several percent, and so do software versions. A
change of clinic can look like a change of body. A `DexaScan` today records no
scanner, software or conditions.

Optional fields on the scan form would help:

- **facility and scanner** (for example "Hologic Horizon W", "GE Lunar iDXA"): a
  change of scanner becomes a known break, and the model of idea 7 can give each
  scanner a bias of its own, estimated where the user has scans on both, or
  taken from published cross-calibrations;
- **fasted and time of scan**, and **exercise or carbohydrate loading in the
  last day**: these move DEXA lean mass by about 2 %, so they set the scan's
  weight in idea 6.

It was worth recording first, because a scan cannot be annotated afterwards
from memory; a method that uses the fields still has to be built.

### 12. Measure change, not only level {#calibration-idea-evaluation}

The backtest measures the error of the estimated body fat % on days it was not
told about. Users mostly care about the *trend*: am I losing fat, am I keeping
muscle. The studies above show that methods which agree on the level can still
disagree on the change. So the backtest should also report:

- the error of the **change between two scans** (leave the middle scan out,
  compare the change the method predicts with the change DEXA saw), and the
  concordance of those changes;
- for methods with uncertainty (ideas 6 and 7), the **coverage**: how often the
  true value falls inside the 68 % and 95 % bands. A band that is too narrow is
  worse than none;
- a **Bland–Altman** summary of corrected value against DEXA (mean bias, limits
  of agreement, slope of the difference against the mean), which shows
  proportional bias that a mean error hides.

This should come first, because it decides whether any of the other ideas is
better than today.

Implemented in `pkg/estimate/backtest_test.go`, `backtest_stats_test.go` and
`backtest_kalman_test.go`:

- **Change between scans.** For each scan with a scan on both sides, the scan
  is left out and the method's change to each neighbour is compared with the
  true change (`changePairs`). It reports the mean absolute error, Lin's
  concordance and the share of changes larger than 0.5 pp whose direction the
  method gets right. One history has only four changes, so the numbers of a
  scenario pool the changes of all 16 histories. On real data the reference is
  the change DEXA saw (`scanChangePairs`), which includes the noise of two
  scans, and it needs at least three real scans.
- **Bland–Altman** of the level after scan 2: bias, limits of agreement and the
  slope of the difference against the mean. The slope is only logged. In a
  world where the truth hardly moves it is about the same for every error law
  (about +1 in the recomposition, exactly +2 when nothing changes), because the
  difference is then regressed on a mean that is mostly the estimate itself.
  Read it only where the truth has a wide range.
- **Coverage** has its helper (`coverage`, tested on hand-made bands) and, since
  idea 7, a caller: the Kalman smoother returns a standard deviation per day, and
  `backtest_kalman_test.go` reports how often the truth is inside the 68 % and 95 %
  bands ([results](11-kalman-smoother.md#kalman-backtest)).

What it shows for today's method, on the fake histories: a scale error that
follows the lean mass costs little on the level but more on the change. At a
slope of −0.5 the error of the change in the bulk and cut grows from 0.52 to
0.69 pp, in the recomposition from 0.48 to 0.55 pp, while the direction of the
change stays right every time. So the time method gets the direction of a large
change right and the size less so, and that is what a better method has to
improve.

### 13. Visceral fat from android fat {#calibration-idea-vat}

Status: partly. The android and gynoid fat mass estimate from the region share is built (below); an estimate of the visceral fat itself is not.


Some DEXA machines report visceral fat (VAT) and some do not. A scan without it
could get an estimate from the android region, which the scan always reports.
The question is how good such an estimate can be.

What the scan gives. Android fat is all the fat in the abdominal region, under
the skin and around the organs. DEXA is a flat picture, so it cannot tell the two
apart. GE (CoreScan) and Hologic (InnerCore) compute VAT by subtracting an
estimate of the subcutaneous layer, which they read from the image (its
thickness at the sides of the abdomen). Their formulas are not published. The
totals alone do not hold that information.

What the literature has. Two studies publish an equation that predicts MRI
visceral fat from DEXA values:

- Laddu et al. (source 15): VAT area (cm², one MRI slice at L4–L5) = 0.016 x
  android fat mass (g) + 11.815. R² 0.57, standard error 10.7 cm², 70 people aged
  11 to 25, GE Lunar Prodigy. Adding sex and weight raises R² to 0.63. The
  coefficients were taken from a text extraction of the paper and must be checked
  against the PDF before they are used.
- Lee et al. (source 16): MRI visceral fat mass (g) = 0.136 x android fat % +
  0.308 x waist (cm) - 0.428 x age (years) - 10.00. R² 0.72, 32 girls aged 9 to
  13. The authors say the equation should not be used.

No equation we found uses only android %, gynoid % and total fat, and none is
validated in adults. The android/gynoid fat ratio is a proxy for central fat, not
an amount. Android fat explains about 60 to 70 % of the variation in VAT at best.

What the app does about it. The scan form takes android and gynoid fat mass in kg
(`android_fat_mass_kg`, `gynoid_fat_mass_kg`), which is what such equations need.
For a scan that has only the percentage, the body service works out an estimate
when the scans are read (`estimate.FillRegionFatMass`, never stored, flagged with
`android_fat_mass_estimated` and `gynoid_fat_mass_estimated`): weight x region
share x percentage. The region share (how much the region weighs as a fraction of
body weight) is the median over the user's own scans that have both the mass and
the percentage. There is no default: we found no published source for it, and the
GE and Hologic regions are drawn differently. Until one scan has the masses,
nothing is estimated.

What is not done. A VAT estimate itself is not implemented. With a share that
is itself an estimate, an equation fitted on young people and an R² near 0.6, the
result would look more certain than it is. It becomes worth building when
there are several scans with both VAT and android mass from the same scanner to
fit on (as in idea 10, per user), or an adult validation of an equation turns up.

### 14. The factor as a function of fat-free mass {#calibration-idea-ffm-fit}

Status: rejected (December 2026). It will not be built; see the
[re-review](#calibration-idea-ffm-fit-review) against the Kalman smoother and the slope attempts of idea 3.
What still held of it was taken up by [idea 15](#calibration-idea-body-paced-bias), which was tried and not kept. The subsections below
are the proposal as it was written, kept so the reasoning is not lost.

Today each scan gives one factor, and a day gets a blend of the two scans
around it by a smoothstep over *time*. That has two weak points. After the last
scan, which is where every recent day lies, the factor is held as it was,
whatever the body does. And the blend follows the calendar, where the error the
factor corrects follows the body (a wrong water share of the lean tissue grows
with the fat-free mass). This is assumption 3 of [Where we are](#where-we-are).

#### Re-review with the smoother {#calibration-idea-ffm-fit-review}

This idea was written before the [Kalman smoother](11-kalman-smoother.md) (idea 7), the two slope attempts
of [idea 3](#calibration-idea-slope-tried) and the recorded scan and reading conditions. They change how
it reads:

- **Scope.** The idea changes the time method: the smoothstep blend and the factor that is held. With the
  smoother on, that path does not run. The smoother is meant to become the default once it has proved
  itself, so a change that only touches the time method serves the fallback.
- **Three scans or more.** The fit is a slope found from the scans alone, with a prior that shrinks it,
  which is the problem of attempt 2 under idea 3: it was measured and reverted, because a slope is hardly
  identifiable from the 2 to 4 scans a person has. The simulation below says the same: with scans 4 kg
  apart the line gains about nothing, and where there is no slope it costs 0.1 to 0.4 kg; only scans
  about 15 kg apart win clearly. It would only come back if a population prior
  ([idea 10](#calibration-idea-population)) or the [Withings model](07-withings-model-design.md) could
  supply the slope.
- **Two scans.** A line between two points is interpolation, not extrapolation, so nothing has to be
  identified. It is cheap and low-risk, but it only changes days between two scans of the time method, and
  that gain is too small to build for a fallback.
- **In the smoother.** What still holds of the idea, that the error follows the body and not the calendar,
  was taken up by [idea 15](#calibration-idea-body-paced-bias), which has no slope to fit and was tried and not kept.

The subsections below are the idea as it was first written, kept so the reasoning is not lost.

#### The method {#calibration-idea-ffm-fit-method}

The method depends on how many scans the person has, per reading group. The
more scans, the more the data can say about how the factor moves with the body.

| Scans | Method |
| --- | --- |
| 1 | A constant correction: the factor of that scan, as today, for all days. |
| 2 | A linear path along fat-free mass between the two scans' factors. |
| 3 or more | A line fitted over all the scans, in fat-free mass (below). |

**One scan** needs no new rule. Nothing says how the factor changes, so it does
not.

**Two scans** give a line through two points. The factor of a day follows where
its scale fat-free mass `x` lies between the fat-free masses of the two scans:

```text
t   = clamp((x − x1) / (x2 − x1), 0, 1)
a   = Δx² / (Δx² + 2 σx²)            Δx = x2 − x1, σx = 0.5 kg
t'  = a × t + (1 − a) × 0.5
f   = (1 − t') × f1 + t' × f2
```

Outside the scans' range `t` is 0 or 1, so the nearest scan's factor holds. The
weight `a` is the guard for two scans that lie close together: when `Δx` is not
larger than the noise on `x`, the position `t` means nothing, and `f` tends to
the mean of the two factors. For scans 4 kg apart `a` is 0.97, for scans 0.3 kg
apart 0.15. Time plays no part. Two points cannot tell a slope from noise, so
this rule stays simple and does not fit or shrink anything.

**Three scans or more** have at least one scan to spare, so the data can show
how much of a slope there is, and a scan that does not fit stands out. The
steps, for each day `d` of each reading group:

1. **One point per scan**: `x` is the scale's fat-free mass at the scan (the
   average of the readings of the week round the scan, so that the same value
   serves for the factor and for the fit), and `y = f × x` is the DEXA fat-free
   mass on the scale's weight basis. (`f` is the factor found at the scan, as
   today.)
2. **Weight each point by its distance in time from the day `d`**:
   `w = 0.5^(|d − date| / half-life)`, with a half-life of twice the person's
   own mean gap between scans (see [how much time
   matters](#calibration-idea-ffm-fit-time)). Weights relative to the day keep a
   past day tied to the scans around it, so that it hardly changes when a scan
   is added far from it.
3. **Fit a line `y = a + b × x` by Deming regression**, with the error variance
   ratio `δ = (σT / σx)²`: the scale's fat-free mass has noise `σx` (the
   average of a week of readings, 0.5 kg) and the DEXA value noise `σT` (1 to 2
   % of 60 kg, 1 kg). Both sides are noisy, so a plain regression of `y` on `x`
   would flatten the slope, and a regression of the factor `f = y / x` on `x`
   gives a false slope (below).
4. **Shrink the slope toward proportional**: `b' = c + s × (b − c)` with
   `c = ȳ / x̄` (the weighted mean factor, the slope of a constant factor) and
   `s = S / (S + k)`. `S` is the weighted sum of squares of the scans' `x` round
   their weighted mean, `k = (σT² + c² σx²) / τ²`, and `τ` is how far from
   proportional a slope may plausibly be (0.5 kg of DEXA per kg of scale). `S`
   grows with every scan and with their spread, so more and more distant scans
   trust the slope more. Keep `b'` between `0.5 c` and `1.5 c`, so that a bigger
   body can never be corrected to less.
5. **Apply it**: the corrected fat-free mass of the day is `y(x) = ȳ + b' × (x −
   x̄)`, with `x` the day's own reading, before the 7-day average, as today. Fat
   mass and body fat % follow from it and the weight.
6. **Cap it** at the scans' range plus a margin of 1 kg (the noise on one day's
   reading): beyond that, the factor of the cap holds (`x × y(cap) / cap`).

These are starting values, not results:

| Parameter | Value | Meaning |
| --- | --- | --- |
| `σx` | 0.5 kg | noise of the week's average scale fat-free mass |
| `σT` | 1 kg | noise of a DEXA fat-free mass |
| `τ` | 0.5 | plausible deviation of the slope from proportional |
| half-life | 2 × mean gap, 6 months to 4 years | how fast a scan fades |
| cap margin | 1 kg | extent beyond the scans |

No rule is needed for scans that disagree: the fit averages them, by distance
in time. A scan far off the line is probably the outlier and is given less
weight in the way of [idea 6](#calibration-idea-scan-error). The user is not
warned: there is nothing they could do about it. The method replaces the time
blend only when the backtest shows it does better.

#### Why Deming {#calibration-idea-ffm-fit-deming}

The factor of a scan is `y / x`. Noise in `x` therefore lands on both axes, and
a regression of the factor on `x` finds a slope that is not there: about
`−f σx² / (x (V + σx²))`, with `V` the variance of the scans' `x`. With three
scans 4 kg apart and 1 kg of noise a simulation gave −0.003 per kg, the size of
the slopes that one looks for. With scans 15 kg apart it was −0.0004. The
regression of `y` on `x` has the opposite problem, a slope that is flattened by
the noise in `x`. Deming regression allows for noise on both sides. Its effect
on a corrected fat-free mass is small (under 0.1 kg in the simulation), but it
removes a bias that would otherwise have the same sign whatever the body does.

#### Simulated behaviour {#calibration-idea-ffm-fit-simulation}

A simulation shows what the fit does with noise. The true DEXA value is a line
in the scale's true value (`T = α + γ x`); each scan has noise `σx = 0.5` kg on
`x` and `σT = 1` kg on `T`; scans have the same weight. The table gives the
root mean square error of the corrected fat-free mass at a day after the last
scan, in kg, over 8000 runs, for a constant factor (the mean of the scans'
factors) and the fit with three values of `τ`:

| Truth | Scans (kg) | Day (kg) | Constant | `τ` 0.3 | `τ` 0.5 | `τ` 0.8 |
| --- | --- | --- | --- | --- | --- | --- |
| No slope | 60, 64, 62 | 66 | **0.69** | 0.82 | 0.99 | 1.11 |
| No slope | 55, 60, 65, 70 | 72 | **0.65** | 0.98 | 1.02 | 1.04 |
| Mild slope | 60, 64, 62 | 66 | 1.07 | **1.01** | 1.07 | 1.14 |
| Mild slope | 55, 60, 65, 70 | 72 | 2.13 | **1.03** | 1.04 | 1.05 |
| Strong slope | 60, 64, 62 | 66 | 2.00 | 1.59 | 1.43 | **1.37** |
| Strong slope | 55, 60, 65, 70 | 72 | 4.68 | 1.26 | 1.13 | **1.10** |

("Mild" is a factor that rises by about 0.004 per kg, "strong" by about 0.007.)
What it shows:

- **Where there is no slope, a constant is better**, by 0.1 to 0.4 kg. The line
  pays for a slope that is not there with the noise in it.
- **Where there is a slope, the line wins, and widely when the scans are far
  apart** (1.0 against 2.1 kg, and 1.1 against 4.7 kg). A constant factor from
  scans at other body sizes is wrong in the same direction every day.
- **With scans only 4 kg apart the data hardly show a slope**: the line gains
  little in the mild case (1.07 against 1.07 at `τ` 0.5), and a stronger prior
  keeps the loss small where there is no slope. The choice of `τ` is therefore a
  choice of what to fear more, and 0.5 is a middle value. The backtest sets it.

The simulation says nothing about drift in time, and the scale is fixed in it. A
world where the error drifts with the calendar belongs in the backtest as well.

#### How much time matters {#calibration-idea-ffm-fit-time}

This part is about the fit of three scans or more. The weight of a scan is
`0.5^(distance / half-life)`, with the distance in time from the day that is
corrected. Scans come rarely, and not at the same pace for everyone: expect
**between 0.5 and 3 scans a year**, so 4 months to 2 years between points.
(These are expectations, not measurements; the real distribution of the scans
per user would replace them.) A fixed half-life cannot suit all: one year is too
short for a person scanned every two years (the nearest other scan would weigh
0.25, and the fit hold hardly more than one scan, with the slope falling back to
a constant), and two years is too long for a person scanned every four months
(the fit would hold nine scans, nearly three years of them).

So the half-life follows the person:

```text
mean gap  = (last scan date − first scan date) / (number of scans − 1)
half-life = 2 × mean gap, but not less than 6 months and not more than 4 years
```

Because the half-life is a multiple of the gap, the weights come out the same at
every rate (for evenly spaced scans, and between the floor and the ceiling). The
scan next to the one at the day weighs `0.5^(1/2) = 0.71` of it, the one after
that 0.50, and the fit holds about 3.4 scans, whatever the pace. The factor of 2
is a choice, and the backtest sets it:

| Half-life as a multiple of the mean gap | Next scan weighs | Scans held |
| --- | --- | --- |
| 1 × | 0.50 | 2.0 |
| **2 ×** | **0.71** | **3.4** |
| 3 × | 0.79 | 4.8 |

("Scans held" is the sum of the weights of the scans on one side of the day,
with the one at the day as 1, for a long history.)
In time, that is for the expected rates:

| Scans a year | Mean gap | Half-life (2 ×) |
| --- | --- | --- |
| 0.5 | 24 months | 48 months (the ceiling) |
| 1 | 12 months | 24 months |
| 3 | 4 months | 8 months |

What follows from it:

- **For a day after the last scan, only the shape of the history counts.** The
  distance to every scan grows by the same amount, so the weights compare the
  scans with each other. A person who has not been scanned for a year gets the
  same fit as one who was scanned yesterday.
- **The floor of 6 months protects against a clinic that repeats a scan** a few
  weeks apart. Without it, two such scans would make the mean gap, and the
  half-life with it, very short, and the older scans would count for nothing.
  Scans that close weigh about the same and average each other's error, as
  intended.
- **The ceiling of 4 years** is for the person who was scanned long ago. Their
  scans keep weighing 0.5 or more.
- **A mean is pulled by a cluster or by a long pause.** Five scans over two
  years with two of them a week apart have a mean gap of 6 months, where the
  usual gap is longer. A median of the gaps would not be pulled. It is a small
  thing to try in the backtest.
- **The time between scans is long compared with the weekly and monthly changes
  of the body.** A line in fat-free mass does what time cannot: between two
  scans a year apart it follows the body day by day, where the time blend can
  only follow the calendar.

#### Scenarios {#calibration-idea-ffm-fit-scenarios}

Both are made up to show how the method behaves, and the numbers are computed
with the rules above (starting values from the table). They are not results of
the backtest.

**Scenario 1: three scans in 24 months, then a new bulk.** The person is
scanned at month 0 (scale fat-free mass 60.0 kg, factor 1.02), month 12
(64.0 kg, 1.05) and month 24 (62.0 kg, 1.04), and "today" is month 30, after 6
months of gaining again. The mean gap is 12 months, so the half-life is 24
months. Before shrinking the slope is 1.5 kg of DEXA per kg of scale; after
shrinking it is 1.30 (month 0) to 1.24 (today), against 1.04 for a constant
factor. The factor each method gives for the day's scale value:

| Month | Scale fat-free mass | Time blend (today) | Line in fat-free mass |
| --- | --- | --- | --- |
| 0 (scan) | 60.0 kg | 1.020 | 1.027 |
| 3 | 61.8 kg | 1.025 | 1.035 |
| 6 | 63.3 kg | 1.035 | 1.042 |
| 12 (scan) | 64.0 kg | 1.050 | 1.046 |
| 18 | 62.6 kg | 1.045 | 1.040 |
| 24 (scan) | 62.0 kg | 1.040 | 1.038 |
| 27 | 64.0 kg | 1.040 | 1.045 |
| 30 (today) | 66.0 kg | 1.040 | 1.048 |

```text
factor
1.0500 |                T   T
1.0475 |                                        L
1.0450 |            *   L       T           L
1.0425 |        L           L
1.0400 |                        L   T   T   T   T
1.0375 |                            L   L
1.0350 |    L   T
1.0275 |L
1.0250 |    T
1.0200 |T
       +--------------------------------------------
        0   3   6   9   12  15  18  21  24  27  30   month
        T = time blend, L = line in fat-free mass, * = the same
```

What it shows:

- **Between the scans, the line follows the body and the time blend follows the
  calendar.** In the first 9 months the person gains 4 kg. The time blend climbs
  slowly toward the second scan, the line climbs with the fat-free mass.
- **The line does not touch each scan** (1.027 against 1.02 at month 0, 1.046
  against 1.05 at month 12). The slope is shrunk, and a scan has an error of its
  own: the gap is 0.002 to 0.007 in factor, 0.1 to 0.4 kg of fat-free mass,
  which is the size of the 1 to 3 % precision of a scan.
- **After the last scan the two part.** The time blend holds 1.040 while the
  person goes from 62 to 66 kg. The line goes to 1.048, which makes 69.1 kg of
  corrected fat-free mass today against 68.6 kg with the held factor, half a
  kilo, in the direction that the earlier scans point to (a bigger body had a
  bigger factor).
- **When the body moves steadily, the two agree.** With five scans of a person
  who gains from 55 to 70 kg in four years at an even pace, the line and the
  time blend differ by at most 0.005 in factor on any day. The line brings
  something when the body does not follow the calendar.

**Scenario 2: two scans in 24 months (the low end of the scan rate).** Scans at
month 0 (60.0 kg, 1.02) and month 24 (64.0 kg, 1.05), "today" at month 30. The
two-scan rule gives:

| Month | Scale fat-free mass | Time blend (today) | Linear in fat-free mass |
| --- | --- | --- | --- |
| 0 (scan) | 60.0 kg | 1.020 | 1.020 |
| 6 | 62.0 kg | 1.025 | 1.035 |
| 12 | 63.5 kg | 1.035 | 1.046 |
| 18 | 63.0 kg | 1.045 | 1.042 |
| 24 (scan) | 64.0 kg | 1.050 | 1.050 |
| 30 (today) | 66.0 kg | 1.050 | 1.050 |

The path touches both scans and follows the body between them. The two methods
differ by up to 0.011 in the middle (1 % of a fat-free mass of about 63 kg, 0.7
kg), when the person gained quickly in the first half year, and not at all after
the last scan: with two scans the factor of the last one holds, as before. Two
scans 0.3 kg apart (60.0 kg at 1.02 and 60.3 kg at 1.06) give about 1.04 for any
day, the mean of the two, because the position between them is noise.

#### Why this axis

| Axis | For | Against |
| --- | --- | --- |
| Time (today) | Always defined | Ignores the body; holds the last factor after the last scan |
| Weight | The scale's most precise value | Blind to recomposition at a flat weight; undefined when two scans weigh the same |
| **Fat-free mass** | It is the value the factor corrects, and the error of the water share follows it; the backtest's `errorLaw` assumes it | Its noise reaches the fit (Deming and shrinkage); undefined when two scans have the same value (the two-scan guard, the shrinkage) |

Fat mass is left out (it is weight minus fat-free mass, so it carries the same
noise at a larger relative size), and so are the water values (derived by
Withings from the impedance, and noisy; a correction based on them was
rejected, see [idea 4](#calibration-idea-hydration)). The literature does not decide it: the
Frija-Masson weight slope is of two other scales, and nobody tested fat-free
mass (see [Smart scales against DEXA](#smart-scales-against-dexa)). The backtest
has to.

#### Against bracketing by time

| | By fat-free mass | Time blend |
| --- | --- | --- |
| One scan | Constant, as today | Constant, as today |
| Two scans | Linear in fat-free mass | Smoothstep over time |
| After the last scan | Follows the body (3 scans or more) | Holds the last factor |
| Scans used for a day | All, weighted by distance in time (3 or more) | The two around it |
| Scans that disagree | Averaged | The factor jumps from one to the other between them |
| Passes through each scan | Two scans yes, 3 or more no | Yes |
| Error that drifts with the calendar | Only through the weights | Yes |

A line that does not touch each scan is the honest one (a scan has its own
error, idea 6), but the chart shows it. And the line loses when the error drifts
with time and not with the body, so the backtest needs a world of that kind as
well as the ones of the simulation and of `errorLaw`.

The evaluation that was proposed: add the fat-free-mass method (`ffm-fit`, with
its rules for one, two and three scans or more) next to today's method in
`methods` (`pkg/estimate/backtest_test.go`) and judge both with the change
between scans of [idea 12](#calibration-idea-evaluation). It was not done, because
the idea was rejected before it was built.

### 15. The smoother's bias ages with the body {#calibration-idea-body-paced-bias}

Status: tried and not kept (December 2026). It was built as an experiment, measured on the synthetic worlds
and on the real export with the Forbes prior and the covariates off, each on alone and both on, and did not
beat the smoother as it is. The code was not kept. It takes up what still held of the rejected [idea
14](#calibration-idea-ffm-fit) and was meant for the Kalman smoother of [idea 7](#calibration-idea-kalman),
which is the only method for the fat-free mass.

The smoother's bias of a scale is a random walk that drifts by the same amount every day (`q_b`, [the
model](11-kalman-smoother.md#kalman-model)), so the bias ages with the calendar, as the time method did. The
error it corrects follows the body. The proposal was to let the drift follow the body as well:

```text
q_b,t = q_b × w_t        w_t = λ + |Δ weekly-average scale fat-free mass| (kg)
```

`λ` keeps a small drift on a day when nothing changes. The weekly average keeps the noise of a single reading
from pacing the bias. What was expected:

- **Between two scans** the smoothed bias is linear in the sum of `w` over the days between them, so it
  moves where the body moves. That is the two-scan path of idea 14, done inside the smoother and for any
  number of scans.
- **After the last scan** the mean is held, as now: nothing is extrapolated, which is what made the slope of
  idea 3 fail. Only the standard deviation grows, and it grows faster when the body changes. The aim was
  the bands: with a strong slope and two known scans the 68 % band held the truth 42 % of the time
  ([Are the bands honest?](11-kalman-smoother.md#kalman-backtest)).
- **EM** stays closed-form: the new `q_b` is the mean of `E[Δb²] / w_t`. There is no new parameter for the
  mean, so the identifiability problem of idea 3 does not arise.

#### What was tried {#calibration-idea-body-paced-bias-tried}

**The change.** The process variance of each bias state was `q_b × pace_t` on day `t`, and the share kept
`q_s`. The pace was scaled to a mean of 1 over the history, so `q_b`, its default and its prior kept their
meaning and only *where* the drift happens changed. The M-step divided each expected squared step by the pace
of its day. The filter, the smoother and the EM sums were checked with a flat pace (a very large `λ`), which
gave the same estimates as without a pace, with and without the Forbes prior, to 1e-9 points of body fat %.
The Forbes prior acts on the share's transition and the pace on the bias's process variance, so the two touch
different entries of the matrices and compose in the filter, the smoother and EM.

**Three ways to measure how much the body moved** (`z` is a fat-free mass series in kg, `w_t = λ·mean|Δz| +
|Δz_t|`), each with `λ` 0.25 and 1:

| Variant | `z` |
| --- | --- |
| A, the proposal | the daily scale fat-free mass (the daily share of the scale readings times the weight trend), as a centred 7-day mean |
| B, two passes | the share of a first plain fit times the 28-day weight trend: the smoother has already removed the noise |
| C | the same daily scale fat-free mass as A, as a centred 28-day mean |

Variant A as proposed is mostly noise: a day's fat-free mass moves about 0.33 kg by noise, and even a 7-day
mean moves about 0.07 kg a day, so `Σ|Δ|` over 300 days is about 16 kg of noise against about 2 kg of real
change. B and C exist to test the idea with a cleaner series. `λ` of 1 was the same as or a little better than
0.25 for every variant, so only it is shown.

**The method.** The synthetic worlds of the backtest (a recomposition, a bulk then a cut and a flat body, 16
histories each, scale error slope 0 to −0.5), the Forbes worlds of [idea 8](#calibration-idea-forbes) (cuts,
a lean-mass cut of an athlete and of an untrained person, a water shift, a bulk and cut with wandering
water), and the real export with fake scans added. Each was run with the four settings of
[the smoother's additions](11-kalman-smoother.md#kalman-additions-together): neither, covariates, Forbes
prior, both. A variant was to be kept only when it was better than the same setting without it on the
left-one-out error and on the change between scans in the slope worlds, closer to the 68 % and 95 % coverage,
and not worse on slope 0, the flat world and the real export, in every one of the four settings. (The worlds
with evening readings and with wandering water that lose water on a cut, which are where the covariates have
something to do, were not run with a pace: see below.)

**On the plain smoother, the slope worlds** (mean absolute error in points of body fat %: after scan 2 / a
scan left out / change between scans; and how often the truth lies in the 68 % band, knowing two scans):

| World | Slope | None | A | B | C |
| --- | --- | --- | --- | --- | --- |
| Recomposition | 0 | 0.59 / 0.50 / 0.22, 80 % | 0.60 / 0.50 / 0.23, 79 % | 0.62 / 0.52 / 0.25, 78 % | 0.60 / 0.50 / 0.23, 78 % |
| | −0.15 | 0.78 / 0.62 / 0.35, 66 % | 0.79 / 0.63 / 0.35, 65 % | 0.82 / 0.65 / 0.37, 64 % | 0.80 / 0.63 / 0.35, 66 % |
| | −0.30 | 1.03 / 0.76 / 0.47, 42 % | 1.04 / 0.77 / 0.48, 41 % | 1.07 / 0.79 / 0.49, 38 % | 1.04 / 0.77 / 0.48, 40 % |
| | −0.50 | 1.38 / 0.98 / 0.64, 22 % | 1.39 / 0.99 / 0.65, 22 % | 1.41 / 1.00 / 0.66, 21 % | 1.39 / 0.98 / 0.65, 22 % |
| Bulk then cut | 0 | 0.62 / 0.51 / 0.54, 78 % | 0.63 / 0.51 / 0.54, 78 % | 0.63 / 0.51 / 0.52, 78 % | 0.62 / 0.51 / 0.54, 78 % |
| | −0.30 | 0.78 / 0.61 / 0.36, 69 % | 0.79 / 0.62 / 0.36, 67 % | 0.79 / 0.62 / 0.36, 68 % | 0.77 / 0.60 / 0.35, 69 % |
| | −0.50 | 0.92 / 0.75 / 0.41, 56 % | 0.93 / 0.76 / 0.42, 55 % | 0.94 / 0.77 / 0.42, 54 % | 0.92 / 0.75 / 0.41, 56 % |
| Flat | any | 0.41 / 0.39 / 0.11, 90 % | 0.41 / 0.39 / 0.11, 90 % | 0.41 / 0.39 / 0.11, 90 % | 0.41 / 0.39 / 0.11, 90 % |

(16 histories: one cell moves by a few hundredths. The direction of a change larger than half a point was
right 100 % of the time in all of them.) Nothing is clearly better, B is the worst, and where the bands were
too narrow (recomposition, slope −0.30, 42 %) they got narrower, not wider.

**Alone and with the other settings, on the real export.** One person, 992 readings, fake scans added where
the export has too few, and the numbers were the same for scale-error slopes 0 and −0.3. Mean absolute error
in points of body fat %: after scan 2 / after scan 3 / a scan left out / change between scans.

| Setting | None | C | B |
| --- | --- | --- | --- |
| Smoother | 0.29 / 0.29 / 0.58 / 0.36 | 0.28 / 0.28 / 0.54 / 0.33 | 0.29 / 0.30 / 0.57 / 0.33 |
| + covariates | 0.27 / 0.30 / 0.52 / 0.32 | 0.26 / 0.30 / 0.49 / 0.29 | 0.26 / 0.29 / 0.52 / 0.30 |
| + Forbes (strength 0.99) | 0.32 / 0.31 / 0.59 / 0.31 | 0.35 / 0.39 / 0.65 / 0.32 | 0.34 / 0.38 / 0.64 / 0.31 |
| + both (strength 0.95) | 0.26 / 0.28 / 0.53 / 0.27 | 0.28 / 0.31 / 0.59 / 0.28 | 0.28 / 0.30 / 0.58 / 0.28 |

**With the Forbes prior and the covariates, on the synthetic worlds** (slopes 0 and −0.3, nine worlds; fitted
strength of the prior and fitted reading noise logged):

- **The fitted strength of the prior did not move** (for example 0.69 and 0.71 in the typical cut, 1.00 and
  1.00 in the trained cut, 0.35 and 0.36 in the recomposition). The two do not compete for the same signal in
  these worlds: the prior moves the share and the pace moves the bias.
- **The covariates stayed inert on clean morning readings**, with or without a pace, as before.
- **The prior's gains were kept or slightly lost.** In the typical cut with a scale slope of −0.3, where the
  prior is already a little worse than the plain smoother (0.46 against 0.41 after scan 2), a paced bias
  made it 0.48 (B). In the bulk and cut, the trained cut and the others the numbers moved by 0.00 to 0.01.
- **Nowhere was a paced setting clearly better than the same setting without a pace**, and the losses were
  largest for B, the pace built from the smoother's own share.

**What it shows.**

- **No gain on the level or on the change between scans.** After the last scan the mean of the bias is held
  whatever the pace, so the error after scan 2 and after scan 3 could not improve, and it did not. Between two
  scans the pace should have helped; it did not, even with the cleaner series of B, which was the worst.
  The likely reason (not isolated): the smoother already follows a body that moves through the readings
  themselves, which carry the share, so the bias has little left to explain between two scans, and a
  concentrated drift only lets EM read the noise of one scan as a bias that moved on a few days.
- **The bands did not get honest.** The bands after the last scan were meant to widen when the body changes.
  Where they were too narrow they got a little narrower (42 % to 38 % to 41 % in the 68 % band at slope
  −0.30). The pace has the same total drift as before, so it only moves it in time, and the part after the
  last scan, which is what the band after it is made of, is not larger.
- **Real readings are mixed.** On the plain smoother and the covariates, a pace built from the daily scale
  values (C) gave a little (0.58 to 0.54 left out, 0.36 to 0.33 for the change). With the Forbes prior on, it
  was worse (0.59 to 0.65 left out, 0.31 to 0.39 after scan 3), which is the setting that moves the share
  while the weight moves, so the two explain the same gap between scale and scan in different ways. This is
  one person with fake scans and a fit of the prior's strength of 0.95 or more, so it is a sign, not a proof.
- **The test that guards the limit did not flip.**
  `TestBacktestTheSmootherIsNoBetterThanTheTimeMethodWhenTheErrorFollowsLeanMass` compares the smoother with
  the time method that it replaced, and the level error after scan 2 was the same or a little worse with a
  pace (1.38 to 1.39 in the recomposition at −0.5).

**Decision.** Not kept. A variant had to be better than the smoother as it is in every one of the four
settings. None was: on the synthetic worlds nothing was clearly better in any setting, and on the real export
the gain of C on the plain smoother and the covariates turned into a loss with the Forbes prior. The cost was a second fit of the model (variant B fits once more before the fit that is used; with
the Forbes prior it reuses the plain fit that the prior already does), for no measurable gain.

**What was not tried.**

- The axis was fat-free mass. Lean soft tissue (the fat-free mass minus the bone mass of the scans) was not.
- The recorded `phase` of a reading or scan (fasting, PSMF, steroid bulk, [idea
  11](#calibration-idea-scan-context)) as a raise of the pace during a phase. There is no data to judge it.
- A pace on the standard deviation only, with the mean of the bias as it is. In this model the mean and the
  variance cannot be paced separately: they come from the same filter.
- The worlds of [the covariates and the Forbes prior together](11-kalman-smoother.md#kalman-additions-together)
  with evening readings, wandering water and water lost on a cut, with a pace. The worlds above, with
  morning readings only, were the ones run.
- More than one real person, and real scans in place of fake ones.

What would change this: scans of several people over a body that changes (so that the pace has something to
explain in the real data), a pace that comes from something other than the readings themselves (the recorded
phase, a measured change of training or diet), or a smoother that has a slope of its own again ([idea
3](#calibration-idea-slope)) so that the two can be told apart.

## Sources

Where only the abstract or a search summary could be read, the entry says so.
Numbers from those should be checked against the full text before they are
relied on in code.

1. de Góes Pacheco AL et al. Error reduction as a calibration strategy for body
   composition measurements: a comparison between bioelectrical impedance
   analysis and dual-energy X-ray absorptiometry. *Clin Nutr ESPEN*.
   2026;71:102843. doi:10.1016/j.clnesp.2025.11.163, [PubMed
   41354406](https://pubmed.ncbi.nlm.nih.gov/41354406/). Abstract only.
2. Prado CM, Heymsfield SB et al. Methodological standards for body composition
   assessment: an expert-endorsed guide for research and clinical applications.
   *Am J Clin Nutr*. 2026;123(5):101283. doi:10.1016/j.ajcnut.2026.101283,
   [PMC13197919](https://pmc.ncbi.nlm.nih.gov/articles/PMC13197919/).
3. Frija-Masson J et al. Accuracy of smart scales on weight and body
   composition: observational study. *JMIR mHealth uHealth*. 2021.
   [PMC8122302](https://pmc.ncbi.nlm.nih.gov/articles/PMC8122302/).
4. Samouda H, Langlet J. Body fat assessment in youth with overweight or obesity
   by an automated bioelectrical impedance analysis device, in comparison with
   the dual-energy x-ray absorptiometry. *BMC Endocr Disord*. 2022.
   [PMC9347159](https://pmc.ncbi.nlm.nih.gov/articles/PMC9347159/).
5. Precision, least significant change and validity of BIA, 3D optical imaging
   and DXA in women aged 40 to 65. *Clin Nutr ESPEN*. 2026. [PubMed
   41662990](https://pubmed.ncbi.nlm.nih.gov/41662990/). Abstract only.
6. Boykin JR et al. Offseason body composition changes detected by dual-energy
   X-ray absorptiometry versus multifrequency bioelectrical impedance analysis
   in collegiate American football athletes. *Sports*. 2021.
   [PMC8402408](https://pmc.ncbi.nlm.nih.gov/articles/PMC8402408/).
7. Seca mBCA 515 against Lunar iDXA for change in postpartum women with
   overweight or obesity. *Food Nutr Res*.
   [PMC11836777](https://pmc.ncbi.nlm.nih.gov/articles/PMC11836777/). Abstract
   only.
8. BIA against DXA for longitudinal change in children and adolescents with
   obesity during a lifestyle intervention. *Nutrition Research*. 2024.
   [S0271531724001489](https://www.sciencedirect.com/science/article/pii/S0271531724001489).
   Abstract only.
9. International Society for Clinical Densitometry. 2013 Official Positions:
   body composition. *J Clin Densitom*. 2013. Search summaries only; check the
   primary text.
10. St-Onge MP et al. Dual-energy X-ray absorptiometry lean soft tissue
    hydration: independent contributions of intra- and extracellular water. *Am
    J Physiol Endocrinol Metab*. 2004.
    [doi:10.1152/ajpendo.00361.2003](https://journals.physiology.org/doi/full/10.1152/ajpendo.00361.2003).
    Abstract only.
11. NIH Technology Assessment Conference. Bioelectrical impedance analysis in
    body composition measurement. 1994.
    [consensus.nih.gov](https://consensus.nih.gov/1994/1994BioelectricImpedanceBodyta015html.htm).
12. Dixon CB et al. The effect of the menstrual cycle on body composition
    determined by contact-electrode bioelectrical impedance analyzers. *Int J
    Exerc Sci*. [Digital Commons
    WKU](https://digitalcommons.wku.edu/cgi/viewcontent.cgi?article=2215&context=ijes).
13. The effect of passive dehydration on phase angle and body composition: a
    bioelectrical impedance analysis. 2024.
    [PMC11279509](https://www.ncbi.nlm.nih.gov/pmc/articles/PMC11279509/).
    Abstract only.
14. Chow CC, Hall KD. The dynamics of human body weight change. *PLoS Comput
    Biol*. 2008.
    [PMC2266991](https://pmc.ncbi.nlm.nih.gov/articles/PMC2266991/). Also the
    basis of the NIDDK Body Weight Planner and of Hall's revision of Forbes'
    rule (*Br J Nutr*).
15. Laddu DR et al. Predicting visceral adipose tissue by MRI using DXA and
    anthropometry in adolescents and young adults. *Int J Body Compos Res*.
    2012;10(4):93-100. [PMC4474487](https://pmc.ncbi.nlm.nih.gov/articles/PMC4474487/).
    The coefficients above come from a text extraction; check them against the
    PDF.
16. Lee V et al. Estimation of visceral fat in 9- to 13-year-old girls using DXA
    and anthropometry. *Obes Sci Pract*. 2018;4(5):437-447.
    doi:10.1002/osp4.297, [PMC6180717](https://pmc.ncbi.nlm.nih.gov/articles/PMC6180717/).
