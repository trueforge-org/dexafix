# Withings owner/cloud protocol

Application addresses use base `0x08008000`. The session paths below
correspond to the protocol described in
[the design document](../../../../developer/12-yow-design.md) §6.

## Host getter — `FUN_080459CC`

`FUN_080459CC` reads DBLIB item 2 into a 64-byte buffer. It then:

1. Searches the buffer for `:80`; if found, it removes the three
   characters in place and logs `New url without :80`.
2. Reads DBLIB item `0xD1` (one byte). If the read succeeds and the
   value is 1, it looks for the built-in string `ws.withings.net`
   (VA `0x0809BC2D`). If found and the buffer length is below `0x3C`
   (60), it shifts the tail and writes `beta` to produce
   `ws.beta.withings.net`, logging `New url beta`.

The default hostname string is `ws.withings.net`; item `0xD1` is a beta
flag, not the host itself. The host buffer is item 2.

## URL builder and transport

`FUN_08045B38` builds `https://%s/%s` or `http://%s/%s` from the host
and a path. It appends `?` or `&` (whichever is missing) followed by
`%cappliver=%d&appname=WBS13&apppfm=device`; `%c` is the separator, the
offset of the format string is `0x93CA7` (VA `0x0809BCA7`), and the
version argument comes from `FUN_08016584`. It logs
`[WS] Https_client browsing <%s>` and calls the request builder
`FUN_0802C4B4`.

The request templates in the application include `POST %.*s?%.*s
HTTP/1.1`, `GET %.*s?%.*s HTTP/1.1` and `HEAD %.*s?%.*s HTTP/1.1`,
with `User-Agent: Mozilla/4.0`, `Host: %s`, `Content-Type:
application/json; charset=utf-8` and `Transfer-Encoding: chunked`.
Response-parser strings include `content-length`, `transfer-encoding`,
`chunked` and `HPE_INVALID_VERSION`.

The URL scheme is parsed by `FUN_0802C338` and selects plain HTTP or
TLS in `FUN_0805EC50`/`FUN_0805E670`; see
[boot and firmware update](04-boot-and-firmware-update.md) and
[TLS](09-tls.md).

## `/once` and `/session action=new`

### `/once` — `FUN_0804746C`

`FUN_0804746C` allocates a 256-byte request buffer, formats the
`action=get` request, sends it through `FUN_08075310` and the shared
HTTP transport `FUN_08045C78`, and logs `[WS] __WsLib_Once` and
`[WS] once is <%s>`. The once string is stored at offset `0xC` of the
once object. `FUN_08047DBC` allocates the once object (0x2C bytes) and
the session object (0x20C bytes), calls `FUN_0804746C` and then
`FUN_08047C20(session, once+0xC)`, and finally calls
`FUN_08047568(session, 0)`.

### `/session action=new` — `FUN_08047C20`

`FUN_08047C20` requires both parameters non-null; the once string must
be non-empty and at most 31 bytes (a length check rejects `len-1 >
0x1E`). It builds the hash material by formatting the three strings
`%s:%s:%s` (VA `0x0809CA2B`) from:

- `FUN_080165FC`: DBLIB item 1, an 18-byte buffer (fallback
  `00:24:e4:00:00:00`).
- `FUN_0806AF60`: DBLIB item 3, a 17-byte buffer (first byte zeroed on
  read failure).
- `param_2`: the once string received from `/once`.

`FUN_08044CEC` runs SHA-256 (init/update/final helpers
`FUN_08027508`/`FUN_08027560`/`FUN_08027584`) over that material and
formats the 32-byte digest as 64 lowercase hex characters with `%02x`.
Thus, as read in the firmware, the login hash is
`SHA-256("auth:secret:once")` in hex where `auth` is DBLIB item 1 and
`secret` is DBLIB item 3. This resolves the earlier open question about
the separators; it agrees with the design document's
`H(mac:secret:nonce)`.

The full request template (offset `0x94A34`, VA `0x0809CA34`) is:

```text
action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d&httpslink=2&hashmethod=sha256&trigger=weather,ds&withaccids=1&feature_mask=%u
```

When the global flag read by `FUN_0801677C` is nonzero, the request
also appends `&final=true` (offset `0x94AF9`). `duration` is 600 and
`network` is 1 in the observed call; `feature_mask` is prepared by
`FUN_0802B180`. On success the code logs `[WS] sessionid is <%s>`;
on failure it logs `[WS] Session error`.

### Session lifecycle

Strings tied to the session include `WsLib_StartSession`,
`action=delete&sessionid=%s`, `[WS] Stop Session` and
`[WS] Stop Specific Session`. The connection manager logs include
`CM_ERROR_WS_START_SESSION`, `CM_ERROR_WS_STOP_SESSION` and
`[CM] Start session successful, carry on` / `[CM] Start session
failed`.

## `action=` request strings

These exact request fragments exist in the application. The right
column is the corresponding path from the design document's endpoint
table, not a separate firmware lookup table.

| Firmware string | Design-document path |
| --- | --- |
| `action=create&sessionid=%s&sessionidaccount=%s` | account/session bind |
| `action=fire&sessionid=%s` | `/v2/event` |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | `/measure` store |
| `maint?action=store&source=%d&type=%d&format=%s` | maintenance store |
| `action=batchstore&sessionid=%s&macaddress=%s` | `/measure` batchstore |
| `action=getlastupdate&objects=devices&sessionid=%s` (and `v2/measure`) | `/v2/measure` |
| `action=getforscale&sessionid=%s` | `/v2/summary` |
| `action=getforecast&sessionid=%s&short=1&enrich=t&airquality=1` | `/v2/weather` |
| `short=1&action=getbydeviceid&sessionid=%s` | `/v2/screen` |
| `action=getcontentbydeviceid&sessionid=%s` | `/v2/screen` |
| `action=getbydevice&sessionid=%s` | `/v2/feature` |
| `action=probe` | `/once` probe |
| `action=get` | `/once` |
| `action=delete&sessionid=%s` | `/session` delete |

The firmware does not spell out the URL path for every `action=`
fragment; the mapping above comes from the design document. One signal
format string is `%s{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":["`;
readings are uploaded through the batchstore path. The `mac=%s\n`
string is in the device-information logger `FUN_080344D0`, and
`hmac=`/`csr=` are in the personalization region
([Bluetooth/WPP](07-bluetooth-wpp.md)); they are not established as
fields of the measurement upload.

## Firmware-offer fields

The session reply can carry a firmware offer. The handlers at
`0x08047A90` and `0x08047A68` store its URL and SHA-1 in the session
object; see [boot and firmware update](04-boot-and-firmware-update.md).
A DexaFix/YOW owner server that leaves `syp.blc`/`syp.sha1` empty
offers no update.
