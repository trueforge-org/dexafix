# Measurement subsystem (weight) and user handling

Status: inferred from strings; no pseudocode walk of the measurement
math itself.

## Weight-only, no body composition on this model (inferred)

No string referencing impedance, body fat, BMI, or an electrode/current
injection concept was found anywhere in the application section (checked
for `imped`, `bmi`, `body fat`, `electrode`, `current inject`, `fat%` —
all **no match**). Combined with `pkg/withings/model/firmware.go`'s label
for this model, `"Body (WBS06)"` (as opposed to e.g. `"Body+"` or `"Body
Cardio"` for scales with impedance), this is consistent with **WBS06 being
a weight-only scale**: the hardware measures only load-cell weight, and the
firmware has no body-composition code path to decompile. This is
**inferred** from absence of evidence, not a positive confirmation (a
dead/unreachable impedance path with no strings referencing it would look
the same); no other WBS06 image or product datasheet was consulted in this
pass.

## Weighing chain (load cells, strain-gauge bridges, ADC/DAC)

- Per-corner analog front end, named by side: `'count : time : HIGHZ_Left_Br
  HIGHZ_Right_Br DAC_Left_Br DAC_Right_Br Weight : MA_short MA_long :
  Valid_pts_counter MA_taken : Arrows'` (a debug-log column header) — two
  bridges (left/right), each read through a high-impedance ADC path and
  excited/compensated through a DAC, feeding a moving-average filter
  (`MA_short`, `MA_long`) before the reported weight.
- Factory calibration: `'parallel <samples> <raw_val> (0:dac 1:no_dac)
  [<algo_flag> <nb_bridge> <cal_enable> (ex:50000 for 50kg)]'`,
  `'[AFFINE] %03.3f kg <-> %.1f adc'` (an affine kg-to-ADC-count mapping is
  fit/stored), `'calib failed at %d kg'`, `'battery_cal'` (a separate
  battery-ADC calibration path, `04-storage-and-flash.md`/power), and the
  console-reported `weight_kg[%d]=%d.%.3d` / `tolerance_kg[%d]=%d.%.3d`
  pairs, i.e. each of (likely) several calibration points has its own
  stored weight and tolerance.
- Tare: `timer_tare`, `' tare_ko=%d'` (a tare failure/status counter).
- `'5: battery charger'` and the `[ACTEST]`/`AC20B` strings
  (`03-architecture.md`) point at a separate factory self-test register
  unrelated to the weighing bridges themselves — likely the display driver
  IC or an RF test register ("AC" register naming is ambiguous from strings
  alone; **unknown** exact chip).
- The "corner weight verification" factory test
  (`[WEIGHTCORNER] ... weight below min`, `Create/Keep/Del IE factory
  weight verif`) stores its result as another named "IE" (information
  element) block, the same small-record naming convention used for
  `FWBLK_IE_WIFI` (`04-storage-and-flash.md`) — suggesting one shared
  generic key/value "IE" store underlies both firmware-block bookkeeping and
  factory test results.

## User / session identity (cloud-assigned, not on-device recognition)

No evidence of **on-device automatic user recognition** (matching a new
weigh-in to a stored user profile by weight pattern) was found — the
`07-cloud-protocol-and-tls.md` upload actions (`store`, `batchstore`,
`getforscale`) take a `sessionid` the cloud issues, and the
`userid`/`nbid`/`user_id` identifiers appear only as parameters threaded
through to the cloud, not compared locally:

- `'[USLIB] No measure stored (no WIFI & no BT config found)'` — the
  **U**ser-**S**torage library buffers a weigh-in locally only when there is
  no connectivity at all to reach the cloud immediately.
- `'[USLIB] User <%s> (%d) structure updated with measure'` — once a user
  slot is known (assigned from a previous cloud roundtrip or from BT/WPP
  context, not determined further here), the local structure for that user
  is updated with the latest measurement, presumably for offline display
  (the screen can show "who weighed in" without a network round trip) and
  later sync.
- `'[CNLIB] Try to connect via wifi (%d)'` / `'Connect wifi OK'` / `'New
  SSID !'` — the connection-library decides whether to reach the cloud over
  Wi-Fi or fall back to presenting the measurement via Bluetooth/the
  companion app instead (`[CNLIB]` = connection library, `03-architecture.md`).
- `IdentifyToken` (offset `0x615c3`) exists but its exact role (a
  BLE/iAP2 handshake token binding the companion app to a specific user,
  vs. a device-identity token) was not resolved from pseudocode in this
  pass — **unknown**.

So "user recognition" on WBS06 appears to be **slot-based and
cloud-confirmed** (a small number of local user slots, each updated by
measurement, with final account attribution happening server-side via
`getforscale`/`store`), not an on-device biometric match. This is
**inferred**, not confirmed by tracing the slot-assignment code.

## Open questions

- The exact number of local user slots and how a new weigh-in is assigned
  to one (by BT pairing context, by weight proximity, or by app selection)
  was not determined.
- Whether WBS06 truly has zero impedance hardware, or merely an unused
  dead code path, cannot be told apart from strings alone.
