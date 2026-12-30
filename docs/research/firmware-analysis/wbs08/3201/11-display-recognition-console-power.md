# Display, recognition, console and power

Offsets below are relative to the application section. The evidence
is static; no firmware or console command was run.

## Display and product strings

`[SCALE_SCREEN] Not enough memory for partner screens` at `0xA420B`
and `[SCREEN THREAD] Unknown screen source %d` at `0xA2AF1` name the
scale display and its screen thread. `[SCREEN] BMI %d, %d, %d` at
`0xA2ACE` and the pregnancy total-gain screen diagnostic at `0xC00BC`
identify two screen types. The custom-screen transfer and storage
messages at `0xB8019` and `0xB8108` refer to WPP. The cloud screen
requests are listed separately in [cloud protocol](08-cloud-protocol.md).

The `WBS04SCREEN` identifier at `0xA2CF1` is consistent with shared
screen code. It is not a WBS04 product identifier for this image.

The RRE font console help includes `rre_font init` (`0xA43BE`),
`rre_font list` (`0xA43CC`), `rre_font font <font_idx>` (`0xA43DA`),
`rre_font color <565 RGB color>` (`0xA43F3`) and
`rre_font print <x> <y> <string>` (`0xA4412`). The `565 RGB` label is
observed; its reading as five red, six green and five blue bits follows
from the format name. These strings do not identify the panel controller.
Backlight has separate help (`backlight: Set the backlight`, `0xA9626`)
and a set-value log (`0xA97BD`).

## User recognition

`No users in dblib.` at `0xA2CAC` names the empty roster case. The cloud
string block logs the number of users parsed (`0xB9E26`) and changes to
`DBLIB_IE_USERS` (`0xB9E3E`), linking the roster to DBLIB. The weight
path logs `[WEIGHT] Choosing between:` at `0xA30A3` and
`[WEIGHT] user select :` at `0xA312B` (trailing space in the literal).
See [measurement](10-measurement-ecg-bia.md) for the adjacent weight
features. The selection rules and thresholds were not traced.

## Console and plugins

The UART connection banner at `0xA2830`, `shell>` prompt at `0xB29EB`,
`Available commands:` at `0xB0799` and `exit shell` at `0xB2B2B` are
static evidence of an interactive UART shell. The port mapping and
access conditions were not checked on hardware.

The shell has a loadable plugin interface. Its help strings include:

| Application offset | Observed help | Role named by help |
| --- | --- | --- |
| `0xB3652` | `plugin load <plugin name> <size>` | Register a plugin sent in hexadecimal. |
| `0xB36B1` | `plugin load_bin <plugin name> <size>` | Register a plugin sent in binary. |
| `0xB370F`, `0xB3740`, `0xB376D` | `plugin delete`, `plugin list`, `plugin purge` | Manage registered plugins. |
| `0xB37EF` | `exec <plugin bin size> <plugin args>` | Execution entry named by the shell help. |

`Firmware version: %i. Plugin compatible with %ld.` at `0xB396A` and
its incompatibility error at `0xB3930` name a firmware-version check.
`Error, plugin's signature does not match its content.` at `0xB399D`
names a signature check. These errors establish neither the signature
algorithm nor whether the same checks apply to every entry point.

## Power and battery

The charger logs `[CHGR] set I=%d`, `[CHGR] enable` and
`[CHGR] disable` (`0xA2F17` through `0xA2F36`), followed by an init log
at `0xA2F45`. `USB plugged` is at `0xA2E13`. The string at `0xA2FA7`
groups USB unplug, button press and weight detection, identifying
candidate wake or exit events; the exact event-to-state transitions
were not traced. Battery help at `0xA9878` names `get_battery [adc]`.

`STANDBY` (`0xA39C1`) and `go in VLLS standby mode for X seconds`
(`0xB3502`) name low-power states. VLLS (Very-Low-Leakage Stop) is a
low-power terminology used by multiple vendors; it does not confirm
a Kinetis part or identify which mode actually runs. Current consumption was not measured.

The Connection Manager (CM) logs a successful session start at
`0xABAA6` and a low-battery update refusal at `0xAB714`. Its error-name
table includes:

| Application offset | Observed error name |
| --- | --- |
| `0xABFEB` | `CM_ERROR_BATTERY` |
| `0xABFFC` | `CM_ERROR_WIFI_INIT` |
| `0xAC00F` | `CM_ERROR_WIFI_CONNECT_OTHER` |
| `0xAC02B` | `CM_ERROR_WIFI_JOIN_BAD_KEY` |
| `0xAC08F` | `CM_ERROR_WS_START_SESSION` |
| `0xAC11C` | `CM_ERROR_WS_STOP_SESSION` |

The names distinguish battery, Wi-Fi and cloud-session failures. The
numeric enum values and the update battery threshold were not traced.
See [boot and firmware update](04-boot-and-firmware-update.md) for the
update paths.

## Build provenance

The observed build string at `0xC92B4` is
`2025-10-16 11:07:17+02:00 on psiclet-P15v`. The same build host is
recorded for
[WBS13 1311](../../wbs13/1311/11-display-recognition-console-power.md).
That is provenance evidence, not proof of identical source revisions.
