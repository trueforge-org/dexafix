# Withings / owner cloud protocol

## Host

```text
wbs03-ws.withings.net/cgi-bin
```

Observed verbatim in `wifi.bin`'s strings. This is the WS-30/WBS03 model's
own cloud endpoint (the `wbs03` label matches the YOW key DexaFix uses for
this exact model, `pkg/yow/profile/profile.go:72`: `YOWKey: "WBS03"`) — a
CGI-based backend, consistent with the "classic" (pre-REST) generation of
Withings scales.

URL-builder format strings, also observed in `wifi.bin`:

```text
http://%s/%s
https://%s/%s
```

Both a plain-HTTP and an HTTPS builder exist in the firmware's string table.
This matches DexaFix's own model table
(`pkg/withings/model/models.go:97`): `"WS30": {Hash: MD5, HashLength: 32,
ClassicGates: true, Ind: IndNone, RosterFeatureMask: 3}` — a "classic" model
that, per `pkg/yow/profile/profile.go:111` ("Classic reports whether the
model uses the classic transport (plain HTTP, MD5)"), is documented
elsewhere in this repository as using **plain HTTP**, not HTTPS, for its own
cloud sync. The presence of an `https://%s/%s` builder string in the same
section as the plain one is therefore either (a) dead/shared code from a
common build across models (later WBS04/05/06/13 models in the same family
do use HTTPS), or (b) used for a narrower purpose this pass did not pin down
(e.g. a firmware-CDN fetch, which `pkg/yow/profile/firmware.go` itself shows
is plain HTTP for WS-30: `StockURL: "http://cdnfw.withings.net/…"`). Not
resolved — see [`09-tls.md`](09-tls.md).

## CGI actions (format strings, observed in `wifi.bin`)

| Format string | Likely purpose (inferred from the action name and parameters) |
| --- | --- |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` | The device's **login/session-open** call: carries `auth` and a `hash` (the login hash — see below), the manufacturer/device id, current firmware version, battery level, and a reboot flag. `trigger=weather&enrich=t` suggests this same call also requests weather-forecast enrichment inline with login. |
| `action=deviceassociationenquiry&sessionid=%s&macaddress=%s` / `…&blindcode=%6.6d` | Asks whether this device (by MAC) is already associated with an account; the `blindcode` variant is the pairing-code flow (a 6-digit code shown to the user, matching the "blind code" pairing UX other Withings scales use). |
| `action=deviceassociationrequest&sessionid=%s&macaddress=%s` / `…&ip=%d.%d.%d.%d` | Requests association/registration of this device to an account, optionally reporting its local IP. |
| `action=batchstore&sessionid=%s&macaddress=%s` | Bulk-upload of stored measurements. |
| `action=store&sessionid=%s&source=%d&type=%d&data=` | Single-measurement upload (source/type-tagged). |
| `action=getforscale&sessionid=%s` | Fetch whatever config/roster the scale itself needs (distinct from the user roster below). |
| `action=create&sessionid=%s&sessionidaccount=%s` | Appears to link a device session to an account session. |
| `action=delete&sessionid=%s` | Session teardown. |
| `action=getforecast&sessionid=%s&short=1` / `…&short=1&enrich=t` | Weather forecast fetch, shown on the scale's screen — see [`11-display.md`](11-display.md) (`"[SCREEN] forecast_KO"`). |
| `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` | A **separate** challenge/response exchange, keyed by `mac_address` and a named `service`, with `method=sha` fixed in the format string (not a login hash — see note below). |

## Login/session hash: MD5, confirmed by cross-reference, not by address

`pkg/withings/model/models.go` (lines 11–17, 97) documents, for the whole
Withings scale-model table maintained by DexaFix:

```go
// Hash is the function of the login hash.
// ...
// The two login hashes: SHA-256 for the Bluetooth-era models and MD5 for the classic ones.
MD5    Hash = "md5"
...
"WS30": {Hash: MD5, HashLength: 32, ClassicGates: true, Ind: IndNone, RosterFeatureMask: 3},
```

and `docs/developer/23-yow-firmware-discovery.md` §"The factory session
secret" documents the **shape** of this hash for the family generally:
`H(mac:secret:once) `, where `secret` is a short (16 hex character) factory
session secret and `once` is a server-issued nonce exchanged in the
`/once` → `/session` flow — for WS-30, `H` is MD5 (32 hex digits) rather
than SHA-256.

**This pass's own, independent findings corroborate that an `/once`-style
exchange exists** in this exact image, but do **not** pin the hash
computation to an address:

- The literal string `"once"` is present in `wifi.bin`'s string table
  (`evidence/wifi/bundle.json`), alongside `"sessionid"`, `"session"`
  itself, and the `[WPP]` session-unpacking strings (`"[WPP] Cannot unpack
  scale session"`, `"[WPP] ctxarg->session: <%s>"`, `"[WPP] parsed scale
  session: %d <%.*s>"`, `"[WPP] received WPP_TYPE_SCALE_SESSION"`).
- No occurrence of the literal `md5`/`MD5` and no recognisable MD5 round
  constant (`0x67452301`, `0xefcdab89`, `0x10325476`) was found anywhere in
  the decompiled pseudocode of `application.bin` or `wifi.bin` (both
  searched). This is expected if the constants are loaded from a literal
  pool Ghidra did not label, or if the MD5 routine is itself inlined/
  table-driven without the textbook initialisation constants visible as
  immediates — **not** evidence the hash is actually SHA-256 here (the
  cross-referenced Go code is authoritative on the algorithm choice for this
  model; this pass could not independently re-derive it from the bytes
  alone).
- **Open question, explicitly not guessed**: which `FUN_<addr>` in
  `wifi.bin` (which owns the HTTP/CGI strings) or `application.bin`
  implements the `/once` nonce request, the `H(mac:secret:once)` digest, and
  the `/session` POST. A follow-up pass with live Ghidra xref queries
  (`find_xrefs_to_name`/`xrefs` on the string address of `"once"` or on the
  `wbs03-ws.withings.net/cgi-bin` string) would be the direct way to locate
  it; that was not done in this pass (see [`README.md`](README.md) "Deeper
  REA" note — out of this pass's budget).

## The `method=sha` challenge — likely unrelated to login

The `"action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1"`
format string fixes `method=sha` as a literal, not a `%s` substitution,
which argues against this being the model-specific login hash (which must
vary between MD5 and SHA-256 across the product line, so a model-aware
codebase would not hardcode `sha` here unless this specific call is
deliberately SHA-only regardless of model). Paired with the generic
`service=%s` parameter, this reads more like a **shared, per-service**
challenge mechanism (e.g. a third-party weather or associated-service
credential check) than the scale's own account login. **Not confirmed** —
recorded as an open question rather than asserted.

## Roster

`RosterFeatureMask: 3` in `pkg/withings/model/models.go` for WS30 is the
only roster-related fact this pass cross-referenced from DexaFix's own
code; no roster-specific format string (e.g. listing multiple users'
weights) was identified among the strings recovered in this pass beyond the
general user-count strings in [`12-user-recognition.md`](12-user-recognition.md).
This is recorded as **unknown** — the roster parser's wire format was not
independently reconstructed from this image.
