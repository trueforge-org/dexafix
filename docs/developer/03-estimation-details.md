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
5. **Calibration.** On each DEXA day inside the series, the offset (DEXA minus
   the reading on that day) is recorded for body fat %. Bone mass has no
   offset (see the bone rule in step 6). Every
   group (method and athlete mode) with a reading of that field on the scan day
   gets its own offset. Several readings of one group on one day are averaged
   first. A group without a reading on the scan day gets no offset from that
   scan. A scan with fat mass and weight but no body fat % gets its body fat %
   calculated as fat mass / weight x 100, so it still calibrates body fat %.
   Weight is measured by DEXA but is never corrected. Hydration and visceral
   fat index are never corrected either, because DEXA does not measure them
   here. A scan with no reading of a group on that day cannot calibrate that
   group.
6. **Estimate.** For each field and day:
   - A DEXA value is used as it is (origin `dexa`).
   - Before the first calibration of the day's group the series is corrected
     with that first calibration's offset.
   - Between two calibrations of the group the offset is blended with a
     smoothstep curve, `w(t) = t²(3 − 2t)`, where `t` is 0 at the earlier scan
     and 1 at the later one: `offset = (1 − w) × earlier + w × later`. The first
     half stays near the earlier scan, and the second half moves towards the
     later one.
   - After the last calibration the last offset is kept.
   - A window that mixes methods applies each reading's own offset: the offsets
     of the groups behind the window's real readings are averaged, weighted by
     how many readings each group has in the window. A group without a
     calibration counts as 0.
   - Corrected values have `corrected: true`. Body fat % is kept within 0 to 100
     after the offset is applied.
   - Bone mass is not offset. The scale's bone mass is a straight line in its
     fat-free mass (`0.046·FFM + 0.26`, see [the Withings
     algorithm](10-withings-algorithm.md#bone)), so it moves with water and
     glycogen while real bone hardly changes. Once at least one scan has a bone
     value, every day takes bone from the scans: the scan's value on a scan day
     (origin `dexa`), a straight line between two scans (origin `interpolated`),
     and the nearest scan's value before the first and after the last (origin
     `held`). The scale's bone value is ignored then; the values are marked
     `corrected: true`. Without a scan that has bone mass, the scale's value is
     used as it is. Lean mass, LMI and the other values that use bone follow
     this value.
   - Fat mass and fat-free mass are calculated on every day with a weight,
     whether or not a calibration applies. When body fat % is known, fat mass =
     weight x body fat % / 100. When it is not, the fat mass already on that day
     is kept. Fat-free mass = weight - fat mass, so the two always add up to the
     weight. The scale's own fat mass and fat-free mass are used only when they
     cannot be calculated, for example on a day with no weight. A DEXA fat mass
     or fat-free mass value on its own day is used as it is, and the other is
     calculated from it where needed. They are marked `corrected: true` when
     the value they come from is corrected or from DEXA. They are unmarked only
     for a group with no calibration at all. Lean mass = fat-free mass - bone
     mass, calculated on every day with both. On a day missing either one there
     is no lean mass. A DEXA lean mass value on its own day is used as it is
     (origin `dexa`). Lean mass is marked `corrected: true` when the fat-free
     mass or bone mass it comes from is corrected or from DEXA.
   - BMI = weight (kg) / height (m)², FMI = fat mass (kg) / height (m)² and
     LMI = lean mass (kg) / height (m)², where lean mass is the fat-free mass
     minus the bone mass. FFMI is the height-adjusted fat-free mass index, as in
     the research papers (Kouri et al., 1995): FFMI = fat-free mass (kg) /
     height (m)², plus 6.1 × (1.8 − H), with H the height in metres. Height comes from the profile
     in cm. Without a height, these four are left out. The Physique Score
     (`physique_score`) = height-adjusted FFMI × exp(−1.5 × [(BF / (1 − BF)) −
     (0.12 / 0.88)]), with BF the body fat as a fraction (`fat_ratio_pct` / 100, so
     12% is 0.12); it is left out without a height, FFMI or body fat %, and at 100%
     body fat. They are marked `corrected: true` when the value
     they come from is corrected or from DEXA. The A/G ratio = android fat % /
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
