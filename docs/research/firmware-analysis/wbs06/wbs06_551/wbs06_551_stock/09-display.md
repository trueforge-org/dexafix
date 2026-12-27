# Display / screens

Status: inferred from strings only.

## LCD hardware

Two controller ICs are supported with a fallback path (`03-architecture.md`):
`LCD_ST7567A` and `LCD_UC1601`, with `'[LCD] fallback to old one
uc1601'` — i.e. the firmware probes/selects a driver and falls back to the
older UC1601 driver when the newer one isn't usable. `'[LCD] ERROR :
lcd_start_cb == NULL'` / `'lcd_get_display_driver == NULL'` show the
driver is selected through a callback-table/vtable pattern rather than a
compile-time `#ifdef`. `'contrast <val>: set contrast to <val> (0-255)'`
exposes an 8-bit contrast control over the console.

Console test commands: `'lcd: Display test pictures in the LCD Display'`,
`'init : initialize the lcd system'`, `'showtest <id>: display the test
picture <id>'`, `'img <w> <h> <raw.....>: display raw image'` (a raw
framebuffer push command), `'release : uninitialize the lcd system'`,
`'test board screen'`.

## Screen state machine

The module managing screen state is literally named `WBS04SCREEN` in the
strings (`0x5c736`) despite being compiled into the **WBS06** firmware —
this screen-management code is shared, unmodified-in-name, across the
WBS04/WBS06 product line (both are basic weight-only "Body" scales from
the same firmware/hardware generation). Named screen states/events found:

- `DISP_FACTORY_CHECK`, `DISP_BT_PAIRING`, `DISP_FORCE_UPDATE`,
  `DISP_FACTORY_RESET` — factory and recovery screens.
- `BT_UP_SCREEN_EVT`, `BT_NOT_PAIRED_EVT` (`06-bluetooth.md`).
- `SCALESETUP_WIFI_SETUP_EVT`, `SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_DONE_EVT` (`05-wifi.md`) drive the setup
  wizard's on-screen state.
- `'screen_device_setup: display screen id=%d'`, `'setup <id> [<msg>] :
  display wifi setup screen <id>'` — screens are addressed by a small
  integer id from the console/setup code, not by name at the call site.
- `'start endsetup screen timer (%u ms)'` — the setup flow has a timeout
  that reverts the screen (or exits setup) if not completed.

## Animation engine

A dedicated `AnimTask` runs independently of the main `ScreenTask`
(`03-architecture.md`): `'[SCREEN] Start anim %p'` (the task is handed a
function pointer / anim descriptor), `'[SCREEN] Stop all anims'`,
`"[SCREEN] Can't create more task !"` (a fixed small pool of concurrent
animation slots), and a named animation `'[ANIM JAUGE]'` ("jauge" = French
for "gauge") with 4 integer parameters (`'off = %d, %d, %d, %d'`) —
consistent with a filling/draining gauge-bar animation (for example a
battery-charge or setup-progress indicator), though the exact meaning of
the 4 offsets was not traced into pseudocode.

## Open questions

- The console-level screen "id" numbering was not mapped to the named
  `DISP_*` constants.
- No font/bitmap resource table was located as a distinct evidence item
  (likely stored as raw pixel data with no printable strings, so invisible
  to a strings-only pass).
