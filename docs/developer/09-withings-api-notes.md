# Withings API notes

Status: reference. This page records what DexaFix knows about the data the Withings API returns, what
is **documented** by Withings and what we only **observed**, and where DexaFix keeps each piece. It
exists because Withings leaves several fields undocumented that matter for [the Withings
model](07-withings-model-design.md) (which algorithm calculated a value, and on which device).

## Sources and how far to trust them

- **Documented** means it is in Withings' public reference: the OpenAPI description
  (`developer.withings.com/openapi.yaml`) or the page *All available health data* for the Body Scan
  (`developer.withings.com/developer-guide/v3/integration-guide/onsite-mode/data-api/all-available-health-data-body-scan/`).
- **Observed** means we saw it in a real export of one account: 2,132 measure groups from February 2023
  to December 2026, made by a Body+, a Body Scan, a ScanWatch 2, a blood pressure monitor and two phone
  step trackers. One account is not every account: an observation says what happened there, not what
  Withings promises. Counts below are from that export.
- Nothing on this page was confirmed by Withings. Where two readings are possible, both are named.

## What DexaFix asks for

| Call | Used for | Notes |
| --- | --- | --- |
| `POST /v2/oauth2` `action=requesttoken` | linking the account and renewing the tokens | a refresh token works once; the worker hands the new pair to the backend before using it |
| `POST /measure` `action=getmeas` `category=1` | every real measurement | no `meastype` filter, so every single-value type Withings has is returned; paged with `offset` while `more` is set; `category=2` (goals) is never asked for |
| `POST /measure` `action=getmeas` `category=1` `meastypes=229` | the raw skin conductance of the Body Scan | a second request in the same period, merged into the groups of the first by `grpid`. It is extra: when it fails the import goes on without it |
| `POST /v2/user` `action=getdevice` | the devices linked to the account | extra as well; see [Devices](#devices) |
| `POST /v2/heart` `action=list` | the ECG list: classification (`ecg.afib`: 0 negative, 1 positive, 2 inconclusive) and heart rate of each recording | extra; paged with `offset` while `more` is set; kept as measurements with the external id `ecg:<signalid>` |
| `POST /v2/heart` `action=get` `signalid=<id>` | the signal of one ECG (`signal`, `sampling_frequency`, `wearposition`) | extra; only for ids the backend does not hold yet (`known_series` of the job), newest first, at most the option `max_ecg_signals` per import; a signal of more than 20,000 samples is skipped. Kept as a series |
| `POST /v2/measure` `action=getactivity` `data_fields=hr_average,hr_min,hr_max,hr_zone_0..3` | the daily heart rate summary | extra; needs the scope `user.activity`; spans of 190 days; kept as measurements with the external id `activity:<date>`, dated 12:00 of that day |
| `POST /v2/sleep` `action=getsummary` `data_fields=hr_average,hr_min,hr_max,rr_average,rr_min,rr_max` | heart and breathing rate of each night | extra; needs `user.activity`; spans of 190 days; kept as measurements with the external id `sleep:<id>`, dated at the end of the night |
| `POST /v2/measure` `action=getintradayactivity` `data_fields=heart_rate` | the heart rate through a day | extra; needs `user.activity`; one call per calendar day (Withings allows 24 hours), at most the option `intraday_days` back from the end of the period; kept as a series per day (at most 2,000 points, averaged in equal groups when there are more) |

These five calls were written from Withings' API reference and tested against a fake server only:
they have not been run against a real account, so field names and limits are as the reference says,
not as observed.

The scope asked for is `user.metrics,user.info,user.activity`. The scope Withings reports with the
tokens is kept with the connection. A connection made before `user.activity` was asked for, or one
stored before the scope was kept (it is renewed once to learn it), skips the three calls that need
it; the settings page then offers **Reconnect Withings**.

Each extra is its own family of measurements: `meas` (the `getmeas` groups, no colon in the external
id), `ecg`, `activity` and `sleep`. An import says which families it fetched in full, and a day
import removes a stored measurement that Withings no longer returns only when its family is among
them, so a call that failed never costs stored data.

Not fetched, on purpose: steps, calories, workouts and the other activity and sleep fields.

## A measure group

`getmeas` returns groups (`measuregrps`). One weigh-in is one group; a blood pressure reading is one
group; the Body Scan sends its vascular values (pulse wave velocity, vascular age) as a group of
their own a moment after the weigh-in.

| Field | Status | Meaning | Kept by DexaFix |
| --- | --- | --- | --- |
| `grpid` | documented | id of the group | `external_id` of the measurement and the scale reading |
| `date` | documented | when it was measured (Unix time) | `measured_at` |
| `created`, `modified` | documented | when Withings received and last changed it (Unix time) | `raw` only |
| `category` | documented | 1 real measurement, 2 goal | goals are skipped |
| `attrib` | documented | how the group was captured and attributed | `attrib` of the measurement; see below |
| `deviceid`, `hash_deviceid` | documented | hashed id of the device. Always equal in the export | `device.id` |
| `model`, `modelid` | documented | device model name and numeric id; both `null` for 46 groups | `device.model`, `device.model_id` |
| `timezone` | documented | the time zone of the device; `null` in 928 groups | `timezone` |
| `comment` | documented | free text; `null` in every group | `raw` only |
| `is_inconclusive` | observed | only on 23 groups that hold ECG-derived values (13 true, 10 false) | `raw` only |

The device models seen, with their `modelid`: Body Scan 10, Body+ 13, ScanWatch 2 94, Withings Blood
Pressure Monitor V2 42, iOS step tracker 1051, HealthKit step iPhone tracker 1057. Each model came
from one hashed device id. The OpenAPI model list agrees with all of these except one: it gives
Body+ the number 5 and does not list 13. Withings sent 13 with the name Body+ in 681 groups, so a
number is not a safe way to tell the scales apart; DexaFix uses the model name.

### `attrib`

Documented values are not repeated here. In the export: 0 on 1,842 groups (a device measured it), 2 on
7 (typed into the app), 5 on 6 (blood pressure monitor and one without a model), and **8 on 277 Body
Scan groups, which are exactly the groups with pulse wave velocity and vascular age**. 8 is not in the
list Withings documents; our guess is that it marks the vascular sub-measurement of a weigh-in. DexaFix
treats 0 and 8 alike. It skips group attribution 1 (the measurement may belong to another person) and
counts 2 and 4 as typed in.

## A measure

Each group holds `measures`; each measure is one value.

| Field | Status | Meaning |
| --- | --- | --- |
| `value`, `unit` | documented | the real value is `value × 10^unit` (`unit` is an exponent, not a unit of measure) |
| `type` | documented | what was measured, the *meastype*; see [the types](#measure-types) |
| `position` | documented | the body position the value belongs to; see [the positions](#positions) |
| `algo` | observed | the version of the algorithm that calculated the value; see below |
| `fm` | observed | the "fat method": which body-fat calculation was selected for the person. Inferred, see below |
| `algo_params` | observed | settings of the algorithm |
| `apppfmid`, `appliver` | observed | the app that relayed a Bluetooth measurement |

The undocumented fields (`algo`, `fm`, `algo_params`, `apppfmid`, `appliver`) are what DexaFix keeps next
to each value as `meta`. A value that has none of them has no entry in `meta`.

### `algo`: a version number in four bytes

`algo` is a 32-bit number. Read as four bytes, highest first, it is a dotted version:
`218300672 = 0x0D030100 = 13.3.1.0`. `models.AlgoVersion` does this. It is `0` (or absent) for what a
person typed in and for values the server derives (the Body+ sends fat-free mass and fat ratio with no
`algo`). Seen in the export, with the first and last day each was in use:

| Device | Values | Version | First day | Last day |
| --- | --- | --- | --- | --- |
| Body+ | weight, composition | `0.0.0.3` | 2023-02-28 | 2025-07-20 |
| Body Scan | weight, composition, segments, water, BMR | `13.3.0.0` | 2025-07-20 | 2026-01-23 |
| Body Scan | the same | `13.3.1.0` | 2026-01-25 | (still in use) |
| Body Scan | heart rate, AFib result | `1.6.1.2` | 2025-07-20 | 2026-01-23 |
| Body Scan | heart rate, AFib result | `1.6.3.0` | 2026-01-25 | (still in use) |
| ScanWatch 2 | heart rate | `1.2.4.1`, `1.6.3.0` | 2023-10-21 | 2026-07-25 |
| ScanWatch 2 | heart rate (earlier) | `17.1.0.1` to `17.1.0.5` | 2023-10-21 | 2025-02-28 |
| ScanWatch 2, step trackers | VO2 max | `0.0.235.42` | 2023-10-25 | 2026-05-26 |

Two things follow. The Body Scan's body-composition algorithm changed once, between 2026-01-23 and
2026-01-25, and its heart-rate algorithm changed on the same days, so a firmware update is the likely
cause. The Body+ never changed its algorithm in the two and a half years it was used. A formula change
that the statistics of [the Withings model](07-withings-model-design.md) find can therefore be
checked against the version, and a version change can be taken as a boundary without any statistics.
Whether a version change changes the *numbers* is a question for that model.

### `fm`

`fm` names the body-fat calculation ("fat method") selected for the person. DexaFix keeps the number
with each value and names it (`models.FatMethodOf`, `fat_method` beside `fm` in the JSON):

| `fm` (low seven bits) | `fat_method` | Calculation |
| --- | --- | --- |
| 0, 1, 2, 6 | `none` | no body fat is calculated |
| 3 | `standard` | the standard one |
| 4 | `athlete` | the athlete one |
| 5 | `standard_plus_5` | standard plus 5 percentage points |
| 7, 8, 127 | `standard` | the firmware treats them as 3 |
| anything else | (none) | unknown |

The top bit changes nothing: 131 is 3.

**What DexaFix does with it.** The athlete mode of an imported reading (`withings` and `yow`) follows
`fm`: 4 is athlete mode, 3 and 5 are not; 0, an unknown number or no `fm` leave your default. A mode a
person gave (`athlete_set`) is never replaced. It is worked out when a reading is read as well as when
it is stored, so readings stored before follow it too, without a migration. The estimates and the
[Withings model](07-withings-model-design.md#athlete-mode) keep 4 and 5 apart from 3.

**The lag.** A change of athlete mode takes time to reach the values, so readings around a change can
carry the new `fm` while their values were still calculated the old way. DexaFix takes `fm` as it is
and assumes no delay, because nothing shows how long it is. Such readings count in the new group.

**Where this comes from, and how sure it is.**

- The table is a reading of the **WS-50 stock firmware** (v1721) by a YourOwnWeigh contributor
  ([pull request 70, comment](https://github.com/TomAnthony/YourOwnWeigh/pull/70#issuecomment-7956015256)).
  The names are the contributor's. Only 3 and 131 were confirmed on hardware.
- YourOwnWeigh ([`server/ts/body_type.ts`](https://github.com/TomAnthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/body_type.ts))
  offers 3 and 4 as the body types "Standard" and "Athlete" of a person on a Body+ or Body Cardio, and
  reads a roster copied from Withings with `fm` 4 as an athlete. So this is the athlete mode.
- That the **cloud API's** `fm` is this same code is **confirmed by the user of DexaFix** (2026-12-23).
  The name and the values (0, 3, 4, 131) agree, and in the export every reading with `fm` 0 was a
  weight without body composition. The few readings with `fm` 4 (one day on a Body+) had body fat
  values like the days around them, which the user explains by the setting taking time to be applied.
- It is the *selected* method, not proof of a formula. Blood pressure and heart rate values carry it
  too, and a Body Scan (WBS13) does not choose its own calculation by `fm`
  ([YOW's notes](https://github.com/TomAnthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/firmware/wbs13/v1311/BODY_COMPOSITION.md)).
- The login reply's `ind.fm` is something else, a feature mask of the device. It is not decoded.

Seen on weight and composition values, by device and year:

| Device | 2023 | 2024 | 2025 | 2026 |
| --- | --- | --- | --- | --- |
| Body+ | 3 (240), 4 (8) | 0 (3), 3 (144), 131 (151) | 0 (7), 131 (128) | none |
| Body Scan | none | none | 131 (82) | 0 (4), 3 (30), 131 (190) |

It does not follow how the measurement reached Withings: the delay between measuring and receiving it
(`created − date`) is the same for 3 and for 131. See also
[Withings algorithm findings](10-withings-algorithm.md#what-changed-with-the-algorithm-version-and-with-fm).

A reading imported before DexaFix kept `meta`, whose raw group was not kept either, has no `fm`; it
stays unknown. Every other stored reading gets `fat_method` from its stored `fm` without a migration.

A scale on YourOwnWeigh firmware does not send `fm` with an upload. For a Body+ and a Body Cardio
DexaFix records, on a weigh-in with body composition of a known person, the `fm` the scale had for that
person when it weighed. The scale measures before it asks for the roster, so DexaFix notes when each
session reply brought a new value and labels only weigh-ins measured after that with it. An older one
gets the previous value, or none when DexaFix never sent one. A group that is sent again keeps its label.

### `algo_params`

Only seen as `{"1": 0}`, on heart rate (type 11) and AFib result (type 130) values of the Body Scan and
the ScanWatch, together with an `algo` of `1.x.x.x`. The meaning of the key is unknown.

### `apppfmid` and `appliver`

On values that reached Withings through the phone app: `apppfmid` is 9 in every case (the iOS app),
and `appliver` is the build of the app. The builds rise with time: 1701 in October 2023, 1831 in
October 2023, 2091 in March 2024, 2281 in February 2025, 2651 in April 2025, 2871 in September 2025,
3201 in November 2026 and 3411 in January 2026 (and again from May to July 2026 on a different device),
so the builds come from different phones at different times, not one app history. The iOS step tracker
reports `appliver` 6040100. Wi-Fi uploads carry neither field. They are kept, because a Bluetooth
measurement may come with other processing than a Wi-Fi one.

## Positions

Documented values of `position`: 0 right wrist, 1 left wrist, 2 right arm, 3 left arm, 4 right foot, 5
left foot, 6 between the legs, 8 left part of the body, 9 right part of the body, 10 left leg, 11 right
leg, 12 torso, 13 left hand, 14 right hand, 15 and 16 cardiovascular areas. DexaFix names positions 0
to 14 (except 7).

**Position 7 is not documented.** It is on every whole-body value of the Body Scan (types 5, 8, 76, 77,
88, 168, 169, 170, 226, 227: 3,000 of 3,000 values) and never on a segment. The Body+ sends the same
types without any position. Its meaning is unknown. DexaFix does not put it in the key, because the value is the whole body anyway; it keeps it
as `position` of the value's `meta`.

The segmental types (173 fat-free mass, 174 fat mass, 175 muscle mass) come once per segment. The
Body Scan sends positions 2, 3, 10, 11 and 12 (both arms, both legs, the trunk). Averages over the
export for fat-free mass: right arm 3.36 kg, left arm 3.33 kg, left leg 9.88 kg, right leg 10.2 kg,
trunk 32.32 kg, which are plausible for those parts. The five add up to the whole-body value within
rounding (62.16 kg against 62.16 kg in the first weigh-in checked). So 2 is the right arm, 3 the left
arm, 10 the left leg, 11 the right leg and 12 the trunk, as documented, and DexaFix keeps them under
`fat_free_mass_right_arm_kg`, `fat_mass_trunk_kg` and so on. A position without a name keeps
`_segment_p<n>`.

## Measure types

The key and label of each type are in `pkg/models/measuretypes.go`. A type that Withings returns and
that has no name there is kept under `withings_type_<code>` with its value as sent, so nothing is lost.

Types the export contained: 1, 4, 5, 6, 8, 9, 10, 11, 54, 76, 77, 88, 91, 123, 130, 135, 136, 137,
138, 155, 158, 159, 167, 168, 169, 170, 173, 174, 175, 226 and 227. Notes on the ones that need them:

| Type | Key | Status | Notes |
| --- | --- | --- | --- |
| 158, 159 | `nerve_health_score_left_foot`, `nerve_health_score_right_foot` | documented on the Body Scan page, absent from the OpenAPI list | the nerve health score of one foot. 290 groups. Range 18 to 99 |
| 167 | `nerve_health_score_feet` | documented | the OpenAPI list says "Nerve Health Score Conductance 2 electrodes Feet", the Body Scan page says the highest score of the two feet. **In the export it is neither the larger of 158 and 159 nor their mean exactly**: it is on average 0.29 above the mean, with a spread of 1.5, and below the larger of the two by 2.2 on average. Treat it as its own value |
| 229 | `electrochemical_skin_conductance` | documented | the raw conductance behind the nerve health scores. **Not returned by `getmeas` without a type filter in the export** (none of 2,132 groups). DexaFix therefore asks for it by type in a second request (`meastypes=229`). Whether Withings returns anything for it to this application is not known yet: the request is harmless when it returns nothing |
| 130 | `afib_result` | documented | the documented result is 0 negative, 1 positive, 2 inconclusive. **The export shows other codes**: 9 (165 times), 10 (124), 0 (14), 2 (4), 7 (2), 5 (1) and -2 (2), on the Body Scan (289 groups), the ScanWatch 2 (21) and two groups without a model. So the list is not complete; keep the number |

  A **WBS08 on YOW firmware** sends the result separately, through `/measure action=store` rather than a `measuregrps` list, and its codes depend on the algorithm version the person's features select (older `0x01060300`: 0, 1, 5, 8, -2; newer `0x01020401`: 6, 7, 9, 10, 11, 12, 2, 5). Keep the number, `algo` and `algo_params` as sent; the traced code tables are in [the WBS08 ECG trace](../research/firmware-analysis/wbs08/3201/17-ecg-signal-protocol.md).
| 135 to 138 | `qrs_interval`, `pr_interval`, `qt_interval`, `qtc_interval` | documented | ECG intervals; Withings does not give the unit (milliseconds is the convention). 16 groups |
| 91, 155 | `pulse_wave_velocity_m_s`, `vascular_age` | documented | arrive as their own group beside the weigh-in on the Body Scan (`attrib` 8) |
| 226, 227 | `basal_metabolic_rate`, `metabolic_age` | documented | calculated; the BMR has no unit in the API |
| 168, 169 | `extracellular_water_kg`, `intracellular_water_kg` | documented | with the total (77) they are the nearest thing to the impedance the cloud API gives (a WBS13 on YOW firmware sends the impedance itself: 177, 178, 189, the phases 201 to 203 and the status 207) |
| 123 | `vo2_max_ml_min_kg` | documented | from the ScanWatch and the phone trackers; 16 groups |

## Devices

`getdevice` (documented) returns the devices linked to the account now: `type` (Scale, Activity
Tracker, Blood Pressure Monitor, ...), `model` and `model_id`, `battery` (high above 75 %, medium above
30 %, else low), `deviceid` and `hash_deviceid`, `timezone`, and `first_session_date` and
`last_session_date` (when the device first and last connected). `fw` (firmware) is documented for
advanced partners only, so an ordinary application probably gets none; DexaFix keeps it when it comes.

`getdevice` needs the OAuth scope `user.info`. The Withings reference does not name the scope for
this call; third-party descriptions say `user.info`, so DexaFix asks for `user.metrics,user.info`
when an account is linked. An account linked before that has only `user.metrics`: the request fails,
the import goes on, and the devices appear after the account is linked again. This has not been
tried against a live account yet.

DexaFix keeps the devices in the body service (`models.Device`, table `devices`). A measurement
points to its device by `hash_deviceid`, which is `device.id` of the measurement and `external_id` of
the device, so the two can be joined. Withings lists only linked devices: a device that was unlinked
stays, with the date of the last import that listed it.

### A guess at the firmware

Without `fw`, the versions in the values are the best hint at the firmware. A firmware update changes
several algorithms at once (the Body Scan's body composition went from 13.3.0.0 to 13.3.1.0 and its
heart rate from 1.6.1.2 to 1.6.3.0 within days), so DexaFix calls a stretch in which every algorithm
of a device kept its version a firmware guess (`models.FirmwareGuess`, `pkg/backend/body/versions.go`).
A change of a version starts a new stretch, unless the stretch began less than 72 hours before (the
groups of one update arrive in their own order); an algorithm seen for the first time joins the
current stretch.

**Versions are per device type.** The same number on two types of device is a coincidence: the Body
Scan and the ScanWatch 2 both report a heart rate algorithm 1.6.3.0. DexaFix therefore follows the
versions per device (a user's page) and per model of device (the administrator's page), and never
compares them across models. A device is named by its model and its number, "Body+ (13)".

The guess is shown on the Withings details page of a user who has it switched on. Administrators
have a hidden research page, `/admin/withings-versions`, that sums the versions of all users per
model of device. Nothing links to it, and it names no user.

## Open questions

- How long after a change of athlete mode the values follow the new formula. Nothing we have shows it.
- Whether `attrib` 8 means "vascular sub-measurement" or something else.
- What position 7 means on whole-body values.
- Why `getmeas` does not return type 229 for this account, and whether it appears when asked for by
  type (`meastypes=229`).
- Whether `algo_params` ever holds anything else.
- What the `afib_result` codes 9 and 10 mean, and whether `getdevice` answers for an ordinary
  application (and whether it reports firmware).

Each of these is answered by more data, not by more code: when you have an answer, change this page
and the label that depends on it.
