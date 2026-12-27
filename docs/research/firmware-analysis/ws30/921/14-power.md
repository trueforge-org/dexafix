# Power

All strings **observed** in `evidence/application/bundle.json` /
`evidence/bootloader/bundle.json`.

## Low-power modes (Kinetis `VLLS`)

```text
go in VLLS standby mode for X seconds
Entering lowpower
```

`VLLS` ("Very Low Leakage Stop") is NXP/Freescale Kinetis-specific
terminology — the strongest single clue to the MCU family (see
[`02-memory-and-boot.md`](02-memory-and-boot.md)). A console-level or
automatic path puts the device into this mode for a specified duration.

## Wake/reset-cause diagnostics

```text
[BOOT_TRACE] *** WARNING *** Early wakeup cause not known
[BOOT_TRACE] *** WARNING *** Timer wakeup cause not known
```

The boot trace explicitly warns when it cannot classify why the device woke
— implying there normally *is* a known, enumerated set of wake causes
(e.g. button press, timer/RTC alarm, external interrupt) that the firmware
checks against a hardware register on boot. The register and its bit
layout were **not identified** (no SVD profile, no symbol).

## Battery

```text
Battery level not found
get_battery
Hardware Power Control:		 
```

`get_battery` is a console command (or internal query) with an explicit
"not found" failure path, and `action=new&…&batterylvl=%d&…` (see
[`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)) confirms
the battery level is reported to the cloud on every login/session-open
call. `"Hardware Power Control:"` reads as a diagnostic/status dump header
(its payload fields were not captured as separate strings in this pass).

## RTC

```text
rtc command
	init       : initialize rtc
	get_time   : get rtc time
rtc_sec=%lu
rtc_msec=%lu
```

A simple init/get-time RTC console command, with millisecond resolution
available in logs (`rtc_msec`) even though the console only exposes seconds
directly.

## External watchdog

```text
ewdog: Test watchdod   [sic]
	on : enable external watchdog
	off : disable external watchdog
	period <value> : set refresh period in ms
```

An **external** (board-level, not just the MCU's internal) watchdog with a
configurable refresh period, exercised through its own console command —
consistent with a production design that wants a hardware watchdog
independent of the MCU's own (possibly less trustworthy, if the MCU itself
hangs) internal one. The vendor's own typo ("watchdod") is preserved
verbatim as it appears in the image.

## iAP power-state bridging

```text
[iAP] NotifyiPodStateChange : Power ON
[iAP] NotifyiPodStateChange : Sleep mode
ERROR : Accessory power mode request failed
```

As an MFi accessory (see [`07-bluetooth.md`](07-bluetooth.md)), the scale
also receives/reports iPod/iPhone power-state transitions over the iAP
link, and can itself be asked to change its "accessory power mode" by the
paired device (with an explicit failure path when that request does not
succeed) — i.e. an iOS device can request the *scale's* power mode change,
not only observe the phone's own state. The exact semantics of "accessory
power mode request" (does it mean the scale enters/exits low power, or
something about the Bluetooth radio only) were **not confirmed**.
