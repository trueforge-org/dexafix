# Withings owner/cloud protocol

Offsets below are relative to the application section.
The request formats and logs are observed
statically. Path mappings use
[the design document](../../../../developer/12-yow-design.md) §6 where
not spelled out by a firmware literal.

## Host template

The host template at `0xB187D` is `wbs08-bs%s.withings.net`, formatted by
`FUN_0003596C` (which also holds `%s.%s`). The `-bs` suffix is read as
Body Scan: the adjacent platform redirect messages explicitly
distinguish targets that are and are not `BS` (`0xB1923` and `0xB18C9`).
The template alone does not establish what is substituted for `%s` in
each environment. WBS13 instead reads its host from DBLIB item 2
(`FUN_080459CC`); WBS08 formats the template in code, a design
difference noted in the [function map](14-function-map.md). DexaFix's
`df2` patch hooks `FUN_0003596C` and the scheme choice in
`FUN_0004D278` to use an owner host and transport stored in DBLIB item
`0x1f0` ([stock TLS verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

## URL builder and transport

The URL formats are `https://%s/%s` at `0xB9481` and `http://%s/%s` at
`0xB948F`, built by `FUN_0004D278`, which also appends the device query
suffix at `0xB94EB`, `%cappliver=%d&appname=WBS08&apppfm=device`. In this
format `%c` is the separator (derived from its position), and
`appname=WBS08` identifies the client. `FUN_0004D474` is the shared
transport send and `FUN_0004EB60` issues the `getlastupdate` query
([function map](14-function-map.md)).

| Application offset | Observed HTTP request template or header |
| --- | --- |
| `0xAF3B0` | `POST %.*s?%.*s HTTP/1.1` |
| `0xAF4D2` | `GET %.*s?%.*s HTTP/1.1` |
| `0xAF57D` | `HEAD %.*s?%.*s HTTP/1.1` |
| `0xAF3E2`, `0xAF503`, `0xAF5AF` | `Host: %s` |
| `0xAF491` | `Content-Type: application/x-www-form-urlencoded; charset=utf-8` |
| `0xAF50D`, `0xAF5B9` | `Content-Type: application/json; charset=utf-8` |
| `0xAF3EC` | `Transfer-Encoding: chunked` (within a larger format) |

The response-parser strings include `content-length` at `0xBBE9B`
and `transfer-encoding` at `0xBBEAA`. These literals do not assign a
method or a content type to every endpoint.

## `/once` and `/session action=new`

### `/once`

`[WS] __WsLib_Once` (`0xB9C8F`), `action=get` (`0xB9CA1`) and
`[WS] once is <%s>` (`0xB9CAC`) name the nonce request and its result.
In the family protocol this request precedes the session login. The
sequence here is inferred from the request and result strings and the
traced [WBS13 session flow](../../wbs13/1311/08-cloud-protocol.md), not a
captured WBS08 exchange.

### `/session action=new`

The longer login template at `0xBA0B9` starts with
`action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d`. A shorter variant at
`0xBA039` ends at `network=%d`. The longer one includes these fields:

| Firmware fragment at `0xBA0B9` | Reading |
| --- | --- |
| `currentfw=%d` | Current firmware version. |
| `batterylvl=%d&duration=%d` | Battery level and session duration fields. |
| `wstarget=1&enrich=t&trademark=%d&network=%d` | Target, enrichment, trademark and network fields. |
| `httpslink=2&hashmethod=sha256` | HTTPS link preference and named digest method. |
| `trigger=weather,ds&withaccids=1&redir=1` | Trigger list, account IDs and redirect flag. |
| `feature_mask=%u` | Unsigned feature mask; this template does not name its bits. |

The login hash is the hex SHA-256 digest of `auth:secret:once`. This is
traced on WBS08, not only inferred from the family: `FUN_0004F4C0`
builds the login request, formats the material template `%s:%s:%s`
(`0xBA0B0`) into `auth:secret:once` through `FUN_00076240`, and calls
`FUN_0004C518`, which runs a three-step hash (`FUN_00028C4C` init,
`FUN_00028CA4` update, `FUN_00028CC8` final) and hex-encodes the digest
with `%02x`. With `hashmethod=sha256` in the same request, the digest is
SHA-256. See the [function map](14-function-map.md) for the WBS13
counterparts (`FUN_08047C20` / `FUN_08044CEC`).

### Session lifecycle

The login result log is `[WS] sessionid is <%s>` at `0xBA1A5`.
The measure requests then carry `sessionid`. Session teardown is named
by `action=delete&sessionid=%s` at `0xB9FBF`, between the two stop-session
logs at `0xB9F9E` and `0xB9FDA`.

## `action=` request strings

| Application offset | Observed fragment | Path or role |
| --- | --- | --- |
| `0xB9C81` | `action=probe` | `/once` probe (family mapping) |
| `0xB97A1` | `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | `/measure` store (family mapping) |
| `0xB9A40` | `action=batchstore&sessionid=%s&macaddress=%s` | `/measure` batchstore (family mapping) |
| `0xB9C1D` | `action=getlastupdate&objects=devices&sessionid=%s` | Nearby `v2/measure` literal at `0xB9C4F` |
| `0xBA2B0` | `action=getforscale&sessionid=%s` | `/v2/summary` (family mapping) |
| `0xBA345` | `action=getforecast&sessionid=%s&short=1&enrich=t&airquality=1` | `/v2/weather` (family mapping) |
| `0xBA751`, `0xBA785` | `short=1&action=getbydeviceid&sessionid=%s`, `action=getcontentbydeviceid&sessionid=%s` | `/v2/screen` (family mapping) |

The batchstore strings include `&measuregrps=` at `0xB9AA1` and
measure records with `value`, `type` and `unit` at `0xB9AE7`. The signal
formats are separate evidence: `ipg_bcg` at `0xB97E6` and a
`v2/signal?action=store` prefix at `0xBA4ED`. See
[measurement, ECG and BIA](10-measurement-ecg-bia.md) for the sensor
strings and [the ECG and signal protocol
page](17-ecg-signal-protocol.md) for the traced request and reply
fields of both the `/measure action=store` result and `/v2/signal`;
their presence here does not identify which signals a given sync
uploads.

## Firmware-offer fields

The login advertises `currentfw` and `httpslink=2`. The cloud string
block names both a firmware checksum (`[WS] FW checksum set to <%s>`
at `0xB9F23`) and an update URL (`[WS] FW update needed at <%s>` at
`0xB9F41`). The strings do not establish the reply-field parsing; see
[boot and firmware update](04-boot-and-firmware-update.md) for what
happens after an offer.

## Local Wi-Fi setup HTTP server

These routes are on the device setup server, not the cloud client:

| Application offset | Observed route | Nearby response evidence |
| --- | --- | --- |
| `0xB6C5F` | `/cgi-bin/probe` | `Content-type: text/plain` at `0xB6C6E`. |
| `0xB6CFC` | `/cgi-bin/wifi_scan` | `wifi_ap_scan` response key at `0xB6D13`, `text/plain` at `0xB6D38`. |
| `0xB6DD6` | `/cgi-bin/wifi_connect` | Status and missing-argument responses at `0xB6DEC` and `0xB6DF9`. |

The literals identify the local setup interface. No route was invoked
or tested on a device.
