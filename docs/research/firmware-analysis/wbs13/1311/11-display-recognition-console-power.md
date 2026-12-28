# Display, recognition, console and power

Application addresses use base `0x08008000`.

## Display and product strings

Screen-related strings include `device setup screen %d unknown`,
`screen %d unknown`, `screen list, skip measures`, `screen with
template %d` and `screen_data has to be initialized`. Product and
screen labels include `Body Smart`, `WITHINGS APP`, `L'APP WITHINGS`,
`ANNIVERSAIRE !`, `body compo.`, `VISCERAL FAT`, `GRASA VISCERAL` and
`GRASSO VISCERALE`.

The `/v2/screen` strings and their `getbydeviceid`/`getcontentbydeviceid`
actions are listed in [cloud protocol](08-cloud-protocol.md). The
earlier claim of a `WBS130` product marker was a string-search artifact:
at application offset `0xA1C19` the certificate CN field `WBS13` is
followed by the next DER TLV tag `0x30` and length `0x20`, which a
plain string scan reads as the ASCII characters `0` and a space.

## User recognition

Strings in the weight path are `[WEIGHT] Choosing between:`,
`[WEIGHT] user select :` (trailing space in the literal),
`[FEATURE_TAGS] Nothings stored` and `[FEATURE_TAGS] Skip userid %lu
no slot left`. The per-user reference-weight rules (`sp.users[].wt` and
`cr`) come from the design document's protocol description; this static
pass did not trace the roster parser or observe a scale choosing a
user.

## Console and plugins

A shell/plugin command interface is present. Strings include
`[SHELL PLUGINS]`, `Overloading previous instance of plugin %s` and
`firmware's version not compatible`. Observed help and command strings
include:

- `device_setup listen`, `device_setup btconnect <reason>`,
  `get_factory_state`, `set_factory_state`, `subsadd <id> <secret>`
  ([Bluetooth/WPP](07-bluetooth-wpp.md)).
- `gpio`, `get_battery [adc]`, `get_time`, `get_ms`, `set_time`,
  `board mux_list`, `wifi`, `bt`, `bcg [time (s)]`, `heart_rate [...]`
  and `suizei`.
- Calibration/battery test modes `1: full weight verif`, `7: corner
  weight verif`, `5: battery charger`, `10: impedence verif` and `11:
  emc ecg in loop`.

The console transport is not established by the strings alone. The
project notes describe UART dumps; this pass did not verify a serial
port mapping or network reachability.

## Power and battery

Battery-related strings include `[CM] Battery too low for update!`,
`CM_ERROR_BATTERY`, `Low bat ignore co_manager alarm`,
`get_battery [adc]` help text and `5: battery charger`. Low-power hooks
in the WLAN path include `mhd_allow_wlan_bus_to_sleep`, `wlan sleep`,
`Get wifi_join semaphore failed` and `Could not get mhd sleep
semaphore`. The string `[RTC][WARN] tpr=%lu ignored (unavailable on
STM32)` names STM32 in the platform path. Exact power states and current
consumption were not traced.

## Build provenance

Observed strings:

- `2025-07-08 14:25:11+02:00 on psiclet-P15v` (application offset
  `0xA2808`; build timestamp and host).
- `[WBS13] Compile info: %s` and `[WBS13] Firmware version = %d`
  (1311).
- `Body Smart` at offset `0x849A0`.

The build host name and the labels are recorded as data only.
