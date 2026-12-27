# Display / screens

All strings **observed** in `evidence/application/bundle.json`.

## Screen manager (`[SCREEN]`)

```text
[SCREEN] Already initialized
[SCREEN] Init
[SCREEN] No screen config
[SCREEN] Get user param
[SCREEN] one user
[SCREEN] More/less than one user
[SCREEN] WEIGHT
[SCREEN] WEATHER
[SCREEN] forecast_KO
```

A central screen manager picks what to show: `WEIGHT` (the weighing
screen) and `WEATHER` (a forecast screen, fed by the cloud's
`action=getforecast` call — see
[`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)) are the
two named screen "modes" found; `forecast_KO` is the failure path when the
forecast fetch did not succeed. `"Get user param"` / `"one user"` /
`"More/less than one user"` show the screen manager branches on how many
users are configured before it can decide what/whose data to show — see
[`12-user-recognition.md`](12-user-recognition.md).

A separate animation sub-system is layered on top:

```text
[SCREEN] AnimTask task created
[SCREEN] Fail to create AnimTask task
[SCREEN] Start anim %p
[SCREEN] Stop anim
[SCREEN] No anim to stop
[SCREEN] Previous anim not stopped
```

— a dedicated task (`AnimTask`, see [`03-architecture.md`](03-architecture.md))
plays one animation at a time (function pointer `%p`), with explicit guards
against starting a second animation before the first stops.

`ScaleSetupScreen: display screen id=%d` is the Wi-Fi/Bluetooth setup wizard
screen, driven by the `device_setup` console command
(see [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) and
[`07-bluetooth.md`](07-bluetooth.md)): each step of pairing/provisioning is
a numbered screen id.

## LCD driver

```text
[LCD] be carefull, lcd_clear_block x + width args don't fit lcd size!!!
[LCD] be carefull, lcd_clear_block y+ height args don't fit lcd size!!!
[LCD] evt thread failed
NO DISPLAY
```

A low-level block-clear primitive with bounds checks (and a vendor typo,
"be carefull", preserved verbatim), an event-driven LCD thread, and a
`"NO DISPLAY"` fallback/error state. The console command
`lcd: Display test pictures in the LCD Display` with `showtest <id>:
display the test picture <id> (the backlight system must have been
initialized` is a factory/engineering test-pattern display.

## Backlight

```text
backlight: Set the backlight
	init : initialize the backlight system
	set <value>: set backlight value (the backlight system must have been initialized
	release : uninitialize the backlight system
[BACKLIGHT] set backlight value to %d
```

A simple init/set/release lifecycle around a single numeric backlight
value, independent of the LCD content driver above. No specific GPIO/PWM
channel was traced to a confirmed address.

## Relationship to anti-tampering / hardware

None of the display strings reveal segment/pixel addresses, a controller
part number, or a communication bus (SPI/I2C/parallel) for the LCD —
**unknown**, not traced in decompiled code in this pass.
