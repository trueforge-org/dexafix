# 03 — Software architecture (WBS13 stock 1311)

All claims are grounded in strings and function addresses in the carved
sections. Function names are Ghidra `FUN_<addr>` placeholders (the image has **no
symbol table**); the inferred roles come from referenced strings (see
`functions.md` and `strings.md`). Addresses are application virtual addresses
(base `0x08008000`) unless noted.

## Four firmware components, two processors

| Component | Section | Role (confirmed) |
| --- | --- | --- |
| Bootloader | `bootloader` (kind 4) | CRC-checked multi-image flasher; stages from external flash; updates app, wireless coprocessor and itself. |
| Application | `application` (kind 1) | The product: RTOS, shell/console, Wi-Fi host driver, BLE/WPAN stack, scale measurement + body composition, the Withings cloud client, TLS, storage (DBLIB). |
| Wireless stack | `wireless` (kind 12) | Opaque STM32 radio-coprocessor (BLE link layer) binary, flashed via FUS. No decompile dir (data/radio blob). |
| WLAN firmware | `wifi` (kind 13) | Broadcom/Cypress WLAN chip firmware downloaded to the combo radio (`mhd_download_firmware`). Runs on the chip's own ARM core (armv7-m). |

So there are at least three code domains: the STM32 application core, the STM32
BLE radio coprocessor (wireless blob), and the Wi-Fi combo chip (wifi blob).

## RTOS and task model (observed)

- A **preemptive RTOS with semaphores and tasks** is present: strings `Get
  wifi_join semaphore failed`, `Get ioctl_sleep semaphore timeout`, `Could not
  get mhd sleep semaphore`, `Start wpan processing thread`, `[WBS13] Failed to
  create main task !!`. The specific RTOS is **not named** in strings
  (**unknown**; the Broadcom "MHD/MKD" layer below is WICED-style). Memory is
  managed by a heap (`FUN_08066694` = `malloc`-like allocator, `FUN_080666A4` =
  free; both appear throughout).
- The application is organised into **lettered/bracketed subsystems** visible in
  log tags: `[BL]`, `[FW]`, `[WCO]` (bootloader/flash), `[WBS13]`, `[WEIGHT]`,
  `[SCALE]`, `[m …]` (measurement), `[BIOZ]`/`[MAX30009]` (impedance front-end),
  `[WPP]`/`[BT_WPP]`/`[WPAN]` (Bluetooth protocol), `[WS]`/`[HTTPS_CLIENT]`/`[CM]`
  (cloud/connection manager), `[ed25519]`/`[verify_cert]`/`[AES_CMAC]` (crypto),
  `[DBLIB]`/`[INITDBLIB]`/`[FLASH CACHE]`/`[CFS]` (storage), `[EVT]` (event bus),
  `[RTC]`, `[ADC]`, `[JM]`.
- An **event bus**: `[EVT] post <%s> (id=%d) data=%p`, named events such as
  `SETUP_HTTPD_REQ_RCVD_EVT`, `BT_PINCODE_DISPLAY_EVT`, `ADV_DISABLE_EVT`.

## Interactive shell / plugin console (observed)

A rich developer console with registrable command "plugins" exists (strings
`[SHELL PLUGINS] Overloading previous instance of plugin %s`, `Error, firmware's
version not compatible with the plugin`). Commands seen include `device_setup`
(`listen`, `btconnect`, `get_factory_state`, `set_factory_state`),
`factory_state`, `gpio`, `get_battery`, `bt` (BLE: `up`, `ping`, `l2ping`),
`get`/`PWM`/`adc`, `session [fwupdate=0]`, MAX30009 (`init`, `release`, `basic`,
`vref_en`, `calib_on_electrode`), and RTC (`get_time`, `get_ms`). This is a
UART/console surface (see `11-…`).

## Libraries and third-party code found

- **picotls** (TLS 1.3) in the application: `ptls_init_ed25519_client_certificate_dynamic`,
  the TLS 1.3 key-schedule labels (`CLIENT_HANDSHAKE_TRAFFIC_SECRET`,
  `SERVER_TRAFFIC_SECRET_0`, `EXPORTER_SECRET`, `TLS 1.3, client/server
  CertificateVerify`). See `09-tls.md`.
- **Broadcom/Cypress WICED-style WLAN stack**, split across app (host driver:
  `bsscfg:*`, `IOVAR`/`IOCTL`, `mhd_download_firmware`, `[MHD]`/`[MKD] ASSERT`)
  and the `wifi` blob (chip firmware: `wlc_*`, `wl%d: … version %s … FWID
  01-%x`, banner `7.45.96_TOB`). See `06-wifi.md`.
- **lwIP-style TCP/IP** (strings `l2cap_input: chained pbuf not supported`,
  `no previous fragment, this must be the first fragment!`, `select_cb->prev`),
  and an **http-parser** family (`HPE_INVALID_VERSION`, `invalid HTTP version`,
  `invalid character in content-length header`, `transfer-encoding`/`chunked`).
- **Analog front-end driver for the Maxim MAX30009 BioZ** (bio-impedance)
  sensor: dozens of `BIOZ_*` register names, `[MAX30009] …`. See `10-…`.
- A floating-point maths core for body composition (`bia compute …`, uses
  `VectorSignedToFloat`, FPU). See `10-…`.

## Call-graph shape

The application holds **2,922 functions**; most are small (median body ≈ 57
bytes), with 133 functions over 1 KiB — the usual embedded shape of many leaf
helpers around a few large state machines (the largest bodies are the WLAN host
driver, the TLS record engine `FUN_0804E950`/`FUN_0804DDBC`, and the WPP/event
dispatchers). The cloud client is a clear cluster: `FUN_0804746C` (`/once`) and
`FUN_08047C20` (`/session` login) call a shared HTTP transport
(`FUN_08045C78`) that drives the request builder `FUN_0802C4B4` ("POST …
HTTP/1.1") over the TLS setup `FUN_0805E670`. The Bluetooth side centres on the
WPP packet dispatcher `FUN_08042340` → the command switch `FUN_08041DD8`.
