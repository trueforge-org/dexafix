# 04 — Pneumatic sensor and sleep computation (wsm01_711_stock)

Static analysis. All offsets are `application.bin` offsets; VA = offset + `0x4000`.
Statements are **inferred** from strings and command names unless marked observed.

The WSM01 is a **pneumatic under-mattress sleep sensor** — an air-filled cushion
whose pressure is read through a bridge/ADC. It is **not a scale**; there is no
load cell or bio-impedance (see `10-absent-subsystems.md`).

## Sensing hardware (observed strings)

| Evidence (offset) | String | Meaning |
| --- | --- | --- |
| `0x2C861` | `CMD_pump : %d, CMD_valve : %d, EMPTYING` | a **pump** and a **valve** drive the cushion |
| `0x2C899` / `0x2C8C1` | `… PUMPING` / `… LEAVING` | inflate / idle states |
| `0x2C7F1` / `0x2C806` | `[MAIN] Valve Closed` / `Valve Opened` | valve control |
| `0x2C52A` | `[PRESSURE] Bridge read <%d> adc => <%d> mV, delta to target %d mV` | pressure read via Wheatstone bridge → ADC → mV |
| `0x2C4F1` | `[PRESSURE] wsm_p_cal.AnOffset[%d] = %d` | per-point analog offset calibration |
| `0x2C729` | `[PRESSURE] %d : Offset <%d> AnOffset <%d>` | calibration table |
| `0x2CD4A` | `gain_resp: … (see array in board_wsm01.c` | respiration-channel gain table |
| `0x2CD94` | `snoring_resp: … board_wsm01.c` | snoring-channel gain table |
| `0x2C770` | `[MAIN] Setting Snore Bridge Gain to <%d>` | programmable gain amplifier |

So one pressure cushion is sampled on **three channels** at different gains:
movement (`p_mvt`), respiration (`p_resp`) and snoring (`p_snoring`). (observed)

## Signals and derived values (observed)

| Offset | String | Meaning |
| --- | --- | --- |
| `0x2CA01` | `p_mvt, p_resp, p_snor` | the three raw channels |
| `0x2CB3A` | `idx:p_mvt,p_mvt_mmHg(*100),p_resp,p_snoring` | pressure in mmHg×100 |
| `0x2C240` | `Compute hrrr_task` | heart-rate + respiration-rate compute task |
| `0x2C29F` | `MESSAGE_COMPUTE_RR_HR_MVT` | the compute message |
| `0x2C2CE` | `[HANDLE_COMPUTE_RR_HR] Start` | compute entry |
| `0x2C2ED` | `[HANDLE_RR_HR] Start` | RR/HR handler |
| `0x2C2BA` | `Computing Vasistas` | produces a VASISTAS time-series record |

Heart rate and respiration rate are extracted from the pressure waveform
(ballistocardiography-style), movement and snoring are separate bands, and the
results are logged as VASISTAS records (see `05-storage-vasistas-flash.md`).
(observed strings; algorithm internals not reconstructed — unknown)

## Measurement cycle (inferred)

1. Pump inflates the cushion to a target pressure (`inflate <pres_target> …`,
   `target inflation (%.2f mmHg*100) not reach after %d sec`).
2. The ADC bridge is read and compared against the target; the best operating
   point is chosen (`[PRESSURE] Best pos=%d (delta=%dmv)`).
3. When a user is detected (`*** User detected => Launching algorithm ***`,
   offset `0x2B709`) the `hrrr` task runs and emits VASISTAS records.
4. The valve empties the cushion between cycles.

## Factory / calibration shell commands (observed)

A USB debug shell (see `09-power-and-console.md`) exposes the sensor directly:
`inflate`, `valve <open/close>`, `set_pwm_motor`, `calib do/set`, `airleakage`,
`verif_airleakage`, `get_raw`, `get_raw_malloc`, `get_mean`, `led`,
`shopfloor`, `private_mode`. These are **factory-test / calibration** entry
points, not normal-operation code. (observed)

## Not present

No pressure-to-weight conversion, no impedance, no body-composition maths. The
"weight" that appears in strings is **user-profile metadata** and a shared
factory-test enum, not a measurement — see `10-absent-subsystems.md`. (inferred)
