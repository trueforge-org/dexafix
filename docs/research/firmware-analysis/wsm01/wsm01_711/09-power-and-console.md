# 09 — Power and console (wsm01_711_stock)

Static analysis. Offsets are `application.bin` offsets; VA = offset + `0x4000`.
(observed / inferred)

## USB debug / factory shell (observed)

The device exposes an interactive **USB shell** used for factory test and sensor
calibration:

| Offset | String |
| --- | --- |
| `0x2B6B1` | `Init USB` |
| `0x2BB74` | `usb shell is active` / `usb shell is not active` |
| `0x2BF78` | `shell_usb <mode> <state>` |
| `0x2B709` | `*** User detected => Launching algorithm ***` |

Shell commands (all observed as help strings): `inflate`, `valve <open/close>`,
`set_pwm_motor <pwm_value>`, `led <init/set> <R G B Brightness>`, `calib do/set`,
`airleakage`, `verif_airleakage`, `get_raw`, `get_raw_malloc`, `get_mean`,
`shopfloor <set/get>`, `private_mode <set/get>`, `erase_all_settings`, and RTC
`get/set/reset` (`time_gmt=%u`, offset `0x32EF5`). The LED is an RGB indicator
(`led … <R G B Brightness>`). These are **factory/debug** surfaces. (observed)

## Console log tags (observed)

The firmware is heavily instrumented with bracketed log tags routed to the shell:
`[MAIN]`, `[WPP]`, `[iAP]`, `[ATT]`, `[EHCILL]`, `[PRESSURE]`, `[HANDLE_RR_HR]`,
`[DBLIB]`, `[INITDBLIB]`, `[FLASHBL]`, `[LWBT]`, `[DEVICE]`, `[BT CB]`,
`[BT_WPP]`, `[EVT]`, `[GAIN]`, `[USER]`, `[WSM Inflate cushion]`,
`----- Withings ----- %d Mhz` (clock banner, offset `0x2B74D`). (observed)

## Power management (observed / inferred)

No battery or charger strings were found — consistent with a **mains-powered**
sleep mat (inferred; the WSM01 plugs into a bedside base). A `battery_state` WPP
command exists in the codec, but it is part of the **shared** `libpairing` command
set reused across Withings products and shows no battery-gauge driver strings
here. (inferred)

Low-power behaviour that *is* present is in the radio link: eHCILL puts the BT
controller to sleep/wake (`[EHCILL] HCILL_GO_TO_SLEEP_IND/ACK`,
`HCILL_WAKE_UP_IND/ACK`), the sensor is powered up/down around each acquisition
(`power_sensor: 1=power up … 2=power down`, offset `0x2CC75`), and iAP reports
host power states (`NotifyiPodStateChange : Sleep mode / Hibernate / Power ON`,
offsets `0x33DAE`+). A watchdog driver was not identified by string. (observed /
inferred)

## UART

The controller link uses eHCILL over UART (`[EHCILL]`). A separate human-facing
UART console was not distinguished from the USB shell; the primary console is the
USB shell above. (observed / inferred)
