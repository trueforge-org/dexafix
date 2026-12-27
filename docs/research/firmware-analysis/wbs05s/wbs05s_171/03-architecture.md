# Architecture overview

Status: mostly **inferred** from strings and library identity; the call
graph itself could not be built for the subsystems that matter most, because
of the Ghidra auto-analysis coverage gap documented in
`02-memory-and-boot.md` ("Open questions — coverage gap"). Read that section
first: everything below the "libraries" heading is grounded in strings, not
in decompiled call paths.

## RTOS / task structure

**Inferred, not identified by name.** The `application` section clearly runs
multiple cooperating threads/tasks under *some* lightweight RTOS or
cooperative scheduler:

- `tcpip_thread` (`0x80753ad`) — lwIP's own standard thread name, strong
  evidence lwIP's TCP/IP stack runs as one scheduled task among others.
- `wpp_thread` / `WPP_THREAD_RUNNING` / `[WPP] wpp_thread task created` —
  a task for "WPP" (see `08-withings-cloud-protocol.md`; WPP packets also
  appear in the Bluetooth path as `BT_WPP`, so this looks like a shared
  framing/session layer used over more than one transport, not an
  HTTP-only concept).
- `lwbtThread` (`0x80673be`) — the Bluetooth stack's own thread.
- `Weight detector task`, `[SCREEN] AnimTask`, `event thread`
  (`evt thread`), and a packet thread (`pkt thread already stopped` /
  `already running`) round out a handful of further tasks for measurement,
  display animation and an internal event dispatcher.
- `Quit scheduler` (`0x80649d8`) is the only string that names "scheduler"
  directly.

No string in either `application.strings.txt` or `bootloader.strings.txt`
names a specific RTOS (no `ChibiOS`, `FreeRTOS`, `ThreadX`, `embOS`, …
identifier was found — see `strings.md` for the full extracted lists this
was checked against). **Unknown**: which RTOS (or in-house scheduler) this
is. The task-naming style ("X task created", "Fail to create X task") is
generic and not conclusive either way.

## Libraries and versions found (observed, from strings; see `strings.md` for every address)

| Library | Evidence | Version observed |
| --- | --- | --- |
| **lwIP** (TCP/IP stack) | `tcpip_thread`, `lwip_netconn_do_writemore: invalid length!`, `lwip_recvfrom_udp_raw: invalid arguments`, `lwip_bind`/`lwip_connect`/`lwip_sendto: invalid address`, `Timeout time too long, max is LWIP_UINT32_MAX/4 msecs` | not printed anywhere found; **unknown** |
| **picotls** (TLS 1.3) | `ptls_init_ed25519_client_certificate_dynamic:`, `[ed25519] %s\n`, `CLIENT_HANDSHAKE_TRAFFIC_SECRET`, `SERVER_HANDSHAKE_TRAFFIC_SECRET`, `TLS 1.3, client CertificateVerify`, `TLS 1.3, server CertificateVerify`, `tls13 ` — these are picotls's own internal label strings (the project is open source; these exact strings and the `ptls_init_ed25519_client_certificate_dynamic` function name are picotls API/internal naming) | not printed; **unknown** exact picotls release |
| **Cypress/Broadcom WICED Wi-Fi host driver** (`mhd_*`, `WDM`, `MHD`) | dozens of `mhd_wifi_*` command names (`mhd_wifi_join`, `mhd_wifi_set_passphrase`, `mhd_wifi_iscan`, …), `[WDM] join: …`, `[MHD] init error %d\n`, `host_wifi_prepare_join` | not printed directly in `application`; the paired **radio** firmware blob (the `wifi` container section) reports itself as `Version: 7.45.96_TOB (test) (gc019aadd) … Ucode Ver: 1043.20736 FWID: 01-cb831533` for a **BCM43430A1** chip — this is the radio-side firmware version, not the host driver's; the host driver (in `application`) is unversioned in the strings found |
| **Broadcom BCM43436S Bluetooth controller config** (`bt` container section) | `'4BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]'` | Bluetooth config/patch version `1018.1043` |
| A small in-house **HTTP client** (not a named third-party library) | raw request templates: `'POST %.*s?%.*s HTTP/1.1\r\nUser-Agent: Mozilla/4.0\r\n…'`, `'GET %.*s?%.*s HTTP/1.1\r\n…'`, `'HEAD %.*s?%.*s HTTP/1.1\r\n…'` | n/a |
| **DbLib** — in-house flash key/value store (see `05-storage-and-flash.md`) | `[DBLIB] …`, `[INITDBLIB] …` | n/a |

**Observed**, the User-Agent the device's own HTTP client sends is literally
`Mozilla/4.0` (from the request templates above) — i.e. the scale
masquerades as an old browser on every cloud request; this is **data
observed in the image**, reported here as a fact about the firmware, not
acted on.

## Call-graph overview

**Not produced in this pass.** The brief asks for a call-graph overview, but
building one meaningfully for the subsystems of interest (cloud protocol,
Wi-Fi host driver, BLE, TLS, display) would require decompiling the ~94 KiB
tail of `application` that Ghidra's auto-analysis never turned into
functions (see `02-memory-and-boot.md`) — out of scope for this static pass,
which was told not to re-run the bulk decompile. For the ~372 KiB of
`application` (and the bulk of `bootloader` and `wifi`) that *was*
decompiled, the functions found there are low-level primitives (string/
memory routines, small arithmetic/bit-twiddling helpers, and the two
section entry points covered in `02-memory-and-boot.md`) with no symbol
names, so a call graph over them would show topology without semantic
meaning. See `functions.md` for the grouped inventory of what *is*
decompiled.

## Subsystem map (what exists, from the container + strings)

| Subsystem | Lives in | Confirmed by | Doc |
| --- | --- | --- | --- |
| Boot / firmware update | `bootloader` (+ `application` as the update target) | `[BL]`/`[FW]` strings, boot-mode names, CRC gates | `04-boot-and-firmware-update.md` |
| Flash key/value store | `application` | `DBLIB`/`INITDBLIB` strings, dual-bank recovery | `05-storage-and-flash.md` |
| Wi-Fi host driver + radio firmware | `application` (`mhd_*`/WICED) + `wifi` container section (BCM43430A1 radio firmware) | `mhd_wifi_*` command names; `wifi` section's own version banner | `06-wifi.md` |
| Bluetooth / BLE | `application` (`[BT_WPP]`, `[SMP]`, `[BLE][GATT]`, `lwbtThread`) + `bt` container section (BCM43436S BT5.2 config) | HCI/SMP/GATT strings; `bt` section's own version banner | `07-bluetooth.md` |
| Withings/owner cloud protocol | `application` (`WsLib_*`, `action=…`) | the `action=` URL-parameter strings, `once`/session strings | `08-withings-cloud-protocol.md` |
| TLS | `application` (picotls) | certificate/TLS1.3 strings | `09-tls.md` |
| Measurement & display | `application` (`_handle_weight`, `[SCREEN]`, `factory_mode`) | weight/impedance strings, screen-state strings, the factory self-test menu | `10-measurement-and-display.md` |
| UART console / power | `application` + `bootloader` | `shell>` prompt, dozens of CLI command-help strings, `charger`/`get_battery`/`standby` strings | `11-uart-console-and-power.md` |

No distinct subsystem evidence was found for **user recognition** (matching
scale readings to a specific household member) as a standalone string
cluster; `_handle_weight`'s strings mention "Multiple users (%d) for
measure" and "measure assigned to one user..but Cannot find him"
(`0x8064ab6`, `0x8064aff`), which is covered under measurement in
`10-measurement-and-display.md` rather than as its own page, since no
further dedicated string cluster (e.g. a footstep/stance-recognition
algorithm name) was found beyond those two lines.
