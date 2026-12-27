# 08 — Withings owner/cloud protocol (WBS13 stock 1311)

This is the heart of the image for DexaFix: the HTTP(S) client the scale uses to
talk to the Withings cloud (`ws.withings.net`) or, when configured, to a
self-hosted owner server. Everything below is **observed** in the application
(base `0x08008000`) and cross-checks the protocol in
`docs/developer/12-yow-design.md` §6.

## Host getter / URL builder — `FUN_080459CC`

Chooses the server host. It reads DBLIB item **`0xD1`** (`FUN_0807127E(0xd1,
&flag, 1)`); when the flag reads `1` it copies a configured host (a
`{ptr,len}`-style pair at `DAT_08045A94`) over the working buffer, otherwise it
uses the compiled-in default **`ws.withings.net`** (string at VA `0x0809BC2D`,
referenced here). It also strips/normalises the host string
(`FUN_08079BFC` = strlen). So the stock scale talks to `ws.withings.net` unless
a host override is provisioned — the hook YOW/DexaFix use to point it at an
owner server (host name only, ≤48 bytes, fixed ports 80/443;
`docs/developer/12-yow-design.md` §2).

## Request transport

- **HTTP client (`[HTTPS_CLIENT]`).** Request builder `FUN_0802C4B4` emits the
  request line templates (VA `0x08092483` onward):
  - `POST %.*s?%.*s HTTP/1.1`, `GET %.*s?%.*s HTTP/1.1`, `HEAD %.*s?%.*s
    HTTP/1.1`
  - `Host: %s`, `User-Agent: Mozilla/4.0`, `Content-Type: application/json;
    charset=utf-8`, `Transfer-Encoding: chunked`.
  - Chunked support both ways (`Write chunked data failed`, response parsing
    `content-length`, `transfer-encoding`, `chunked`, `HPE_INVALID_VERSION`).
  - The query string the WBS13 appends is built with
    `%cappliver=%d&appname=WBS13&apppfm=device` (so `?appliver=1311&appname=WBS13&apppfm=device`).
- **Path style.** The scale targets vendor CGI-style paths; the actions below
  are carried as form/query fields (`action=…`), matching YOW's endpoint table.

## The `/once` + `/session` login (the key flow)

### `/once` — `FUN_0804746C`

Fetches a single-use nonce. It allocates a 256-byte request buffer, formats a
request (`action=get`), sends it through the shared HTTP transport
(`FUN_08075310` → `FUN_08045C78`), and logs `[WS] __WsLib_Once` then `[WS] once
is <%s>`, storing the 4-byte-aligned "once" value into the session struct
(`param_1+0xC`). This is the `/once action=get` call that returns a 24-hex
one-time code (`docs/developer/12-yow-design.md` §6.2).

### `/session action=new` — `FUN_08047C20`

Builds and sends the login request. Observed:

- **Template** (VA `0x0809CA34`, referenced here):
  `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d&httpslink=2&hashmethod=sha256&trigger=weather,ds&withaccids=1&feature_mask=%u`
- **`auth`** is the scale MAC; the function rejects an `auth` token longer than
  31 bytes (`iVar2 - 1U < 0x1E` guard) or empty.
- **`hash`** is the login hash and **`hashmethod=sha256`** is sent literally —
  WBS13 is a SHA-256 model. Per `docs/developer/12-yow-design.md` §6.3 the server
  computes the same value as `SHA-256("<auth as sent>:<secret>:<once>")` and
  compares in constant time against the live one-time codes; the firmware is the
  client that supplies `auth`, `hash` and the one-time code it fetched. The
  secret is the device's `DBLIB_IE_SECRET`. (The firmware confirms the **method
  and fields**; the exact material string is the server's contract, cited from
  the design doc.)
- Other fields are device state getters: `mfgid`, `currentfw` (=1311),
  `batterylvl`, `duration`, `trademark`, `network`, and a `feature_mask`
  (`FUN_08016620`/`FUN_08016584`/`FUN_08044CC4` supply them; `FUN_0801677C`
  toggles an HTTP-vs-HTTPS branch, adding `httpslink`). `withaccids=1`,
  `trigger=weather,ds`, `enrich=t`, `wstarget=1`.
- On success it parses `sessionid` (`[WS] sessionid is <%s>`, string
  `sessionid`); failures log `[WS] Session error`. The session id is a 24-hex
  token used by every later call.

### Session lifecycle

- `__WsLib_Once` → `WsLib_StartSession` (`FUN_08047C20`, string
  `WsLib_StartSession`) → data calls → `action=delete&sessionid=%s` to end it
  (`[WS] Stop Session <%s>`, `[WS] Stop Specific Session <%s>`).
- A connection manager drives it: `[CM] Start session successful, carry on`,
  `[CM] Start session failed with error code %d`, `[CM] Stop session`,
  `CM_ERROR_WS_START_SESSION` / `…STOP_SESSION`.

## Data endpoints (observed `action=` strings)

| Request string in image | Endpoint (YOW mapping) |
| --- | --- |
| `action=create&sessionid=%s&sessionidaccount=%s` | account/session bind |
| `action=fire&sessionid=%s` | `/v2/event action=fire` |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | `/measure action=store` |
| `maint?action=store&source=%d&type=%d&format=%s` | maintenance store |
| `action=batchstore&sessionid=%s&macaddress=%s` | `/measure action=batchstore` (the readings upload) |
| `action=getlastupdate&objects=devices&sessionid=%s` | `/v2/measure getlastupdate` |
| `v2/measure` | measure endpoint base |
| `action=getforscale&sessionid=%s` | `/v2/summary getforscale` |
| `action=getforecast&sessionid=%s&short=1&enrich=t&airquality=1` | `/v2/weather getforecast` |
| `short=1&action=getbydeviceid&sessionid=%s` | `/v2/screen getbydeviceid` |
| `action=getcontentbydeviceid&sessionid=%s` | `/v2/screen getcontentbydeviceid` (WBS13-specific) |
| `action=getbydevice&sessionid=%s` | `/v2/feature getbydevice` |
| `action=probe` | `/once action=probe` (Wi-Fi reachability check) |
| `action=get`, `action=delete&sessionid=%s` | `/once get`, `/session delete` |

Readings are uploaded as JSON. A body-impedance signal payload is emitted as
`{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":[…`, and readings carry
`mac=%s` and an `hmac=` field (an HMAC over the payload; `[AES_CMAC]` and the
MAC/HMAC helpers are present). The call order the firmware follows matches
`docs/developer/12-yow-design.md` §6.1 (`/once`, `/session action=new`,
`/v2/event`, `/v2/summary`, `/measure`, `/v2/measure`, `/v2/screen`,
`/v2/feature`, `/session action=delete`).

## Firmware-update fields in the session

The session reply can carry a firmware offer (`syp.blc`/`syp.sha1`), which the
scale downloads chunked and SHA-verified (`04-boot-and-firmware-update.md`). A
DexaFix/YOW owner server leaves these empty, so no update is ever triggered.
