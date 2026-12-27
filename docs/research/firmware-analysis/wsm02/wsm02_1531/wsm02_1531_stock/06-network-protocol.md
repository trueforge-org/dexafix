# 06 — Network: local setup server and Withings cloud protocol

Static analysis. Strings from `sections/application.bin`; offsets are
section-relative file offsets (load = `0x4000 + offset`).

## 1. Wi-Fi connectivity — observed

- The host runs **lwIP** + **Broadcom DHD** over the BCM43430 WLAN blob
  (`03-architecture.md`, `10-wifi-bluetooth-coprocessors.md`).
- Soft-AP / Wi-Fi-Direct setup mode: `Error: Soft AP or Wi-Fi Direct group
  owner already up`; WPA options enumerated (`wpa2 aes`, `wpa1 tkip aes`, …).
- mDNS responder advertises the device as `_withings-wsm02-bridge`
  (off `0x6d339`) for local app discovery. (observed)

## 2. Local setup web server (httpd) — observed

An embedded HTTP server serves the phone-app setup flow:

- `[HTTPD] …` lifecycle strings (bind/listen/accept, `Parse GET`, `Parse POST`,
  `Url = <%s>`, `No document found for url <%s>, send 404`, keep-alive).
- CGI endpoints (served locally, over the setup AP):
  - `/cgi-bin/probe` — device probe/identity.
  - `/cgi-bin/wifi_scan` — scan for networks.
  - `/cgi-bin/wifi_connect` (off `0x65976`) — receive the home-Wi-Fi
    credentials from the app.
- HTTP request parser is the Node-style `http_parser`
  (`HPE_INVALID_HOST`, `HPE_INVALID_VERSION`). (observed)

This is the on-device side of the Wi-Fi onboarding; the Wi-Fi password the app
POSTs here is a credential handled in RAM (not stored in this image). (observed)

## 3. Withings cloud ("WS") protocol — observed

Cloud host **`ws.withings.net`** (off `0x6e727`). URL builder `https://%s/%s`
(→ HTTPS; TLS in `07-tls.md`). The device identifies itself with
`appver=%d&appname=WSM02&apppfm=device` (off near `0x6e54e`).

Session lifecycle (classic Withings device "WS" session API — observed query
strings):

| Query string (format) | Purpose (inferred) |
| --- | --- |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t` (off `0x6ecdc`) | **login / session open** — device auth token + `hash`, reports mfg id, current firmware, battery; requests a 300 s session |
| `action=create&sessionid=%s&sessionidaccount=%s` | bind the device session to the owner account |
| `action=fire&sessionid=%s` | trigger/keep-alive |
| `action=delete&sessionid=%s` | close session |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | upload a typed data blob |
| `action=store&source=1&type=1&sessionid=%s&mac=%s&data=` and `…type=4…` | upload (source 1 = device) typed records keyed by device MAC |
| `action=storewamhf&sessionid=%s&userid=%d&measuregrps=` (off `0x711ae`) | upload measurement groups for a user |
| `&sessionid=%s&userid=%d&completed=%d` | per-user completion marker |
| `v2/measure` (off `0x70d14`), `v2/certificate` (off `0x6e797`) | REST paths: measurement submission and device-certificate (re)issue/verify |

Account identity fields used in the above: `accountid`, `accountids`,
`account_secret` (off `0x62aa3`), `advertise_key`. (observed)

The `auth` + `hash` pair in `action=new` is the device's login hash (equivalent
to the `/once` + `/session` login-hash flow described for Withings scales).
The device secret itself is **not** in this image; the `hash` is computed at
runtime from a stored secret. (inferred; no key bytes present to record.)

Session-start confirmation at runtime: `[WS] Session started with sessionid
<%s>`. Measurement gating: `[CNLIB] New measures !`, `[CNLIB] No measure stored
don't connect...`, `[USLIB] GET MEASURE COUNT`. (observed)

## 4. Relation to DexaFix — observed

DexaFix's scale protocol work (`docs/developer/12-yow-design.md` §6) targets
weighing scales; WSM02 is a sleep mat and is not a YOW-supported model. The
cloud protocol here is the same **"WS" device-session** family (host getter,
`action=new`/`create`/`store`, session id, device `hash`), which corroborates
the shape documented for scales but is exercised for sleep measurement groups,
not weigh-ins. No scale-specific `/once` or roster-parser string was needed;
the `action=new&auth&hash` login and `storewamhf` upload are the analogues here.
