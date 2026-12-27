# 11 — Display and UI

The WBS04 Body Cardio has a monochrome LCD driven by a `ScreenTask`/`AnimTask`
pair. App addresses = file offset + 0x4000; all strings **observed**, flow
**inferred** (stripped).

## LCD driver (observed)

Two LCD controller drivers are compiled in, selected at runtime:

- `LCD_ST7567A` (@0x70f74) and `LCD_UC1601` (@0x70f80) — the two supported
  128×*n* monochrome controllers.
- `[LCD] fallback to old one uc1601` (@0x75ea4) — if the primary (ST7567A)
  controller is not detected, it falls back to the UC1601.
- `[LCD] ERROR : lcd_start_cb == NULL`, `[LCD] ERROR : lcd_get_display_driver ==
  NULL` (@0x75e54/0x75e77) — driver-registration guards.
- Drawing helpers: `[LCD] be carefull, lcd_clear_block x + width args don't fit
  lcd size!!!` (@0x75dc4), raw-image blit `img <w> <h> <raw.....>: display raw
  image` (@0x75f8b), test pictures `showtest <id>` (@0x75f5d).
- Console group `lcd <cmds>` (@0x75ede) with `init` / `showtest` / `img` /
  `release`.

## Backlight (observed)

A separate backlight subsystem (`backlight` console group @0x6fb44):

- `[BACKLIGHT] set backlight value to %d` (@0x6fb1d), `set <value>`, `init`,
  `release`.

## Screen / animation engine (observed)

- `ScreenTask` (@0x77ede) and `AnimTask` (@0x77d35) — the display and
  animation FreeRTOS tasks. `[SCREEN] AnimTask task created` (@0x77d65),
  `[SCREEN] Fail to create AnimTask task`, `[SCREEN] Can't create more task !`
  (@0x77d12) — a per-animation task is spawned.
- `[SCREEN] Start anim %p` (@0x77cfa), `[SCREEN] Stop all anims` (@0x77d85),
  `[SCREEN] Init` / `Already initialized` / `Already uninitialized`.
- `screen_device_setup: display screen id=%d` (@0x77dae) and `setup <id> [<msg>] :
  display wifi setup screen <id>` (@0x77fe1) — the Wi-Fi onboarding screens are
  addressed by numeric id.
- `[ANIM JAUGE] off = %d, %d, %d, %d` (@0x77f03) — a "jauge" (gauge) animation,
  likely the weight/measurement progress bar.

## Named display states (observed)

Tag `WBS04SCREEN` (@0x6eaaf) groups device-specific screen states, driven through
a `display_sem` semaphore (`xSemaphoreGive(display_sem)`):

| State string | Addr | Shown when (inferred) |
| --- | --- | --- |
| `DISP_OFF` | 0x6eb31 | display off |
| `DISP_BT_PAIRING` | 0x6eb56 | Bluetooth pairing in progress (`06-bluetooth-wpp.md`) |
| `DISP_FACTORY_CHECK` | 0x6ebe2 | factory self-check |
| `DISP_MENU` | 0x6ec0c | menu |
| `BT_UP_SCREEN_EVT` | 0x7436b | Bluetooth firmware-update screen (`04`) |

`start endsetup screen timer (%u ms)` (@0x6fc5a) marks the end-of-setup screen.
The forecast/weather screen is fed by the cloud `action=getforecast`
(`07-cloud-protocol.md`). The exact bitmap assets and glyph tables were **not**
extracted (**unknown**); only the driver and state machinery are evidenced here.
