# Subsystem: Wi-Fi + Withings/owner cloud protocol

All **observed** from `strings` on `sections/application.bin` unless marked otherwise; none of
this was executed, only read as static data.

## Wi-Fi client

- `ap_start [ssid] [channel]`, `ap_start_ent [ssid] [channel]`, `connect [ssid] [key] [<ip> <mask>
  <gw> <dns>]` — shell commands for both open and enterprise (802.1X, `_ent`) association.
- WPA/WPA2 mode table printed by a debug command: `2: wep shared`, `3: wpa1 tkip`, `4: wpa1 aes`,
  `5: wpa1 tkip aes`, `6: wpa2 tkip`, `7: wpa2 aes`, `8: wpa2 tkip aes`.
- `bsscfg:ssid`, `bsscfg:sup_wpa`, `bsscfg:sup_wpa2_eapver`, `bsscfg:wpa_auth` — these are the
  literal Broadcom `wl` driver IOVar names used to configure the WLAN co-processor (passed down
  to the `wifi` section's firmware described in `03-architecture.md`).
- `/cgi-bin/probe`, `/cgi-bin/wifi_connect`, `/cgi-bin/wifi_scan` — a local HTTP(S) **setup
  server** the scale itself runs (classic Withings "join my Wi-Fi AP, POST your home Wi-Fi
  credentials" first-time setup flow), distinct from the cloud sync client below.
- `"/!\ Erasing WIFI conf ! /!\"` — a debug/reset command that wipes stored Wi-Fi credentials.

## Withings cloud ("WS"/"WsLib") protocol

Host: `ws.withings.net` (the only `*.withings.net`/`*.withings.com` style host string found in
this section). Bundle IDs `com.withings.wiScaleNG`, `com.withings.wiScaleNG7`,
`com.withings.wbs05.data` appear as literal strings but are **app-store bundle identifiers**
reused as protocol constants/user-agent-like tags, not evidence this device runs those apps.

Query strings built with `sprintf`-style placeholders (`%s`/`%d`), all under action-based
endpoints consistent with Withings' historic scale sync protocol:

| Query (format string) | Purpose (inferred from name + params) |
| --- | --- |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1[&hashmethod=sha256&trigger=weather&withaccids=1&feature_mask=%d]` | **Session login** — the `/once`-style login hash (`auth`/`hash` pair), with `hashmethod=sha256` making the hash algorithm explicit in the newer variant. The `[WS] once is <%s>` / `[WS] __WsLib_Once` strings are the device's own name for the login nonce ("once") used to build `hash`. |
| `action=create&sessionid=%s&sessionidaccount=%s` | Create/bind a session to an account. |
| `action=delete&sessionid=%s` | End a session. |
| `action=fire&sessionid=%s` | "Fire" the session (trigger server-side processing — matches Withings' known `/session` "fire" step after a sync). |
| `action=getforscale&sessionid=%s` | Pull data addressed to this scale (e.g. pending config/firmware). |
| `action=getforecast&sessionid=%s&short=1&enrich=t` | Weather forecast (used by the `trigger=weather` login variant above, for a weather display feature). |
| `action=batchstore&sessionid=%s&macaddress=%s` | Batch-store multiple readings, keyed by scale MAC. |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` and `maint?action=store&source=%d&type=%d&format=%s` | Store one reading/log blob; `maint?` prefix is a separate maintenance-channel variant. |
| `action=probe` | Reachability probe (paired with `/cgi-bin/probe`, the device's own probe endpoint, so this is likely the *client* probing the server or vice versa). |
| `short=1&action=getbydeviceid&sessionid=%s` | Pull data by device id. |

Session/user bookkeeping logs: `[WS][GETACCOUNTIDS]`, `[WS][GETUSER]`, `[WS] %d user(s) parsed`,
`[WS] Adding DBLIB_IE_USERS`, `[WS] Change in DBLIB_IE_USERS` — the scale caches a small local
roster of up to a few users ("DBLIB_IE_USERS", a Withings-internal "item entry" table) pulled from
`getforscale`, consistent with `AGENTS.md`'s household/profile model being server-side; the
*device*-side roster parser is the `DBLIB_IE_USERS` code referenced here, matching the brief's
"roster parser" lead.

Firmware-over-the-air tie-in (also see `04-boot-and-update.md`):
`"[WS] FW update needed at <%s>"`, `"[WS] FW checksum set to <%s>"`, `"[WS] Dl failed, reboot to
FIRST BOOT"`, `"[WS] Dl OK, use the new fw"`.

Transport: `"[WS] Https_client browsing <%s>"` / `"[WS] Https_client err <%d>"` show the cloud
client goes over an HTTPS client component named `Https_client` — tying into the TLS evidence in
`06-tls.md`.

Misc: `"[WS] Json parse Error we didnt return to root"` shows at least part of the protocol
(likely the newer `getforecast`/weather or account-roster replies) is JSON, not only
`key=value` query-string style; `[WS][WLOG]` lines show a separate "wlog" (weight/event log?)
upload path with its own send loop and error/size counters.

## Open questions

- Exact `/once` and `/session` hash construction (fields hashed, salt/key) was not traced to a
  specific decompiled function in this pass — the string evidence names the mechanism
  (`__WsLib_Once`, `hashmethod=sha256`) but the hash's input assembly was not walked.
- Whether `getforscale`/`getforecast` responses are query-string or JSON-encoded was not
  confirmed either way beyond the one `Json parse Error` string.
