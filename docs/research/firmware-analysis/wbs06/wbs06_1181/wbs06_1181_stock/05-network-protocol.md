# Subsystem: Wi-Fi + Withings/owner cloud protocol

All **observed** from `strings` on `sections/application.bin` unless marked otherwise; none of
this was executed, only read as static data. This image's Wi-Fi/cloud string surface is a
byte-for-byte match of `wbs04_2231_stock`'s equivalent strings (same query formats, same host),
confirming the two models share this part of their application source.

## Wi-Fi client

- `connect [ssid] [key] [<ip> <mask> <gw> <dns>]` — shell command for Wi-Fi association.
- WPA/WPA2 mode table printed by a debug command: `2: wep shared`, `4: wpa1 aes`, `5: wpa1 tkip
  aes`, `7: wpa2 aes`, `8: wpa2 tkip aes`.
- `bsscfg:ssid`, `bsscfg:sup_wpa`, `bsscfg:sup_wpa2_eapver`, `bsscfg:wpa_auth`,
  `bsscfg:event_msgs` — the literal Broadcom `wl` driver IOVar names used to configure the WLAN
  co-processor (passed down to the `wifi` section's firmware described in `03-architecture.md`).
- `/cgi-bin/probe`, `/cgi-bin/wifi_connect`, `/cgi-bin/wifi_scan` — a local HTTP(S) **setup
  server** the scale itself runs (the classic Withings "join my Wi-Fi AP, POST your home Wi-Fi
  credentials" first-time setup flow), distinct from the cloud sync client below.
- `"/!\ Erasing WIFI conf ! /!\"` — a debug/reset command that wipes stored Wi-Fi credentials.

## Withings cloud ("WS"/"WsLib") protocol

Host: `ws.withings.net` (the only `*.withings.net`/`*.withings.com` style host string found in
this section). Bundle IDs `com.withings.wiScaleNG`, `com.withings.wiScaleNG7`,
`com.withings.wbs05.data` appear as literal strings but are **app-store bundle identifiers**
reused as protocol constants/user-agent-like tags, not evidence this device runs those apps (note:
`wbs05` appears in one of these identifiers even though this is a WBS06 image — further evidence
of a shared source tree carrying a string from a sibling model forward unchanged).

Query strings built with `sprintf`-style placeholders (`%s`/`%d`), all under action-based
endpoints consistent with Withings' historic scale sync protocol:

| Query (format string) | Purpose (inferred from name + params) |
| --- | --- |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1[&hashmethod=sha256&trigger=weather&withaccids=1&feature_mask=%d]` | **Session login** — the `/once`-style login hash (`auth`/`hash` pair), with `hashmethod=sha256` making the hash algorithm explicit in the newer variant. The `"[WS] once is <%s>"` / `"[WS] __WsLib_Once"` strings are the device's own name for the login nonce ("once") used to build `hash`. |
| `action=create&sessionid=%s&sessionidaccount=%s` | Create/bind a session to an account. |
| `action=delete&sessionid=%s` | End a session. |
| `action=fire&sessionid=%s` | "Fire" the session (trigger server-side processing — matches Withings' known `/session` "fire" step after a sync). |
| `action=getforscale&sessionid=%s` | Pull data addressed to this scale (e.g. pending config/firmware). |
| `action=getforecast&sessionid=%s&short=1&enrich=t` | Weather forecast (used by the `trigger=weather` login variant above, for a weather display feature). |
| `action=batchstore&sessionid=%s&macaddress=%s` | Batch-store multiple readings, keyed by scale MAC. |
| `maint?action=store&source=%d&type=%d&format=%s` | Store one reading/log blob via a maintenance-channel variant. |
| `action=probe` | Reachability probe (paired with `/cgi-bin/probe`, the device's own probe endpoint). |
| `short=1&action=getbydeviceid&sessionid=%s` | Pull data by device id. |

Session/user bookkeeping logs: `[WS] Adding DBLIB_IE_USERS`, `[WS] Change in DBLIB_IE_USERS`,
`[WS] No change in DBLIB_IE_USERS` — the scale caches a small local roster of users
("DBLIB_IE_USERS", a Withings-internal "item entry" table) pulled from `getforscale`, consistent
with `AGENTS.md`'s household/profile model being server-side; the *device*-side roster parser is
the `DBLIB_IE_USERS` code referenced here, matching the brief's "roster parser" lead.

Firmware-over-the-air tie-in (also see `04-boot-and-update.md`):
`"[WS] FW update needed at <%s>"`, `"[WS] Dl failed, reboot to FIRST BOOT"`,
`"[WS] Dl OK, use the new fw"`.

Transport: `"[WS] Https_client browsing <%s>"` and the `[HTTPS_CLIENT]` family of log strings
(`"[HTTPS_CLIENT] Parser error %s"`, `"[HTTPS_CLIENT] %s"`, `"[HTTPS_CLIENT] %s %d"`) show the
cloud client goes over an HTTPS client component named `Https_client` — tying into the TLS
evidence in `06-tls.md`.

Misc: `[WS][WLOG]`-family strings (`wlog_init`, `wlog <cmds>`, `"[info][CM] Send wlog"`, and a
shell help string naming bit-flags `0x10 (send wlog), 0x20 (send events), 0x40 (send extras)`)
show a separate "wlog" (weight/event log?) upload path with its own send loop, consistent with
`wbs04_2231_stock`'s `[WS][WLOG]` findings.

## Open questions

- Exact `/once` and `/session` hash construction (fields hashed, salt/key) was not traced to a
  specific decompiled function in this pass — the string evidence names the mechanism
  (`__WsLib_Once`, `hashmethod=sha256`) but the hash's input assembly was not walked.
- Whether `getforscale`/`getforecast` responses are query-string or JSON-encoded was not confirmed
  beyond the one `"[WS] Json parse Error we didnt return to root"` string (**observed**, present
  here too, verbatim match with `wbs04_2231_stock`).
