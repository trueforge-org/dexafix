# Wi-Fi subsystem

Status: inferred from strings in both the `application` section (the host
MCU's Wi-Fi driver/manager code) and the `wifi` container section itself
(the Broadcom coprocessor's own firmware blob). No function-level
pseudocode walk of the host driver was done beyond the cloud-protocol
anchors in `07-cloud-protocol-and-tls.md`.

## The Wi-Fi coprocessor

- **Chip:** Broadcom **BCM43430A1** (802.11 b/g/n + Bluetooth combo).
  Identity string recovered from the `wifi` container section itself:
  `'wl%d: Broadcom BCM%s 802.11 Wireless Controller %s'` and the full ROM
  banner `'43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-
  keepalive-aoe-lpc-swdiv-srfast-fuart Version: 7.45.45.17 CRC: 7fde6310
  Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID:
  01-f3ac5915'` (observed, `evidence/wifi`, see `02-memory-and-boot.md` for
  why this blob has no Cortex-M vector table of its own).
- **Host-side stack:** Broadcom **WWD** (WICED Wi-Fi Driver) on the MCU
  talks to the coprocessor; `lwIP` provides the host's own TCP/IP stack
  (`03-architecture.md`).

## Host driver / manager (application section, `[WWD]`/`[WDM]`/`[WIFIM]`/`[WIFIMFW]`)

- Join/scan: `'[WWD] join: ssid=<%.*s>, sec=0x%08x, key=<%.*s>'`,
  `'[WWD] join: wiced_res=%d, wifim_res=%d'`, `'[WDM]
  wwdm_join_event_handler: leave. state=%d, wifim_err=%d, stopped=%d'`.
- A **Wi-Fi manager** layer (`[WIFIM]`) sits above WWD and owns connection
  state, DHCP, static-IP, and AP mode: `'[WIFIM] connect: use static ip'`,
  `'...no IP settings (use DHCP)'`, `'ap_start: bad state %d'`, `'ap_stop:
  bad state %d, apsta = %d'` (station+AP concurrent mode, "apsta"),
  `'[WIFIM] netif_up: use DHCP'`/`'use static ip'`/`'DHCP timeout'`.
  Country-code handling: `'[WIFIM] country IE not found, use default
  country'`, `'country "%s" is mapped to "%s"'`.
- **SSID/credential storage:** console commands `set_ssid <ssid> <auth>
  [<key>]`, `get_ssid`, `del_ssid`, `get_bssid`, with a DB-backed default
  (`'Default SSID not set in DBLib. Use set_ssid command to save a
  SSID.'`) — "DBLib" is the firmware's small persistent key/value store
  (also used elsewhere in the firmware; not further traced here).
  `'2 : wep shared'` is one literal value of an authentication-type
  enumeration in the console help text; the other values were not
  recovered as strings (printed numerically).
- **Firmware block loader** (`[WIFIMFW]`): loads the `wifi` container
  section into the coprocessor from a dual-bank external-flash store at
  bring-up — see `04-storage-and-flash.md` for the bank/CRC mechanism
  (`FWBLK_IE_WIFI`, `wifi_crc_1`/`wifi_crc_2`).

## WPP over Wi-Fi (`[WPP]`)

The scale's own binary command protocol ("WPP") runs over both Wi-Fi and
Bluetooth transports (the Bluetooth side is in `06-bluetooth.md`). Over
Wi-Fi the setup/AP-mode flow is explicit in strings:

- `': start scale setup, waiting for wifi or bt incomming connections'`
- `SCALESETUP_WIFI_SETUP_EVT`, `SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_DONE_EVT` — the scale puts itself into
  an **AP mode with a DHCP server** (`[DHCPD]`) during setup, which is what
  a phone/tablet connects to in order to hand it real Wi-Fi credentials.
- WPP packet handling: `'[WPP] CMD WIFI PARSED'`, `'[WPP] Process fw
  update, packet size [%d]'` (firmware updates can themselves be delivered
  over the WPP channel, not only via the cloud session), `'[WPP]
  wifim_wpp_connect failed rc = %d'`, `'[WPP] received
  WPP_TYPE_WIFI_ENABLE'`, `wifi_enable = %d`, `'[WPP_WIFI] /!\\ erasing
  WIFI conf !'` (a literal backslash-escaped warning in the source),
  `WPP_WIFI_COUNTRY_SET`/`_GET`/`_DEL`.
- Scan reporting: `'[WPP] Start scanning of all SSIDs'` / `'...of SSID
  <%.*s>'`, `'SSID: <%.*s>'`, `'BSSID: %02x:...'`, `'hidden SSID, skip'`.
- `'[WPP] App version = %ld'` — the companion app reports its own version
  as part of the WPP handshake.

## Reconnect / recovery

`'WIFI RECONNECT POST UP'`, `'WIFI RECONNECT'` plus the `[CM]` Connection
Manager states `CM_STATE_WIFI_CONNECT`, `CM_STATE_WIFI_UPDATE`,
`CM_ERROR_WIFI_FAILURE` (`03-architecture.md`) show Wi-Fi join failures are
handled by a dedicated state machine with its own reconnect/backoff logic,
separate from the WWD/WIFIM layers that actually perform the join.

## Open questions

- The authentication-type enumeration behind `set_ssid <ssid> <auth>
  [<key>]` was only partly recovered (`2 : wep shared` is the only named
  value found in strings); WPA/WPA2/open values are presumably numeric
  constants without accompanying help text.
- No function addresses for the host-side WWD/WIFIM code were resolved to
  specific pseudocode in this pass (the string-literal-pool cross-reference
  technique used for the cloud protocol in `07-cloud-protocol-and-tls.md`
  was not repeated for every Wi-Fi string; this page is string-evidence
  only).
