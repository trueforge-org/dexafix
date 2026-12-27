# Estimates

## How it works

A smart scale is convenient but biased. A DEXA scan is accurate but rare. The
app compares the two on the day of a scan and uses the result (a factor on the
fat-free mass) to correct the scale between scans.

- Stored readings are never changed. Everything below is calculated from them
  and kept in a memory cache until the data or the date changes (see
  [Estimate cache](../developer/03-estimation-details.md#estimate-cache)).
- First the app builds its own per-day series: the most accurate reading of
  each day, averaged over a centred 7-day window of real readings, with the
  gaps filled in by straight lines.
- A scale measures water and calculates the fat-free mass from it; fat mass and
  body fat % come from that. So the app corrects the **fat-free mass** and
  calculates the rest, the same way.
- On the day of each DEXA scan the app records a factor: the fat-free share of
  the weight on the scan, divided by the fat-free share of the scale's own
  reading that day (not the smoothed series). Your scale's weight stays the
  basis, so a difference in weight between the two devices does not end up in
  the fat mass.
- On a day with a DEXA value, that value is used.
- On every other day, each reading's fat-free mass is multiplied by the nearby
  factor, and only then averaged over the 7 days.
- Fat mass is the weight minus that fat-free mass, and body fat % is the fat
  mass divided by the weight.

Example: one DEXA scan on 2026-03-01 says 80 kg with 65.6 kg of fat-free mass
(82 %), so 18.0 % body fat. The scale says 80 kg with 64.0 kg (80 %), so 20.0 %,
every day. The factor is 0.82 / 0.80 = 1.025, so the scale's 64.0 kg becomes
65.6 kg.

| Date       | Scale body fat (%) | Estimate (%) | Origin                   |
| ---------- | ------------------ | ------------ | ------------------------ |
| 2026-03-01 | 20.0               | 18.0         | `dexa`                   |
| 2026-03-02 | 20.0               | 18.0         | `measured`               |
| 2026-03-05 | none               | 18.0         | `interpolated` or `held` |

Only the fat-free mass is labelled *corr.*; the values calculated from it are
not. The scale's own fat mass and body fat % are used only when they cannot be
calculated, for example on a day without a weight.

The full rules are in [Estimation details](../developer/03-estimation-details.md).

## Estimate switches {#estimate-switches}

**Settings → Body and method** has two switches, both on until you turn them off.
They are saved with **Save estimate settings** and change only what is
calculated; your readings and scans stay as they are. The rest of this page
describes the estimates with both on.

- **Weight smoothing.** Off: no value is averaged over 7 days (weight,
  hydration, visceral fat and the others). A day with a reading shows its
  morning reading. Days without one are still on a straight line between
  readings, and the last is held. It does not switch off the Kalman smoother of
  the fat-free mass, which belongs to the next switch.
- **DEXA-based body composition calibration.** Off: no value is corrected from
  your scans. Fat-free mass, fat mass, body fat % and lean mass come from your
  scale's readings (averaged when weight smoothing is on), and the bone mass is
  the scale's. A day with a scan still shows the scan's own values, and the A/G
  ratio, which only a scan has, is still held. No calibration factors are
  listed, and only the bone mass has a standard deviation.

In the API these are `weight_smoothing` and `dexa_calibration` of
`/api/v1/users/{id}/settings`.

## The daily estimates step by step {#how-estimates-work}

Each field is handled on its own. The estimated fields are weight, body fat, fat mass, fat-free mass, bone mass, lean mass, hydration, visceral fat index, BMI, FMI, LMI, FFMI, the Physique Score, the A/G ratio and the pulse wave velocity (PWV).

1. **Morning reading.** Per day, field and group (method plus athlete mode), the first reading at or after 04:00 in your time zone is used, not the average of the day, because food, drink and exercise move the measurement. Weight is picked the same way. A day with no reading after 04:00 averages what it has. Missing values are ignored. A reading far from the other readings of its group around it (a guest on your scale) is left out.
2. **Most accurate reading.** Each day uses the group whose method ranks highest for that field ([Method accuracy](#method-accuracy)). A method without a value for the field is skipped, so a caliper reading with only body fat does not hide the scale weight.
3. **Rolling average.** Each day with a reading is averaged over the real readings within 3 days before and after it (a 7-day window, shorter at the ends). Only real readings count, never filled-in days. With at least 3 days with a real reading in the window, that average is the day's value; otherwise the day keeps its reading.
4. **Missing days** are not averaged: they get a value on a straight line between the nearest days with a reading (origin `interpolated`). After the last day with a reading the value is repeated up to today (origin `held`).
5. **Calibration.** On each DEXA day, the factor for the fat-free mass is recorded (see [Calibration](#calibration)). It is applied to each daily reading **before** steps 3 and 4, so the averaging and the gap filling work on corrected values.
6. **Estimate.** A DEXA value is used as it is (origin `dexa`). Other days use the corrected series: before the first calibration with its factor, between two calibrations blended with a smooth curve, after the last calibration with the last factor.

Fat mass is calculated as the weight minus the fat-free mass on every day with both, and body fat % as fat mass / weight x 100, so the three always add up. They are not averaged themselves. A reading's fat-free mass is its own value, or its weight minus its fat mass, or its weight times (100 % minus its body fat %); a reading without a weight, such as a caliper, takes the day's mean weight. Lean mass is fat-free mass minus bone mass (only on days with both). BMI, FMI and LMI are weight, fat mass and lean mass divided by height squared. FFMI is the height-adjusted fat-free mass index, as in the research papers: fat-free mass divided by height squared, plus 6.1 × (1.8 − H), where H is your height in metres. The Physique Score is that day's height-adjusted FFMI × exp(−1.5 × [(BF / (1 − BF)) − (0.12 / 0.88)]), where BF is your body fat as a fraction (12% is 0.12). Without a height in Settings these are left out, and so is the Physique Score at 100% body fat. The A/G ratio is android fat % divided by gynoid fat %, from DEXA scans; after a scan the latest ratio is held until the next one. PWV (in m/s) comes from the stored [measurements](06-scans-and-readings.md#measurements) of an import such as Withings: it is averaged per day, filled in between measurements and held after the last one, like the other fields.

Only the fat-free mass is corrected. Weight is never corrected (the scale's weight is the basis), nor are hydration, visceral fat index and PWV.

Bone mass is not corrected but taken from your DEXA scans, because the scale does not measure bone: it calculates it from fat-free mass, so it swings with water while real bone hardly changes. With at least one scan that has a bone mass, every day shows a straight line between two scans, and the nearest scan's value before the first and after the last. Without such a scan the scale's value is used.

## Height-adjusted FFMI {#height-adjusted-ffmi}

Fat-free mass index (FFMI) is fat-free mass in kilograms divided by height in metres squared. Taller people carry more fat-free mass in general, so plain FFMI rises with height even at the same muscularity. The height-adjusted FFMI, also called normalized FFMI, removes most of that effect by adding 6.1 × (1.8 − H), where H is your height in metres. The adjustment is to a height of 1.80 m: shorter than that raises the value, taller lowers it.

Example: 80 kg of fat-free mass at 1.90 m. FFMI is 80 / 1.90² = 22.16 kg/m². The adjustment is 6.1 × (1.8 − 1.90) = −0.61, so the height-adjusted FFMI is 21.55 kg/m².

This app shows the height-adjusted value as **FFMI** wherever FFMI appears, including the Physique Score, which uses it. The plain value is not shown.

### Reference values and sources

- **Natural limit (Kouri et al., 1995).** Kouri and colleagues measured body composition in male athletes, some of whom used anabolic-androgenic steroids, and reported normalized FFMI values. The non-users in their sample stayed up to about 25 kg/m², and many users were above that. The authors called the results preliminary and a possible screening aid, not a diagnosis. The figure of about 25 kg/m² is therefore a rule of thumb for natural muscle. It is not a test for steroid use, and a value above it does not prove anything about a person.
- **Population percentiles (Schutz et al., 2002).** Schutz and colleagues measured FFMI and fat mass index (FMI) in 5,635 healthy Swiss adults aged 24 to 98, using bioelectrical impedance checked against DEXA, and gave percentiles by age and sex. Their FFMI is normalized to height squared only, not adjusted to 1.80 m. Use it to see where a value stands among people of the same age and sex, not as a limit.
- **The coefficient.** Most sources quote 6.1. At least one summary of the 1995 paper gives 6.3. I did not confirm which the paper uses. The difference is 0.2 × (1.8 − H), which is 0.1 kg/m² at 1.30 m or 2.30 m, so the choice matters little within normal heights.

### References

- Kouri EM, Pope HG Jr, Katz DL, Oliva P. Fat-free mass index in users and nonusers of anabolic-androgenic steroids. *Clinical Journal of Sport Medicine*. 1995. [Abstract](https://journals.lww.com/cjsportsmed/abstract/1995/10000/fat_free_mass_index_in_users_and_nonusers_of.3.aspx)
- Schutz Y, Kyle UUG, Pichard C. Fat-free mass index and fat mass index percentiles in Caucasians aged 18–98 y. *International Journal of Obesity*. 2002;26:953–960. [PubMed](https://pubmed.ncbi.nlm.nih.gov/12080449/)

## Reading the table {#estimate-badges}

- A **DEXA** badge marks a value from a DEXA scan; a **corr.** badge marks a corrected value.
- Gray values have no reading of their own on that day. A gray **est** tag in front of a date marks a day where every value is estimated. See [Gray values and the est tag](#estimate-gray-est).
- Hover a value to see its origin (`measured`, `interpolated`, `held`, `dexa`), the method and mode it is based on, and the raw reading.
- The overview tiles show the latest value with the change; the chart has a selector for the measurement and the time range.

### Gray values and the est tag {#estimate-gray-est}

Gray and **est** answer two different questions, and neither one colors a whole row because of a single value.

- **Gray is per value.** A value is gray when the day has no reading of its own for it: it is interpolated between two readings, or held (repeated) after the last one. A value that was measured that day, or comes from a DEXA scan, stays in the normal color, also when other values on the same row are gray.
- **Calculated values follow their source.** Fat mass, fat-free mass, lean mass, BMI, FMI, LMI, FFMI and the Physique Score are calculated from other values and take over their origin. Fat mass is therefore gray on a day where body fat % is interpolated, even when the weight was measured. The A/G ratio comes from DEXA scans only, so it is gray (held) on every day except a scan day.
- **est is per day.** The **est** tag appears only when the whole day is estimated: no value of that day is measured or from a scan. These are the days between two readings without a reading of their own, and the days after the last reading up to today. A day with at least one measured value never gets **est**.
- **The tag looks at all values, not at the visible columns.** Hiding the weight column does not turn a day with a weight reading into an **est** day.
- **Hover** a value to see its origin: `measured`, `interpolated`, `held` or `dexa`.

Example: you weigh yourself on 1, 2, 3 and 4 March and measure body fat on 1 and 4 March only. On 2 and 3 March the weight is in the normal color, while body fat, fat mass and fat-free mass are gray; there is no **est** tag, because the weight is measured. If you skip 3 March completely, that row is gray in every cell and has the **est** tag.

## Method accuracy {#method-accuracy}

- **What:** a ranking of the measurement methods, most accurate first. Page: **Settings → Body and method**.
- **Default:** hydrostatic, BodPod, caliper, smart scale, tape, visual AI.
- **Effect:** when several methods have a reading for the same field on a day, the highest-ranked wins.
- **How to change:** drag the rows (or use the up and down buttons); without JavaScript there are rank number inputs. In the API: `PUT /api/v1/users/{id}/settings` with `"method_ranking": ["bodpod", "scale"]`; methods you leave out follow in default order.
- **Gotcha:** a method only wins for fields it actually measured.

## Athlete mode {#athlete-mode}

- **What:** many scales have an athlete setting that changes their estimate. A reading in athlete mode is a different kind of reading from a normal one.
- **Setting:** *Athlete mode by default* under **Settings → Body and method**. It presets the checkbox for new readings, is applied to API readings that leave `athlete_mode` out, and to Withings imports. Default: off.
- **Imported readings:** a reading from Withings or a YourOwnWeigh scale takes its mode from the *fat method* the source names: athlete or standard. Your default applies only when there is none. A mode you gave a reading yourself is kept. This also applies to readings imported before. With a Withings account, right after you switch athlete mode, a few readings can already carry the new mode while the scale still calculated them the old way; DexaFix cannot tell which. A weigh-in of a YourOwnWeigh scale keeps the mode the scale had when it weighed.
- **Effect:** each reading keeps its own flag. DEXA calibration is kept separately for normal and athlete readings, and for readings to which the scale added 5 points of body fat. A new group is not calibrated until a scan falls in it. If the normal and athlete group of one method both have a value on a day, the one matching your default wins.
- **Gotcha:** changing the default does not change stored readings.

## Calibration {#calibration}

The factor, which is only for information (see below), is `(DEXA fat-free mass / DEXA weight) / (scale fat-free mass / scale weight)`, using the scale's own values that day, not the 7-day average. The DEXA fat-free mass is the scan's own value, or its lean mass plus bone mass, or its weight minus fat mass. The DEXA weight is the scan's own, or its fat-free mass plus fat mass. Without a weight on either side the factor is the plain ratio of the two fat-free masses. Every group (method and athlete mode) with a fat-free mass on the scan day gets its own factor; several readings of one group on one day are averaged first. A group without a reading on the scan day gets no factor from that scan.

Example: a DEXA scan on 2026-03-01 says 80 kg, of which 65.6 kg is fat-free (82 %), while the scale says 80 kg with 64.0 kg (80 %). The factor is 1.025: the scale's fat-free mass is about 2.5 % too low on that day. The estimate does not multiply by it; the smoother learns the same bias from the scan, together with how it drifts and how noisy the scale is.

If DEXA weighs 2 kg more than the scale at the same fat-free share (82 % of 82 kg against 82 % of 80 kg), the factor is 1.0 and nothing is corrected: the difference was in the weight, not in the body.

The *Calibrations in use* card on the estimates page lists each scan's factors per method and mode (for example *Fat-free mass ×1.025*). If it says none, add scale readings on the day of a DEXA scan.

The factors are shown for information only. The fat-free mass is not calculated with them but by the [Kalman smoother](../developer/11-kalman-smoother.md): one model of your own readings and scans, which uses DEXA to correct the scale. The card says what the model found for each scale: how much it reads above or below DEXA, and how much one reading varies from day to day. On a scan day the estimate is the model's best value, not the scan itself: a scan is a measurement with an error of about one point of body fat %, so the day shows a value close to the scan, with the scan's own value in the tooltip and the table cell. See [Uncertainty](#estimate-uncertainty).

## Range and columns {#estimate-range}

- **Range:** 30 days, 90 days (default), 1 year or all time. It applies to both the chart and the daily table. Query parameter `range` with the values `30`, `90`, `365` or `all`.
- **Graphs and columns:** see below. They are remembered separately.

### Graphs {#estimate-graphs}

The *Graphs* menu above the chart picks which estimated fields are drawn, up to 8 at once. The first time, only weight is drawn. The choice is remembered per account, separately from the columns of the table, and unchecking every graph hides the chart.

- **One axis per unit.** Graphs with the same unit (for example weight, fat mass and fat-free mass, all in kg) share one axis. A field without a unit (the visceral fat index, the Physique Score and the A/G ratio) has a scale of its own, so it gets an axis of its own.
- **Left and right.** The unit with the most graphs goes on the left axis, the next one on the right axis. More units are stacked beside those, alternating left and right, and the chart then says it mixes several kinds of values. Read exact values from the tooltip.
- **Colours.** Each graph has a fixed colour slot, given in the order of the fields in the table, and an axis that carries one graph has a line in that colour. With two or more graphs a legend names each graph, its unit and its axis.
- **Hover.** The tooltip of a day lists every graph that has a value that day, with how it was found (DEXA, interpolated, held or corrected).
- **Not enough data.** A graph with fewer than two days of data in the range is left out, and a note says which.

### Uncertainty {#estimate-uncertainty}

The bone mass always comes with a standard deviation, and so do the fat-free mass, fat mass, body fat %, lean mass, FMI, LMI, FFMI and the Physique Score (BMI does not: your weight is taken as exact). A standard deviation is how far off the value is likely to be. About two days in three the true value is within one standard deviation of the estimate. It is smallest around a DEXA scan and grows the further a day is from one, and on days without a reading. It is **not** a promise: it assumes that the scale's error is a constant that drifts slowly, and it is too small when the scale's error depends on how much lean mass you have (see [the limits](../developer/11-kalman-smoother.md#kalman-limits)).

The smoother also uses how people usually lose and gain weight (most of a weight loss is fat, less so when you have little fat) to guess how your fat-free mass moves while your weight does. It only matters while your weight changes steadily over weeks, and how much it counts is learned from your own scans.

The smoother estimates your fat-free mass; the rest follows from it and your weight. So fat mass has the same ± in kilograms as the fat-free mass: every kilogram it is unsure of in one is the same kilogram in the other. Fat mass is the smaller number, so relative to itself it is less certain, and body fat % is the fat-free share turned around, so its ± is the share's in points.

The bone mass of a day comes from your scans, so its band is about 1 % (the precision of a scan) on a scan day, a little wider between two scans and growing slowly after the last one, as real bone drifts. Before your first scan with bone mass, the value is the scale's guess, which can be about 10 % off, so the band is wide; one scan makes it narrow. Only what is modelled has a band: weight and BMI have none.

The *Uncertainty* menu above the chart, which only appears when the estimates have a standard deviation, has two choices, both on until you turn them off and remembered per account:

- **Band around the graphs:** a lightly shaded band of one standard deviation around each graph that has one. The tooltip then shows the value as `value ± deviation`.
- **± on the tiles:** the deviation next to the value in the tiles above the chart.

The daily table always has the deviation in the tooltip of a cell, and the scan's own value on a scan day.

### Columns {#estimate-columns}

The *Columns* menu above the table shows and hides columns. The choice is remembered per account. Columns added later start out visible.

## Per-day re-import and Strength Level {#resync-day}

With Withings connected, a **↻** button on each row re-imports that one day (see [Re-import one day](04-withings-and-strength-level.md#re-import-one-day)). With Strength Level enabled for you, a **⇪** button sends that day's weight and body fat to Strength Level (see [Strength Level](04-withings-and-strength-level.md#strengthlevel)).
