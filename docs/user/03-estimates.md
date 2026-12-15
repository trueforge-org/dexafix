# Estimates

## How it works

A smart scale is convenient but biased. A DEXA scan is accurate but rare. The
app uses the difference between the two (the offset) to correct the scale
between scans.

- Stored readings are never changed. Everything below is calculated from them
  and kept in a memory cache until the data or the date changes (see
  [Estimate cache](../developer/03-estimation-details.md#estimate-cache)).
- First the app builds its own per-day series: the most accurate reading of
  each day, averaged over a centred 7-day window of real readings, with the
  gaps filled in by straight lines.
- The offset is `DEXA - the actual reading` on the day of each DEXA scan. The
  reading is the scale's own value that day, not the smoothed series.
- On a day with a DEXA value, that value is used.
- On every other day, the series is corrected by the nearby offset.

Example: one DEXA scan on 2026-03-01 with body fat 18.0 %, while the scale says
20.0 % every day. The reading on the scan day is 20.0 %, so the offset is
-2.0 percentage points.

| Date       | Scale (%) | Estimate (%) | Origin                   |
| ---------- | --------- | ------------ | ------------------------ |
| 2026-03-01 | 20.0      | 18.0         | `dexa`                   |
| 2026-03-02 | 20.0      | 18.0         | `measured`               |
| 2026-03-05 | none      | 18.0         | `interpolated` or `held` |

Fat mass and fat-free mass are then calculated from the body fat % and the
weight on every day with a weight, whether or not a calibration applies. The
scale's own values are used only when they cannot be calculated.

The full rules are in [Estimation details](../developer/03-estimation-details.md).

## The daily estimates step by step {#how-estimates-work}

Each field is handled on its own. The estimated fields are weight, body fat, fat mass, fat-free mass, bone mass, lean mass, hydration, visceral fat index, BMI, FMI, LMI, FFMI, the Physique Score, the A/G ratio and the pulse wave velocity (PWV).

1. **Daily average.** Readings are averaged per day, per field and per group (method plus athlete mode). Missing values are ignored.
2. **Most accurate reading.** Each day uses the group whose method ranks highest for that field ([Method accuracy](#method-accuracy)). A method without a value for the field is skipped, so a caliper reading with only body fat does not hide the scale weight.
3. **Rolling average.** Each day with a reading is averaged over the real readings within 3 days before and after it (a 7-day window, shorter at the ends). Only real readings count, never filled-in days. With at least 3 days with a real reading in the window, that average is the day's value; otherwise the day keeps its reading.
4. **Missing days** are not averaged: they get a value on a straight line between the nearest days with a reading (origin `interpolated`). After the last day with a reading the value is repeated up to today (origin `held`).
5. **Calibration.** On each DEXA day, the offset (DEXA minus the scale's reading that day) is recorded. See [Calibration](#calibration).
6. **Estimate.** A DEXA value is used as it is (origin `dexa`). Other days are corrected by the offset: before the first calibration with its offset, between two calibrations blended with a smooth curve, after the last calibration with the last offset.

Fat mass is calculated as weight x body fat % / 100 on every day with a weight, and fat-free mass as weight minus fat mass, so the two always add up to the weight. Lean mass is fat-free mass minus bone mass (only on days with both). BMI, FMI and LMI are weight, fat mass and lean mass divided by height squared. FFMI is the height-adjusted fat-free mass index, as in the research papers: fat-free mass divided by height squared, plus 6.1 × (1.8 − H), where H is your height in metres. The Physique Score is that day's height-adjusted FFMI × exp(−1.5 × [(BF / (1 − BF)) − (0.12 / 0.88)]), where BF is your body fat as a fraction (12% is 0.12). Without a height in Settings these are left out, and so is the Physique Score at 100% body fat. The A/G ratio is android fat % divided by gynoid fat %, from DEXA scans; after a scan the latest ratio is held until the next one. PWV (in m/s) comes from the stored [measurements](06-scans-and-readings.md#measurements) of an import such as Withings: it is averaged per day, filled in between measurements and held after the last one, like the other fields.

Only body fat % is corrected with an offset. Weight is never corrected, nor are hydration, visceral fat index and PWV.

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

- **What:** a ranking of the measurement methods, most accurate first. Page: Settings.
- **Default:** hydrostatic, BodPod, caliper, smart scale, tape, visual AI.
- **Effect:** when several methods have a reading for the same field on a day, the highest-ranked wins.
- **How to change:** drag the rows (or use the up and down buttons); without JavaScript there are rank number inputs. In the API: `PUT /api/v1/users/{id}/settings` with `"method_ranking": ["bodpod", "scale"]`; methods you leave out follow in default order.
- **Gotcha:** a method only wins for fields it actually measured.

## Athlete mode {#athlete-mode}

- **What:** many scales have an athlete setting that changes their estimate. A reading in athlete mode is a different kind of reading from a normal one.
- **Setting:** *Athlete mode by default* in Settings. It presets the checkbox for new readings, is applied to API readings that leave `athlete_mode` out, and to Withings imports. Default: off.
- **Effect:** each reading keeps its own flag. DEXA calibration is kept separately for normal and athlete readings. If the normal and athlete group of one method both have a value on a day, the one matching your default wins.
- **Gotcha:** changing the default does not change stored readings.

## Calibration {#calibration}

The offset is `DEXA - the reading on the scan day`, using the scale's own value that day, not the 7-day average. Every group (method and athlete mode) with a reading of that field on the scan day gets its own offset; several readings of one group on one day are averaged first. A group without a reading on the scan day gets no offset from that scan.

Example: a DEXA scan on 2026-03-01 says body fat 18.0 %, while the scale says 20.0 %. The offset is -2.0 percentage points, so on 2026-03-02 a scale reading of 20.0 % becomes an estimate of 18.0 %.

The *Calibrations in use* card on the estimates page lists each scan's offsets per method and mode. If it says none, add scale readings on the day of a DEXA scan.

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

### Columns {#estimate-columns}

The *Columns* menu above the table shows and hides columns. The choice is remembered per account. Columns added later start out visible.

## Per-day re-import and Strength Level {#resync-day}

With Withings connected, a **↻** button on each row re-imports that one day (see [Re-import one day](04-withings-and-strength-level.md#re-import-one-day)). With Strength Level enabled for you, a **⇪** button sends that day's weight and body fat to Strength Level (see [Strength Level](04-withings-and-strength-level.md#strengthlevel)).
