# Architecture, runtime and libraries

## Container sections

| Section | Kind | Role observed from bytes and strings |
| --- | ---: | --- |
| bootloader | 4 | CRC/version/FUS-gated boot and update loader; see [boot notes](04-boot-and-firmware-update.md). |
| application | 1 | Product firmware: RTOS/tasks, cloud client, TLS, storage, measurement and Bluetooth/WPP. |
| wireless | 12 | Opaque radio blob; no decompile directory. Bootloader strings mention wireless firmware and FUS; exact contents unknown. |
| wifi | 13 | Thumb code for the WLAN chip, base assumed 0, reset `0x2258`; shared byte-for-byte with WBS05S 171; see [Wi-Fi](06-wifi.md). |

The application and the wifi blob are both ARM Thumb code. The wireless
section is not mapped or decompiled here. The number of physical
processors is not established from the container alone.

## Runtime and libraries identified by strings

- **Tasks and semaphores:** strings such as `Start wpan processing
  thread`, `[WBS13] Failed to create main task !!`,
  `Get wifi_join semaphore failed` and `Could not get mhd sleep
  semaphore`. No RTOS name string was found in the application.
- **Heap helpers:** `FUN_08066694` and `FUN_080666A4` are called as
  allocation/free helpers throughout (for example by the TLS verifier
  and HTTP code).
- **picotls-style TLS:** `ptls_init_ed25519_client_certificate_dynamic:`,
  TLS 1.3 key-schedule labels and CertificateVerify context strings;
  see [TLS](09-tls.md). These point to picotls or a related
  implementation without a version string.
- **lwIP and WICED/WWD strings:** `lwip_netconn_do_writemore: invalid
  length!`, `lwip_recvfrom_udp_raw: invalid arguments`,
  `LWIP_UINT32_MAX/4`, `select_cb->prev` assertions, the console help
  text `init (init WICED & lwIP)`, `mhd_download_firmware`, `[MHD]`
  messages, `bsscfg:sup_wpa` and `bcm43438_request`. The code uses
  these library names; the exact Wi-Fi hardware part is not proven from
  them.
- **HTTP parser strings:** `HPE_INVALID_VERSION`, `invalid HTTP
  version`, `invalid character in content-length header` and
  `transfer-encoding`/`chunked`, consistent with an http-parser-style
  parser.
- **MAX30009 driver strings:** `[MAX30009]` logs and a `BIOZ_*`
  register-name block; see [measurement](10-measurement-body-composition.md).
- **Crypto helpers:** AES tables at application offsets `0x78820` to
  `0x79820` (four 1,024-byte tables) and S-box at `0x0809D96E`, used
  by `FUN_0804A0D4`; SHA-256 init/update/final routines used by the
  login hash; Ed25519 strings in the TLS path. See
  [TLS](09-tls.md).

## Subsystem strings and call-graph chains

Application log tags bind areas together, for example `[WBS13]`,
`[WEIGHT]`, `[SCALE]`, `[BIOZ]`/`[MAX30009]`, `[WPP]`/`[BT_WPP]`/
`[WPAN]`, `[WS]`/`[HTTPS_CLIENT]`/`[CM]`, `[ed25519]`/`[verify_cert]`/
`[AES_CMAC]`, `[DBLIB]`/`[INITDBLIB]`/`[FLASH CACHE]`/`[CFS]` and
`[EVT]`. An event-bus string is `[EVT] post`; named events include
`SETUP_HTTPD_REQ_RCVD_EVT`, `ADV_DISABLE_EVT` and
`BT_PINCODE_DISPLAY_EVT`.

The application has 2,922 indexed functions (median body 56 bytes; 41
over 1 KiB; largest `FUN_08050444`, 5,214 bytes). Address buckets are in
[functions.md](functions.md); they do not define subsystem boundaries.

Some traced chains:

- Cloud: `FUN_080459CC` reads the host string; `FUN_08045B38` builds
  the URL with `appliver`/`appname` and calls `FUN_0802C4B4`; URL
  parsing and connection choice are `FUN_0802C338`/`FUN_0805EC50`;
  `/once` is `FUN_0804746C`, `/session` is `FUN_08047C20`, and the
  session-response handler is `FUN_08047568`. See
  [cloud protocol](08-cloud-protocol.md).
- Bluetooth WPP: `FUN_08042340` unpacks a packet and calls
  `FUN_08041DD8`, which dispatches to `FUN_08043124`, `FUN_08044038`,
  `FUN_08044388` and `FUN_080445E8`. See
  [Bluetooth/WPP](07-bluetooth-wpp.md).
- Shell: strings include `[SHELL PLUGINS]`, `Overloading previous
  instance of plugin %s` and `firmware's version not compatible`; the
  console help strings are in
  [display and console](11-display-recognition-console-power.md).

Ghidra's function index is not a complete map of executable bytes.
Some real routines are absent from it, including the update-offer
handlers at `0x08047A68` and `0x08047A90`, the TLS CertificateVerify
callback at `0x080284DC`, and code in the gaps around `0x08034590` to
`0x08034B98` and `0x08035900` to `0x08035AD8`. They are identified in
the relevant pages by address and local disassembly.
