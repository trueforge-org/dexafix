# Calibration ideas

Status: ideas, not implemented. This page collects ways the calibration of scale
readings against DEXA scans could be improved, with the research behind them.
Nothing here describes how the app behaves today; for that, see [Estimation
details](03-estimation-details.md). This page is only about correcting readings
with scans. How a Withings scale calculates its numbers, and when that changes,
is a different subject with its own page: [Withings model
design](07-withings-model-design.md). Some ideas below use what that page finds,
but the two are built and shown separately.

## Where we are {#where-we-are}

Today a DEXA day records one factor for the fat-free mass per group: DEXA's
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
   changed.
4. **Every reading is worth the same.** It is not. Food, drink, exercise and
   skin temperature move bioimpedance, and the time of day is a proxy for most
   of them.

The ideas below each attack one of these. They are roughly ordered from cheap to
ambitious. The [summary table](#calibration-ideas-summary) at the end compares
them.

## What the research says

### Smart scales against DEXA {#smart-scales-against-dexa}

- **Frija-Masson et al. (2021)** compared three smart scales (Téfal Body
  Partner, Terraillon DietPack and Withings Body Cardio) with a Lunar iDXA in 153
  outpatients of a Paris hospital, referred for a DEXA scan (mostly because of
  long-term steroids). Each person stood on one scale, once, so it compares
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
  mass, [idea 14](#calibration-idea-ffm-fit).

This is the "state-aware method" the backtest was written for (`methods` in
`pkg/estimate/backtest_test.go`, and the test that shows the time method losing
accuracy when the error follows lean mass).

### 4. Correct the water assumption, not the fat {#calibration-idea-hydration}

**Partly implemented.** The calibration now corrects the fat-free mass with one
constant factor (its share of the weight) and calculates fat mass and body fat %
from it. What is still open is the form below that follows the water split
(`h = h0 + k × ECW / TBW`) and the backtest on more than one real scan.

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

### 6. The scan is a measurement, not the truth {#calibration-idea-scan-error}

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

When a person gains or loses weight, how much of it is fat is not arbitrary.
**Forbes' rule**, in the form used in the body weight models of Chow and Hall
(2008), says that a small change of weight splits as

```text
ΔFFM / ΔW = C / (C + FM),   C ≈ 10.4 kg
```

so a lean person loses relatively more lean mass, and a person with much fat
loses mostly fat.

Weight is the one thing the scale measures well. Used as the process model of
idea 7, this rule gives the filter an estimate of the fat change from weight
alone, independent of impedance. The impedance-based reading then only has to
pull the estimate away from the rule when there is a reason (training, a
strength programme). Its weight should be modest: the rule is about averages,
and resistance training changes the split (Boykin's athletes gained fat-free
mass while losing fat). The Strength Level data DexaFix already imports could
indicate when a user is training and loosen the prior then.

### 9. Covariates of the scale's error {#calibration-idea-covariates}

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

Most users will have zero, one or two scans. A slope (idea 3) or a hydration
fraction (idea 4) cannot be fitted from that. But on a server with several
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

This is a schema change (a new migration) and a form change, so it is worth it
only together with a method that uses the fields.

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

### 13. Visceral fat from android fat {#calibration-idea-vat}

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

Today each scan gives one factor, and a day gets a blend of the two scans around it
by a smoothstep over *time*. That has two weak points. After the last scan, which is
where every recent day lies, the factor is held as it was, whatever the body does.
And a day uses at most two scans, so a third scan changes nothing for it. The error
the factor corrects follows the body (a wrong water share of the lean tissue grows
with the fat-free mass), not the calendar. This is assumption 3 of [Where we
are](#where-we-are).

#### The method {#calibration-idea-ffm-fit-method}

Per reading group:

1. **One point per scan**: the scale's fat-free mass on the scan day and the factor
   found there, as today (DEXA's fat-free share of the weight over the scale's).
2. **Fit a line through all the points**: `f(FFM) = a + b × FFM`, with each scan
   weighted by its age, with a half-life of twice the person's own average time
   between scans (see [how much time matters](#calibration-idea-ffm-fit-time); the
   backtest sets the factor 2), so that recent scans count more.
3. **Shrink the slope `b` toward 0** when the scans' fat-free masses lie close
   together compared with the scale's day-to-day noise on it (about 0.5 to 1.5 kg).
   One scan gives exactly today's constant factor, and scans that barely differ
   give almost a constant.
4. **Apply it** to each daily reading with that day's own scale value, before the
   7-day average, as today: `FFM_corrected = FFM × f(FFM)`. Fat mass and body fat %
   follow from it and the weight.
5. **Cap it** outside the range of the scans' fat-free mass (the range plus a
   margin), so that the line is not extended far.
There is no reset at a change of the Withings algorithm, scale or athlete mode: one
line covers all scans, and the age weights of step 2 let old scans fade.

There is no feedback in step 4: the value on the axis is the scale's own reading,
before any factor. Its noise moves the factor a little (0.5 to 1.5 kg of noise
across a 5 kg spread of the scans moves a factor of about 1.05 by less than 0.01),
and the shrinkage of step 3 takes care of the case where it would matter. This is
[idea 3](#calibration-idea-slope) written as a factor, and it replaces the time blend
only when the backtest shows it does better.

No rule is needed for scans that disagree. Two scans with almost the same
fat-free mass but different factors are simply averaged by the line, by age. A scan
far off the line is probably the outlier and is given less weight in the way of [idea 6](#calibration-idea-scan-error). The
user is not warned: there is nothing they could do about it.

#### How much time matters {#calibration-idea-ffm-fit-time}

The weight of a scan is `0.5^(age / half-life)`. Scans come rarely, and not at the
same pace for everyone: expect **between 0.5 and 3 scans a year**, so 4 months to 2
years between points. (These are expectations, not measurements; the real
distribution of the scans per user would replace them.) A fixed half-life then
cannot suit all: one year is too short for a person scanned every two years (the
previous scan would weigh 0.25, the fit hold hardly more than one scan, and the
slope fall back to a constant), and two years is too long for a person scanned every
four months (the fit would hold nine scans, nearly three years of them).

So the half-life follows the person:

```text
mean gap  = (date of the last scan − date of the first scan) / (number of scans − 1)
half-life = 2 × mean gap, but not less than 6 months and not more than 4 years
```

Because the half-life is a multiple of the gap, the weights come out the same at every
rate (for evenly spaced scans, and between the floor and the ceiling). The previous
scan weighs `0.5^(1/2) = 0.71` of the newest, the one before
it 0.50, and the fit holds about 3.4 scans, whatever the pace. The factor of 2 is a
choice, and the backtest sets it:

| Half-life as a multiple of the mean gap | Previous scan weighs | Effective number of scans |
| --- | --- | --- |
| 1 × | 0.50 | 2.0 |
| **2 ×** | **0.71** | **3.4** |
| 3 × | 0.79 | 4.8 |

In time, that is for the expected rates:

| Scans a year | Mean gap | Half-life (2 ×) |
| --- | --- | --- |
| 0.5 | 24 months | 48 months (the ceiling) |
| 1 | 12 months | 24 months |
| 3 | 4 months | 8 months |

What follows from it:

- **Only the shape of the history counts, not the calendar.** The weights compare
  scans with each other, so the age of the last scan changes nothing. A person who
  has not been scanned for a year gets the same fit as one who was scanned
  yesterday.
- **With one scan there is no gap** and no weight: the factor is today's constant.
- **With two scans the weights do not change the line** (two points fix it). They
  only enter through the shrinkage of step 3 and from the third scan on.
- **The floor of 6 months protects against a clinic that repeats a scan** a few
  weeks apart. Without it, two such scans would make the mean gap, and the half-life
  with it, very short, and the older scans would count for nothing. Scans that close
  weigh about the same and average each other's error, as intended.
- **The ceiling of 4 years** is for the person who was scanned twice, long ago. Their
  scans keep weighing 0.5 or more.
- **A mean is pulled by a cluster or by a long pause.** Five scans over two years
  with two of them a week apart have a mean gap of 6 months, where the usual gap is
  longer. A median of the gaps would not be pulled. It is a small thing to try in the
  backtest.
- **The time between scans is long compared with the weekly and monthly changes of
  the body.** A line in fat-free mass does what time cannot: between two scans a year
  apart it follows the body day by day, where the time blend can only follow the
  calendar.

#### Two scenarios {#calibration-idea-ffm-fit-scenarios}

Both are made up to show how the method behaves, and the numbers are computed with
the steps above (half-life twice the mean gap between scans, noise of the scale's
fat-free mass 1 kg, a margin of 1 kg for the cap). They are not results of the backtest.

**Scenario 1: three scans in 24 months, then a new bulk.** The person is scanned at
month 0 (scale fat-free mass 60.0 kg, factor 1.02), month 12 (64.0 kg, 1.05) and
month 24 (62.0 kg, 1.04), and "today" is month 30, after 6 months of gaining again.
The mean gap is 12 months, so the half-life is 24 months and the weights, against the
newest scan, are 0.50, 0.71 and 1. The line is `f = 1.0387 + 0.0050 × (FFM − 62.2)`,
and its slope is 68 % of the unshrunk one. The factor each method gives for the day's
scale value:

| Month | Scale fat-free mass | Time blend (today) | Line in fat-free mass |
| --- | --- | --- | --- |
| 0 (scan) | 60.0 kg | 1.020 | 1.028 |
| 3 | 61.8 kg | 1.025 | 1.037 |
| 6 | 63.3 kg | 1.035 | 1.044 |
| 12 (scan) | 64.0 kg | 1.050 | 1.048 |
| 18 | 62.6 kg | 1.045 | 1.041 |
| 24 (scan) | 62.0 kg | 1.040 | 1.038 |
| 27 | 64.0 kg | 1.040 | 1.048 |
| 30 (today) | 66.0 kg | 1.040 | 1.053 |

```text
factor
1.055 |                                        L
1.050 |            L   *   T               L
1.045 |        L   T       L   T
1.040 |                        L   *   *   T   T
1.035 |    L   T
1.030 |L
1.025 |    T
1.020 |T
      +--------------------------------------------
       0   3   6   9   12  15  18  21  24  27  30   month
       T = time blend, L = line in fat-free mass, * = the same
```

What it shows:

- **Between the scans, the line follows the body and the time blend follows the
  calendar.** In the first 9 months the person gains 4 kg. The time blend climbs
  slowly toward the second scan, the line climbs with the fat-free mass.
- **The line does not touch each scan** (1.028 against 1.02 at month 0, 1.048
  against 1.05 at month 12). Its error is 0.002 to 0.008 in factor, that is 0.1 to
  0.5 kg of fat-free mass, which is the size of the 1 to 3 % precision error of a scan
  itself.
- **After the last scan the two part.** The time blend holds 1.040 while the person
  goes from 62 to 66 kg. The line goes to 1.053 (held at its cap from 65 kg), which
  makes 69.5 kg of corrected fat-free mass today against 68.6 kg with the held
  factor, almost a kilo, and in the direction that the earlier scans point to (a
  bigger body had a bigger factor).

**Scenario 2: two scans in 24 months (the low end of the scan rate).** Scans at month 0
(60.0 kg, 1.02) and month 24 (64.0 kg, 1.05), "today" at month 30. The mean gap is 24
months, so the half-life is 48 months and the earlier scan weighs 0.71.

| Month | Scale fat-free mass | Time blend (today) | Line in fat-free mass |
| --- | --- | --- | --- |
| 0 (scan) | 60.0 kg | 1.020 | 1.024 |
| 6 | 62.0 kg | 1.025 | 1.036 |
| 12 | 63.5 kg | 1.035 | 1.044 |
| 18 | 63.0 kg | 1.045 | 1.041 |
| 24 (scan) | 64.0 kg | 1.050 | 1.047 |
| 30 (today) | 66.0 kg | 1.050 | 1.053 |

With two scans the unshrunk line goes through both points whatever the weights, and
the slope is then shrunk to 80 % because the scans are only 4 kg apart. The
two methods differ by up to 0.011 in the middle (1 % of a fat-free mass of about
63 kg, 0.7 kg) and hardly at all after the last scan (69.3 against 69.5 kg), since
the cap holds the line at 65 kg and the slope is shallow. So with few
scans, most of what the line brings is in the months between the scans, and the
benefit after the last scan grows with the number of scans and the size of the change.

#### Why this axis

| Axis | For | Against |
| --- | --- | --- |
| Time (today) | Always defined | Ignores the body; holds the last factor after the last scan |
| Weight | The scale's most precise value | Blind to recomposition at a flat weight; undefined when two scans weigh the same |
| **Fat-free mass** | It is the value the factor corrects, and the error of the water share follows it; the backtest's `errorLaw` assumes it | Its noise reaches the factor (step 3); undefined when two scans have the same value (the line shrinks to a constant) |

Fat mass is left out (it is weight minus fat-free mass, so it carries the same
noise at a larger relative size), and so are the water values (derived by Withings
from the impedance, and noisy; the water split belongs to
[idea 4](#calibration-idea-hydration)). The literature does not decide it: the
Frija-Masson weight slope is of two other scales, and nobody tested fat-free mass
(see [Smart scales against DEXA](#smart-scales-against-dexa)). The backtest has to.

#### An example

Five scans, with the scale's fat-free mass in kg and the factor: 60 / 1.02,
64 / 1.05, 64.3 / 1.10, 61 / 1.04 and 66 / 1.07. Without weights by age, the line is
`f = 1.056 + 0.0095 × (FFM − 63.1)`. At 60 kg the factor is 1.027, at 64 kg 1.065
and at 66 kg 1.084. The two scans at 64.0 and 64.3 kg, whose factors are 1.05 and
1.10, are averaged to about 1.067 for both. After the last scan, a person who keeps
gaining lean mass gets a rising factor (up to the cap of step 5), where the time
blend would hold 1.07.

#### Against bracketing by time

| | Line in fat-free mass | Time blend |
| --- | --- | --- |
| After the last scan | Follows the body | Holds the last factor |
| Scans used for a day | All, weighted by age | The two around it |
| Scans that disagree | Averaged | The factor jumps from one to the other between them |
| One scan | Today's constant | Today's constant |
| Passes through each scan | No (with 3 or more) | Yes |
| Error that drifts with the calendar | Only through the age weights | Yes |

A line that does not touch each scan is the honest one (a scan has its own error,
idea 6), but the chart shows it. And the line loses when the error drifts with time
and not with the body, so the backtest needs a world of that kind as well as the one
of `errorLaw`.

Evaluation: add the line (`ffm-fit`) next to today's method in `methods`
(`pkg/estimate/backtest_test.go`) and judge both with the change between scans of
[idea 12](#calibration-idea-evaluation).

## Summary {#calibration-ideas-summary}

| Idea | Fixes | Effort | Needs | Expected gain |
| --- | --- | --- | --- | --- |
| [1. Pair the scan with the nearest reading](#calibration-idea-pairing) | wrong pair | small | nothing new | small, every user |
| [2. Morning readings first](#calibration-idea-standardise) | noisy readings | small | nothing new | small to medium |
| [3. Offset and slope](#calibration-idea-slope) | proportional bias | medium | 2+ spread-out scans | large during big changes |
| [4. Hydration fraction](#calibration-idea-hydration) (partly implemented) | wrong water assumption | medium | water from the scale | medium to large, consistent fields |
| [5. Bone from DEXA](#calibration-idea-bone) (implemented) | made-up bone value | small | 1 scan | small, steadier lean mass |
| [6. Scan as a measurement](#calibration-idea-scan-error) | DEXA noise | small to medium | nothing new | fewer spikes, honest changes |
| [7. Kalman smoother](#calibration-idea-kalman) | most of the above | large | nothing new | large, plus uncertainty bands |
| [8. Forbes prior](#calibration-idea-forbes) | impedance noise | medium, with 7 | weight series | medium between scans |
| [9. Error covariates](#calibration-idea-covariates) | odd readings | medium | many readings | small to medium |
| [10. Population priors](#calibration-idea-population) | too few scans | large | several users, sex | large for new users |
| [11. Scan context](#calibration-idea-scan-context) | scanner changes | small, plus migration | user input | medium when a clinic changes |
| [12. Measure change](#calibration-idea-evaluation) | blind spots of the backtest | small | nothing new | decides the rest |
| [13. VAT from android fat](#calibration-idea-vat) | scans without VAT | medium | android mass, scans with VAT | small, weak evidence |
| [14. Factor as a line in fat-free mass](#calibration-idea-ffm-fit) | calendar-only ageing, last factor held | medium | 2+ scans with different fat-free mass | large during and after big changes |

A sensible order: 12 first, so every idea is judged on the same numbers. Then 1,
2 and 5, which are cheap and need nothing new. Then 14 (with 3 as its general
form) or 4 as the first state-aware method in the backtest. Then 7, with 6 and 8 as parts of it. 9, 10
and 11 when there is enough data, and enough users, to support them.

Every idea keeps the rules of today's calibration: stored readings are never
changed, fields that DEXA does not measure are not corrected, and a method
replaces the factor only when the backtest shows it does better.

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
