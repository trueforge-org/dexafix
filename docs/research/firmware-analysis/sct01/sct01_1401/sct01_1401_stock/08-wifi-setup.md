# Wi-Fi and setup server — `sct01_1401_stock`

Observed from application strings. The WLAN silicon's own firmware is the
`wifi` section (`11-radio-coprocessors.md`); this page covers the **host-MCU**
Wi-Fi/setup logic.

## Wi-Fi client (observed)

- IP stack: **lwIP** (`lwip_bind/connect/sendto`, `netconn_getaddr`).
- Driver: Broadcom **DHD** over SDIO to the WLAN chip (`[DHD_RTOS]`, `broadcom
  wl`, `%s: Broadcom SDPCMD CDC driver`, `Read %x, instead of 0xFEEDBEAD from
  the WLAN chip` — the DHD bus-ready magic, `bcm ready`, `bcm4330_request:
  pwron/pwroff module`). Note the host driver uses legacy `bcm4330_*` symbol
  names, while the actual radio blob reports **BCM43430A1**
  (`11-radio-coprocessors.md`) — the driver name is historical, **observed**.
- Security modes listed (observed): `wep shared`, `wpa1 aes`, `wpa1 tkip aes`,
  `wpa2 aes`, `wpa2 tkip aes` — a WEP/WPA1/WPA2 client.
- Runtime: `[MAIN] WIFI RECONNECT`, `WiFi Update thread`, `Wifi connect result:`,
  `Wifi Key Error`, `Wifi address 0x%x`, `Wifi size 0x%x`, `Country ... NOT
  supported, fallback`.

## Setup / provisioning server (observed)

When unprovisioned, the device runs a soft-AP + local HTTP server so a phone can
hand it Wi-Fi credentials:

- Setup state machine events: `SCALESETUP_WIFI_SETUP_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_DONE_EVT`, `SCALESETUP_HTTPD_REQ_RCVD_EVT`,
  `SCALESETUP_LISTEN_TIMEO_EVT`, `SCALESETUP_ACTIVITY_TIMEO_EVT`.
  (The `SCALESETUP_` prefix is the shared Withings setup framework name; this
  product is a thermometer, not a scale.)
- HTTP server (`[HTTPD]`): `Accept ok/ERROR`, `bind failed`, `Body received:
  sz=%d`, `End of body received`, `Found resource %p, type=%s`, `Client served,
  disconnect`.
- CGI endpoints (observed): `/cgi-bin/probe`, `/cgi-bin/wifi_scan`,
  `/cgi-bin/wifi_connect`.
- JSON responses (observed):
  - probe: `{"status":0,"body":{"probe_reply":{"name":"%s","mac":"%s","mfg_id":%u,"bl_version":%u,"soft_version":%u}}}`
  - scan: `{"status":0,"body":{"wifi_ap_scan":[ ... ]}}`
- Entry point: `device_setup listen : start scale setup, waiting for wifi or bt
  incomming connections`; factory-state getters/setters
  (`device_setup get_factory_state`, `set <state>`).

**Inferred** flow: the phone app connects to the device's AP (or over BT), calls
`/cgi-bin/probe` to identify it (name, MAC, mfg id, bootloader + software
version), `/cgi-bin/wifi_scan` to list nearby APs, and `/cgi-bin/wifi_connect`
to deliver the chosen SSID + key; the device then joins the network and reaches
`ws.withings.net`.

## Unknowns

- SDIO vs other host bus to the WLAN chip (SDPCMD/CDC suggests SDIO;
  **inferred**).
- Exact `/cgi-bin/wifi_connect` request body (credential fields) — not dumped.
