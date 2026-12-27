# 04 — Sensor acquisition and sleep algorithm

This is the measurement subsystem of a **sleep sensor mat**. There is **no scale
measurement here** (no load cell, no bio-impedance weight) — see
`10-absent-subsystems.md`. All strings below are observed; the flow is inferred.

## Pneumatic pressure sensor (observed)

The mat uses an air bladder whose pressure is read while a **pump** and **valve**
set the working point:

- `CASE 0 : … CMD_pump : %d, CMD_valve : %d, EMPTYING`
- `CASE 1/2/3 : … PUMPING`

so there is a small state machine cycling EMPTY → PUMP → measure. Pressure
calibration is stored and applied:

- `[PRESSURE] wsm_p_cal.AnOffset[%d] = %d` — per-channel analog offsets.
- `err wsm_p_cal_load` — calibration load from flash.
- `ADC calib failed` — ADC self-calibration.

## Signals derived (observed)

The raw pressure stream is decomposed into three bands, each with its own gain:

- **movement** `p_mvt` (also expressed in mmHg: `p_mvt_mmHg(*100)`),
- **respiration** `p_resp` (gain `gain_resp`, "number of respiration gain to set
  (see array in board_wsm01.c)"),
- **snoring** `p_snoring` (gain `gain_snoring`; `[GAIN] snoring`,
  `[MAIN] Setting Snore Bridge Gain to <%d>`).

Developer/console acquisition commands (observed, in the UART console):

```
get_raw        <nb_pt> <gain_resp> <gain_snoring> <power_sensor>
get_raw_malloc <nb_pt> <gain_resp> <gain_snoring> <power_sensor> <nb_cycle_counter>
get_raw_math   <nb_s> <time_to_wait>
get_mean       <nb_pt> <power_sensor>
```

Column headers dumped by these: `idx,p_mvt,p_resp,p_snoring` and
`idx:p_mvt,p_mvt_mmHg(*100),p_resp,p_snoring`.

## Heart rate / respiration rate and sleep staging (observed)

Heart rate (HR) and respiration rate (RR) are extracted (ballistocardiography-style
from the same pressure signal) in a dedicated task: `[HANDLE_RR_HR] Leaving RR HR
task event`.

The computed per-epoch record is the Withings **VASISTAS** structure. Its field
order is spelled out verbatim at VA ≈ `0x37xxx` / referenced near `0x2ECEC`
("Computing Vasistas"):

```
start_time : presence : sleep_stage : hr_median : rr_median :
hr_certitude/rr_certitude : hr_asdnn/rr_asdnn : hr_pnn/rr_pnn :
hr_rmssd/rr_rmssd : hrrr_gain/mvt_counter : rr_detect : pim/max :
press_mean/0 : real_psg : temp : var_press : var_hrrr : filter_hrrr :
press_compress : 0 : 0
```

So each epoch stores: presence detection, a sleep stage, median HR and RR, several
heart-rate-variability measures (asdnn, pnn, rmssd), a motion counter, PIM/max
activity, mean pressure, a `real_psg` flag (polysomnography reference marker),
temperature and variance/filter diagnostics. (observed field names; semantics
inferred from standard sleep-metric naming)

## User profile and "weight" (observed — important)

A user profile is synced to the device and logged as:

```
id %d gender %d birth %d height %d weight %d name %s
```

Here **weight is an input profile attribute** (used by the sleep algorithm, e.g.
for calibration), **not a measured value**. Supporting strings:
`No weight, using default value` and `1: weight verif` (a factory-mode label).
The device never weighs anyone. (inferred, consistent with a sleep mat; observed
strings)

## Storage of the samples

Epoch records are written to the VASISTAS log in external SPI flash; see
`05-storage-vasistas-flash.md`.
