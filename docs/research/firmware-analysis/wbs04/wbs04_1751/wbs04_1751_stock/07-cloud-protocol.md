# 07 — Withings owner/cloud protocol and local setup server

Two HTTP surfaces: an **outbound HTTPS client** to the Withings cloud ("wslib"),
and an **inbound local HTTP server** ("[HTTPD]") used during Wi-Fi setup. App
addresses = file offset + 0x4000; all strings **observed**.

## Hosts and endpoints (observed)

| String | Addr | Role |
| --- | --- | --- |
| `ws.withings.net` | 0x7bdf8 | the owner/web-service API host |
| `go.withings.com` | 0x77f51 | secondary host |
| `v2/certificate` | 0x7be68 | fetch the server/public key material |
| `GET %s HTTP/1.1` / `POST %s HTTP/1.1` | 0x7515b / 0x74fe0 | request line builders |
| `Host: %s` | 0x7500b, 0x7518b | Host header (URL builder) |
| `[HTTPS_CLIENT] Get socket failed` | 0x752f4 | outbound TLS client |

This matches the DexaFix "scale protocol" model (`12-yow-design.md` §6): a host
getter + URL builder + session login + roster fetch.

## Session login — the `once` / `new` hash (observed)

The login is the classic Withings challenge flow:

1. Get a nonce: the string `once` (@0x7c35d) and `[WS] In StartSession, once <%s>`
   (@0x7c5e3) — the scale obtains a server `once`.
2. Authenticate: build the `action=new` query (@0x7c61a):

   ```text
   action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t
   ```

   `hash` is computed over the `once` + a device credential (`method=sha`; the
   service-key path is `action=get&mac_address=%s&service=%s&challenge=%s&
   method=sha&keyonly=1` @0x7be21). `[WS] Session started with sessionid <%s>`
   (@0x7c6b7) confirms success.
3. The returned `sessionid` (and `sessionidaccount`) is then used by every data
   action.

The per-request device-identity fragment `%cappliver=%d&appname=WBS04&apppfm=device`
(@0x7bc11) is appended to requests — **`appname=WBS04` directly confirms the model**.

### Note on `fm`

The task brief mentions `fm=131`. **No `fm=` / `fat_method` URL parameter was
found** in this v1751 image; the device-identity fragment carries only
`appliver`/`appname`/`apppfm`, and `mfgid`/`currentfw`/`batterylvl`/`wstarget`/
`trigger` in the login. The fat method (`fm`) is a per-reading attribute Withings
attaches **cloud-side** (see repository `CLAUDE.md`); it is **not emitted by this
firmware** (observed absence; the earlier firmware may simply predate it —
**inferred**).

## Data actions (observed, all `&sessionid=%s`-based)

| Action | String addr | Purpose (inferred) |
| --- | --- | --- |
| `action=create&sessionid=%s&sessionidaccount=%s` | 0x7baf2 | open a data session |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | 0x7c0bc | upload one measurement |
| `action=batchstore&sessionid=%s&macaddress=%s` | 0x7c1f5 | bulk upload |
| `action=fire&sessionid=%s` (`&type=%d`, `&userid=%ld`) | 0x7bfa8 | trigger/notify |
| `action=delete&sessionid=%s` | 0x7c393 | delete |
| `action=get` / `action=getforscale&sessionid=%s` | 0x7c5d8 / 0x7c890 | fetch config / **the user roster for this scale** |
| `action=getforecast&sessionid=%s&short=1&enrich=t` | 0x7c98f | weather forecast (shown on screen) |
| `action=probe` | 0x7c350 | probe |

## Roster parser (observed)

`getforscale` returns the scale's users; the parser stores them as
`DBLIB_IE_USERS` (`[WS] Adding DBLIB_IE_USERS`, `[USLIB] %d new users` @0x7cbca).
Per-user fields seen:

- `"],"version":%ld,"userid":%ld,` (@0x7c136) and `&userid=%ld`/`&userid=%d` —
  the **userid**.
- `birth_date:` (@0x7cd42), `Birthday : %d/%d` (@0x7ca93), `birthday!` (@0x77b1d),
  `<birth_date>` (@0x7cf1a) — the **birth-date** roster field. (The brief's `bd`
  short field name was **not** found as a literal; the firmware logs it as
  `birth_date`/`Birthday` — observed. `bd` mapping is **unknown** here.)
- `<screen_conf> * CONFIG_MODULE_WSOBJECT_USERS_SCREENCONF` (@0x7cdd2),
  `<weighttrend> * …WEIGHTTREND` — per-user screen config and weight-trend flags.
- `[USLIB] userstr %s : %d %d %d %d` (@0x7cbfa) — the packed user struct.

Height/sex are used by the body-composition `calc` (`10-measurement-body.md`),
which takes `sex` and `size` (height) as inputs.

## Local Wi-Fi-setup HTTP server (observed)

An lwIP-based server ("[HTTPD]") serves the phone/app during onboarding:

- Parser: `http_parser_execute rc=%d`, `Parse GET`/`Parse POST`, `Url = <%s>`,
  `No document found for url <%s>, send 404`, `HTTP/1.0 %d`, keep-alive handling.
- CGI endpoints (observed): **`/cgi-bin/probe`**, **`/cgi-bin/wifi_scan`** (returns
  `{"ssid":"%s","rssi":%d,"auth_flags":%u}`), **`/cgi-bin/wifi_connect`**
  (`Join SSID %.*s with authentication %d`).
- `device_setup get : return 0 if factory state OFF … or 1 for factory state ON`
  (@0x74543) — a factory/first-setup flag.
- `SCALESETUP_HTTPD_REQ_RCVD_EVT` ties the server to the setup state machine.

These are the same capabilities the WPP BT path offers (`WPP_TYPE_WIFI_ENABLE`,
`WPP_WIFI_COUNTRY_*`), so a user can set the scale up over either BT or the local
HTTP AP.
