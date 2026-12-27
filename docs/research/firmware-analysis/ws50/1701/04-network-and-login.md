# WS-50 (WBS02) firmware 1701 — Withings cloud protocol (HTTP, plain and with "sha")

All evidence in this page is from `strings` over `sections/application.bin`
(file offsets converted to load addresses by adding the confirmed base
`0x4000`; see `02-memory-and-boot.md`). No function was traced end-to-end
from HTTP-send to string-use in this pass — the strings below are read as
format-string literals the firmware builds requests from, not as confirmed
call sites; addresses given are **string locations**, not calling-function
addresses, unless stated otherwise.

## Host

- `"wbs02-ws.withings.net/cgi-bin"` — file offset `0x75353`, load address
  `0x79353`. Matches the model code `WBS02` used throughout
  `pkg/yow/profile/firmware.go`/`pkg/withings/model/firmware.go` for this
  device, and is consistent with the brief's "HTTP-only, MD5 login" note:
  this is a **plain-HTTP** hostname+path prefix (no scheme), built into a
  full URL with the `"http://%s/%s"` (offset `0x746c8`→`0x7a6c8`, inferred
  nearby) / `"https://%s/%s"` URL-builder pair (both present — the firmware
  *can* build an HTTPS URL, but WS-50/WBS02's actual login/measurement
  traffic is documented elsewhere in DexaFix as HTTP; this image does not
  by itself prove which scheme is used for which endpoint — **unknown**,
  worth a dynamic check).
- `/cgi-bin/probe`, `/cgi-bin/wifi_connect`, `/cgi-bin/wifi_scan` — three
  concrete CGI paths observed as literal strings (not format strings),
  i.e. endpoints the scale calls with a fixed path rather than a
  caller-supplied one.

## Login / session action strings

The following `action=…` query-string templates were found as contiguous
literal strings (each null-terminated, several adjacent in memory, implying
a table of request templates rather than ad hoc string-building):

| Template | Reads as |
| --- | --- |
| `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` | a **challenge/response** step: the scale supplies its MAC, a target service name and a challenge, with `method=sha` — i.e. this device's login/identification hash is **SHA**-based at the HTTP query level, not raw MD5-in-the-clear, despite the brief's "MD5 login hash" expectation for this model family. See "Login hash: reconciling MD5 vs SHA" below. |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` | registering/announcing itself to the cloud with an `auth` value, a separate `hash`, its manufacturing ID, current firmware version, battery level and a reboot flag — the `trigger=weather` suggests this is also how the scale pulls weather/forecast content for its screen (paired with `action=getforecast…` below) |
| `action=create&sessionid=%s&sessionidaccount=%s` | creates a session, given both a device-side and an account-side session id |
| `action=delete&sessionid=%s` | ends a session |
| `action=deviceassociationenquiry&sessionid=%s&macaddress=%s[&blindcode=%6.6d]` | asks whether this scale (by MAC) is associated to an account, optionally with a 6-digit "blind code" (the on-screen pairing code shown during setup — **inferred**) |
| `action=deviceassociationrequest&sessionid=%s&macaddress=%s[&ip=%d.%d.%d.%d]` | requests association, optionally reporting its local IP |
| `action=getforscale&sessionid=%s` | fetches data addressed to this scale (per-user settings/roster — see below) |
| `action=getforecast&sessionid=%s&short=1[&enrich=t]` | weather forecast for the display |
| `action=storehf&sessionid=%s&measuregrps=` / `action=store&sessionid=%s&source=%d&type=%d&data=` | uploads a heart-rate/"hf" measure group, or a generic typed measurement, respectively |
| `action=batchstore&sessionid=%s&macaddress=%s` | batched measurement upload |
| `action=probe` | the probe action (paired with the fixed `/cgi-bin/probe` path above); string elsewhere describes it as `"probe: Query device info (firmware version, mac address, …"` — a diagnostic/identify call, also reachable from the console shell (see `06-bootloader.md`'s sibling console notes and `strings.md`) |

## "once" / nonce and the login hash — reconciling MD5 vs SHA

Two separate, adjacent short strings were found at file offset `0x6b83a`
(load `0x6f83a`): `"agt"` immediately followed by `"once"` (each its own
null-terminated string, back to back in the string table) — consistent with
a nonce-challenge field literally named `once`, matching the well-known
Withings `/cgi-bin/once` endpoint that returns a server nonce for the
scale to fold into a login hash (external knowledge of the Withings
protocol, cross-referenced against this device's own strings, not itself
proof of the full flow — **inferred**, no `/once` or `/session` path string
was found as a literal in this image; those paths may be built from the
common `wbs02-ws.withings.net/cgi-bin` prefix plus a per-call suffix that
was not isolated in this pass).

Separately, the `"id-md5"` string at file offset `0x74611` (load `0x78611`)
is **not** a login-hash label — in context it sits inside a run of OID
short-names (`id-md2`, `id-md4`, `id-md5`, `id-sha1`, `id-sha224`,
`SHA-384`, `id-sha512`) that is the standard ASN.1 OID-to-name table shipped
by a small X.509/crypto library (see `03-architecture.md`). So:

- The brief's expectation ("WS-50 uses plain HTTP and an MD5 login hash")
  is **not directly confirmed** by this image's strings; what is directly
  observed is a `method=sha` challenge/response query template and a
  generic crypto-library OID table that includes MD5 among many other
  algorithms it merely knows the name of.
- This is flagged as an **open question**: either (a) the MD5 login hash
  used by this model is computed without ever naming "md5" in a string
  (likely — hash algorithms are usually called by function pointer, not by
  OID name, for a fixed-purpose login hash), making the `method=sha` string
  the actual login-challenge method and MD5 a separate, untraced hash used
  elsewhere, or (b) the "MD5 login hash" belongs to a different, older
  firmware line for this model and 1701 already moved to `method=sha`. No
  function was traced in this pass to settle this; doing so needs following
  the `action=get&…&method=sha…` string's cross-reference to its
  calling/building function and then the hash routine it feeds (not done —
  see `README.md`, "how to reproduce").

## Roster / per-user data

`"nb_user %d"` and `"[CM] Fail to alloc user"` strings, plus the
`getforscale` action above, are consistent with the scale holding a small
roster of users (own + household) fetched by `getforscale`, matching
DexaFix's own household/profile model description in `AGENTS.md`
(**external cross-reference, not itself derived from this image**). The
actual roster wire format (field names, how many users, which measurement
fields) was **not** recovered from strings in this pass — no JSON/field-name
strings resembling a user roster schema were found (open question).

## HTTP client

A full HTTP/1.1 header and URL-builder string set is present (see
`03-architecture.md`); of note for the login/upload flow specifically:
`"Content-Type: application/x-www-…"` (form-encoded POST bodies, matching
the `action=…&key=value&…` query-string style above being sent as a POST
body rather than a GET query string — **inferred**, consistent with the
Withings API's known form-POST convention) and `"Expect: 100-continue"` /
`"100 Continue"` support for large uploads.
