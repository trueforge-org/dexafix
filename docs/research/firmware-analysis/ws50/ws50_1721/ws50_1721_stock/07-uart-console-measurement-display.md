# UART console, measurement, and display — `ws50_1721_stock`

Subsystem: `application` section. **Observed** from strings
(`evidence/application`, full list `strings.md`); not traced through
decompiled code.

## UART console

A substantial interactive debug console is built in, with one command
group per module, each printing its own usage text when invoked without
arguments (classic embedded-shell style). Groups found by name/usage
string:

- `rtc` — `init`, `get_time`.
- internal **flash** — `erase range <offset> <length>`, `dump <offset>
  <size>`.
- external **flash** (separate command set) — `readid`, `readconfig`,
  `erase all/firm`, `erase range <offset> <length>`, `dump <offset>
  <size>`, plus more (truncated in the extract above).
- **weight**/ADC — `get <mode> <samples> <nb_no_dac> <nb_dac>`, `convcurve
  <samples> <mean> [...]`, `parallel <samples> <raw_val> ...`,
  `multi_adc`, `adc get <adc> <channel> <pin> [<samples>]`.
- **HR (heart-rate?) weight** — `measure <start>`, `raw_weight <time> (s)`,
  `get_adc_hr_weight_raw_value`, `get_adc_hr_raw_value`, `set_fqa_params
  <expected hr> ...` (names suggest some form of pulse/HR-assisted
  measurement calibration mode, not confirmed further).
- **Wi-Fi** (`wl`-style) — `init`, `join [<ssid>] [<auth> <key>]`,
  `set_ip`/`set_ssid`/`get_ssid`/`del_ssid`, `pktgen`, `ioctl`, legacy
  `up <ip> <mask> <gw> <dns>` / `down`; auth values enumerated 0–8 (open,
  WEP open/shared, WPA1 TKIP/AES/TKIP+AES, WPA2 TKIP/AES/TKIP+AES).
- **Bluetooth HCI** — `up <mode> (0:NORMAL 1:MONITOR 2:PING)`, `down`,
  `hcicmd <ogf> <ocf> [<byte1> ...]` (raw HCI command injection), `hcicmd2
  <opcode> [...]`.
- **dblib** (a small key/value or IE-record store) — `[subs]add <id> <size>
  <datahex>`, `del <id>`, `dump [<bank> [<id>]]`; also used by the Wi-Fi
  module (`"Default SSID not set in DBLib. Use set_ssid command..."`).
- **timezone** — `settz get`, `settz set <value in seconds>` (e.g. `settz
  set 7200` → UTC-02:00:00 — note the sign convention printed is inverted
  from the usual UTC offset sign, i.e. a positive seconds value represents
  a *negative* UTC offset in this firmware's own example text).
- **GPIO** — `set <gpio> <mode> <state>` with modes `OUTPP`, `OUTOD`,
  `OUTHD`, `IN`, `INPU`, `INPD`, `HIGHZ`; `get <gpio> <mode>`.
- **device_setup** — `listen` (start scale setup, waiting for Wi-Fi or BT
  incoming connections), `btconnect <reason>` (connect via BT, truncated
  in the extract).
- **reset-context** debug — `dump`, `erase`, `gen` (generate a hardfault,
  i.e. a deliberate crash-test command).
- **trace** — `trace : on/off` (global debug-trace enable toggle).
- A **Withings cloud** debug group (the `assoc_v2`/`session`/`send_raw_data`
  commands documented in `06-cloud-protocol.md`/`04-boot-and-update.md`).
- SDIO error reporting (`"[SDIO] error launching command\n"`,
  `"[SDIO] SDIO_COMMAND_END_BIT_ERROR_INT\n"`,
  `"[SDIO] SDIO_COMMAND_INDEX_ERROR_INT\n"`) ties this console's
  `sdio_cmd52`/`sdio_cmd53` hooks to the same SDIO transport the Wi-Fi/BT
  DHD driver uses (`05-radios.md`).

**inferred**: this is a factory/engineering UART console compiled into
production firmware (common for this class of device), not something a
retail user interacts with; it exposes low-level flash erase, GPIO control
and raw HCI injection, which would be a meaningful attack surface if the
UART is reachable without authentication on the assembled device — **this
report makes no claim about physical/electrical UART accessibility on the
product**, only about what the firmware itself exposes once a UART
connection is established.

## Measurement

- Weight: an ADC-based pipeline with both "DAC-assisted" and "no-DAC" modes
  (`get <mode> <samples> <nb_no_dac> <nb_dac>`), a "weight detector" task
  (`"[SCALE] Weight detector task created\n"`), and calibration-curve
  tooling (`convcurve`, `parallel ... <algo_flag> <nb_bridge> <cal_enable>`).
- A pressure sensor, **MS5607**-family (`"[MS5607] Failed to get ADC\n"`,
  `"...Failed to get PROM_0\n"`), paired with bootloader-area calibration
  constant names `v_co2`, `v_50k`, `v_3_5`, `v_imp`, `osc_wifi`, `osc_32k`,
  `bat_measure`, `analog` (from `bootloader`'s strings — these read like
  named calibration-table slots, not necessarily all related to the
  pressure sensor specifically). A console group explicitly named `[CO2]`
  exists (`"[CO2] GET MEASURE COUNT"`), suggesting this WS-50 variant (or at
  least its shared firmware codebase) has CO2/air-quality sensing code
  present, whether or not this particular SKU ships the sensor physically.
  **unknown**: whether the CO2 code path is active on a standard WS-50, or
  present only because it is shared with a sibling product's firmware.
- `"[CM] Fail to alloc user\n"`, `"nb_user %d\n"`, `"Erase all user
  settings...\n"` — per-user measurement-profile storage, with a
  console/debug command to erase it (user recognition / multi-user
  profiles on the scale, matching the product's known "up to 8 users"
  style feature; exact storage format not traced).

## Display

A dedicated screen/animation subsystem: `"[SCREEN] Init\n"`, `"[SCREEN]
Already initialized\n"`, `"[SCREEN] Start anim %p\n"`, `"[SCREEN] Stop
anim\n"`, `"[SCREEN] AnimTask task created\n"` (own task, `AnimTask`), a
second task `ScreenTask`, and an LCD driver with bounds-checking debug
asserts: `"[LCD] be carefull, lcd_clear_block x + width args don't fit lcd
size!!!"`, `"...y+ height args don't fit lcd size!!!"` (both messages as
literally misspelled in the firmware). A scrolling-text feature exists with
its own speed-limiting logic: `"[LCD SCROLL] SCROLLING TOO FAST, decreasing
speed to 1 pxl scroll by ms"`. The product name string `"WS50SCREEN"`
appears as its own literal, and a `BT_UP_SCREEN_EVT` event name ties a
specific screen to a Bluetooth-connection-up event. A console test-menu
exists too: `"test board screen\nweight : display weight screen\nflip
<val> 1: yes 0: no\n..."`.
