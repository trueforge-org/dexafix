# The Kalman smoother

Status: implemented, and **the only way the fat-free mass is calibrated** (it used to be an administrator's
setting, off by default; that setting is gone and a migration deleted its stored value). A user can switch DEXA
calibration off, and then the smoother does not run ([Estimate switches](03-estimation-details.md#switches)). This page describes calibration [idea 7](08-calibration-ideas.md#calibration-idea-kalman)
as it was built, what it replaces, what it does not replace, how it was tested and where it falls short.
Like the rest of the calibration it is only about correcting scale readings with DEXA scans. How a Withings
scale calculates its numbers is another topic ([Withings model design](07-withings-model-design.md)) and is
not touched. The rest of the estimates is in [Estimation
details](03-estimation-details.md). The comparisons below with "today's method" or "the time method" are with the method the smoother replaced: a copy of it is kept in the tests (`pkg/estimate/timemethod_test.go`) as the baseline of the backtest. The code is `pkg/estimate/kalman.go`.

## Summary

- The estimates today correct the scale's fat-free mass with a **factor** found at each scan, blend the
  factors between scans with a smoothstep curve, average 7 days and draw straight lines over gaps. Each of
  these is a rule of thumb. The smoother replaces all four with **one statistical model of the person's own
  history** that is fitted to their own readings.
- It still **calibrates against DEXA**. A scan is an observation of the true body composition, and every
  scale has a *bias* that the scans pin down. The estimate follows DEXA right after a scan and goes back
  towards the scale plus its last known bias as the scan gets older, with an uncertainty that grows.
- A scan is a **measurement, not the truth**: it has an error of about one point of body fat %, so on a scan
  day the estimate is the model's best value, and the scan's own value is returned next to it.
- Every estimate of the fat-free mass, fat mass, body fat % and lean mass gets a **standard deviation**.
- The weight is **not** part of the uncertain state. It is precise, it stays the basis, and the model only
  decides which share of it is fat-free.
- In the backtest it is clearly better than today's method when the scale's error is a constant offset or
  depends only a little on the lean mass, and **worse when the error grows strongly with the lean mass**
  (a slope per scale, [idea 3](08-calibration-ideas.md#calibration-idea-slope-tried), was tried and did not
  help on balance, and so was [idea 15](08-calibration-ideas.md#calibration-idea-body-paced-bias), a bias
  that ages with the body, which gave nothing on the synthetic worlds, with or without the Forbes prior and the
  covariates).

## What it replaces and what it does not {#kalman-replaces}

The steps of the estimates are listed in the package comment of `pkg/estimate/estimate.go`. What the smoother does
to each step:

| Step or feature | With the smoother |
| --- | --- |
| Morning reading per day and group, pairing a scan with the nearest reading, outlier removal, covariates ([ideas 1, 2 and 9](08-calibration-ideas.md)) | **Not replaced.** They run first and decide which readings go in. The reading nearest to a scan's time is the scale observation of that day, as before. The covariates are still useful next to the smoother, but less so: see [Covariates next to the Kalman smoother](03-estimation-details.md#covariates-and-smoother) |
| The most accurate group wins each day (the method ranking) | **Replaced for the value**, kept for the labels. The model uses the readings of *every* group, each with its own bias and noise. The ranking still decides the `method` and `athlete_mode` shown on a day |
| The factor at each scan: DEXA's fat-free share over the scale's | **Replaced** by the bias of each group, a state that the scans estimate. Calibrations are still computed and returned (the Calibrations list), but only as information |
| The smoothstep blend between two factors; the last factor held for ever | **Replaced.** The bias is a slow random walk: between scans it is the smoothed path between them, after the last scan it is held with an uncertainty that grows |
| The centred 7-day average (at least 3 readings) | **Replaced.** The length of the smoothing follows from the fitted drift of the body against the noise of a reading, per person |
| Straight line over days without a reading, the last value held up to today | **Replaced.** A day without a reading is predicted by the model, with a larger standard deviation. After the last reading the share is held, also with a growing one. The `origin` of a day (`measured`, `interpolated`, `held`) is unchanged |
| Fat mass = weight − fat-free mass; body fat % = fat mass over weight | **Not replaced.** They follow from the smoothed fat-free mass and the weight series, so the three always add up |
| A DEXA value on its own day wins | **Replaced for the fat-free mass, fat mass, body fat % and lean mass** on a scan day that has a reading series around it: the day shows the model's value, the origin stays `dexa`, and `scan` has the scan's own value. **Not replaced** for the weight, the bone mass, the visceral fat, the A/G ratio and every other field a scan has: they stay the scan's. A scan with no readings at all keeps winning too |
| Bone mass from the scans, not the scale ([idea 5](08-calibration-ideas.md#calibration-idea-bone)) | **Not replaced.** It has its own `sd`, with or without the smoother |
| The weight series, hydration, visceral fat index, pulse wave velocity | **Not replaced.** They are not calibrated by DEXA and are built as before |
| BMI, FMI, LMI, FFMI, Physique Score | **Not replaced**, but they are calculated from the new fat-free mass, fat mass and lean mass, so they change with them. FMI, LMI and FFMI carry the `sd` of their source divided by the height squared, and the Physique Score has one (see step 4 of the data flow below). BMI has none: the weight is exact |
| [Idea 8](08-calibration-ideas.md#calibration-idea-forbes), the Forbes prior for how a weight change splits | **An addition** to the smoother, always on: see [the Forbes prior](#kalman-forbes) |
| [Ideas 3, 10, 13, 14 and 15](08-calibration-ideas.md) (slope, population priors, VAT from android fat, the factor as a function of fat-free mass, a bias that ages with the body) | **Not built, not replaced.** Idea 14 is rejected; [idea 15](08-calibration-ideas.md#calibration-idea-body-paced-bias), which took up what still held of it for the smoother, was tried and not kept, like the slope of idea 3; idea 6 (the scan as a measurement) is built into the smoother; idea 12 (the backtest) is how it was judged |
| The [Withings model](07-withings-model-design.md) | **Not touched.** It never used DEXA, and the smoother does not use its formulas |
| Stored readings and scans | **Never changed.** Only the estimates computed from them differ from before |

## The model {#kalman-model}

Each day is a step of a *state-space model*. What is not seen is the **state**, what is seen is the
**observations**. Everything is in the unit of the **fat-free share**, `s = fat-free mass / weight` (0.80 is
a body fat % of 20); a change of 0.01 is one point of body fat %.

```text
state per day:   x = [ s, b_1, …, b_k ]
                 s    the body's true fat-free share
                 b_g  the bias of scale group g: what its readings are above the truth

process:         s_t   = s_t-1   + w,  w ~ N(0, q_s)      (a random walk: the body changes slowly)
                 b_g,t = b_g,t-1 + w,  w ~ N(0, q_b)      (a random walk: a scale drifts slowly)

observations:    scale reading of group g    y = s + b_g + e,  e ~ N(0, r_g)
                 DEXA scan                   y = s       + e,  e ~ N(0, r_dexa)
```

A *group* is a measurement method with an athlete mode (and fat method 5 apart), as everywhere in the estimates. `y` is the reading's
fat-free mass over its weight. A reading with a fat mass, or only a body fat %, gives the same share.

### Why the share, and why the weight is not a state

The sketch of idea 7 had the fat mass, the fat-free mass and the weight as states and the weight reading as
`W = FM + FFM + small noise`. That treats the weight as an uncertain sum. It is not: it is the most accurate
number a scale gives (in the comparison with DEXA of [the research](08-calibration-ideas.md) the median weight error was 0 to 0.3 kg),
while its fat-free mass is off by kilograms. Making the weight noisy would only let the model argue with the best
number it has.

So the weight stays the basis (the weight series of the estimates, or the scan's weight on a scan day), the
model only decides **which share of it is fat-free**, and then

```text
fat-free mass = s × weight          (the posterior mean of s, at the day's weight)
fat mass      = weight − fat-free mass
body fat %    = fat mass / weight × 100 = (1 − s) × 100
```

This is also how today's calibration works (the scale's weight is not corrected), so no weight difference
between a scan and a scale ends up in the fat mass. A change of weight moves the fat-free mass in
proportion to the share, which is the correct first-order behaviour; what the model cannot do is find out
that the *share* changed because of the weight change (that is the [Forbes prior](#kalman-forbes) of idea 8, always on).

### How DEXA calibrates the scale

Look at one scale. Its readings are `s + b`: the truth plus a bias. Alone they cannot tell the two apart,
since a scale that reads 3 points of body fat low looks the same as a body with 3 points less fat. The **scans
are what separate them**: a scan sees `s` directly, so the difference between the scale and the scan on the
same days is `b`. The model finds it by itself:

- **No scan.** The prior of every bias is 0 and the prior of the share is centred on the first reading, so
  the estimate is the smoothed scale. Nothing is marked corrected.
- **One scan.** The scan sets the bias of every scale that read near it, to about its difference with the
  scan, give or take the error of a scan (`b` has a prior sd of 5 points, the scan 1). Far from the scan the
  estimate is the scale minus that bias, like today's factor, but with an uncertainty that grows with the
  distance.
- **More scans.** The bias is estimated at several points and the model draws the most likely path through
  them. If the offset really was constant, the scans agree and the uncertainty of the bias shrinks with
  every scan; if the scale drifted, the bias follows it, as fast as the fitted `q_b` allows.
- **Several scales.** Each group has a bias of its own. An athlete-mode scale that reads 2 points
  differently from the normal mode is aligned by the model instead of making the estimate jump when the
  winning group changes. A group never seen near a scan has a bias that is only as certain as its prior and
  the shared share; it shows as a larger `bias_sd`.
- **A scan far from any reading.** The scan is still an observation, but there is no series for its day to
  replace, so it keeps winning that day (see the table above).

How fast a correction loses its value is `q_b`: the longer since the last scan, the larger the
standard deviation of the bias (by `q_b` per day), and far from any scan the estimate is the scale plus the
last known bias with that uncertainty. It is a statement about the *scale*, not the calendar alone: a scale
whose readings move with the body keeps a bias that hardly changes. The model does **not** know that the body
changed unless the scale shows it, and a scale that is blind to a change of lean mass (an error that follows
the lean mass) is the limit described below.

## The filter and the smoother

`filter` is a standard Kalman filter that goes forward over the days of the grid, which runs from the first
observation (reading or scan) to the last, or today. The transition is the identity plus a diagonal process
variance, so a day's prediction is the day before with a larger variance. Several observations on a day are
applied one after the other as scalar updates (no matrix has to be inverted):

```text
h·P    the row of the covariance that the observation touches
S      = h·P·hᵀ + r                          the variance of the surprise
K      = P·hᵀ / S                            the gain
x     += K × (y − h·x)                       move the state to the observation
P     −= (h·P)ᵀ(h·P) / S                     and shrink its variance
```

`smooth` is the **Rauch–Tung–Striebel** pass back over the same days: for each day it combines the filtered
state with the smoothed state of the day after, so a day uses *all* readings and scans, before and after it:

```text
C_t    = P_t|t · (P_t|t + Q)⁻¹                 (a 1 + k square matrix; inverted with a Cholesky factorisation)
x_t|T  = x_t|t + C_t (x_t+1|T − x_t+1|t)
P_t|T  = P_t|t + C_t (P_t+1|T − P_t+1|t) C_tᵀ
```

The output for each day is the mean of `s` and its standard deviation. A day with no observation just has
none: it is predicted by the days around it, which is why no step for filling a gap is needed.

The matrices are small (`1 + k`, with `k` the number of groups, normally 1 to 3), so a pass is a few
multiplications per day. The cost is dominated by the number of days and by EM, see below.

## Fitting the noise to the person: EM {#kalman-em}

The model has a handful of numbers: the drift of the share (`q_s`), the drift of a bias (`q_b`), the noise
of each group (`r_g`) and the error of a scan (`r_dexa`). They are not the same for everyone: a scale with
noisy readings needs more smoothing than a quiet one, and a person who changes fast needs less.

The **EM algorithm** (expectation-maximisation) fits them to the person's own data: the smoother gives the
expected squared steps of each state and the expected squared residual of each observation, and every
parameter becomes their mean. This is repeated until the likelihood stops improving.

- **A prior around the defaults.** Each update adds the default as if it had been seen for a number of days
  (`smootherNoiseDays` 30, `smootherShareDays` 10, `smootherBiasDays` 365), so a parameter without evidence
  keeps its default and is never zero. A person with a week of data gets the defaults; a person with years
  gets their own values. (The prior of `q_s` is weak on purpose: the scans show the share drift only a
  few times, and a stronger prior in days would outweigh them. This was found by simulation, see below.)
- **Acceleration.** Plain EM is slow here, because most of the share is only seen through a few scans, so
  the likelihood is nearly flat along a ridge. `squarem` extrapolates along the last two EM steps in the
  logarithm of the parameters (SQUAREM, Varadhan and Roland, 2008), with a bounded step length, and the
  extrapolation is only kept when it is at least as good as the first EM step. A cycle is three EM rounds;
  at most 20 cycles run, and EM stops when a cycle gains less than 0.01 in log-likelihood.
- **`r_dexa` is fixed.** The scan's error (1 point of body fat %) is known from the literature and a
  person has too few scans to fit it.
- **What EM cannot do.** It finds a local optimum, and `q_b` is hardly identifiable with one or two scans.
  That is why its prior is strong. If the data tell it nothing, the default stays.

| Parameter | Default | Where it comes from |
| --- | --- | --- |
| Noise of a scale reading, `√r_g` | 0.0045 (0.45 points of body fat %) | the day-to-day noise measured on a real export, as in the backtest (`btScaleNoiseBF`) |
| Error of a scan, `√r_dexa` | 0.01 (1 point of body fat %) | the precision of DEXA body fat %, 0.9 to 3 % ([the research](08-calibration-ideas.md)); a little above the 0.7 the backtest simulates, on purpose |
| Drift of the share, `√q_s` | 0.0015 per day | a random walk of 0.15 points of body fat % per day (about 0.8 after a month); chosen, not measured. The fitted value replaces it |
| Drift of a bias, `√q_b` | 0.0003 per day | about 0.6 points of body fat % in a year, a slow ageing of a scale |
| Prior of the share before the first observation | sd 0.1 | nothing is known |
| Prior of a bias before the first scan | sd 0.05 | a scale that is 5 points off is unusual |

None of these is a published constant. They were chosen to be reasonable and checked on the simulated
histories; with more real scans they should be revisited.

## From the share to the estimates

Compute (in `estimate.go`) uses the smoother like this, unless `Options.NoDexaCalibration` is set:

1. The usual steps 1 (morning reading, outliers, covariates) and the weight series run first. The readings
   of the fat-free mass are **not** multiplied by a factor.
2. `smoothShare` collects the observations: for each day and group the fat-free mass over the weight of the
   reading (the group's own weight, or the weight of the day for a reading without one, such as a caliper),
   and for each scan its fat-free mass over its weight (the scan's own, or the day's weight when it has
   none). On a scan day with a time (`taken_at`) the reading nearest to it, within three hours, replaces
   the morning reading of its group, as in the factor's pairing. Observations later than tomorrow and more
   than 50 years back are left out (the first only when today is known), as in the series.
3. The model is fitted and smoothed; the fat-free mass of every day that the fat-free series covers is
   `mean × weight of the day`, with `sd × weight` as its standard deviation. A day for which the smoother
   has no share or the series no weight keeps the scale's value, uncorrected.
4. The fat mass, body fat % and lean mass are derived as before. Their standard deviations are carried:
   the fat mass has the same, the body fat % has `100 × sd` (in points), and the lean mass has the fat-free mass's and the
   bone mass's combined (the root of the sum of squares; the bone mass has its own, see [idea 5](08-calibration-ideas.md#calibration-idea-bone)).
   The fat mass has the same `sd` in kilograms as the fat-free mass on purpose: with the weight exact,
   fat mass = weight − fat-free mass, so every kilogram the model is unsure of in one is the same kilogram in
   the other. The fat mass is the smaller number, so its *relative* uncertainty is the larger. FMI, LMI and FFMI
   carry the `sd` of fat mass, lean mass and fat-free mass over the height squared. The Physique Score
   `FFMI × E` (`E` the exponential factor of its formula) has `E × sd(FFMI) + FFMI × E × 1.5 / (1 − BF)² × sd(BF)`, with
   `BF` the body fat as a fraction: both come from the one share, so a higher share raises FFMI and lowers `BF`, and
   both raise the score; the two terms add, they are not independent. The score has no `sd` when
   either input has none. BMI has none, the weight being exact. Other values have none.
5. On a scan day the four values are the model's. They keep `origin: dexa`, and `scan` has what the scan
   said. `corrected` is set when at least one scan went into the model.

### What the page shows

The Estimates page draws the standard deviation as a band around each graph and as a ± on the tiles, and each
user chooses whether to see either (`users.hide_sd_chart` and `users.hide_sd_tiles`, migration 11, saved by
`POST /internal/v1/users/{id}/estimates/uncertainty`; both shown until hidden). The menu is offered only when the
newest day has a standard deviation (the bone mass's counts, so it is offered without the smoother too). On a scan day the chart marks the scan at the scan's own value
(`scan`), not at the model's. The band is clipped to the plot. With the smoother on, the Calibrations card
does not list the factors (they are not used) and instead gives a line per scale with its bias against DEXA
in points of the fat-free share (the opposite of body fat %) and, at the newest weight, in kilograms of
fat-free mass and fat mass, and the noise of one reading, with a note on why fat mass has the same ± as the
fat-free mass. See [Estimates](../user/03-estimates.md#estimate-uncertainty).

### What the API returns

`GET /api/v1/users/{id}/estimates` adds per value `sd` (kg, points for the body
fat %, as the value) on the four values (the bone mass has one always, scan or not), `scan` on a scan day, and one `smoother` object with the number of
EM rounds, the scans used, the fitted drifts, and per group the readings, the noise, the bias on the last
day and its standard deviation (all as shares: the bias of a scale that reads 2.7 points of body fat too low
is +0.027). Without a reading or scan to go on nothing is added. See [the JSON API](02-json-api.md).

## How well it works: the backtest {#kalman-backtest}

The backtest of [idea 12](08-calibration-ideas.md#calibration-idea-evaluation) (`pkg/estimate/backtest_test.go`,
`backtest_kalman_test.go`) compares the smoother with today's time method on three simulated bodies, a
recomposition, a bulk then a cut and a flat body, on 12 histories each, and on a real export. A scale's
error is made to follow the lean mass with a slope (`offset = off0 + slope × (lean − lean0)` points of body
fat % per kg), from 0 (a constant offset) to −0.5 (a scale that sees only part of the lean mass). The mean
absolute error in points of body fat %, on days that the method was not told about:

| World | Slope | After scan 2: time / smoother | After scan 3: time / smoother | A scan left out: time / smoother | Change between scans: time / smoother |
| --- | --- | --- | --- | --- | --- |
| Recomposition | 0 | 0.88 / **0.59** | 0.68 / **0.47** | 0.64 / **0.50** | 0.48 / **0.22** |
| | −0.15 | 0.94 / **0.78** | 0.68 / **0.57** | 0.66 / 0.62 | 0.49 / **0.35** |
| | −0.30 | 1.01 / 1.03 | 0.69 / 0.73 | 0.70 / 0.76 | 0.51 / 0.47 |
| | −0.50 | **1.13** / 1.38 | **0.69** / 0.95 | **0.76** / 0.98 | **0.55** / 0.64 |
| Bulk then cut | 0 | 1.00 / **0.62** | 0.68 / **0.50** | 0.69 / **0.51** | 0.52 / 0.54 |
| | −0.15 | 0.96 / **0.69** | 0.68 / **0.54** | 0.67 / **0.53** | 0.49 / **0.38** |
| | −0.30 | 0.93 / **0.78** | 0.69 / **0.58** | 0.74 / **0.61** | 0.53 / **0.36** |
| | −0.50 | 0.93 / 0.92 | 0.69 / **0.65** | 0.92 / **0.75** | 0.69 / **0.41** |
| Flat | any | 0.86 / **0.41** | 0.68 / **0.41** | 0.65 / **0.39** | 0.48 / **0.11** |

(Bold is the better one where the difference is more than noise. 16 histories: one world's numbers move by
a few hundredths.) The direction of a change larger than half a point was right 100 % of the time for both.

What it shows:

- With a **constant offset** (slope 0) the smoother is better everywhere, and the change between scans of
  a recomposition is less than half as wrong. In a flat body it is about half as wrong, because it
  averages the readings between the scans instead of a week.
- With a **strong slope** (the scale blind to lean mass, −0.5) it is *worse* in the recomposition, and a
  tie in the bulk and cut. A bias that is a constant, however slowly it drifts, cannot be a line in the lean
  mass. That is the case for [idea 3](08-calibration-ideas.md#calibration-idea-slope) and
  [idea 15](08-calibration-ideas.md#calibration-idea-body-paced-bias) (a bias that drifts with the body: tried, no gain). A test
  (`TestBacktestTheSmootherIsNoBetterThanTheTimeMethodWhenTheErrorFollowsLeanMass`) keeps this limit in view
  and fails when a later change makes the smoother better there, so that this page is updated.
- **On real readings**, with fake scans added where the export has too few (one real scan and three fake
  ones, 991 readings, aggregate numbers only): after scan 2 the error was 0.29 (smoother) against 0.72
  (time), after scan 3 0.29 against 0.33, with a scan left out 0.58 against 0.83. This is one person, and
  the fake scans follow the same assumed error law, so it says that the real *noise* is handled well, not
  that the real scale error is.

### Are the bands honest?

A band that is too narrow is worse than none. `coverage` of idea 12 finally has a caller: the share of days
where the true body fat % is inside the mean ± 1 sd (should be 68 %) and ± 1.96 sd (should be 95 %), on
days with no scan:

| World | Slope | All scans known: 68 % band / 95 % band | Knowing only scans 1 and 2 |
| --- | --- | --- | --- |
| Recomposition | 0 | 83 % / 98 % | 80 % / 100 % |
| | −0.30 | 72 % / 94 % | **42 % / 90 %** |
| Bulk then cut | 0 | 80 % / 98 % | 78 % / 100 % |
| | −0.30 | 80 % / 97 % | 69 % / 97 % |
| Flat | 0 and −0.30 | 84 % / 99 % | 90 % / 100 % |

With a constant offset the bands are somewhat **too wide** (a scan is assumed to be off by a point, the
simulated one by 0.7), which errs on the safe side. Where the scale's error follows the lean mass and the
model has seen only two scans, they are **too narrow** (the 68 % band holds the truth 42 % of the time). The
model has no way to know it is wrong in a way it was not built for, so treat the band as the uncertainty
*given an additive bias*, not as a promise.

The simulation also found two things that are now in the code and in the tests: a prior on `q_s` worth 60
days pulled the fitted drift to 0.0012 when the truth was 0.0008, which made the estimates too jumpy (it is
10 days now); and judging EM's convergence on a single plain step stopped it far from the optimum
(it is judged on a whole accelerated cycle now).

## The Forbes prior {#kalman-forbes}

Always part of the smoother, with no setting (see [the admin page](../admin/09-the-admin-page.md#admin-forbes);
`Options.noForbes` in `pkg/estimate` exists for the backtests only). Idea 8 and the backtest are in [calibration idea 8](08-calibration-ideas.md#calibration-idea-forbes). It
changes only the process model of the share. Without it the share is a random walk, so a change of weight is predicted to be lean in proportion to
the share. With it, on the days where the weight trend changes, the share moves towards the fraction that Forbes' rule says is lean:

```text
s_t = s_t-1 + λ·g_t·(f_t − s_t-1) + w,   w ~ N(0, q_s)
g_t = (W_t − W_t-1) / W_t               the relative change of the weight trend
f_t = C / (C + FM_t-1),  C = 10.4 kg     Forbes' fraction, FM = (1 − s)·W the fat mass
```

This is linear in the state, so the same filter and smoother run with a transition `a_t = 1 − λ·g_t` on the share and a control `u_t = λ·g_t·f_t`; the
biases keep the identity. With `λ = 0` or no weight change it is today's model exactly, and the tests pin that down.

- **The weight trend** is the centred 28-day average of the daily weights (at least 5 readings in the window), with gaps filled by a straight line and the
  ends held. A day's weight carries water that moves with a few days' memory; fed into the prior it only adds noise, and with an unsmoothed weight a fixed
  strength was up to 2.7 points of body fat % worse in the backtest.
- **The fraction `f_t`** needs the fat mass, which is what the smoother is estimating, so the filter is linearised at the share of an earlier fit: first the
  plain smoother, then once more at the share of the fit with the prior (`forbesPasses`, two). One pass leaves 0.5 points of share on a 10 kg weight loss
  without readings; three passes match an Euler integration of the rule exactly, and two are within 0.0003 (`TestForbesTransitionFollowsTheRuleOnADietWithNoReadings`).
- **The strength `λ`** in [0, 1] is fitted per user inside EM with the other parameters, pulled towards 0.5 by a prior worth about a year of steady weight
  change (`forbesPriorStrength`, `forbesPriorWeight`). Its update is a weighted regression of the expected step of the share on `g·(f − s)`, in closed
  form from the smoothed first and second moments. A person whose scans show no effect gets a small `λ` and the plain smoother; every user is fitted on
  their own readings and nothing is pooled. It is returned as `smoother.forbes_strength`.
- **No weight, no prior.** Days without a weight trend get the plain transition, and a history with no weight at all gets no prior and no `forbes_strength`.
- **Checked against** a brute-force solution of the same linear-Gaussian model over the whole history (smoothed means, variances, and the sums that EM
  uses), `TestForbesSmootherAndEMSumsMatchTheWholeHistoryPosterior`.

What it does and does not do is in [calibration idea 8](08-calibration-ideas.md#calibration-idea-forbes): about 0.1 to 0.2 points of body fat % closer after the
second scan while the weight changes steadily, no change while it is steady, a tie on one real export, and a few cases a little worse. Left out after trying
them: extra process noise for the rule's own error, a cap on the fraction, the fraction averaged over the uncertainty of the share, and a strength above 1
(the fit reached 1 on a bulk and cut and on a trained cut, so one may help).

## The covariates and the Forbes prior together {#kalman-additions-together}

Two additions sit on the smoother and are always on (their administrator's settings were removed): the
[covariates](03-estimation-details.md#covariates-and-smoother) (idea 9) and the [Forbes prior](#kalman-forbes) (idea 8).
Each was measured alone against the plain smoother. This section is about how they relate, and what the four ways to
switch them would do: neither, covariates, Forbes, both (the backtests still run all four; production runs "both"). The numbers are from `pkg/estimate/backtest_cov_forbes_test.go`
(December 2026; `go test -v -run TestBacktestCovForbes ./pkg/estimate -args -backtest`, with the export in the repository root for the
real-data test). The synthetic worlds average 12 histories each (16 when the tables above were made); the real export is one person.

### Where each one acts

```text
readings ─ outliers ─ covariates? ─ daily values ─┬─ the smoother's observations (the share of each day)
                       (rewrites the readings)    └─ the day's weight ─ 28-day trend ─ Forbes? ─ the smoother's prediction between days
```

| | Covariates | Forbes prior |
| --- | --- | --- |
| What it changes | The **observations**: each reading's fat-free mass is moved to what a reference morning reading would show | The **prediction** between two days: how the share moves while the weight does |
| Where in `Compute` | Step 1, before the daily values (`adjustForCovariates`) | Inside the smoother (`forbes.go`), fed the daily weights |
| What it reads | The hour of the day, the weekend, hydration over weight, the share of the water outside the cells | The daily weights, as a centred 28-day average |
| Time scale | A reading against the readings within 72 hours of it | Weeks |
| What is learned | A ridge/Huber regression per scale, with at least 60 readings | One strength (0 to 1) per user, by EM, starting at 0.5 |
| What it never changes | The weight, and the level (the scans set it) | A day on which the weight trend is flat |
| Needs | Readings at other hours, or water values, to have anything to correct | A weight that changes steadily, and scans on both sides of the change |

They share no input. The covariates never change the weight, so the weight trend that the prior uses is the same with or
without them. They meet in three places, all inside the smoother:

1. **The fitted reading noise.** The smoother fits one noise per scale by EM. Evening readings among morning ones look like
   noise to it. With the covariates the fitted noise of a scale fell from 1.05 to 0.45 points of body fat % in the worlds
   below that mix hours, and it did not move (0.44 to 0.44) where every reading is at the same hour. Less noise
   means every reading counts for more.
2. **The strength of the prior.** The strength is fitted from how the share moves on the days the weight moves, so it
   depends on what else moves the share. Water that wanders is fat-free mass and moves the share; the fit then finds
   less rule in the steps and the strength falls. See the table of the combined worlds.
3. **The water.** The covariates read hydration over weight against its overall median, and a change of the weight on a cut
   or bulk is also a change of the water. Whether the two then count the same thing twice was tested with 1.5 kg of
   water lost during a cut: it made no visible difference (the rows differ by 0.01 to 0.02 points from the same world with
   only wandering water). A hydration that follows the lean mass closely was a different case, below.

### What each does to the estimate, alone

Mean absolute error of the body fat % in points, after the second scan ("fwd2"); "moves" is how far the setting
moves the body fat % of a day from the plain smoother's, on average.

| World | Plain smoother | Covariates | Forbes |
| --- | --- | --- | --- |
| Steady body, evening readings and guests (`backtest_day_test.go`), one scan | 0.18 | **0.10** | 0.18 |
| Clean morning readings, weight steady (flat, recomposition, water shift) | 0.41 to 0.59 | same, moves 0.001 to 0.002 | same, moves up to 0.008 |
| Clean morning readings, weight moves (bulk then cut, trained cut, typical cut, scale slope 0) | 0.50 to 0.66 | same, moves 0.002 | **0.40 to 0.52**, moves 0.19 to 0.21 |
| The same with a scale whose error follows the lean mass (slope −0.3), typical cut | 0.41 | 0.42 | 0.46 (worse) |
| The same, bulk then cut and trained cut | 0.77 to 0.78 | same | **0.59 to 0.61** |

- **Covariates alone** do what they were built for: they remove the effect of the hour of the day. With clean
  morning readings they have nothing to correct and are inert (they move the estimate by 0.002 points).
- **Forbes alone** helps while the weight moves steadily and does nothing while it does not. It can be a little worse
  where a lean mass holds on a cut that the rule says would lose it (the typical cut with a scale slope of −0.3).

### Both

| World (mixed hours, 40 % of the days have only an evening reading) | Plain smoother | Covariates | Forbes | Both |
| --- | --- | --- | --- | --- |
| Typical cut, evening readings only: fwd2 / change | 0.51 / 0.20 | 0.51 / 0.17 | 0.45 / 0.18 | **0.41 / 0.12** |
| Trained cut | 0.61 / 0.25 | 0.67 / 0.27 | 0.52 / 0.23 | 0.53 / 0.22 |
| Bulk then cut | 0.58 / 0.41 | 0.63 / 0.53 | 0.50 / 0.35 | 0.50 / 0.40 |
| Flat | 0.43 / 0.17 | 0.41 / 0.11 | 0.43 / 0.17 | 0.41 / 0.11 |
| Same, with water that wanders (sd 0.7 kg): typical cut | 0.51 / 0.24 | 0.50 / 0.20 | 0.51 / 0.24 | 0.49 / 0.20 |
| Same, bulk then cut | 0.57 / 0.41 | 0.60 / 0.50 | 0.55 / 0.35 | 0.58 / 0.37 |
| Morning readings only, with wandering water and 1.5 kg lost on the cut: trained cut | 0.60 / 0.25 | 0.60 / 0.25 | 0.57 / 0.23 | 0.57 / 0.23 |

Read as pairs (fwd2 / change, points of body fat %). The leave-one-out error does not always follow: in the bulk and cut with evening readings it was 0.47 (plain), 0.50, 0.48 and 0.51 (both).

- **They do not get in each other's way.** With clean data, or with morning readings, "both" equals the better of the two
  (the covariates are inert, the prior does its work). Where each one has something to do (a cut with mixed hours), the
  gains add up: in the typical cut the error after scan 2 falls from 0.51 to 0.41 and the error of the change between
  scans from 0.20 to 0.12, more than either alone.
- **The prior lowers the strength when the water wanders.** In the typical cut the fitted strength was 0.74 without wandering
  water and 0.11 with it (0.04 with the covariates on too); in the bulk and cut, 1.00 and 0.93 (0.80 with the covariates).
  The prior then gives up most of its gain and the estimates fall back towards the plain smoother (in the typical cut, 0.51 with or
  without it). A likely reason is that it cannot tell a change of the water from a change of the body; that was not tested.
- **The covariates can hurt where the hydration follows the lean mass.** In the worlds built with hydration at 0.73 of the
  lean mass, a lean mass that rises and falls (a trained cut, a bulk and cut) moves the hydration with it, and the regression
  took part of that for an effect of the hour (the likely cause; the fit itself was not inspected): the covariates alone were 0.05 to 0.06 points worse after scan 2 and the
  error of the change in the bulk and cut rose from 0.41 to 0.53. With the prior on, most of that was undone (0.50 and 0.40
  for the bulk and cut, 0.53 against 0.52 for the trained cut), (the prior moves the share with the weight trend, which may be why). This is a
  synthetic link that is stronger than a real scale's (the hydration there is measured with its own error); it shows the
  direction of the risk, not its size. The loss does not appear with morning readings only (the covariates move the
  estimate by 0.006 to 0.017 points there).

### On the one real export

992 readings, 2,134 stored measurements, fake scans added where the export has too few. The numbers were the same for all four
error slopes of the backtest, so one set is shown. Mean absolute error in points of body fat %.

| | After scan 2 | After scan 3 | Leave one out | Change between scans | Fitted strength |
| --- | --- | --- | --- | --- | --- |
| Plain smoother | 0.29 | 0.29 | 0.58 | 0.36 | |
| Covariates | 0.27 | 0.30 | 0.52 | 0.32 | |
| Forbes | 0.32 | 0.31 | 0.59 | 0.31 | 0.99 |
| Both | **0.26** | **0.28** | **0.53** | **0.27** | 0.95 |

How far each moves the estimate on the 1,387 days (with minus without; all the real scans):

| | Fat-free mass, mean (largest) | Body fat %, mean (largest) | Last 14 days, fat-free mass / body fat % |
| --- | --- | --- | --- |
| Covariates | +0.025 kg (0.23) | −0.034 pp (0.32) | +0.125 kg / −0.166 pp |
| Forbes | +0.060 kg (0.32) | −0.095 pp (0.49) | −0.032 kg / +0.042 pp |
| Both | +0.083 kg (0.33) | −0.126 pp (0.48) | +0.096 kg / −0.127 pp |

- On this person's readings the two **add up**: the shifts of "both" are the sum of the two shifts (+0.025 + 0.060 = +0.085
  kg against +0.083; −0.034 − 0.095 = −0.129 pp against −0.126).
- Each is mixed alone: the covariates are better in three columns and 0.01 worse in one; the prior is 0.01 to 0.03 worse in
  three columns and better for the change. Both together are better than the plain smoother in all four columns. This is one
  person with fake scans, so it is a sign and not a proof.
- The latest days move mostly because the covariates move readings taken around noon to the morning; the prior moves them by
  −0.03 kg on average.
- The strength found was close to 1 (0.99 and 0.95 with the fake scans, 0.98 and 0.94 with the real scans only). The fit cannot say
  why, and one person is one person.

### What to do

- **Covariates alone**: worth it when readings are taken at different hours of the day. They change nothing for someone who
  always weighs in the morning.
- **Forbes alone**: worth it for someone whose weight changes steadily over weeks and who has scans on both sides of
  the change. It does nothing with a steady weight.
- **Both**: they act on different things and are both on. With clean data and with mixed hours the gains add up. When
  the water wanders the prior's strength falls and its gain shrinks (in the bulk and cut 0.55 / 0.35 alone, 0.58 / 0.37 with the
  covariates on). The risk found is the covariates'
  and not the combination's: a hydration that follows the lean mass closely can make them read a real change of the lean
  mass as an effect of the water. Check the Estimates page for a change of the fat-free mass that follows the hydration.
- What was **not** tested: more than one real person, a real export with many more water values, a second scale, a strength
  above 1 and the covariates with a fit on fewer than 60 readings.

## Limits {#kalman-limits}

- **An additive bias only.** The error of a scale is modelled as a constant that drifts, in the unit of
  the share. An error that grows with the lean mass or the weight (a slope) is not in the model, and
  the numbers above show what it costs. A slope per group was tried in this model (idea 3) and did not
  help on balance, because a slope is hardly identifiable from a person's few scans: see [what was
  tried](08-calibration-ideas.md#calibration-idea-slope-tried). Idea 14 (the factor as a function of
  fat-free mass) was rejected, and [idea 15](08-calibration-ideas.md#calibration-idea-body-paced-bias),
  a bias that ages with the body, was tried with and without the Forbes prior and the covariates and gave
  no gain on the level, on the change between scans or on the bands (see [what was
  tried](08-calibration-ideas.md#calibration-idea-body-paced-bias-tried)); the bands stay too narrow where the
  error follows the lean mass.
- **The scan's error is fixed** and the same for every scanner. A change of clinic or scanner (idea 11) is
  an unmodelled jump, and so is a scan after a carbohydrate-loaded weekend. The fields to model it are
  recorded and unused.
- **The weight prior is a prior, not a measurement.** By itself a change of weight tells the model nothing
  about the split between fat and lean mass: the share stays where it was, which is about 80 % lean. It sees a
  change of the share only through the readings. The [Forbes prior](#kalman-forbes) is the fix, and it
  helps only while the weight changes steadily.
- **A group never seen near a scan** has a bias that is not pinned down; the estimate then rests on the
  other groups through the shared share, and the standard deviation says so.
- **Local optimum and priors.** EM can stop in a local optimum, and the defaults above are not published
  constants. A person with very few readings gets the defaults.
- **Only the fat-free share.** Nothing else DEXA measures is smoothed this way (no regional values, no
  visceral fat).
- **Cost.** The benchmark history (10 years, 3,650 days, two methods, a scan every 90 days) took 69 ms with
  the smoother against 53 ms without it (`go test -bench Compute ./pkg/estimate`, the development machine),
  and the result is cached per user.

## Where it is and how it is tested

| What | Where |
| --- | --- |
| The model, the filter, the smoother, EM and the glue | `pkg/estimate/kalman.go` |
| Its use in the estimates | `Compute` in `pkg/estimate/estimate.go` (`Value.SD`, `Value.Scan`, `Result.Smoother`) |
| The time method it replaced, as a test baseline | `pkg/estimate/timemethod_test.go` (`computeTimeMethod`) |
| Unit tests: the filter against the closed form of a random walk, growth of the variance, the biases of two scales found, EM finding the noise and the drift, defaults kept with little data, determinism, fallbacks | `pkg/estimate/kalman_test.go` |
| The backtest against today's method, and the coverage of the bands | `pkg/estimate/backtest_kalman_test.go`, `backtest_test.go` (`methods`), `go test -run Backtest -v ./pkg/estimate` |
| The cost | `BenchmarkCompute10Years` in `pkg/estimate/bench_test.go` |
