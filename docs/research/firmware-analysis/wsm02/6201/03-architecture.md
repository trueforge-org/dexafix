# Architecture: RTOS, libraries, call-graph overview

## RTOS

**Observed**: FreeRTOS. The string `"[FREERTOS] Create task main failed !"` names it directly, and
the application references `wwd_` and WICED. The host driver is separate
from the [shared radio image](09-wifi-bluetooth-coprocessors.md).

## Libraries identified by string evidence

| Library | Evidence | Confidence |
| --- | --- | --- |
| **FreeRTOS** | `"[FREERTOS] Create task main failed !"` | observed |
| **lwIP** (TCP/IP stack) | Dozens of `lwip_*`/`dhcp_*` assertion and debug strings (`"lwip_bind: invalid address"`, `"dhcp_create_msg: dhcp != NULL"`, `"[DHCPD] ..."` — this image runs its own DHCP **server**, for the Wi-Fi-AP setup mode, in addition to the lwIP DHCP client) | observed |
| **WICED / `wwd_` (Cypress/Broadcom Wi-Fi driver)** | `wwd_wifi_join`, `"[WWD] join: ssid=<%.*s>..."`, `"[WIFIM] using wiced"` | observed |
| **newlib** (C library), version **4.3.0.20230120** | Embedded `cortex-toolchain` paths name the newlib source version | observed |
| **picotls** (TLS 1.3 implementation) | `ptls_init_ed25519_client_certificate_dynamic:` — the `ptls_` prefix is picotls's own naming convention; see `06-tls.md` | observed |
| A small JSON parser, name unconfirmed | `"[WPP] ERR JSON_parser_done KO"`, ` WSLIB_JSON_ERROR` | observed (strings only; not cJSON/jsmn by name) |

No GCC/Clang version banner string was found (compiler identity unconfirmed beyond the newlib
version above, which at least bounds the toolchain generation to ca. early 2023 or later).

## WsLib — the shared Withings cloud-sync library

**Observed**: the `[CM]`/`WsLib_*`/`WSLIB_*`-prefixed strings (`"[CM] Store sleep data failed with
error code %d"`, `WsLib_FirmwareUpdateChunked retry`, ` WSLIB_SIGNATURE_ERROR`, `
WSLIB_JSON_ERROR`) are the same "Connectivity Manager"/"WsLib" cloud-sync library already
documented for the scale family's `05-network-protocol.md` pages (`action=new&...`, `action=create
&sessionid=...`, `v2/measure`, `maint?action=store&...`). This is a library DexaFix's own device
taxonomy would call "shared across Withings device firmware", not something specific to the Sleep
Analyzer — see `05-network-protocol.md` for the endpoints this image actually calls.

## Traced paths

The [update handler](04-boot-and-update.md) and the [matrix processing
stages](08-measurement-display-power.md) were followed through the saved
Ghidra output. [Function counts](functions.md) do not assign areas of
flash to subsystems. The complete task graph and exact compiler version
were not recovered.
