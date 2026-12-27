# WS-50 (WBS02) firmware 1701 — measurement, display and the debug console

## Model identity confirmation

The literal string `"WS50SCREEN"` is present in `sections/application.bin`
(screen/task-naming convention also seen as `ScreenTask`, `AnimTask`) —
**direct, observed confirmation** that this image is built for the WS-50,
matching the model code supplied with this task and `pkg/withings/model/
firmware.go`'s `{Device: "WS50", Label: "WS-50 (WBS02)", Version: 1701, …}`
entry exactly (same version number, 1701).

## Measurement (weight / bio-impedance)

- `"[AFFINE] %03.3f kg <-> %.1f adc"` — a linear (affine) calibration
  mapping raw ADC counts to kilograms; `"adc max = %d - measures_left_z =
  %d.%.3d - measures_right_z = %d.%.3d - weight[0] = %d"` names left/right
  "z" measurement channels alongside the weight, consistent with a
  **two-channel load-cell bridge** (left/right) feeding the weight
  calculation (**inferred** — WS-50/WBS02 is documented by Withings as a
  basic weight+impedance scale, consistent with left/right electrode pairs
  for a single bio-impedance channel rather than the 4- or 8-electrode
  segmental setups of later models).
- `"fat (%)"`, `"detect_weight"`, `"bridge_weight"`, `"raw_weight <time>
  (s)"`, `"get_adc_hr_weight_raw_value"`, `"hr_weight=%d"`,
  `"min_hr_res_weight=%d"` / `"max_hr_res_weight=%d"` /
  `"mean_hr_res_weight=%d"`, `"first_weight_adc=%d"` — console/debug
  commands and variables around weight acquisition and a `fat (%)`
  field, consistent with `AGENTS.md`'s description of fat % being a
  Withings-calculated field derived from impedance rather than a direct
  measurement (external cross-reference; this image does not itself reveal
  the fat-% formula).
- `"[SCALE] Fail to create weight detector task"`, `"[SCALE] Weight
  detector task created"`, `"[SCALE] Weight detector task exit"` — weight
  acquisition runs as its own RTOS task.
- `"	1: weight verif"` (console submenu entry) and `"parallel <samples>
  <raw_val> (0:dac 1:no_dac) [<algo_flag> <nb_bridge> <cal_enable>
  (ex:50000 for 50kg)]"` — a factory/engineering calibration command that
  takes a known reference weight (the example uses 50 kg) to calibrate the
  bridge(s); `nb_bridge` as a parameter supports the two-channel inference
  above.

## Display

- `"	init : initialize the lcd system"`, `"lcd: Display test pictures in
  the LCD Display"`, `"[LCD] evt thread failed"`, two `[LCD]` bounds-check
  warnings for `lcd_clear_block` (x+width / y+height exceeding the panel
  size) — a small graphics/LCD driver with its own event thread.
  `"	img <w> <h> <raw.....>: display raw image"` is a console command to
  push an arbitrary raw image to the panel (factory/diagnostic use).
- `ScreenTask`, `AnimTask`, `[SCREEN] Init`, `[SCREEN] Start anim %p`,
  `[SCREEN] Stop anim`, `[ANIM JAUGE] off = %d, %d, %d, %d` ("jauge" =
  French for "gauge") — a screen state machine with its own animation task,
  able to run a gauge-style animation (plausibly the weighing/loading
  animation shown while a measurement stabilises — **inferred**).
- `"weight             : display weight screen"`, `"setup <id> [<msg>]:
  display wifi setup screen <id>"`, `"ScaleSetupScreen: display screen
  id=%d"`, `"test board screen"`, `"start endsetup screen timer (%u ms)"` —
  console commands to force specific screens, and the setup-screen family
  tied to the Wi-Fi/Bluetooth provisioning flow (`05-wifi-bluetooth-and-
  update.md`).
- `"[LCD SCROLL] SCROLLING TOO FAST, decreasing speed to 1 pxl scroll by
  ms"` — a text-scrolling feature (e.g. for long Wi-Fi names or forecast
  text) with a self-limiting speed clamp.

## User recognition / roster

- `"nb_user %d"`, `"[CM] Fail to alloc user"` ("CM" plausibly "cloud/
  connection manager" or "C"ontext "M"anager — **unknown** which) — a small
  in-memory table of known users, populated from the `action=getforscale`
  cloud call (`04-network-and-login.md`). No weight-based user-recognition
  heuristic (matching a measured weight to a known user, as later models
  with multiple profiles do) was found as a distinct string in this pass;
  **unknown** whether WS-50 auto-recognises among multiple users or expects
  a single/primary user per scale.

## Buttons

- `buttonCO2`, `buttonP`, `buttonW`, `"CO2 BUTTON"`, `"P BUTTON"`,
  `"NO BUTTON PRESSED"` — at least three named physical buttons: a "CO2"
  button (**unknown** function — WS-50 is a body-composition scale without
  a documented air-quality sensor; possibly a button name inherited from a
  shared firmware codebase with Withings' Smart Body Analyzer/air-quality
  products and not actually wired/used on this model — open question),
  a "P" (power? profile?) button and a "W" (weight?) button.

## Debug console / UART

A full interactive shell is built into `application`:

- `"[Ashell>%s"` prompt format, `"back to shell"`, `"exit shell"`,
  `"SHELL"` — the shell itself; `rs232_init_dma` names the UART transport
  (RS-232-style UART with DMA) the shell almost certainly runs over
  (**inferred** — no string explicitly says "console runs on UART X", but
  `rs232_init_dma` is the only serial-transport init function name found,
  and no USB-CDC or network-console string was found as an alternative).
- Shell commands enumerated by their own usage strings include: `set_ssid`,
  `del_ssid`, `get_ssid`, `join`, `dump <offset> <size>` (raw flash dump,
  naming `DBLIB_START_DEFAULT_INTERNAL_1 = 0x7E000` and
  `DBLIB_BANK_SIZE_INTERNAL_1 = 0x1000` — concrete flash-layout constants
  for the `DBLib` storage layer, **observed**), `img`, `init`, `lcd`,
  `weight`, `setup`, `get_battery`, `get_adc_hr_weight_raw_value`,
  `raw_weight`, `parallel`, `hcicmd`, `hcicmd2`, `ioctl <cmd> <set/get>
  [buf]`, `get <pin0a> <pin0b> <pin1a> <pin1b> <dma_used>`, `sdio_cmd52`,
  `sdio_cmd53`, `sdio_cmd53_dma`, `device_setup listen`, `session
  [fwupdate=0]`. `"Enable/disable debug traces"` is a generic trace-level
  toggle. This console is clearly a **factory/engineering** interface
  (direct ADC/DMA/SDIO/HCI access, raw flash reads, forced screens), not a
  customer-facing feature — consistent with similar debug shells documented
  for other Withings scale models.
- `"[HTTPD] handle_message_complete_callback: Keep alive"` /
  `"… Kill connection"`, plus `"invalid socket state for {err,recv,sent}
  callback"` — the HTTP client/stack logs through the same trace facility;
  these are generic HTTP-stack-internal messages, not specific to the
  login/cloud flow in `04-network-and-login.md`.
