# Temperature measurement — `sct01_1401_stock`

This is the product's core function and replaces the "body-composition" subsystem
of the scale images. Observed from application strings; algorithm **inferred**.

## Sensor: infrared thermopile array (TPA)

- Driver tag `[TPA]`; the bootloader powers a `tpa_ldo` (thermopile LDO rail).
- Per-pixel and ambient readings: `calib pixel <id> <temp_x1000> (nb_point)`,
  `calib ambient <id> <temp_x1000> (nb_point)`, `calib ambient_value`,
  `Ambient id : %d`, `Ambient: m = %.10f, ptat0 = %.10f` (a linear ambient model
  with slope `m` and a PTAT zero `ptat0` — PTAT = proportional-to-absolute-
  temperature reference).
- `Max ambient: %d, version: %d`, `read_temp (nb_point)`.

**Inferred**: the Thermo sweeps an IR thermopile array (multiple pixels) across
the temporal artery; it reads each pixel and an ambient/PTAT reference, picks the
peak, and corrects for ambient temperature — matching the product's "16 infrared
sensors, 2000 measurements per scan" design.

## Conversion pipeline (observed)

- `Conversion coefficients (cubic regression)` — a **cubic polynomial** maps the
  raw/compensated sensor value to a body temperature.
- Calibration store: `calib init <version>`, `calib compute (ambient|pixel)`,
  `calib display <info|lookup|conversion|ambient|pixel|result>`, `calib
  erase_all`, `Calib version : %d`, `lookup_table version used: %d`,
  `lookup` / `conversion` tables. So calibration has versioned **lookup tables**
  plus the cubic conversion, stored per device and adjustable from the console.
- Output: `[TPA] Body Temp : `, `[TPA] Body Temp (interpolation) : %d`,
  `[TPA] Body_max : %d`, `Temp_x1000 : %d, Val_x10: %d`, `Temprend time : %ld,
  tbody : %d` (temperatures carried as integer milli-degrees `_x1000`).

## Measurement flow (observed GUI/task strings)

- `[GUI] DISP_MEASURE_START` → `DISP_MEASURE_PROCESS` → result, or
  `DISP_MEASURE_ERROR`; `[GUI] Do Measure`.
- `[MAIN] Measure task success/failed`, `[MAIN] Measure Calloc failed`,
  `the on_body callback failed`, `HPE_CB_body` (a "body detected" callback).
- Result stored via the connection manager (`[CM] ... stored !`) and later
  uploaded (`05-cloud-protocol.md`).

## Trigger / user presence

The `IQS213` Azoteq capacitive sensor (`10-display-proximity-power.md`) detects
the device being placed against the temple and triggers a measurement
(**inferred**): the `on_body` callback and `HPE_CB_body` tie presence to the
measure task.

## Unknowns

- The cubic conversion coefficients and lookup-table contents (per-device
  calibration data, not dumped).
- Pixel count / exact array geometry (not stated in strings).
- The temporal-artery peak-selection algorithm (in unnamed `FUN_*`).
