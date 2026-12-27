# Network protocol: Wi-Fi client/AP and the Withings cloud sync

## Wi-Fi

**Observed** (from `evidence/application/bundle.json` strings):

- **Station mode** (joining the home network): `wwd_wifi_join`, `"[WWD] join: ssid=<%.*s>,
  sec=0x%08x, key=<%.*s>"`, `"[WIFIM] join_by_ssid: SSID <%.*s> scan rc=%d"`, scan/RSSI/BSSID
  logging (`"\tbssid = %02x:%02x:..."`, `"[WWD] join: RSSI=%d, BSSID: ..."`). WEP and WPA/WPA2 key
  handling is present (`bsscfg:sup_wpa`, `bsscfg:sup_wpa2_eapver`, `"[WIFIM] Compute WPA key"`,
  `"[WLT] compute 256-bits wpa key"`, `"[WWD] join: bad wep key"`), consistent with the "2.4 GHz
  b/g/n, WEP/WPA/WPA2" spec already recorded for this model in
  `docs/developer/21-more-withings-devices-plan.md` section 1/10.4.
- **Setup (AP) mode**: the device runs its own DHCP **server** (`[DHCPD]` strings,
  `"DHCP Server started"`) and a local setup HTTP server
  (`SETUP_HTTPD_REQ_RCVD_EVT`, `"[WPP] Start scanning of all SSIDs"`, `"[WPP] Start scanning of
  SSID <%.*s>"`), driven through named state-machine events
  `SETUP_WIFIAP_WIFI_CONNECT_{EVT,OK_EVT,NG_EVT,DONE_EVT}`. This matches the shape (not the exact
  routes — no `/cgi-bin/wifi_connect`-style path string was found in this image's string table,
  unlike `WBS04`'s) of a device acting as its own access point during onboarding so a phone/setup
  helper can hand it Wi-Fi credentials, before the device switches to station mode.
- The `WPP` prefix on `"[WPP] Start scanning of ..."` shows the same **WPP** (Withings Protocol)
  command-naming convention used for the BLE command dispatcher on other devices
  (`07-ble-setup.md`) is reused here for a Wi-Fi-scan command too — i.e. `WPP` is a general
  device-command framework, not BLE-specific, **inferred** from this cross-use of the prefix.

## Withings cloud ("WsLib"/"CM") protocol

**Observed**, all from literal format strings in `evidence/application/bundle.json`:

- **Device-specific cloud host**: `"wsm02-bs%s.withings.net"` — a per-model, printf-templated
  hostname (the `%s` is filled at runtime, presumably with a serial number or similar identifier),
  distinct from the generic `ws.withings.net` host used by scales (`WBS04`'s
  `05-network-protocol.md`). This is a **new, model-specific finding** not previously documented in
  this repository's device-plan pages for `WSM02`.
- **Session lifecycle** (shared "WsLib" shape with the scale family):
  - `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t
    &trademark=%d&network=%d` (shorter form) and a longer variant adding
    `&httpslink=2&hashmethod=sha256&withaccids=1&redir=1` — the enrolment/"once" query. It carries
    a `batterylvl` field even though no battery-charging string was found anywhere in this image
    (see `08-measurement-display-power.md`); **inferred** that this field is inherited from a
    shared query-template library used across Withings' whole device line and is not necessarily
    meaningful for a mains-powered device, not separately confirmed.
  - `action=create&sessionid=%s&sessionidaccount=%s`, `action=fire&sessionid=%s`,
    `action=delete&sessionid=%s` — session create/keep-alive/teardown, the same verbs as the scale
    family's session lifecycle.
  - `action=probe`, `action=get`, `action=update&activityid=%s`.
- **Data upload endpoints**:
  - `action=store&model=%d&subcategory=%d`
  - `action=store&source=1&type=1&sessionid=%s&mac=%s&data=` and
    `action=store&source=1&type=4&sessionid=%s&mac=%s&data=` — raw per-session data chunks (type 1
    vs. type 4 unconfirmed meaning; by product context, most likely pressure/mat raw samples vs. a
    second channel such as audio/snoring or heart-rate, **unconfirmed**).
  - `action=storewamhf&sessionid=%s&userid=%d&measuregrps=` — a **measure-group** upload, the same
    verb family ("WAM" = Withings' generic "weight and more" measure-group model) used by scales to
    post body-composition groups. Its presence in a sleep-mat image is **observed** as a string;
    whether this device actually calls it (e.g., to post something like average heart rate or
    sleep-derived values as a measure group) or the code path is dead/unused on this product is
    **unconfirmed** — not traced to a caller in this pass.
  - `v2/measure` — a bare endpoint path string, consistent with the generic Withings measure API
    used across the product line.
  - `"v2/device?action=getgatewayinfo&sessionid=%s&mac_addresses=["` — a gateway/device-discovery
    call, by name for finding other Withings devices on the same network (consistent with
    household/multi-device setups), not traced further.
- **Firmware update**: `WsLib_FirmwareUpdateChunked` (see `04-boot-and-update.md`).
- **Generic HTTP client**: templated `GET`/`HEAD`/`POST` request-line formatters with a
  `User-Agent: Mozilla/4.0` header and `Content-Type: application/json; charset=utf-8` — the same
  lwIP-based HTTP(S) client shape as the scale family, confirming **JSON**, not XML or a binary
  format, as the wire payload format for this device's cloud calls (**observed**, by the
  `Content-Type` header string and the `[WPP] ERR JSON_parser_done KO` parser-error string in
  `03-architecture.md`).

## Difference from the scale family

No weight/body-composition measure-type codes or calibration strings were found anywhere in this
image (see `08-measurement-display-power.md` and `strings.md`) — the upload verbs above are the
*same cloud session/transport library* as the scale family ("WsLib"), but the payload content this
device actually sends is sleep/pressure data (`action=store&source=1&type=…`), not weight groups,
reinforcing the identification in `README.md`.

## Open questions

- Exact meaning of `type=1` vs. `type=4` in the raw-data store calls.
- Whether `action=storewamhf` (measure-group store) is reachable from any code path on this
  product, or is dead code inherited from the shared library.
- The onboarding HTTP route names actually served by the setup AP's local HTTP server (no
  `/cgi-bin/...`-style literal path string was found for this image, unlike `WBS04`'s).
