# DEXA scans and scale readings

## DEXA scans {#dexa-page}

Page: `/u/{id}/dexa` lists your scans; add one at `/u/{id}/add/dexa` (**+ Add data**). A DEXA scan is your reference. A scan needs a date and at least one measurement. Numbers may use a decimal comma. Every field is optional.

| Field | JSON key | Unit | Meaning |
| --- | --- | --- | --- |
| Date | `measured_at` | date | Required, from 1900-01-01 to tomorrow. In the API an RFC 3339 timestamp; its date in your time zone is used. Scans are matched to scale readings by the reading's day in your time zone. |
| Time | `taken_at` | your time zone | Optional. When the scan was done. With a time, the scan is compared with the weigh-in nearest to it (within 3 hours); without one, with the first weigh-in of the day. Weigh yourself just before the scan. In the API an RFC 3339 timestamp that falls on the scan's date. |
| Facility, scanner | `facility`, `scanner` | text | Optional, up to 100 characters each: where the scan was done and on which machine. Only recorded for now; a change of scanner can look like a change of your body. |
| Fasted | `fasted` | yes, no, unknown | Optional. |
| Loading | `loaded_last_day` | checkbox | Optional: exercise or carbohydrate loading in the 24 hours before the scan. |
| Phase | `phase` | list | Optional: `fasting`, `psmf` (a protein-sparing modified fast) or `steroid_bulk`. Empty is the usual phase. |
| Weight | `weight_kg` | kg | Total body weight. Used as the estimate on the scan day but never corrected. |
| Body fat | `fat_ratio_pct` | % | Body fat percentage. Calibrates the scale's body fat %. If left out but fat mass and weight are known, it is calculated as fat mass / weight x 100. |
| Fat mass | `fat_mass_kg` | kg | Total fat mass. |
| Fat-free mass | `fat_free_mass_kg` | kg | Weight minus fat mass (includes bone). |
| Lean mass | `lean_mass_kg` | kg | Fat-free mass minus bone mass (lean soft tissue). |
| Bone mass (BMC) | `bone_mass_kg` | kg | Bone mineral content. Replaces the scale's bone mass in the estimates. |
| Visceral fat (VAT) | `visceral_fat_mass_kg` | kg | Visceral adipose tissue mass. Stored and exported; it is not used in estimates, because scale visceral fat is an index, not a mass. |
| BMD | `bmd_g_cm2` | g/cm² | Bone mineral density. |
| T-score | `t_score` | standard deviations | Bone density compared with a healthy young adult. |
| Z-score | `z_score` | standard deviations | Bone density compared with people of your age and sex. |
| Android fat | `android_fat_pct` | % | Fat percentage of the android (abdominal) region. |
| Gynoid fat | `gynoid_fat_pct` | % | Fat percentage of the gynoid (hip) region. With android fat it gives the A/G ratio. |
| Android fat mass | `android_fat_mass_kg` | kg | Fat mass of the android region, as the DEXA report lists it. Stored and exported; not used in estimates. |
| Gynoid fat mass | `gynoid_fat_mass_kg` | kg | Fat mass of the gynoid region, as the DEXA report lists it. Stored and exported; not used in estimates. |
| Notes | `notes` | text | Up to 500 characters. |

If a scan has the android or gynoid fat % and a weight but no fat mass for that region, the scan list and the export show an estimate of it, marked `android_fat_mass_estimated` or `gynoid_fat_mass_estimated` in the API. It is weight x region share x fat %, where the share is how much the region weighs compared with your body weight, taken from your own scans that have both the mass and the %. Until one of your scans has the masses, nothing is estimated. The estimate is never saved; enter the real value from your report to replace it.

A scan only calibrates the scale when the scale has a reading of the same kind on the same day. It is compared with your first reading of that day after 04:00, or, when you gave the time of the scan, with the reading nearest to it (within 3 hours). Add your scale readings for the scan day (see [Calibration](03-estimates.md#calibration)). Deleting a scan removes its calibration.

### Gray values (calculated while typing) {#auto-fill}

While you fill in a form, an empty field shows a gray value when it can be calculated from what you typed. Weight, body fat %, fat mass and fat-free mass calculate from each other: any two give the rest. On the DEXA form, lean mass + bone mass gives fat-free mass. A typed value is never replaced. Gray values are saved with the form unless you type something else. This needs JavaScript; without it the fields stay empty.

## Scale readings {#scale-page}

Page: `/u/{id}/scale` lists your readings; add one at `/u/{id}/add/reading` (**+ Add data**). A reading is one measurement from a scale or another method. The times are in your [time zone](01-using-the-app.md#time-zone). The page shows 100 readings per page, newest first, with **Older** and **Newer** links. The links use the query parameter `before`, a cursor that marks where the next page starts.

| Field | JSON key | Unit | Meaning |
| --- | --- | --- | --- |
| Date & time | `measured_at` | your time zone | Required, from 1900-01-01 to tomorrow. Of several readings on one day (in your time zone) the first one after 04:00 is used per method. The API takes an RFC 3339 timestamp. |
| Method | `method` | see below | Default `scale`. |
| Athlete mode | `athlete_mode` | yes/no | Defaults to your Settings default when left out in the API. |
| Fasted, loading, phase | `fasted`, `loaded_last_day`, `phase` | yes/no/unknown, checkbox, list | Optional conditions of the weigh-in, as for a scan above. They change the water and glycogen a scale reads. They are recorded and shown next to the reading, and not used in the estimates yet. |
| Weight | `weight_kg` | kg | |
| Body fat | `fat_ratio_pct` | % | |
| Fat mass | `fat_mass_kg` | kg | |
| Fat-free mass | `fat_free_mass_kg` | kg | |
| Muscle mass | `muscle_mass_kg` | kg | Stored; estimates use fat-free and lean mass instead. |
| Hydration | `hydration_kg` | kg | Body water. Never corrected. |
| Bone mass | `bone_mass_kg` | kg | Calculated by the scale from fat-free mass; replaced by DEXA bone mass in the estimates. |
| Visceral fat | `visceral_fat_index` | index | The scale's unitless index. Never corrected. |
| Notes | `notes` | text | Up to 500 characters. |
| Source | `source` | text | Where the reading came from: `manual` (default), `withings`, `yow` (a [YOW scale](07-yow-scales.md), shown as `YOW scale`; reserved, the API refuses it) or any text you send by API. |
| External id | `external_id` | text | Your own stable id. Readings with an external id are upserted on (source, external id), so repeated imports do not duplicate. |

The gray calculated values (see [above](#auto-fill)) work on this form too. Deleting a reading cannot be undone.

### Measurement method {#measurement-method}

Each reading records how it was measured. The key goes in the API `method` field.

| Key | Label | Default rank |
| --- | --- | --- |
| `hydrostatic` | Hydrostatic weighing | 1 (most accurate) |
| `bodpod` | BodPod | 2 |
| `caliper` | Skinfold caliper | 3 |
| `scale` | Smart scale (Withings, manual) | 4 |
| `tape` | Tape / Navy formula | 5 |
| `visual-ai` | Visual AI | 6 |
| `manual-entry` | Typed into an app (unknown method) | 7 (least trusted) |

Readings of different methods are never mixed: each method (and athlete mode) is calibrated against DEXA on its own. See [Method accuracy](03-estimates.md#method-accuracy). A re-import never changes the method or athlete mode of a stored reading. A Withings import marks values that were typed into the Withings app (instead of measured by the scale) as `manual-entry`, so they do not distort the scale's own calibration; rank or ignore that method as you see fit.

### Athlete mode on a reading {#scale-athlete}

Tick **Athlete mode** when the scale was set to its athlete setting (which changes how it estimates fat). The box starts out as your default from Settings. See [Athlete mode](03-estimates.md#athlete-mode) for the effect.

## Measurements {#measurements}

A measurement is everything one device measured at one moment, as an integration such as Withings returns it. It is kept next to the scale readings. It does not change the estimates, except that a pulse wave velocity becomes the estimated field PWV (see [Estimates](03-estimates.md)). Each measurement has a kind: `blood_pressure` when it holds a systolic or diastolic value, `temperature` when it holds a temperature, `scale` when it holds body composition values (a weigh-in also holds values such as pulse wave velocity), and `other` for the rest, for example a standalone ECG interval. Measurements come from imports only: you cannot add one by hand, but you can delete one.

The values are in real units under fixed keys:

| Key | Unit |
| --- | --- |
| `systolic_bp_mmhg`, `diastolic_bp_mmhg` | mmHg |
| `heart_pulse_bpm` | bpm |
| `ecg_afib_class` (0 negative, 1 positive, 2 inconclusive), `ecg_heart_rate_bpm` | the ECG result, without a unit; bpm |
| `activity_hr_average_bpm`, `activity_hr_min_bpm`, `activity_hr_max_bpm` | bpm, per day |
| `activity_hr_zone_0_s` to `activity_hr_zone_3_s` | seconds in each heart rate zone, per day |
| `sleep_hr_average_bpm`, `sleep_hr_min_bpm`, `sleep_hr_max_bpm` | bpm, per night |
| `sleep_rr_average`, `sleep_rr_min`, `sleep_rr_max` | breaths per minute, per night |
| `temperature_c`, `body_temperature_c`, `skin_temperature_c` | °C |
| `pulse_wave_velocity_m_s` | m/s |
| `vo2_max_ml_min_kg` | ml/min/kg |
| `extracellular_water_kg`, `intracellular_water_kg` | kg |
| `fat_free_mass_<part>_kg`, `fat_mass_<part>_kg`, `muscle_mass_<part>_kg` | kg, for the body part `right_arm`, `left_arm`, `left_leg`, `right_leg` or `trunk` (and `right_wrist`, `left_wrist`, `right_foot`, `left_foot`, `between_legs`, `left_side`, `right_side`, `left_hand`, `right_hand`); a position Withings gives no name is `<type>_segment_p<n>` |
| `nerve_health_score_left_foot`, `nerve_health_score_right_foot`, `nerve_health_score_feet` | without a unit |
| `spo2_pct`, `spo2_meter_pct` (pulse oximeter) | % |
| `heart_pulse_meter_bpm` (pulse oximeter) | bpm |
| `blood_glucose_mg_dl` | mg/dL |
| `urine_ph`, `urine_specific_gravity`, `urine_calcium_creatinine_ratio` | without a unit |
| `urine_nitrites_umol_l` | µmol/L |
| `urine_ketones_mmol_l`, `urine_vitamin_c_mmol_l`, `urine_calcium_mmol_l`, `urine_creatinine_mmol_l` | mmol/L |
| `withings_type_<code>` | a type Withings returned that has no name here, as Withings sent it |
| `vascular_age`, `metabolic_age`, `afib_result`, `afib_ppg_result`, `qrs_interval`, `pr_interval`, `qt_interval`, `qtc_interval`, `nerve_response_score`, `electrochemical_skin_conductance`, `basal_metabolic_rate` | as Withings reports them, without a unit |

The body composition keys of the scale readings (`weight_kg`, `fat_ratio_pct`, ...) are kept too. The `raw` field holds the group as Withings sent it, with every field, including the ones Withings does not document. Next to each value DexaFix keeps what Withings says about it (`meta`: the version of the algorithm that calculated it, the `fm` flag, the body position) and the `device` that made it. All of this is described in [Withings API notes](../developer/09-withings-api-notes.md).

### Heart {#heart-page}

Page: `/u/{id}/heart`. One card for each kind of value, newest first, 100 per page with **Older** and **Newer** links. A list holds every measurement that has one of its values, whatever kind the measurement is, so a value that arrives together with a weigh-in (pulse wave velocity, the pulse) is listed here too. The times are in your [time zone](01-using-the-app.md#time-zone).

| List | Values |
| --- | --- |
| Blood pressure | systolic and diastolic pressure (mmHg) and the pulse measured with them (bpm) |
| Heart rate | the pulse of a weigh-in or a watch (bpm); the pulse of a blood pressure reading is in its own list above |
| Heart rate through the day | the average, lowest and highest heart rate of each day (bpm) and the seconds in each of the four heart rate zones |
| Pulse wave velocity | pulse wave velocity (m/s) and vascular age |
| ECG and atrial fibrillation | the AFib results (negative, positive or inconclusive), the heart rate during an ECG and the QRS, PR, QT and QTc intervals |
| Blood oxygen | SpO2 (%), SpO2 from a pulse oximeter (%) and the oximeter's pulse (bpm) |
| Fitness | VO2 max (ml/min/kg) |

Heart rate through the day needs Withings' `user.activity` permission. If Add data says
that Withings was connected before heart data was asked for, use **Reconnect Withings** there; nothing
you imported is lost.

**Delete** removes one entry and cannot be undone; a later import of the same day brings it back. A value that came with a weigh-in has no **Delete** here: it belongs to the [scale](#scale-page) reading and goes with it. The old address `/u/{id}/blood-pressure` moves to this page.

#### Graphs {#heart-graphs}

Each card starts with a graph for each metric in it (blood pressure with its two values, the
pulse, the heart rate through the day, the time in the heart rate zones, pulse wave
velocity, vascular age, the ECG heart rate and intervals, blood oxygen, VO2 max). A graph shows the
mean of each day with a point at each day that has a value, and joins days that are at most two weeks
apart. Hover over a point for its value. The links **30d**, **90d**, **1y** and **All** at the top
set the range of all the graphs, counted back from the newest value of each. A metric with values on
fewer than two days has no graph. The AFib result is a category and has none.

#### ECG recordings {#heart-ecg}

Below the lists, **ECG recordings** lists every recording with its result, heart rate and length.
**View trace** draws it the way an ECG is printed: strips of five seconds, on a grid whose large box
is 0.2 seconds. The height is scaled to the recording, so the boxes tell time only, not millivolts.
**Delete** removes one recording; a later import fetches it again.

#### Continuous heart rate {#heart-day}

The last card draws the heart rate through one day against the time of day, the newest day with data
first. Use **Previous day**, **Next day** or the date field to look at another day. How many days
back an import fetches is an administrator's setting
([workers](../admin/07-workers.md#withings-options)).

### Sleep {#sleep-page}

Page: `/u/{id}/sleep`. Works like the Heart page, with graphs above its lists:

| List | Values |
| --- | --- |
| Heart rate in sleep | the average, lowest and highest heart rate of each night (bpm) |
| Breathing rate in sleep | the average, lowest and highest breathing rate of each night (breaths per minute) |

Both need Withings' `user.activity` permission. While there is nothing to show, the page links to
[Add data](01-using-the-app.md#add-data). DexaFix does not import sleep stages or duration from
Withings.

When nights arrive from a Withings Sleep mat (WSM02) of your household, the page starts with your
mats: each mat shows the current bed state (away, in bed awake, falling asleep or asleep, from the
newest synced minutes or a sleep-state push), and the last completed night with its scores, a
gap-aware hypnogram and timeline charts. With two mats in a household, a shared-bed card shows
"Anyone in bed" and "Both in bed" using only the mats mapped to you; a mat you cannot see is not
assumed occupied or empty. Below that is **Sleep mat nights**: the nights of the last 7, 14 or 30
days with their duration, stages, the two scores and the source label (`Sleep mat (label)`). Choose **View** for the detail of one night: the stage
timeline, charts of heart rate, breathing rate, heart rate variability, snoring, AFib probability,
pressure and the other values the mat sent, the summary of the night, a JSON download of the
night and the raw values in a collapsible section. The charts leave a gap where minutes are missing or a value is outside the
usable range, and the raw sentinels are listed as the mat sent them. The scores are DexaFix's own
simple summaries, not Withings' score. Everything on the page is device data, not a medical
diagnosis, and sleep data is not used in the DEXA calibration or the Withings model. The detail of a
night is yours alone; in a household, owners see the mat's device settings, sleeper mappings and
only the metadata of unassigned nights, and assign them to a member whose sleeper mapping covers
them.

When **Record snoring clips** is turned on for a Sleep mat (an owner can do it on the household page,
an administrator on the Sleep devices page), short bedroom audio clips the mat records appear on
your Sleep page and on a night's detail with a player and a download link. Clips can contain
speech. They are stored encrypted in the body service, kept for 7 days, and visible only to you. A
clip outside your sleeper mapping stays unassigned until an owner assigns it with that night.

### Wellbeing {#general-page}

Page: `/u/{id}/wellbeing`. Works like the Heart page, with graphs above its lists:

| List | Values |
| --- | --- |
| Temperature | body temperature, skin temperature and the other temperature Withings reports, in °C |
| Nerve health | the nerve health scores of the left foot, the right foot and both feet, the nerve response score and the electrochemical skin conductance, as Withings reports them, without a unit |

The old addresses `/u/{id}/general` and `/u/{id}/temperature` move to this page.

### Other measurements

Page: `/u/{id}/other`. Lists the measurements of kind `other`: everything Withings sent that is not a
scale reading, blood pressure or temperature, and that no section of the Heart, Sleep or Wellbeing page shows
(a measurement whose values are all shown by a list of one of these pages, such as pulse wave
velocity, ECG, heart rate, VO2 max, breathing rate or nerve health values, is left out). Each row shows every value under its key with its
unit. The page exists only while the [Withings details](04-withings-and-strength-level.md#withings-details)
are allowed for you and switched on; otherwise the page and its tab are not found. It works like the
blood pressure page, with **Delete** for each row.
