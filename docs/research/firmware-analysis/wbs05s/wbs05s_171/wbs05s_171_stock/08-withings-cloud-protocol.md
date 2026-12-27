# Withings / owner cloud protocol ("WS"/"WsLib")

Status: **inferred from strings**, cross-checked against DexaFix's own
discovery notes for this exact family of protocol
(`docs/developer/23-yow-firmware-discovery.md`, which this task was allowed
to read in full). No function implementing this protocol is in the
decompiled set (all strings below sit at `0x8071*`–`0x8073*`, far above the
`0x805e100` coverage boundary, see `02-memory-and-boot.md`) — everything
here is from strings only, not from a traced call graph.

## Transport and request shapes (observed)

The HTTP client builds its own requests from hand-rolled templates (not a
named third-party HTTP library — see `03-architecture.md`):

```
POST %.*s?%.*s HTTP/1.1\r\nUser-Agent: Mozilla/4.0\r\nHost: %s\r\n%.*sTransfer-Encoding: chunked\r\nConnection: Keep-Alive\r\n%s\r\n
GET %.*s?%.*s HTTP/1.1\r\nUser-Agent: Mozilla/4.0\r\nHost: %s\r\nContent-Type: application/json; charset=utf-8\r\nConnection: Keep-Alive\r\n
HEAD %.*s?%.*s HTTP/1.1\r\nUser-Agent: Mozilla/4.0\r\nHost: %s\r\nContent-Type: application/json; charset=utf-8\r\nConnection: Keep-Alive\r\n\r\n
```

plus `"Content-Type: application/x-www-form-urlencoded; charset=utf-8\r\n"`
and, for the binary upload path,
`"Content-Type: application/x-binary\r\nBinary-Param: data\r\nSession-Id: %s\r\n"`.
A URL builder exists for both schemes: `"https://%s/%s"`,
`"http://%s/%s"` (`0x8071ba4`, `0x8071bb2`) — i.e. the device can build
either an HTTP or HTTPS request from a stored host and path, consistent
with DexaFix's own discovery notes that "a sync is unconditionally HTTPS
[in some models]... only a dedicated scheme-selection patch (not just a
host change)" changes that — this image was **not** tested live, so which
scheme it defaults to in practice is **unknown** from statics alone.
`"[WSLIB] Error - URL buffer is too small. Increase the buffer size of %d
bytes\n"` (`0x8071bbf`) confirms a fixed-size URL buffer exists.

## Error/status vocabulary (observed)

A single enum-like family of status strings is logged with a leading space
(suggesting they are appended to a common prefix by the same formatter):
`WSLIB_OK`, `WSLIB_MEM_ERROR`, `WSLIB_HTTP_ERROR`, `WSLIB_JSON_ERROR`,
`WSLIB_WS_ERROR`, `WSLIB_SIGNATURE_ERROR`, `WSLIB_DBLIB_ERROR`,
`WSLIB_REBOOT_NEEDED`, `WSLIB_SSL_CONNECT_ERROR`, `WSLIB_SESSION_REDIR`
(`0x8071ca0`–`0x8071d48`). `WSLIB_SIGNATURE_ERROR` and
`WSLIB_SSL_CONNECT_ERROR` both point at authenticated/encrypted transport
being load-bearing for this protocol, matching the TLS evidence in
`09-tls.md`. `WSLIB_SESSION_REDIR` suggests the server can redirect an
in-progress session (e.g. to a different host/session), though no further
detail was found.

## `/once` → `/session` login (observed strings, matches DexaFix's own discovery notes)

- `"\n[WS] __WsLib_Once"` (`0x807225c`), `"action=get"` (`0x807226f`),
  `"[WS] once is <%s>\n"` (`0x807227a`) — the device fetches a server-issued
  nonce ("once"), matching exactly the `/once` step
  `docs/developer/23-yow-firmware-discovery.md` describes for this scale
  family: "the nonce-exchange routine behind `/once`... the SHA-256
  session-login hash that computes `H(mac:secret:nonce)`".
- `"\n[WS] WsLib_StartSession\n"` (`0x80726d5`), `"[WS] sessionid is
  <%s>\n"` (`0x80726bd`), `"sessionid"` (`0x8072752`) — the device then
  starts a session and receives/holds a `sessionid` string, matching the
  discovery doc's `/session` step ("the session constructor and POST
  behind `/session`").
- `"serial=%s\n"` (`0x806d0df`) and `"hmac="` (`0x806cb55`) are both
  present nearby in the string table (see `09-tls.md` for `hmac=`'s
  likely TLS-certificate-request context) — **inferred, not confirmed**,
  that the device's serial number is one of the login hash's inputs
  alongside the MAC address and a secret, per the discovery doc's
  `H(mac:secret:nonce)` formula; this image's strings alone do not spell
  out the exact hash input order.
- `"[WS] Stop Session <%s>\n"` / `"[WS] Stop Specific Session <%s>\n"`
  (`0x80724fa`, `0x80724be`) and the explicit `action=delete&sessionid=%s`
  query (`0x80724df`) are session teardown.

## Query-string actions observed (device → server)

Every one of these is a literal `printf`-style query-string template found
in `application`'s strings; `%s`/`%d` placeholders are filled in by code
this task did not decompile, so parameter **semantics** below are inferred
from the field names themselves, not verified against code:

| Action | Template | Address |
| --- | --- | --- |
| Enrol/register a new device | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d` | `0x8072559` |
| Same, extended variant (adds HTTPS link, SHA-256 hashing, weather/DS trigger, "withaccids") | `…&httpslink=2&hashmethod=sha256&trigger=weather,ds&withaccids=1&feature_mask=%u` | `0x80725d9` |
| Create a session (linking a session id to an account) | `action=create&sessionid=%s&sessionidaccount=%s` | `0x8071d6c` |
| Fire/trigger something in an existing session | `action=fire&sessionid=%s` | `0x8071dd5` |
| Delete a session | `action=delete&sessionid=%s` | `0x80724df` |
| Probe (liveness/capability check?) | `action=probe` | `0x807224f` |
| Generic get | `action=get` | `0x807226f` |
| Get device info "for scale" | `action=getforscale&sessionid=%s` | `0x8072783` |
| Get weather forecast | `action=getforecast&sessionid=%s&short=1&enrich=t&airquality=1` | `0x80727f6` |
| Get content by device id (short form) | `short=1&action=getbydeviceid&sessionid=%s` | `0x8072899` |
| Get content by device id | `action=getcontentbydeviceid&sessionid=%s` | `0x80728cd` |
| Batch-store (measurement upload) | `action=batchstore&sessionid=%s&macaddress=%s` | `0x807206b` |
| Get last update for the device roster | `action=getlastupdate&objects=devices&sessionid=%s` | `0x80721eb` |
| Maintenance store (diagnostics upload) | `maint?action=store&source=%d&type=%d&format=%s` | `0x8071f7e` |

`action=getlastupdate&objects=devices` is **inferred** (field names only)
to be the roster-refresh request the discovery doc calls out as applying
`sp.users` into the on-device user table — this task did not find a
`sp.users`/`sp.blc` literal in this image's strings, so that identification
is tentative, by analogy to WBS13's documented behaviour, not confirmed
on WBS05S specifically.

The binary-upload Content-Type (`application/x-binary`, `Binary-Param:
data`, `Session-Id: %s`) is **inferred** to be how larger payloads (e.g. a
firmware image, per `mhd_download_firmware`/`"Firmware downloaded"` in
`04-boot-and-firmware-update.md`, or a bulk measurement/ECG blob) are
transferred outside the query-string actions above, rather than every
payload travelling as `x-www-form-urlencoded`.

## Branding strings (observed, not protocol-relevant)

`"WITHINGS APP"` (`0x8065237`) and `"L'APP WITHINGS"` (`0x80652e0`,
French) are UI label strings for the companion phone app's name, shown on
the scale's own display per `10-measurement-and-display.md`.

## Open questions

- *Unknown*: the exact byte layout and hash order of the login
  hash (`H(mac:secret:nonce)` per the discovery doc, with `serial=%s` and
  `hmac=` of uncertain role) — not decompiled in this pass.
- *Unknown*: whether `action=probe` and `action=get` are used standalone or
  only as sub-steps of a larger exchange.
- *Unknown*: the exact roster ("`sp.users`"-equivalent) format for this
  model; not found by name in this image's strings.
