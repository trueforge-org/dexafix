# Withings cloud protocol, HTTP client/server, and TLS — `ws50_1721_stock`

Subsystem: `application` section. All strings quoted are **observed**
(`evidence/application`, full list in `strings.md`); protocol-flow
descriptions built from them are **inferred** and explicitly marked; nothing
here was confirmed by tracing decompiled call sites (no string→function
cross-reference could be established for this address range — see the "Why
no function citations" note at the end).

## Host and endpoint

- Cloud host + base path, as a single literal: `"wbs02-ws.withings.net/cgi-bin"`.
  `wbs02` matches the model's recipe key in `pkg/yow/profile/firmware.go`
  (`StockURL: "http://cdnfw.withings.net/wbs02/..."`) and the Withings model
  code for WS-50/WBS02 — **observed**, cross-checked against the project's
  own naming.
- URL assembly format strings: `"http://%s/%s"` and `"https://%s/%s"` both
  exist, i.e. the application can build either scheme; which one it uses by
  default for the cloud host is **not established by string evidence alone**
  — see "Plain HTTP vs HTTPS" below.
- A local HTTPD (device-side web server, for the companion app/browser to
  configure Wi-Fi) serves distinct paths: `"/cgi-bin/probe"`,
  `"/cgi-bin/wifi_scan"`, `"/cgi-bin/wifi_connect"`. This is the
  **device's own setup server**, not the cloud client — do not confuse the
  two `/cgi-bin/...` namespaces (cloud: `wbs02-ws.withings.net/cgi-bin` with
  `action=` query parameters; local: `/cgi-bin/probe` etc. with no host,
  served by the scale itself during setup). **observed**/**inferred**
  distinction.

## HTTP client and server implementation

- An HTTP/1.x request/response builder with its own format strings:
  `"Host: %s%s%s:%hu\r\n"`, `"Host:"`, `"User-Agent:"`, `"HTTP/"`, `"HTTPS"`,
  `"%s HTTP/%s\r\n%s%s%s%s%s%s%s%s%s%s%s"`, `"User-Agent: %s\r\n"`,
  `"Content-Type: application/x-www-form-urlencoded\r\n"`. A distinct
  User-Agent string is set: `"Withings UserAgent"`.
- A local HTTP **server** (device-side) built on what is very likely the
  Joyent/Node `http_parser` library (function name in a log string:
  `"[HTTPD] http_parser_execute rc=%d\n"` — see `03-architecture.md`),
  with its own request/response lifecycle logging: `"[HTTPD] Url =
  <%s>\n"`, `"[HTTPD] Body received: sz=%d, <%.*s>\n"`, `"[HTTPD] Parse
  POST\n"`, `"HTTP/1.0 404 Not Found\r\n"`, `"HTTP/1.0 200 OK\r\n"`,
  `"[HTTPD] handle_message_complete_callback: Keep alive\n"`.
- A higher-level HTTP **client** module, log-tagged `[WS]` (very likely
  "Withings", not confirmed as a third-party library): `"[WS] Curling
  <%s>\n"`, `"[WS] Curling <%s> (size:%d)\n"`, `"[WS] Curl err <%d>\n"`.
  `http_proxy` is also a recognised config key, so the client supports an
  HTTP proxy setting. **observed**; "Curl" here is the module's own verb,
  not confirmed to be linked against real libcurl.

## The cloud `action=` protocol (query-string RPC over HTTP)

Every cloud call found in strings is a single GET/POST with an `action=`
query parameter, matching the long-documented Withings legacy device cloud
protocol shape:

| `action` value | Full query template (as found) |
| --- | --- |
| `probe` | `action=probe` |
| `get` | `action=get` (bare) and the fuller form below |
| `get` (service key) | `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` |
| `new` (open/create session + report status) | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` |
| `create` | `action=create&sessionid=%s&sessionidaccount=%s` |
| `delete` | `action=delete&sessionid=%s` |
| `deviceassociationenquiry` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s&blindcode=%6.6d` (and a variant without `blindcode`) |
| `deviceassociationrequest` | `action=deviceassociationrequest&sessionid=%s&macaddress=%s&ip=%d.%d.%d.%d` (and a variant without `ip`) |
| `getforscale` | `action=getforscale&sessionid=%s` |
| `getforecast` | `action=getforecast&sessionid=%s&short=1&enrich=t` (and a variant without `enrich=t`) |
| `store` | `action=store&sessionid=%s&source=%d&type=%d&data=` |
| `storehf` | `action=storehf&sessionid=%s&measuregrps=` |
| `batchstore` | `action=batchstore&sessionid=%s&macaddress=%s` |

Plus a bare endpoint `"v2/certificate"` and a `sessionid` literal used as a
stand-alone string too. **observed** verbatim; the response format for any
of these calls was not found as a literal (no XML tag or JSON-key string
was found in `application`'s strings — see "roster/response parsing" below).

### Login / session-establishment hash — open question, not confirmed as MD5

The brief's lead says WS-50 (WBS02, MD5 login) is plain-HTTP with an MD5
login hash. **No string in this image contains "md5"/"MD5", "/once", or
"/session" as a literal**, and the one `action=` call that does carry both
an `auth=` and a `hash=` parameter (`action=new&auth=%s&hash=%s&mfgid=...`)
names neither parameter's algorithm in any string. The *only* place a hash
algorithm is named explicitly in this image is the unrelated service-key
call `action=get&...&method=sha&keyonly=1`, which says `sha`, not `md5`, and
is a different call (`get`, for a per-service key, likely the weather
service given the later `getforecast` calls) from the `action=new`
login/session call. The TLS library's OID strings (`id-sha1` … `id-sha512`)
only describe X.509 signature/hash algorithm identifiers available to the
TLS stack generally, not the application-layer login hash either.

**Conclusion: the login hash algorithm used in `action=new`'s `hash=`
parameter is not confirmed by string evidence in this image — it is an open
question, not asserted as MD5**, per the brief's explicit instruction not to
assume it. Confirming it would require tracing the function that formats
`action=new&...` and the function(s) that compute whatever feeds its
`hash=%s` substitution, which was not done in this pass (see "Why no
function citations" below).

### Plain HTTP vs HTTPS, and the TLS library

Both `"http://%s/%s"` and `"https://%s/%s"` URL-builder formats exist, and a
`"v2/certificate"` endpoint suggests at least one HTTPS call (fetching a
certificate). A real TLS implementation is linked in (see
`03-architecture.md`): ciphersuite name strings in the exact mbed
TLS/PolarSSL naming style, **RSA key exchange only** —
`TLS-RSA-WITH-AES-128-CBC-SHA`, `-128-CBC-SHA256`, `-256-CBC-SHA256`,
`-256-CBC-SHA` — plus the TLS PRF label strings `"master secret"`, `"key
expansion"`, `"client finished"`, `"server finished"`. No `ECDHE`/`DHE`
ciphersuite string was found, i.e. **if** TLS is used for the cloud calls,
it is with RSA key exchange only (no forward secrecy), consistent with an
older embedded TLS stack of this vintage (bootloader compiled 2014,
application strings reference a 2017 compile date — see `strings.md`).
Whether the day-to-day `action=` calls (session, store, getforecast, …) go
over plain HTTP, and only the `v2/certificate` fetch (or firmware-update
download) goes over HTTPS, or whether all of them are HTTPS, is **not
established by string evidence** — **open question**, consistent with the
brief's caution to report this rather than assume "WS-50 is plain-HTTP" for
every call just because the model is the one historically known for
plain-HTTP, MD5-login scales.

### Response / "roster" parsing

No XML tag, JSON key, or any other structured-response literal was found in
`application`'s strings (searched for `<result`, `<body`, `xml`, etc. with
no hits). **unknown**: the response wire format and whether a "roster"
(device/user list) parser exists in this image at all, let alone its shape.
This is a genuine gap relative to the brief's listed subsystem
("...roster parser") — flagged as **not found**, not glossed over.

### Firmware-update URL

`"FW UPDATE URL INVALID"` and `"FW UPDATE URL %s\n"` (see
`04-boot-and-update.md`) show the cloud session response can carry an
update URL; combined with the `session [fwupdate=0]` console command
(`07-uart-console.md`), an update is requested as part of the same session
flow that normally returns weather/forecast data (`action=new` →
`getforecast`-shaped calls), gated by a flag. **observed** strings,
**inferred** flow; not traced through code.

## Keys and credentials (recorded by offset/hash only, per the brief's rule)

- `application` has one genuinely high-entropy byte run at **file offset
  `0x62000`, length 7,168 bytes** (VA `0x66000`–`0x67bff`), SHA-256
  `d20a520ba366ef0bf2d8e1d3c46ed511c203f58ef033e7afd6f8c57f69ee926f`.
  37% of its bytes are in the printable ASCII range, matching what random
  byte content would produce by chance — **inferred**: likely embedded key
  or credential material (a baked-in RSA key, certificate, or similar),
  given the nearby `"Get new rsa keys ....\n"`, `"[WITHINGS] swap rsa
  keys"`, `"[WSLIB] Load key failed"` strings in the same general cloud/TLS
  code region. **Kind and exact byte range within the run are unknown** — no
  further decoding or extraction was attempted, per the rule against
  recording key material or a live-extraction procedure.
- The second "high entropy" run REA's byte-entropy scan flagged (file
  offset `0x74000`, length 1,024 bytes) was checked by hand and found to be
  **dense but printable** short-string data (`DICT`, `LDAP`, `"<no prot..."`
  fragments), i.e. a protocol/scheme name table, not key material — recorded
  here only to say it was checked and ruled out, no secret recorded.
