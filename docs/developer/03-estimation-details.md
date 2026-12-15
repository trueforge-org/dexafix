# Estimation details

The summary for users is in [Estimates](../user/03-estimates.md).

Estimates are computed from the stored data. The result is cached per user and
recalculated when the data or the date changes (see
[Estimate cache](#estimate-cache)). Stored readings are never changed. Each
field is handled on its own.

1. **Daily average.** Readings are averaged per day (a calendar day in the user's time zone), for each field and each
   group. A group is a measurement method plus athlete mode. Missing values are
   ignored.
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
5. **Calibration.** A scale estimates the fat-free mass (FFM) from the water
   it measures; fat mass and body fat % are calculated from it. So DEXA scans
   calibrate the **fat-free mass**, and only that. A reading's FFM is its own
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
   or a `W_scale` above 0 the factor is the plain ratio. Several readings of one
   group on one day are averaged first, a group without a reading on the scan
   day gets no factor from that scan, and a reading of 0 or less gets none. The
   factor is stored per group in `Calibration.Factors`; `Calibration.Offsets` is
   deprecated and always empty.
6. **Estimate.** For each field and day:
   - A DEXA value is used as it is (origin `dexa`).
   - **The factor is applied before the smoothing.** Before steps 3 and 4 run
     on the fat-free mass, every daily reading of a group is multiplied by that
     group's factor *on its own day*: before the group's first calibration its
     first factor, between two calibrations the blend with a smoothstep curve,
     `w(t) = t²(3 − 2t)`, where `t` is 0 at the earlier scan and 1 at the
     later one: `factor = (1 − w) × earlier + w × later`, after the last
     calibration the last factor. A group without a calibration has factor 1.
     The 7-day average and the straight-line filling then work on corrected
     readings, so a window that mixes methods applies each reading's own
     factor. `Raw` stays the reading the scale gave.
   - Fat mass and body fat % are **not smoothed themselves**: on every day with
     a weight and a FFM, FFM is limited to between 0 and the weight, fat mass =
     weight − FFM and body fat % = fat mass / weight × 100, so the three always
     add up. A day without a FFM starts from its fat mass or its body fat %. A
     DEXA fat mass on its own day is used as it is and the FFM is the weight
     minus it; a DEXA body fat % or FFM is kept as well. A day without a weight
     keeps the scale's own fat mass and body fat %.
   - Only the FFM is marked `corrected: true` (when its group, or a group in its
     window, has a calibration). The values calculated from it (fat mass, body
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
