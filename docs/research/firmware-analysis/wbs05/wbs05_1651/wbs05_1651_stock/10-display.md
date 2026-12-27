# Display / screens, and user recognition — `wbs05_1651_stock`

Scope note: the brief lists "display / screens" and "user recognition" as separate subsystems.
Display/screens has substantial string evidence; user recognition has almost none beyond what is
already covered in `09-measurement.md`'s single `user_id=%d` log line. Rather than create a
near-empty page, user recognition's findings (and lack thereof) are folded into this page's final
section, per golden rule 1 (keep documentation minimal and accurate, no filler).

## Display controllers

```
LCD_ST7567A
LCD_UC1601
[LCD] fallback to old one uc1601
[LCD] ERROR : lcd_get_display_driver == NULL
[LCD] ERROR : lcd_start_cb == NULL
[LCD] be carefull, lcd_clear_block x + width args don't fit lcd size!!!
[LCD] be carefull, lcd_clear_block y+ height args don't fit lcd size!!!
```

Two LCD controller drivers are compiled in, **observed**: **ST7567A** and **UC1601** (both are
real monochrome LCD segment/COG driver ICs commonly used in small bathroom-scale displays). The
explicit "fallback to old one uc1601" string, plus a NULL-driver guard, show the firmware probes
for which controller is actually fitted at runtime and falls back to UC1601 if detection of a
newer driver fails — i.e. this single application image supports **more than one physical display
revision** of the WBS05 hardware. This is consistent with Withings reusing one firmware build
across minor hardware revisions of the same scale model.

## Screen/animation task

```
[SCREEN] Init
[SCREEN] Already initialized
[SCREEN] Already uninitialized
[SCREEN] AnimTask task created
[SCREEN] Fail to create AnimTask task
[SCREEN] Can't create more task !
screen_device_setup: display screen id=%d
screens
POST_SETUP_SCREENS_FINISHED
```

A dedicated `AnimTask` RTOS task (also named in `03-architecture.md`) drives on-screen animation,
separate from the main measurement/network logic; `screen_device_setup` takes a numeric screen
id, consistent with a state-machine of discrete named screens (setup wizard steps, weigh-in
result, error states, etc.), and `POST_SETUP_SCREENS_FINISHED` marks completion of the device's
guided setup-screen sequence specifically.

## Backlight

```
backlight
[BACKLIGHT] set backlight value to %d
backlight: Set the backlight
init : initialize the backlight system
release : uninitialize the backlight system
```

A simple on/off-or-leveled backlight subsystem with its own init/release lifecycle, independent
of the LCD controller driver itself (likely a separate LED/PWM peripheral rather than something
the LCD controller IC drives).

## Console test commands

```
flash_cache_test get_config: Display config parameters
lcd: Display test pictures in the LCD Display
img <w> <h> <raw.....>: display raw image
display the cache
```

Further confirming this is reachable from the developer shell (`11-uart-console.md`): raw-image
injection and a cache-dump command exist for display bring-up/debugging.

## User recognition — thin evidence, documented honestly

The brief asks for a user-recognition page. Beyond `DBLIB_IE_USERS` (the cloud-synced roster,
`07-cloud-protocol.md`) and the single log line `timestamp=%ld, nbid=%d, user_id=%d`
(`09-measurement.md`), **no further strings or named functions referring to automatic user
matching/recognition (by weight signature, impedance signature, or similar) were found** in this
image's strings dump. This does not rule out such logic existing in `decompiled/application/`'s
2633 largely-unnamed functions; it means this pass's string-based method did not surface it. This
is recorded as **unknown**, not asserted as "the device does no auto-recognition" — the two are
different claims, and only the weaker one is supported by the evidence gathered here.

## Open questions

- Which hardware revision(s) of WBS05 use ST7567A vs. UC1601 was not determined (no hardware was
  inspected; this is a firmware-only static analysis).
- No function implementing user auto-recognition (if any) was located.
