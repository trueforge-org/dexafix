# UART / console, and power — `wbs05_1651_stock`

Scope note: as with `10-display.md`, "power" has thin, scattered string evidence rather than
enough for a self-contained page; it is folded into this page's final section.

## UART console / shell

```
*****************UART IS CONNECTED***************
back to shell
shell>
shell>%s
shell echo <on | off>
exit shell
Connection Manager Shell Command
Modify board personnalization (type 'perso help' for details)
--help
```

**Observed**: a full interactive text shell (`shell>` prompt, `--help`, `exit shell`, local echo
toggle) is reachable over UART in this production firmware, with at least a `perso` (board
personalization) command group and a "Connection Manager Shell Command" group. Every console
command this report cites elsewhere (`calib`, `measure`, `parallel`, `connect [ssid] [key] ...`,
`pmc <MODE> <SEC>`, `img <w> <h> <raw...>`, `lcd`, `flash_cache_test`, `charger`, `get_battery`)
is registered on this same shell, confirming a single unified debug console exposes Wi-Fi,
calibration, display, power, and battery test commands together — **observed**, by the shared
`shell>`-prefixed command-help string shape across all of them.

No explicit AT-command set was found (checked; `wifi.bin` has none either, see `05-wifi.md`) —
this is a bespoke line-oriented shell, not a modem-style AT interface.

## Power / battery

```
pmc <MODE> <SEC>: switch in MODE mode during SEC
vlls
go in VLLS standby mode for X seconds : <nb_seconds> <button> (0:no it, 1:it)
standby
standby=ok
standby_delay=%d
wake up in %d s
[BOOT_TRACE] *** WARNING *** Early wakeup cause not known
[BOOT_TRACE] *** WARNING *** Timer wakeup cause not known
```

**Observed**: the `pmc` (Power Management Controller) console command and the `VLLS`
("Very-Low-Leakage Stop") mode name are **NXP/Freescale Kinetis**-specific terminology — see
`02-memory-and-boot.md`, where this same evidence is used to identify the MCU family. The
firmware supports entering VLLS standby for a configurable duration, optionally gated on a
button-press wake source (`<button> (0:no it, 1:it)` — "it" likely abbreviating "interrupt"),
and logs boot-time traces when it cannot determine why it woke up from standby (early wakeup, or
a timer wakeup, with a specific warning for each unknown-cause case) — consistent with a
battery-powered scale that spends most of its life in a deep sleep mode and must identify its
wake reason (button press vs. RTC/timer) on each boot.

```
battery_cal
charger
charger set_param <target%> <hyst%> [mv]
CM_ERROR_BATTERY
[err][CM] Battery too low for update!
get_battery
get_battery [adc]: get [adc] battery level
No charging param stored
[WSLIB] Battery level not found
5: battery charger
```

A battery-charger subsystem with its own calibration (`battery_cal`), configurable charge
target/hysteresis percentages and a millivolt override (`charger set_param`), and a direct
ADC-level readback command (`get_battery [adc]`). The Connection Manager explicitly refuses a
firmware update when the battery is too low (`"Battery too low for update!"`,
`CM_ERROR_BATTERY`), tying this subsystem directly into the boot/update flow in
`04-boot-and-update.md` as a precondition gate, not merely a status readout.

## Open questions

- No pseudocode function was individually attributed by address to any shell command or power/
  battery string in this pass; command dispatch (how a typed shell line maps to a handler
  function) was not traced.
- The specific Kinetis sub-family and its exact VLLS wake-source set (beyond the one button
  input named in the command help) were not determined.
