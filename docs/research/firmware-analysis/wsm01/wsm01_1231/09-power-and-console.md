# 09 — Power management, LED and the UART console

Static analysis. Strings observed; semantics inferred.

## Power / battery (observed)

- `[EHCILL] Goto sleep, Change GPIo` and `[iAP] NotifyiPodStateChange : Sleep
  mode` — BT-driven low-power sleep.
- `Enable/disable power-on timelimit`, `ERROR : Accessory power mode request
  failed`, `<power_sensor>` argument on the acquisition commands (the pressure
  sensor front-end is powered only while sampling).
- Factory mode `5: battery charger` — a battery charger test path, implying the
  device is battery-backed (or has a charger IC). `[ACTEST]` covers the analog/
  charger self-tests.

Fine-grained sleep states and clock gating are handled per peripheral; exact power
states are **unknown** (no explicit state table string). (inferred)

## LED (observed)

- `<R G B Brightness>: value (0-255)` — an **RGB LED** with brightness, set from
  the console. (observed)

## GPIO console (observed)

A GPIO configuration command exposes pin modes:

```
<mode> is either OUTPP(push pull), OUTOD(open drain), OUTHD(high drive),
        IN(high-z), INPU(pull-up), INPD(pull-down), HIGHZ(disabled)
<state> is either 0 or 1
```

## UART / debug console (observed)

The firmware ships a rich text console (over UART). Commands seen:

| Command | Purpose (inferred) |
| --- | --- |
| `info` | "prints memory information" |
| `get_raw`, `get_raw_malloc`, `get_raw_math`, `get_mean` | pressure/sensor acquisition (see `04`) |
| `calib`, `calib do <pt_number>` | pressure/ADC calibration |
| `erase <fw\|bl\|all>` | erase firmware / bootloader / all (see `07`) |
| `byte_write <address> <byte>` | raw dblib write (see `05`) |
| `bkp <cmd>` | backup-register dump |
| `boot_trace <cmd>` | boot trace control |
| GPIO set (modes above), LED set (`<R G B Brightness>`) | board bring-up |

### Factory mode (observed)

A factory-test selector lists:

```
0: not in factory mode
1: weight verif
2: emc
3: functionnal test
4: force impe + hr
5: battery charger
```

Modes `1` ("weight verif") and `4` ("force impe + hr", impedance) name scale-type
tests. **No code backing a load cell or impedance front-end was found** — these
are a **shared Withings factory-test enumeration** reused across products; on a
sleep mat the relevant ones are the functional test, EMC and charger tests. "hr"
(heart rate) *is* implemented here (via the pressure signal). (inferred; the enum
labels are observed)

> Security note: the console offers direct flash erase/write and raw memory
> access. On a production unit this is normally gated (factory mode / a physical
> UART), but the gating logic was not traced. All of this is **data observed in
> the image**; nothing was executed. (unknown gating)
