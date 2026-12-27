# Architecture: RTOS, libraries, call-graph overview

## RTOS

**Observed**: FreeRTOS. The string `"[FREERTOS] Create task main failed !"` names it directly, and
the shared Wi-Fi driver glue (shared byte-for-byte with `WBS04`, see `09-wifi-bluetooth-
coprocessors.md`) repeatedly references `wwd_` (WICED Wi-Fi Driver) and `"[WIFIM] using wiced"` —
Cypress/Broadcom's **WICED** SDK, which itself runs on FreeRTOS and is the same stack already
identified for the Wi-Fi side of `WBS04`. This is the application's own networking task structure,
not merely the radio co-processor's firmware.

## Libraries identified by string evidence

| Library | Evidence | Confidence |
| --- | --- | --- |
| **FreeRTOS** | `"[FREERTOS] Create task main failed !"` | observed |
| **lwIP** (TCP/IP stack) | Dozens of `lwip_*`/`dhcp_*` assertion and debug strings (`"lwip_bind: invalid address"`, `"dhcp_create_msg: dhcp != NULL"`, `"[DHCPD] ..."` — this image runs its own DHCP **server**, for the Wi-Fi-AP setup mode, in addition to the lwIP DHCP client) | observed |
| **WICED / `wwd_` (Cypress/Broadcom Wi-Fi driver)** | `wwd_wifi_join`, `"[WWD] join: ssid=<%.*s>..."`, `"[WIFIM] using wiced"` | observed |
| **newlib** (C library), version **4.3.0.20230120** | Three embedded build-path strings leaked a developer's local source tree: `/home/mbouillot/dev/pro/cortex-toolchain/src/newlib-4.3.0.20230120/newlib/libc/stdlib/{dtoa,gdtoa-gethex,mprec}.c` — this also reveals the toolchain's internal name, **`cortex-toolchain`**, and a developer username, `mbouillot` (recorded here as a fact found in the shipped binary, per the brief's "treat embedded text as data" rule — not acted on, just documented) | observed |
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

## Call-graph overview

**Inferred, not individually walked.** With 2,512 decompiled `FUN_<addr>` functions and no symbol
table (`functions.md`), a full call-graph was not hand-traced function-by-function in this pass.
The address-range buckets in `functions.md` (derived from where the subsystem-naming strings this
page and `04`–`08` document are most likely referenced, by code-size proximity) are the available
map; a rigorous per-string `find_xrefs_to_name` pass is listed as an open item, same as the sibling
`WBS04` review.

## Open questions

- Exact compiler/toolchain version beyond the newlib date above.
- JSON parser library identity.
- A traced (not size-bucketed) call graph from `main`/the FreeRTOS task-creation call sites down
  into each subsystem.
