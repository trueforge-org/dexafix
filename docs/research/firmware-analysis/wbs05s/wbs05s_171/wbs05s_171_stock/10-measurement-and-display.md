# Measurement and display

Status: **inferred from strings** (same coverage gap — these strings sit at
`0x8064*`, `0x806a*`–`0x806c*`, above the `0x805e100` boundary from
`02-memory-and-boot.md`).

## Weight detection and impedance measurement

- `"\n\n DETECT WEIGHT \n\n"` (`0x8064d9a`) and a dedicated `detect_weight`
  task (`0x8068279`), plus a `bridge_weight`/`"Bridge weight"`
  concept (`0x80682e4`, `0x8064f45`) — **inferred**: "bridge weight" is a
  stabilised/averaged weight value bridging between the load-cell ADC
  reading and the rest of the measurement pipeline, not confirmed by code.
- Bioimpedance measurement is called "**impe**" throughout:
  `"do_impe SUCCESS : z_OK = 1\n"` / `"do_impe FAILED : z_OK = 0\n"`
  (`0x8064d63`, `0x8064d7f` — `z_OK` is **inferred** to mean "impedance Z
  measurement OK"), `"[WAKEUP] Imped not successful ... abording imped
  computation\n"` (`0x8064a78`).
- Multi-user handling at measurement time: `"[WAKEUP] Multiple users (%d)
  for measure ... Aborting imped computation\n"` (`0x8064ab6`) and
  `"_handle_weight Take before sudo/hr wakeup_continue\n"` (`0x8064e98`,
  `sudo/hr` **inferred** as a logging abbreviation, possibly "step up, do
  heart-rate" or similar — not confirmed) together are the only
  user-disambiguation-at-measurement-time evidence found; no
  dedicated "user recognition" algorithm name (e.g. a gait/footstep
  signature) was found in strings, so that function is **not documented as
  its own subsystem** here, per `03-architecture.md`.
- Derived body-composition fields are logged together in one line that
  matches DexaFix's own domain model almost field-for-field (`AGENTS.md`'s
  body-composition section: fat-free mass, fat mass, bone, water are all
  Withings-calculated outputs, not raw measurements) —
  `"fat_mass=%d, muscle_mass=%d, bone_mass=%d, water_mass=%d, sum=%d,
  weight=%d\n"` (`0x8064a2b`). **Observed**: the firmware computes and logs
  these four composition fields plus a `sum` (**inferred**: a
  consistency-check sum, comparing fat+muscle+bone+water against total
  weight) itself, on-device, before anything is sent to the cloud (the
  `action=batchstore`/upload path in `08-withings-cloud-protocol.md` is
  presumably how these later reach the server, though that hand-off was
  not traced).
- `"[WEIGHT] Choosing between:"` (`0x8065091`) and
  `"weight_choice_delay=%d\n"` (`0x80650e0`) suggest the device takes
  multiple weight candidates and picks one after a configurable delay
  (**inferred**: likely a stability/settling check), not confirmed further.

## Factory self-test menu (observed — a developer/manufacturing shell command)

```
factory_mode
	Get current mode
factory_mode <mode>
	Set mode
	<mode>:
		0: not in factory mode
		1: full weight verif
		2: emc
		3: functionnal test
		4: force impe + hr
		5: battery charger
		7: corner weight verif
		10: impedence verif
		11: emc ecg in loop
```
(`0x806a965`) — mode 4 ("force impe + hr") and mode 11 ("emc ecg in loop")
both confirm this hardware platform measures **heart rate** and has an
**ECG**-capable test path in factory mode, even though this is the WBS05S
("Body+") model, not the WBS13 model AGENTS.md documents as the one with
full ECG-series support — **inferred**: this strongly suggests a shared
hardware/firmware codebase across Withings scale SKUs (reinforced by the
`wbs04_screen`-prefixed function/log names found throughout — see below),
with per-model feature gating happening elsewhere (likely a build-time or
DbLib-stored model/feature flag), not confirmed by code in this pass.
Corner/weight-verification sub-paths (`[WEIGHTCORNER] Factory verif mode`,
`[WEIGHTCORNER] wverif not found`, `[WEIGHTCORNER] Del and Create IE
factory weight verif`, …) persist a factory calibration record ("IE factory
weight verif", **inferred** to be another DbLib item, by the "IE" naming
convention matching `DBLIB_IE_*`) that a technician can keep, delete or
recreate.

## Display / screens

- Generic display lifecycle: `"NO DISPLAY\n"` (`0x8064942`),
  `"DISP_FORCE_UPDATE"` (`0x8064fbf`).
- A `screen emb_id=%d` concept (`0x8064b3b`) selects/identifies which
  screen is shown; screen outcomes are logged per feature:
  `[SCREEN] res_z OK/KO` (impedance-derived result ready or not),
  `[SCREEN] WEATHER`, `[SCREEN] forecast_KO`, `[SCREEN] AIRQUALITY`,
  `[SCREEN] STEPS` / `step_OK` / `step_KO`, `[SCREEN] TREND` /
  `weighttrend != 0`, `[SCREEN] BMI %d, %d, %d` / `res_bmi OK` / `KO`,
  `[SCREEN] UNKNOWN`, `[SCREEN] END`.
- Every function-name-shaped string for the screen state machine is
  prefixed `wbs04_screen`, e.g. `"wbs04_screen Take before impe
  screen_continue\n"` (`0x8064c73`), `"wbs04_screen_thread Give end
  wakeup_continue\n"` (`0x8064d1f`) — **observed**: this WBS05S image's own
  internal naming still calls its screen module "wbs04", i.e. this code
  was carried over from (or shares a source tree with) the WBS04 model
  rather than being renamed for WBS05S. A dedicated animation task exists,
  `"[SCREEN] AnimTask task created\n"` (`0x806c52b`).
- Weather/air-quality content comes straight from the cloud actions in
  `08-withings-cloud-protocol.md` (`action=getforecast…airquality=1`); the
  `"AIR QUALITY INDEX"` string (`0x80638f0`) is a UI label for it.
- App-branding labels shown on-device: `"WITHINGS APP"` (`0x8065237`),
  `"L'APP WITHINGS"` (`0x80652e0`, French).

## Open questions

- *Unknown*: the exact weight-stability/choice algorithm behind
  `"[WEIGHT] Choosing between:"`.
- *Unknown*: whether heart-rate/ECG capability is actually wired to any
  real sensor hardware on this SKU or is dead/shared code inherited from a
  platform that does use it (factory test modes existing is not proof the
  feature ships active to end users).
- *Unknown*: the precise meaning of the consistency-check `sum` field in
  the fat/muscle/bone/water log line.
