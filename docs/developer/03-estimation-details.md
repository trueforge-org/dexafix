# Estimation details

The summary for users is in [Estimates](../user/03-estimates.md).

**The fat-free mass is estimated by the [Kalman smoother](#kalman-smoother), which
replaces steps 2 (for the value), 3 and 4 and the factor of steps 5 and 6 for it;**
the other fields follow steps 0 to 4 as written, and so does the fat-free mass on a
day the smoother has no weight to go on. Step 5's factors are still worked out and
returned, for information only.

A user can take two parts out, on the settings page or with the API
([Estimate switches](#switches)); the steps below are the estimates with both on.

Estimates are computed from the stored data. The result is cached per user and
recalculated when the data or the date changes (see
[Estimate cache](#estimate-cache)). Stored readings are never changed. Each
field is handled on its own.

0. **Readings left out.** A reading far from the other readings of its group
   within 3 days either side, in its weight (more than 3 kg and 5 spreads) or in
   its fat-free share of the weight (more than 4 points and 5 spreads), is a
   guest on the scale or someone else's reading, and is left out. The spread is
   1.4826 times the median absolute deviation of the group's differences. A
   reading with fewer than 3 neighbours is kept. Constants: `OutlierWindow`,
   `OutlierK`, `OutlierFloorKg`, `OutlierFloorShare` in `pkg/estimate/outliers.go`.
   The test option `KeepOutliers` turns this off.
   The readings are
   then always moved to morning conditions: see [Covariates](#covariates).
1. **Morning reading.** Per day (a calendar day in the user's time zone), field
   and group, the first reading at or after 04:00 local time is used (`MorningHour`),
   not the average of the day: food, drink and exercise move the impedance, so
   the first reading is the one that speaks about the same conditions each day,
   and about those of a scan. Weight follows the same rule, so weight and
   fat-free mass belong together (fat mass is their difference). A day with no
   reading after 04:00 averages what it has. A group is a measurement method plus
   athlete mode; a scale's readings with fat method 5 (5 points added) are a group
   of their own. An imported reading's athlete mode follows its
   [fat method](09-withings-api-notes.md#fm). Missing values are ignored. Stored measurements (PWV) are still averaged.
2. **Most accurate reading.** Each day uses the group whose method ranks
   highest for that field. The default order, most accurate first, is
   hydrostatic, BodPod, caliper, smart scale, tape, visual AI, typed into an
   app (`manual-entry`). Change it on the
   settings page. A method without a value for the field is skipped, so a
   caliper reading with only body fat does not hide the scale weight. If the
   normal and athlete group of one method both have a value, the one matching
   the user's athlete-mode default wins.
3. **Rolling average.** A day with a reading is averaged over the real readings
   within 3 days before and after it (a 7-day window, shorter at the ends of the
   series). Only real readings count, never days filled in by step 4. If the
   window has at least 3 days with a real reading, the day's value is that
   average. Otherwise the day keeps its reading. Days without a reading are not
   averaged. Peaks are not capped.
4. **Missing days.** A day without a reading gets a value on a straight line
   between the nearest days with a reading, using their values from step 3
   (origin `interpolated`). After the last day with a reading, its value is
   repeated up to today (origin `held`). The held value can therefore be the
   last average, not the last raw reading.
   This is the per-day series.

   The estimates page shows the origin of each value. A cell is gray (class
   `filled`) when its origin is `interpolated` or `held`. A row gets the `est`
   tag when the day has values and none of them is `measured` or `dexa`. This
   is judged over all values of the day, not only the visible columns. Calculated
   fields (fat mass, lean mass, indices) take over the origin of their source, so
   they are gray when their source is.
5. **Calibration factors (for information).** A scale estimates the fat-free mass (FFM) from the water
   it measures; fat mass and body fat % are calculated from it. So DEXA scans
   calibrate the **fat-free mass**, and only that, through the smoother. The factors below are not
   applied to anything; they are returned as `calibrations` so you can see how far each group's
   readings are from a scan on its day. A reading's FFM is its own
   value, else weight − fat mass, else weight × (1 − body fat %/100); a reading
   without a weight (a caliper) takes the day's mean weight. On each DEXA day
   inside the series, every group (method and athlete mode) with a FFM on that
   day gets a factor, the DEXA share of the weight over the group's:

   ```text
   factor = (F_dexa / W_dexa) / (F_scale / W_scale)
   ```

   `F_dexa` is the scan's fat-free mass, else lean + bone, else weight − fat
   mass, else weight × (1 − body fat %/100). `W_dexa` is the scan's weight, else
   `F_dexa` + fat mass. `W_scale` is the group's weight that day, else the day's
   mean weight. The scale's weight is the basis and is never corrected, so a
   weight difference between the two devices is not put into the fat mass
   (with the plain ratio `F_dexa / F_scale` the fat mass would absorb it: on one
   real export the body fat came out 0.9 points below DEXA). Without a `W_dexa`
   or a `W_scale` above 0 the factor is the plain ratio. The reading
   compared is the group's morning reading of the scan day (step 1) or, when the scan
   has a time (`taken_at`), the group's reading nearest to it within 3 hours
   (`PairWindow`; of two equally near ones the earlier). A group without a reading on the scan
   day gets no factor from that scan, and a reading of 0 or less gets none. The
   factor is stored per group in `Calibration.Factors`; `Calibration.Offsets` is
   deprecated and always empty.
6. **Estimate.** For each field and day:
   - A DEXA value is used as it is (origin `dexa`).
   - **The fat-free mass is the smoother's** (see [Kalman smoother](#kalman-smoother)): its
     share of the weight times the day's weight. `Raw` stays the reading the scale gave.
   - Fat mass and body fat % are **not smoothed themselves**: on every day with
     a weight and a FFM, FFM is limited to between 0 and the weight, fat mass =
     weight − FFM and body fat % = fat mass / weight × 100, so the three always
     add up. A day without a FFM starts from its fat mass or its body fat %. A
     DEXA fat mass on its own day is used as it is and the FFM is the weight
     minus it; a DEXA body fat % or FFM is kept as well. A day without a weight
     keeps the scale's own fat mass and body fat %.
   - Only the FFM is marked `corrected: true` (when the smoother had at least one scan). The values calculated from it (fat mass, body
     fat %, lean mass, the indices, the Physique Score) are not marked, and
     neither is weight or bone mass.
   - Bone mass is not scaled. The scale's bone mass is a straight line in its
     fat-free mass (`0.046·FFM + 0.26`, see [the Withings
     algorithm](10-withings-algorithm.md#bone)), so it moves with water and
     glycogen while real bone hardly changes. Once at least one scan has a bone
     value, every day takes bone from the scans: the scan's value on a scan day
     (origin `dexa`), a straight line between two scans (origin `interpolated`),
     and the nearest scan's value before the first and after the last (origin
     `held`). The scale's bone value is ignored then. Without a scan that has bone mass, the scale's value is
     used as it is. Lean mass, LMI and the other values that use bone follow
     this value.
   - The bone mass always has a standard deviation (`sd`), with or without a scan. With scans it is a scan's error (1 % of the value, the precision of a
     whole-body scan) plus the drift of the true bone (1 % a year, as a random walk):
     1 % on a scan day, a little more between two scans (the largest in the middle), and
     growing with the square root of the days after the last scan or before the first. Without a
     scan that has bone mass it is the formula's miss, 10 % of the value (an assumption, not yet
     measured), plus 0.046 times the fat-free mass's `sd`. The lean mass has an
     `sd` only when the fat-free mass has one (a day the smoother estimated), the square root of the sum of the
     squares of the two.
   - Lean mass = fat-free mass - bone mass, calculated on every day with both.
     On a day missing either one there is no lean mass. A DEXA lean mass value
     on its own day is used as it is (origin `dexa`).
   - BMI = weight (kg) / height (m)², FMI = fat mass (kg) / height (m)² and
     LMI = lean mass (kg) / height (m)², where lean mass is the fat-free mass
     minus the bone mass. FFMI is the height-adjusted fat-free mass index, as in
     the research papers (Kouri et al., 1995): FFMI = fat-free mass (kg) /
     height (m)², plus 6.1 × (1.8 − H), with H the height in metres. Height comes from the profile
     in cm. Without a height, these four are left out. The Physique Score
     (`physique_score`) = height-adjusted FFMI × exp(−1.5 × [(BF / (1 − BF)) −
     (0.12 / 0.88)]), with BF the body fat as a fraction (`fat_ratio_pct` / 100, so
     12% is 0.12); it is left out without a height, FFMI or body fat %, and at 100%
     body fat. The A/G ratio = android fat % /
     gynoid fat %, from DEXA scans that have both values (origin `dexa` on the
     scan day). After a scan, the latest ratio is repeated (origin `held`)
     until the next scan with a ratio. There is no value before the first such
     scan.
   - PWV (`pulse_wave_velocity_m_s`, m/s) comes from stored measurements, not
     from scale readings: `Options.Measurements` carries those that hold a value
     of an estimated measurement field (`estimate.HasMeasurementField`). The
     measurement's method is its group (an empty one is `device`), so the method
     ranking, the same-day average, the interpolation and the holding up to
     today work as for every other field. It is never corrected, because DEXA
     scans have no PWV. The body version also changes when a measurement is
     stored or deleted, so the estimate cache follows it.

## Estimate cache

Computing the estimates walks a user's whole history, so the result is kept in
memory per user (for the 32 most recently used users), by the
[body service](../admin/08-body-service.md) that computes it. It is reused until
something it depends on changes, and there is no list of places that have to
remember to clear it. The cache is tied to three things:

- the user's body version, a counter in the database that every change to the
  user's scans and readings (web, API, imports) increments in the same
  transaction;
- the settings the estimates depend on: time zone, height, method ranking and
  athlete default, which the api process sends with every call;
- the date, since the series runs up to today.

Because the counter lives in the database, a change made by another process or
server sharing a Postgres database is seen at once as well. The cache starts
empty after a restart or upgrade.

`GET /api/v1/users/{id}/estimates` sends an `ETag`. A client that sends it back
in `If-None-Match` gets `304 Not Modified` while nothing changed, without the
server computing or sending anything, which suits dashboards that poll.

## Covariates {#covariates}

The estimates always correct readings for the time of day and the water; there
is no setting for it (an earlier administrator's setting, `estimates.error_covariates`,
was removed by migration 13). `Options.noCovariates` exists only for the backtests.
For each group with at least 60 readings that have a weight and a fat-free
mass (`CovariateMinReadings`), `pkg/estimate/covariates.go` explains the
fat-free share of each reading minus the mean share of its neighbours within 3
days (those not far from their median) with a ridge regression (penalty 20 on
standardised features) with a Huber loss, fitted by 8 rounds of reweighting. The
features are the hour of the day (sine and cosine, two harmonics), weekend, the
hydration fraction (hydration over weight) against its median and, when a
stored measurement with the same moment holds `extracellular_water_kg`, the
share of the extracellular water in the total water against its median. A
reading's fat-free mass becomes weight × (share − (f(x) − f(x_ref))), where x_ref
is the median hour of the days' first readings, a weekday and the median water.
So a reading is moved to the conditions of a morning reading; the level of the
scale is still DEXA's to correct. Groups with too few readings are untouched.
The body service passes the water measurements only when the setting is on, and
the setting is part of the cache key.

On the backtest world of `backtest_day_test.go` (an evening that reads 1.6 points
of body fat too high, 40 % of days with an evening reading only, 3 % guests) the
mean absolute error of the body fat % was 0.84 points with the defaults, 0.88
with the outliers kept and 0.39 with the covariates.

### Covariates next to the Kalman smoother {#covariates-and-smoother}

The covariates run before the smoother (step 1 of `Compute`, then the smoother), so the two are on
together; the smoother then takes the moved readings as its observations. The smoother has no feature
for the hour or the weekday: its model is one bias per scale group and one noise per group. So the
question is whether the covariates still add something. `backtest_covariates_test.go` measures it
(December 2026; run with `go test -v -run TestBacktestCovariates ./pkg/estimate`, with the export in the
repository root for the real-data tests).

| What | Time method | with covariates | Smoother | with covariates |
| --- | --- | --- | --- | --- |
| Evening-bias world (`backtest_day_test.go`), mean absolute error of body fat %, truth 20 | 0.84 | 0.39 | 0.18 | 0.10 |
| One real export (992 readings, 2,134 stored measurements, extracellular water included), real readings with 3 to 4 fake scans, error after scan 2, pp | 0.72 | 0.68 | 0.29 | 0.27 |
| the same, after scan 3 | 0.32 | 0.31 | 0.29 | 0.30 |
| the same, leave one out | 0.83 | 0.81 | 0.58 | 0.52 |

What this says:

- The smoother already removes most of the evening bias of the synthetic world, so the covariates have
  much less to correct (a gain of 0.08 pp, against 0.45 pp for the time method).
- On the real export the covariates with the smoother are neutral to slightly better (at most 0.06 pp in
  one of three columns, 0.01 pp worse in another); the fitted noise of the scale group falls from 0.417
  to 0.384 pp, so they explain a small part of the real variance. One person's export is not enough to
  call it better; it does show no harm.
- **How far they move the estimate** (same export, 1,387 days, with minus without): the fat-free mass by
  +0.025 kg on average with the smoother (range −0.13 to +0.23 kg) and by −0.024 kg without it (range
  −0.18 to +0.18 kg); the body fat % by −0.034 pp and +0.040 pp. The weight never changes. The ranking
  of the methods and the athlete default made no difference to these numbers.
- **The latest days move more than the average.** With the smoother, the correction of the newest days
  was +0.10 to +0.15 kg of fat-free mass and −0.13 to −0.19 pp of body fat, because the first readings
  of those days were taken around noon, not in the morning. A reading at noon has a lower fat-free
  share than the same body had at 07:00 (by what the fit learned); the covariates give it the share of
  the reference morning reading. So with covariates a midday reading **raises** the fat-free mass and
  **lowers** the body fat %, by design. If you see the opposite, or a larger shift, look at the hour
  and weekday of the readings first.
- Not covered: more than one person (the fit is per user and one export is one person), a scale with
  extracellular water for every reading (here 301 of 992 have it) and readings of different scales on
  the same day.

Decision: always on. It is not needed with the smoother for the level
(the scans anchor it); it helps most for readings taken at other hours than the morning.

How it behaves next to the [Forbes prior](#forbes-prior), alone and together, is measured in
[The covariates and the Forbes prior together](11-kalman-smoother.md#kalman-additions-together). In short: they act on
different things (the readings, and the smoother's prediction between days) and both are always on; on the real export both
together were better than the plain smoother in all four error measures.

## Forbes prior {#forbes-prior}

Always part of the Kalman smoother; there is no setting for it (an earlier administrator's setting, `estimates.forbes_prior`, was removed by migration 13; `Options.noForbes` exists only for the backtests). It makes the smoother predict a weight change as
Forbes' rule says it splits into fat and lean, instead of keeping the fat-free share where it was. It changes nothing while the weight is steady. It is
described in [The Forbes prior](11-kalman-smoother.md#kalman-forbes) and tested in [calibration idea 8](08-calibration-ideas.md#calibration-idea-forbes). Without a change of weight it has nothing to do, and the strength it learns starts at 0.5.

## Estimate switches {#switches}

Two settings of a user, both on by default. The columns (`users.weight_smoothing_off`,
`users.dexa_calibration_off`), the body token's fields and `estimate.Options`
(`NoWeightSmoothing`, `NoDexaCalibration`) say what is off, so that a missing value
means on. Both are part of the estimate cache key.

- **Weight smoothing off**: step 3 is skipped for every field, so a day with a
  reading keeps it and step 4 draws the lines between readings. The Kalman smoother
  is not a 7-day average and keeps running.
- **DEXA calibration off**: there is no Kalman smoother and so no Forbes prior; the
  fat-free mass follows steps 3 and 4 like the other fields, and fat mass and body
  fat % still follow from it and the weight. No factors (step 5): `calibrations` is
  empty and `smoother` is absent. Bone mass is the scale's, with the formula's
  `sd`; no other value has an `sd` (a scan day's bone keeps the scan's). A scan
  day still shows the scan's own values, without `scan`. The A/G ratio is still
  held after a scan, since only a scan measures it and holding it corrects no
  scale value.

The covariates and the outlier filter use no scans and are not affected. The
[Withings model](07-withings-model-design.md) is a separate feature and is not
affected either.

## Kalman smoother {#kalman-smoother}

The fat-free mass is calibrated by a model of the fat-free share (fat-free mass over weight)
with one bias per scale group, fitted to the person's readings and scans
(`pkg/estimate/kalman.go`). It is the only method of calibration: a user can only switch calibration
off ([Estimate switches](#switches)). It replaces what
used to be the factor of step 5, the blend and the application of the factor in step 6, the 7-day
average of step 3 and the straight lines of step 4 for the fat-free mass. It uses the readings of
every group, not only the best one of the day. On a scan day the fat-free mass, fat mass, body fat %
and lean mass are the model's value (origin still `dexa`, the scan's own value in `scan`); the
weight, bone mass and every other value of the scan stay the scan's. Steps 0 and 1 (outliers,
covariates, the morning reading, the pairing with a scan's time), the weight, bone from the scans and
the calculation of fat mass and body fat % from the fat-free mass and the weight are unchanged. The
four values get a standard deviation (`sd`), and the lean mass's is the fat-free mass's and the bone
mass's combined, as independent errors (the bone mass has its own `sd`, see above). A user with no
reading that has both a weight and a fat-free mass, and no scan, has no smoother fit: the
fat-free mass is then the series of steps 3 and 4, uncorrected.

The model, the fitting, what it replaces and does not, the backtest and the limits are on
[The Kalman smoother](11-kalman-smoother.md).
