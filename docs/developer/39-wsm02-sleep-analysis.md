# WSM02 sleep analysis

Status: **written and tested on synthetic nights only. The Sleep dashboard, night detail and current bed state call it for a person's own nights; no mat was used to check it.**

The Go package `pkg/sleepnight` turns the minutes of a Withings Sleep mat (WSM02) into nights and naps, two scores and the current bed state. It is pure (standard library only, no clock, no storage) and has its own input type, `Minute`. It is part of the [WSM02 plan](37-wsm02-sleep-plan.md). Nothing it returns is a diagnosis, and sleep data stays out of the DEXA calibration and the Withings model.

## What is assumed {#wsm02-analysis-assumptions}

None of this was verified on a mat. The stage codes, the ranges and the timing come from reading [OpenThings](https://github.com/nphil/openthings) (MIT) at commit `8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114` and the [6201 image analysis](../research/firmware-analysis/wsm02/6201/05-network-protocol.md).

| Item | Assumption |
| --- | --- |
| Stage | 0 awake, 1 light, 2 deep, 3 REM, 15 nobody on the mat. A minute without a stage, or with another code, is treated as no data. |
| `still_awake` | 1 means the mat does not yet consider the sleeper asleep. It only affects the bed state, not the durations. |
| Heart and breathing rate | Tenths per minute. Used from 35 to 150 beats and from 6 to 40 breaths. |
| RMSSD and SDNN | Milliseconds, used from 5 to 250. A minute with `hrv_quality_score` 0 or less is not used. |
| Snoring | A value above 0 is a minute with snoring. |
| AHI, breathing probability, movement | Negative values are missing. The units are unknown; the values are shown as sent. |
| AFib probability | 0 to 100, counted for minutes asleep only; anything else is missing. 50 or more counts as high. |
| Timing | A sleeping mat syncs about every half hour and releases minutes late. |

Pressure is accepted but not used.

## Nights and naps

Minutes are ordered and cut to whole minutes. Of two rows for one minute the later one in the input wins, so give the CSV rows after the live ones.

- A **gap** is unknown time. It is never counted as awake or as an empty bed.
- Occupied minutes no more than 30 minutes apart belong to one stay. An empty mat (stage 15) never starts one.
- Two stays are one session if the break is at most 3 hours, both together last at most 14 hours, the earlier part has less than 4 hours of sleep, and either the break is at most 45 minutes or both parts have sleep. So a nap after a full night stays a nap, and sitting on the bed in the evening does not start the night.
- A session with at least 3 hours asleep is a `night`, with less sleep a `nap`, with none `rest`. A night that is still going on reads as a nap until it reaches 3 hours.

## Per session

- **In bed** is awake plus asleep. **Out of bed** is empty-mat time between the first and last occupied minute. **Unknown** is time without data.
- **Sleep onset** is the start of the first 10 minutes asleep in a row, or the first minute asleep if there is no such run. **Final wake** is the end of the last minute asleep.
- **Time to sleep** (start to onset) and **time to wake up** (final wake to end) are left out when more than 5 minutes of that stretch are unknown.
- **Interruptions** are the separate times awake or out of bed between onset and final wake.
- Vitals are the minimum, average and maximum of the occupied minutes with a usable value.

## The scores {#wsm02-analysis-scores}

Both are DexaFix's own simple formulas from 0 to 100, not Withings' score and not OpenThings'. They were not tuned or validated on real nights. Each is the weighted mean of the parts that have data.

There is no score ("not a night") for a nap or rest, and none ("not enough data") when less than 80 % of the session is known.

### Sleep score

| Part | Weight | 100 | 0 |
| --- | ---: | --- | --- |
| `duration` | 40 | 7.5 hours asleep | no sleep; linear |
| `depth` | 20 | 3 hours of deep and REM together | none; linear |
| `continuity` | 25 | no interruption | minus 8 for each interruption and 1 for each minute awake after onset |
| `time_to_sleep` | 15 | up to 20 minutes | 60 minutes or more; linear. Left out when unknown. |

### Recovery score

| Part | Weight | Formula |
| --- | ---: | --- |
| `variability` | 35 | average RMSSD: 0 at 15 ms, 100 at 70 ms. Needs 30 minutes with a value. |
| `heart_settling` | 30 | how far the lowest 30-reading average asleep lies below the average of the first 30 readings in bed; 10 % or more is 100. Needs 60 minutes asleep with a heart rate. |
| `breathing` | 20 | 100 minus 4 times the average AHI, minus the percentage of time in bed with snoring. Left out without AHI. |
| `restfulness` | 15 | 100 minus 3 times the percentage of time awake or out of bed. |

Without `variability` and `heart_settling` there is no Recovery score.

## Bed state

`CurrentState(minutes, now)` returns a state and the first minute it rests on. Minutes more than 5 minutes after `now` are ignored.

| State | When the newest minute |
| --- | --- |
| `away` | is an empty mat |
| `in_bed_awake` | has stage 0 |
| `falling_asleep` | has a sleep stage but `still_awake` 1, or ends fewer than 5 such minutes in a row |
| `asleep` | ends at least 5 minutes in a row with a sleep stage |
| `unknown` | does not exist, or is older than 45 minutes (20 for an empty mat) |

Because minutes arrive late, the state lags behind the bed. When the sleep-state push is available (OpenThings' `/v2/event` types 75, 76 and 77) and is newer than the minutes, the dashboard uses that stored state instead; the same age limits apply.
