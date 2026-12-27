# UART console and power

Status: **inferred from strings** (same coverage gap as elsewhere — the
console strings sit at `0x8064*`–`0x806d*`, above the `0x805e100` boundary
from `02-memory-and-boot.md`; the only strings in this area that *are*
backed by a decompiled function are the ones quoted for the bootloader's
fault handler in `04-boot-and-firmware-update.md`, which lies in a
different, lower-addressed section).

## A full interactive developer shell exists

`"\nshell>%s"` / `"\rshell>%s"` (`0x806c8aa`, `0x806c8b4`) is the prompt.
Dozens of commands were identified by their own help text across the
sections above and this one; collected here are the ones that don't belong
to a more specific subsystem page:

| Command | Purpose (from its own help text) | Address |
| --- | --- | --- |
| `get_battery [adc]` | read the battery level (optionally via a named ADC channel) | `0x8066c00` |
| `charger set_param <target%> <hyst%> [mv]` / `del_param` / `get_param` | configure/clear/read the battery-charger's target/hysteresis parameters | `0x8066c2e` |
| `battery_cal` | battery calibration (name only; no help text captured) | `0x806d256` |
| `bkp <cmd>` (`dump`, `erase <fw|bl|all>`) | dump or erase backup/retained registers, selectively for firmware, bootloader or all | `0x8066d15` |
| `boot_trace <cmd>` (`init`, `print`, `store`, `restore`) | manage a persisted boot-event trace/counter | `0x806831d` |
| `erase` (see `05-storage-and-flash.md`) | wipe application flash data, preserving MAC address, device secret and TLS client keys | `0x806d130` |
| `factory_mode [<mode>]` (see `10-measurement-and-display.md`) | read or set the factory self-test mode | `0x806a965` |
| `gpio: set/get GPIO` (`set <gpio> <mode> <state>`, `get`, `monitor <gpio> <duration_seconds>`) | direct GPIO pin control, including a timed monitor | `0x806ad33` |
| `gpio: Set/Reset GPIO of DAC` | separate GPIO helper specifically for a DAC's control pins | `0x806af98` |
| `run <lse/lsi1/lsi2/hse> <seconds> <gpio>` / `stop …` / `hse_capa <capa>` / `lsi2_trim <trim>` / `record <quartz>` / `read` | clock-output (MCO/LSCO) and oscillator-trim test commands — ties to STM32 RCC strings in `02-memory-and-boot.md` | `0x80655b1` |
| `wifi …` / `wifi_no_update …` / `wifi_update …` / `bt` / `do` (Connection Manager) | drive a Wi-Fi/Bluetooth/cellular sync, with or without allowing a firmware update | `0x8068b48` (see `04-boot-and-firmware-update.md`) |
| the Wi-Fi shell (`init`, `request`, `release`, `scan`, `join …`, …) | full Wi-Fi driver control from the console | `0x806f56f` (see `06-wifi.md`) |
| the Bluetooth/HCI shell (`up <mode>`, `hcicmd …`, `l2ping …`, `le_txtest`/`le_rxtest`, …) | raw HCI/BLE PHY test control from the console | `0x8067938` (see `07-bluetooth.md`) |

## Boot-trace / wakeup diagnostics

`"[BOOT_TRACE] *** WARNING *** Invalid boot trace code ID : %d\n"`
(`0x8068196`), `"[BOOT_TRACE] Boot Counter %s increased\n"` (`0x80681d4`),
`"[BOOT_TRACE] *** WARNING *** Timer wakeup cause not known"` (`0x80681fc`),
`"[BOOT_TRACE] *** WARNING *** Early wakeup cause not known"` (`0x8068236`)
— **inferred**: the device records why it woke up/booted (timer vs. "early"
wakeup vs. a normal cause) into a persisted trace, with named boot-counter
items, surviving warnings when the cause can't be classified. This is
distinct from the bootloader's own boot-*mode* machinery
(`04-boot-and-firmware-update.md`); this trace looks like an
`application`-side diagnostic log rather than a boot-mode decision input,
though the two could still interact — not confirmed either way.

## Power states

A `standby`/`shutdown` command set exists with several sleep depths:
`"\tshutdown\n\tstandby\n\tstop2\n\tstop1\n\tstop0\n"` (`0x8066437`) —
**inferred**: `stop0`/`stop1`/`stop2` match STM32L4-family low-power STOP
mode depths (progressively deeper RAM/clock retention), consistent with
the STM32 peripheral evidence in `02-memory-and-boot.md`; not confirmed
against a specific STM32 part. A separate low-level standby test exists:
`"go in VLLS standby mode for X seconds : <nb_seconds> <button>
(0:no it, 1:it)\n"` (`0x806d2fc`) with its own status strings
`"standby_delay=%d\n"` / `"standby=ok\n"` (`0x806d37c`, `0x806d38e`) —
**"VLLS"** ("Very-Low-Leakage Stop", a Kinetis/NXP naming convention) is
inconsistent with the STM32 "stopN" naming just above; **unknown** whether
this is leftover naming from a different MCU family used on an earlier
platform revision, or this task's naming inference for the `stop0/1/2`
commands is simply wrong. Not resolved in this pass.

A Connection-Manager-level battery gate on firmware updates exists
(`"[CM] Battery too low for update!\n"`, `CM_ERROR_BATTERY`, see
`04-boot-and-firmware-update.md`).

## Open questions

- *Unknown*: the exact MCU family/part — the STOP0/1/2 naming points to
  STM32, the VLLS naming points to NXP Kinetis; both can't be right for the
  same chip, and this task did not resolve the discrepancy (it may simply
  be two independently-named test commands for logically similar but
  different low-power features).
- *Unknown*: whether the UART console (and the Wi-Fi/BLE/HCI shells
  reachable from it) is reachable in production units or only on a
  debug/factory build — this image's own strings don't distinguish a
  "debug" vs. "release" build identity beyond the `(test)` tag on the
  bundled Wi-Fi radio firmware noted in `06-wifi.md`.
