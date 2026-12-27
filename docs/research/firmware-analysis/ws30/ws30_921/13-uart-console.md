# UART / debug console

The release build was evidently **not stripped of its engineering debug
console**: `application.bin`'s strings include full help text for a
substantial command set, implying a text-based command-line interface was
compiled in and, at minimum, reachable through some interface (most likely
a UART, given the vintage and the `rtc`/`bkp`/`ewdog`/`gpio` command set
below, which are the kind of commands an engineer would want at a serial
prompt during bring-up). **Whether this console is reachable on a
production-shipped unit** (always-on UART header, a hidden key-combo to
enable it, disabled entirely and only the strings remain as dead weight) was
**not determined** in this pass — no UART driver initialisation or input
dispatch loop was traced to a specific function.

## Commands found (grouped by subsystem; verbatim help text)

| Command | Help text (verbatim, line-wrapped for readability) | Covered in |
| --- | --- | --- |
| `weight` | `get <mode> <samples> <nb_no_dac> <nb_dac>`; `convcurve …`; `parallel …` | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `adc` | `get <adc> <channel> <pin> [<samples>=1]` | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `multi_adc` | `get <pin0a> <pin0b> <pin1a> <pin1b> <dma_used>` | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `dac` | `init` / `set <value>` / `release` | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `gpio` | generic GPIO set/get, **and** a second, DAC-specific `gpio` variant | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `flash` | `readid` / `readconfig` / `erase all/firm` / `erase range …` / `dump …` / `dumpfirm` / `write …` | [`05-storage-and-flash.md`](05-storage-and-flash.md) (external-flash variant; the internal-flash commands are a separate group) |
| (internal flash) | `erase range <offset> <length>` / `dump <offset> <size>` / `byte_write <address> <byte>` | [`05-storage-and-flash.md`](05-storage-and-flash.md) |
| `dblib` | `[subs]add <id> <size> <datahex>` / `del <id>` / `dump [<bank> [<id>]]` | [`05-storage-and-flash.md`](05-storage-and-flash.md) |
| (Wi-Fi) | `init` / `join …` / `set_ip …` / `set_ssid …` / `get_ssid …` / `del_ssid …` / `pktgen …` / `ioctl …` / legacy `up …` | [`06-wifi.md`](06-wifi.md) |
| (Bluetooth HCI) | `up <mode>` / `down` / `hcicmd <ogf> <ocf> […]` / `hcicmd2 <opcode> […]` / `flush` / `ping <addr> <msg>` / `listen` / `connect <reason>` / `l2ping <bdaddr> [<count>]` | [`07-bluetooth.md`](07-bluetooth.md) (raw HCI access — a significant engineering-console capability if reachable) |
| `device_setup` | `listen` / `btconnect <reason>` (`user_request=0x01`, `device_request=0x02`, `firmware_update=0x03`) | [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) |
| `lcd` | `showtest <id>` | [`11-display.md`](11-display.md) |
| `backlight` | `init` / `set <value>` / `release` | [`11-display.md`](11-display.md) |
| `bkp` | `dump` (all backup registers) | — (not otherwise covered; backup/retained registers, likely holding the boot-mode request from [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md), **not confirmed**) |
| `rtc` | `init` / `get_time` (and `rtc_sec=%lu` / `rtc_msec=%lu` log lines) | [`14-power.md`](14-power.md) |
| `ewdog` | `on` / `off` / `period <value>` (external watchdog) | [`14-power.md`](14-power.md) |
| `settz` | `get` / `set <value in second>` (timezone) | — |
| `factory_mode` | get/set mode `0`:normal / `1`:weight verif / `2`:emc / `3`:functional test | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `perso` | "Modify board personnalization (type 'perso help' for details)" | — (board personalisation data; fields not enumerated in this pass) |
| `session` | `assoc_v2 <token>` / `session [fwupdate=0]` / `send_raw_data` | [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) |
| `curpower` | (listed under power strings; no help text captured) | [`14-power.md`](14-power.md) |
| (reset-context) | `dump` / `erase` (all reset ctx) / `gen` (generate hardfault) | — (a deliberate hard-fault-generation command — useful for crash-handler testing, also a potential DoS primitive if reachable without authentication) |

## Security note (observed, not exploited)

The raw-HCI (`hcicmd`), raw-flash (`write <offset> <size> <data>`,
`byte_write <address> <byte>`), raw-ioctl (`ioctl <cmd> <set/get> [buf]`),
and deliberate-hardfault commands are each, by themselves, a meaningful
capability if this console is reachable without physical disassembly or
authentication. This pass found **no evidence either way** about
reachability (no UART peripheral address was confirmed, no "enter console"
gesture or password string was found). Recorded as an open question for a
future hardware-based or deeper static pass, not as a finding of an
exploitable vulnerability.
