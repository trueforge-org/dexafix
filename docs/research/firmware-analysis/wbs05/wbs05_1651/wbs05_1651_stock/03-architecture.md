# Architecture — `wbs05_1651_stock`

## RTOS and middleware stack (application section)

All items below are **observed** string evidence in `sections/application.bin`
(`strings -n 5|6`), cross-checked against the decompiled function/entry evidence in
`decompiled/application/`. None of this is from a symbol table — the image is stripped
(only `entry` and Ghidra-detected call `thunk_*` wrappers have non-`FUN_` names; see
`functions.md`); subsystem attribution here is from literal strings and task names actually
embedded in the data, which the firmware itself logs/prints at runtime.

- **WICED** (Cypress/Broadcom's embedded Wi-Fi/IoT SDK) — the `[WWD] join: wiced_res=%d,
  wifim_res=%d` string names WICED's "WWD" (WICED Wi-Fi Driver) layer by its own log prefix;
  `Could not initialize WWD thread[/ semaphore]`, `Could not start WWD thread` confirm a
  dedicated WWD RTOS thread drives the external BCM43438 radio.
- **lwIP** TCP/IP stack — `lwip_bind`, `lwip_connect`, `lwip_netconn_do_writemore`,
  `lwip_recvfrom_udp_raw`, `lwip_sendto`, `tcpip_thread`, `failed to create tcpip_thread mbox`,
  `TCPIP thread already launched` are lwIP's own internal log/assert strings verbatim.
- **An HTTP/HTTPS client+server stack** (name not identified from strings alone, but behaviour
  matches an http_parser-style implementation): `[HTTPD] Accept ERROR`, `[HTTPD] bind failed`,
  `[HTTPD] http_parser_execute rc=%d`, `HPE_CB_url`, `HPE_INVALID_HEADER_TOKEN`,
  `HPE_INVALID_URL` (the `HPE_*` prefix is the exact error-code naming convention used by
  Joyent's `http_parser` C library), `[HTTPS_CLIENT] Parser error %s`, `GET %.*s?%.*s HTTP/1.1`,
  `HEAD %.*s?%.*s HTTP/1.1`. **Inferred**: this is `http_parser` (the library WICED itself bundles
  for its HTTP server/client), not a bespoke parser.
- **TLS/X.509 client stack**: EC/ECDSA strings (`EC key for ECDH`, `Generic EC key`,
  `ecdsa-with-SHA1`/`ECDSA with SHA1`, `ecdsa-with-SHA256`/`ECDSA with SHA256`,
  `id-ecDH`, `-----BEGIN/END CERTIFICATE REQUEST-----`, `Extended Key Usage`) plus
  certificate-verification strings (`[CRTVFY] Certificate verification failed`,
  `[CRTVFY] Public key does not match`, `[CRTVFY] Unable to parse CA cert`,
  `Client certif not provisioned`, `Client keys not provisioned`). No `mbedtls`, `wolfssl` or
  `polarssl` literal library-name strings were found, so the specific TLS library was **not**
  identified by name in this pass (**unknown**); the OID-name strings (`ecdsa-with-SHA1`,
  `id-ecDH`) are generic ASN.1/X.509 names that several embedded TLS stacks (including WICED's
  bundled one) use verbatim. See `docs/developer/31-stock-tls-verification.md` for DexaFix's own
  prior findings on stock TLS verification behaviour, which this image was not re-tested against
  (static only).
- **RTOS tasks / threads** (names as embedded, each implying its own thread of control under
  whatever WICED's underlying RTOS is — ThreadX for WICED-SDK-based Broadcom/Cypress platforms is
  the common pairing, but no `ThreadX`/`tx_` literal string was found here, so this is
  **inferred**, not confirmed by name):
  - `tcpip_thread` — lwIP's own TCP/IP processing thread.
  - WWD thread (unnamed string, referenced via `Could not start WWD thread`) — radio driver.
  - `lwbtThread` ([LWBT] prefix) — Bluetooth stack driving the BCM4343x BT firmware and its
    dual-bank update mechanism (`FW0`/`FW1`).
  - `event thread` ([EVT] prefix) — generic event dispatch.
  - `AnimTask` — screen animation task ("[SCREEN] AnimTask task created").
  - `iAP2_Task` — Apple "Made for iPhone" accessory protocol (iAP2) task.
  - An unnamed "weight detector task" (`Fail to create weight detector task`) — the
    bio-impedance/weight measurement pipeline.
  - A DHCP server thread (`[DHCPD] create thread error %d`) for the scale's own Wi-Fi
    access-point/setup mode.
  - A packet/raw-data thread (`[RAW] Failed to start rawdata task`, `pkt thread already
    running/stopped`).

## Call-graph overview

- **Total decompiled functions**: `2633` in `application` (entry `0x19a4c`), `1412` in `wifi`
  (entry `0x2084`), `95` in `bootloader` (entry `0x9d8`). `bluetooth` has **no** decompiled
  functions (and no `decompiled/bluetooth/` directory), because it is a Broadcom BT radio
  firmware/configuration **data** blob (`BRCMcfgS`/`BRCMcfgD`/`BCM4...` strings, see
  `04-bluetooth.md`), not ARM code the application MCU executes directly.
- Symbol recovery is effectively nil: of `2633` application functions, only `59` have a
  non-`FUN_000xxxxx` name, and every one of those is either the synthetic `entry` label or a
  Ghidra-detected `thunk_FUN_<addr>` (a direct-jump trampoline to another local function) — see
  `functions.md`. No imported/exported symbol table, no debug info. Function *purpose* below is
  inferred entirely from referenced string literals, call shape, and cross-section consistency,
  never from a name Ghidra invented.
- **Shared code across models**: `wifi.bin` and `bluetooth.bin` in this WBS05 image are
  byte-identical to the same sections already analysed under `wbs04_2231_stock/` (SHA-256 match,
  see `evidence/{wifi,bluetooth}/copied-from.txt`). Only `application.bin` (firmware logic,
  version `1651`) and `bootloader.bin` (version `6`) are specific to this WBS05 capture.
- A deep, address-by-address call graph of all 2633+1412+95 functions was **not** hand-traced in
  this pass (out of scope for the time available); `functions.md` groups the inventory by address
  range and cites the representative, string-anchored functions this report does name. Anyone
  continuing this analysis can pull a full graph via `decompiled/<section>/decompile-index.json`
  (which lists every function's address and body range) plus REA's `get_call_graph`/
  `build_call_path` tools in a private Ghidra session, per the brief's "Deeper REA" section.

## Subsystem inventory (confirmed present, each detailed in its own page)

| Subsystem | Evidence | Page |
| --- | --- | --- |
| Boot / firmware update | bootloader mode strings, CRC/flash strings | `02-memory-and-boot.md` (boot flow), `04-boot-and-update.md` |
| Wi-Fi (WWD/lwIP, STA+AP, DHCP server) | WWD/lwIP/DHCPD strings | `05-wifi.md` |
| Bluetooth (LWBT stack, dual-bank radio fw, BLE GATT, SPP/RFCOMM, iAP2) | `[LWBT]`, `[BLE][GATT]`, `[RFCOMM CB]`, `iAP2_Task` strings | `06-bluetooth.md` |
| Withings/owner cloud protocol | `action=...&sessionid=...`, `ws.withings.net`, `com.withings.*` strings | `07-cloud-protocol.md` |
| TLS / certificate verification | `[CRTVFY]`, EC/ECDSA, cert-request strings | `08-tls.md` |
| Measurement / body composition | `calib`, `measure`, `fat_mass=...`, ADC/frequency strings | `09-measurement.md` |
| Display / screens | `LCD_ST7567A`, `LCD_UC1601`, `[SCREEN]`, backlight strings | `10-display.md` |
| User recognition | sparse (`user_id=%d`) — see page for caveats | `10-display.md` (folded in; see note) |
| UART / console (shell) | `shell>`, `UART IS CONNECTED`, Connection-Manager shell strings | `11-uart-console.md` |
| Power / battery | `battery_cal`, `charger`, `get_battery`, `CM_ERROR_BATTERY` strings | `11-uart-console.md` (folded in; see note) |

Two subsystems the brief lists (user recognition, power) have **thin** string evidence in this
image compared to the others; rather than pad a nearly-empty page for each, their findings are
folded into the nearest related page and called out explicitly, per golden rule 1 (minimal,
accurate documentation — no filler pages). See each page's own scope note.
