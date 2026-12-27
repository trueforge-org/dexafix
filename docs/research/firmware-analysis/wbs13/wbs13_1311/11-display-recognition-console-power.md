# 11 — Display, user recognition, console and power (WBS13 stock 1311)

Smaller subsystems, each grounded in strings (application VAs, base
`0x08008000`).

## Display / screens

- The scale has a screen driven by server-described "screen" descriptors
  (`/v2/screen`, `08-cloud-protocol.md`). Strings: `[SCALE] No screen list, skip
  measures`, `device setup screen %d unknown`, product labels `Body Smart`,
  `WITHINGS APP`, `L'APP WITHINGS`, `ANNIVERSAIRE !` (birthday), `body compo.`,
  and localized `VISCERAL FAT` / `GRASA VISCERAL` / `GRASSO VISCERALE`
  (English/Spanish/Italian) — on-device localized metric labels.
- Screen content per user is carried in the login roster (`cs` = screens list)
  and refined by `/v2/screen getcontentbydeviceid`.

## User recognition

The scale decides **who** stood on it from the per-user reference weights in the
login roster (`sp.users[].wt`/`cr`, `docs/developer/12-yow-design.md` §6.3). When
more than one user is plausible it logs `[WEIGHT] Choosing between:` and
`[WEIGHT] user select :`; a reading with no confident match becomes a
guest/unattributed reading. `[FEATURE_TAGS] Skip userid %lu no slot left`
bounds the number of recognised users.

## UART / console

A full developer console (serial) with a plugin command registry
(`03-architecture.md`). Beyond the measurement/BLE/setup commands already listed,
it includes: `gpio` (set/get/monitor), `get_battery [adc]`, ADC (`get <chan>
<gpio> …`), PWM control, RTC (`get_time`, `get_ms`, `get_battery`), clock/MCO/LSCO
pin control, DMA/timer config, and `board mux_list`. Logging is ANSI-coloured
(`[31m…`, `[34m…`). This console is the primary low-level diagnostic surface and
is how UART dumps in `docs/developer/23-yow-firmware-discovery.md` §2 are taken;
it is **not** reachable over the network.

## Power / battery

- Battery gating of operations: `[CM] Battery too low for update!`,
  `CM_ERROR_BATTERY`, `[CNLIB] Low bat ignore co_manager alarm`, console
  `get_battery` / `5: battery charger`.
- Low-power management hooks in the WLAN path (`mhd_allow_wlan_bus_to_sleep`,
  `Get wifi_join semaphore`, sleep semaphores) and the usual STM32 clock control
  (RCC/MCO/LSCO console commands, `[RTC][WARN] tpr=%lu ignored (unavailable on
  STM32)`).

## Build provenance (observed)

- Build banner: `2025-07-08 14:25:11+02:00 on psiclet-P15v` (build timestamp and
  host), `[WBS13] Compile info: %s`, `[WBS13] Firmware version = %d` (1311).
- Product strings `Body Smart`, `WBS130` markers near the end of the application
  rodata.

These are **observed** strings; the build host name is recorded as data only.
