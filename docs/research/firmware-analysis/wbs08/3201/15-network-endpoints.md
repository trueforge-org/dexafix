# Network endpoints and transport

Every network destination and path found in the WBS08 3201 application,
how each is formed, the function that issues it, and whether WBS13 1311
has the same. Addresses use the application link base `0x4000`
([CPU and boot](02-memory-and-boot.md)); findings are static (no
captured traffic). The HTTP(S) request assembly is traced in the
[function map](14-function-map.md); TLS is in [TLS](09-tls.md); the
firmware-update fetch is in [OTA](16-ota-firmware-update.md).

## Hosts

| Role | WBS08 | How formed | WBS13 |
| --- | --- | --- | --- |
| Cloud (owner) | `wbs08-bs%s.withings.net` (`0xB187D`) | formatted in code by `FUN_0003596C` | `ws.withings.net`, read from DBLIB item 2 (`FUN_080459CC`) |
| Redirect | a server-set origin, stored with its own CA | MPFM redirect state machine ([TLS](09-tls.md)) | same MPFM design |
| Firmware | the URL the session reply supplies | not a fixed host ([OTA](16-ota-firmware-update.md)) | same |

The `%s` in the WBS08 template is substituted per environment (an
environment/region tag); the value is not established from the image.
WBS08 builds the host in code, where WBS13 reads a stored host item —
the one structural difference in how the destination is chosen. The
consequence: stock WBS08 exposes **no owner-settable host item**, so there is
no BLE host-set that would point it at another server the way WBS13's
DBLIB item does. Redirecting a stock WBS08 to a different origin is therefore
either name resolution to the `wbs08-bs%s.withings.net` host, or the
server-driven MPFM redirect ([TLS](09-tls.md), "MPFM redirects"), whose
state transitions were not traced. This is a stock-firmware property,
independent of any patch. DexaFix's `df2` patch adds a BLE owner host through
item `0x1f0` and hooks the host builder and scheme choice
([stock TLS verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

## Ports and scheme

The request builder `FUN_0004D278` formats `https://%s/%s` (`0xB9481`)
or `http://%s/%s` (`0xB948F`) and the scale selects the scheme; the
login sends `httpslink=2`. No port literal is in the image; the Withings
scale family uses 80 for HTTP and 443 for HTTPS (external constraint,
not an image string). Plain HTTP and TLS transports are chosen from the
URL scheme, the same split WBS13 documents.

## DNS and name resolution

Name resolution is the lwIP resolver (`netconn_gethostbyname`,
`do_gethostbyname`, `dns server out of array`, `DNS response for wrong
host name`). The Wi-Fi console `connect`/`set_ip` commands accept an
explicit DNS server, else DHCP supplies one. No hardcoded resolver or
NTP host was found; the clock is set from the session reply, not a
dedicated time server (as in the WBS13/family protocol).

## Cloud endpoints (outbound)

Each path is a relative path appended to the host; the request carries
`action=` and `sessionid=` form fields. "Fn" is the WBS08 issuing
function. "WBS13" marks whether the same action/path exists in WBS13
1311.

<!-- markdownlint-disable MD013 -->

| Purpose | Path | Action and key fields | WBS08 fn | WBS13 |
| --- | --- | --- | --- | --- |
| Nonce | (once) | `action=get` → `once` (`0xB9CA1`) | `FUN_0004EC94` | yes |
| Reachability probe | (once) | `action=probe` (`0xB9C81`) | `FUN_0004EC28` | yes |
| Session login | (session) | `action=new&auth&hash&…&hashmethod=sha256&redir=1&feature_mask` (`0xBA0B9`) | `FUN_0004F4C0` | yes, without `redir=1` |
| Session teardown | (session) | `action=delete&sessionid` (`0xB9FBF`) | `FUN_0004F370` | yes |
| Upload readings | (measure) | `action=batchstore&sessionid&macaddress&devtype&category=1&measuregrps=…` (`0xB9A40`) | measure cluster; entry `FUN_0004E160` | yes |
| Poll device updates | `v2/measure` | `action=getlastupdate&objects=devices` (`0xB9C1D`) | `FUN_0004EB60` | yes |
| Account association | `v2/association` | `action=create&sessionid&sessionidaccount` (`0xB9648`) | `FUN_0004D5F8` | yes |
| Event report | `v2/event` | `action=fire&sessionid` (`0xB96A1`) | `FUN_0004D700` | yes |
| Per-scale summary | `v2/summary` | `action=getforscale&sessionid` (`0xBA2B0`) | `FUN_0004F81C` | yes |
| Weather forecast | `v2/weather` | `action=getforecast&short=1&enrich=t&airquality=1` (`0xBA345`) | `FUN_00085ED2` | yes |
| Signal (ECG) upload | `v2/signal` | `action=store&sessionid&userid&timestamp&signaltype&meta…&fw&grpid` (`0xBA4ED`) | `FUN_0004FBA4` / `FUN_0004FEC4` | **no (WBS08 only)** |
| Generic store | (store) | `action=store&sessionid&source&type&format&data=` (`0xB97A1`) | `FUN_0004D9E8` | yes |

<!-- markdownlint-enable MD013 -->

- **`v2/signal` is WBS08-only** in this comparison: it uploads a
  recorded signal (the `signaltype`, `metafreq`, `metaformat`,
  `metaresolution`, `metachannel`, `metagain`, `metaduration` fields fit
  the ECG/cardio recording the [measurement](10-measurement-ecg-bia.md)
  page documents). WBS13 1311 has no `v2/signal`. The exact query
  fields, the raw binary body layout, the paired `/measure action=store`
  result request, and what happens to the recording on every outcome of
  either request (including a `503`) are traced in full in [the ECG and
  signal protocol page](17-ecg-signal-protocol.md).
- **WBS13 has endpoints WBS08 does not**: `v2/screen`
  (`action=getbydeviceid` / `getcontentbydeviceid`) and a
  `maint?action=store` path. The screen-sync endpoints fit the WBS13
  slot-screen feature; they were not found in WBS08.
- Everything else (once, session, batchstore, getlastupdate,
  association, event, summary, weather, store) is **common to both**,
  with identical action names and fields apart from WBS08's `redir=1` in
  the login.

## HTTP transport framing

The request builders are shared with WBS13 (same strings):

| Field | Value |
| --- | --- |
| Request line | `POST %.*s?%.*s HTTP/1.1` (`0xAF3B0`), `GET …` (`0xAF4D2`), `HEAD …` (`0xAF57D`), or `HTTP/1.0 %d` |
| Host | `Host: %s` |
| User-Agent | `User-Agent: Mozilla/4.0` (`0xAF3C9`) |
| Connection | `Connection: Keep-Alive` (`0xAF40C`) |
| Body (forms) | `Content-Type: application/x-www-form-urlencoded; charset=utf-8` |
| Body (JSON) | `Content-Type: application/json; charset=utf-8` |
| Chunked send | `Transfer-Encoding: chunked` (`0xAF3EC`); `Write chunked data failed` on error |
| Session header | `Session-Id: %s` (`0xB9954`) |
| Response parse | `content-length` (`0xBBE9B`), `transfer-encoding` (`0xBBEAA`); `HPE_INVALID_FRAGMENT` names a chunked-parser error |

The client is HTTP/1.1 (with an HTTP/1.0 path), sends `POST`/`GET`/`HEAD`
with a `Mozilla/4.0` User-Agent and keep-alive, and both reads and
writes chunked bodies. There is no sign of HTTP/2 or ALPN `h2`. The
framing strings are byte-for-byte the same as WBS13's, so a server (or a
reimplementation) that serves WBS13 serves WBS08 at the HTTP layer.

## Local setup server (inbound)

While provisioning over its SoftAP, the scale **serves** a small HTTP
server (the `[HTTPD]` parser); it does not connect out to these. The
paths are `/cgi-bin/probe` (`0xB6C5F`), `/cgi-bin/wifi_scan`
(`0xB6CFC`) and `/cgi-bin/wifi_connect` (`0xB6DD6`). This is the Wi-Fi
onboarding surface, not a cloud destination, and is the same shape the
other Withings scales serve.

## Reuse summary

For a DexaFix endpoint intended to receive WBS08 and WBS13 from one
codebase: the host/port/scheme, the once/session/measure/v2 action set,
and the HTTP framing are shared. A server that already answers the
WBS13 actions needs only to also answer **`v2/signal`** for WBS08 (and
may ignore `redir=1`); WBS13's `v2/screen` and `maint` paths are not
used by WBS08. The protocol dispatch in `pkg/withings` keys on the
action/path, so adding `v2/signal` handling is the main new surface.
