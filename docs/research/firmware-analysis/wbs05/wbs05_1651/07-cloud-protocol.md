# Withings / owner cloud protocol — `wbs05_1651_stock`

Scope: the application section's "WsLib"/"WS"-prefixed cloud client, the "once"/"session" login
flow, the multi-user roster, and the HTTP query actions it sends. All evidence below is
**observed** string literals from `sections/application.bin` (`strings -n 3`..`-n 6`); no
function in `decompiled/application/` was individually attributed to a specific string by address
in this pass (see the "Open questions" note).

## Host

```
ws.withings.net
```

Single embedded hostname, **observed**. No scheme/port/path prefix was found concatenated to it
in the strings dump (the URL is almost certainly built at runtime from this host constant plus a
path and query string assembled in code — the `action=...` query strings below are the clearest
evidence of that). `com.withings.wbs05.data`, `com.withings.wiScaleNG`, `com.withings.wiScaleNG7`
are also present — **inferred** to be Android package / storage-namespace identifiers the device
firmware references for its companion apps (`wiScaleNG`/`wiScaleNG7` match Withings' historic
Android app package naming; `wbs05.data` is model-specific, suggesting per-model persisted-data
namespacing shared with a mobile app or a WICED filesystem key).

## "once" / "session" login flow ("WsLib")

```
[WS] __WsLib_Once
[WS] once is <%s>
[WS] WsLib_StartSession
[WS] sessionid is <%s>
[WS] Stop Session <%s>
[WS] Session error
CM_ERROR_WS_START_SESSION
CM_ERROR_WS_STOP_SESSION
[info][CM] Wslib init successful, carry on
[err][CM] Error initializing wslib with error code %d
CM_ERROR_WS_WSLIB_INIT
```

This is the firmware-side counterpart of the `/once` and `/session` Withings cloud login flow
DexaFix's own documentation already describes from the server side
(`docs/developer/23-yow-firmware-discovery.md` §3–5 names this flow; not re-read in full here
beyond its brief-permitted sections). `__WsLib_Once` fetches a one-time token/challenge ("once"),
and `WsLib_StartSession` exchanges it for a `sessionid`, which is then threaded through every
subsequent query action as `&sessionid=%s` (see "Query actions" below). `WsLib_StartSession`'s
failure path has its own named error code (`CM_ERROR_WS_START_SESSION`), separate from session
*teardown* (`CM_ERROR_WS_STOP_SESSION`, `"[info][CM] Stop session"`), i.e. the Connection Manager
(`[CM]` prefix — see `pkg/backend`/gateway naming conventions are unrelated; this `CM` is the
firmware's own internal module) treats session start/stop as two independently-faulting steps.

Login/account-registration-flavoured query actions (full literal strings, **observed**):

```
action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1
action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t&trademark=%d&network=1&hashmethod=sha256&trigger=weather&withaccids=1&feature_mask=%d
```

Both carry an `auth`/`hash` pair alongside the device's `mfgid` (manufacturing ID, also seen in
the bootloader's update path, `04-boot-and-update.md`) and current firmware version. The second,
longer variant explicitly names its hash method: `hashmethod=sha256` — **observed**, confirming
the login/weather-trigger hash in this firmware revision is SHA-256-based (earlier Withings scale
generations are documented elsewhere as MD5-based; this image uses SHA-256 for at least this
particular `action=new` call). The `trigger=weather` suffix suggests this specific `action=new`
call is how the scale requests weather-forecast enrichment data tied to its account session, not
the primary device-pairing login call — **inferred**, the primary pairing/login hash construction
itself (what goes into `auth=%s&hash=%s` byte-for-byte) was not traced in pseudocode.

## Query actions (full session-scoped action list, **observed**)

```
action=get
action=probe
action=getforscale&sessionid=%s
action=batchstore&sessionid=%s&macaddress=%s
action=create&sessionid=%s&sessionidaccount=%s
action=delete&sessionid=%s
action=fire&sessionid=%s
action=getforecast&sessionid=%s&short=1&enrich=t
short=1&action=getbydeviceid&sessionid=%s
```

**Inferred** roles, from the action verb and surrounding error-code names only (not traced to
specific handler functions):

- `getforscale` — fetch data scoped to this scale (likely the roster of users assigned to it).
- `batchstore` — upload a batch of measurements for this scale's MAC address.
- `create` with both `sessionid` and `sessionidaccount` — link/create an account-to-scale
  association (two distinct session identifiers in one call, consistent with linking a new
  owner's account session to the device's own scale session).
- `delete` — remove something session-scoped (unclear what without further tracing — could be a
  user, a pending measurement, or the session itself).
- `fire` — trigger a server-side action for the session (name alone does not say which).
- `getforecast` / `getbydeviceid` — weather forecast fetch, matching the `trigger=weather` login
  variant above.

## Multi-user roster ("DBLIB_IE_USERS")

```
[WS] Adding DBLIB_IE_USERS
[WS] Change in DBLIB_IE_USERS
[WS] No change in DBLIB_IE_USERS
[WS] %d user(s) parsed
[WS][GETUSER]
[WS][GETACCOUNTIDS]
[WSLIB] Error Max Account reached!!
[WSLIB] Error Max User reached!!
DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS
```

`DBLIB_IE_USERS` is an "information element" (the `DBLIB_IE_*` family names a tagged binary
record format — compare `DBLIB_IE_MACADDRESS`, `DBLIB_IE_SECRET`, `DBLIB_IE_TLS_CLIENT_KEYS`,
each an IE tag for a different persisted record type) that holds the **roster parser**'s output:
the list of users/accounts assigned to this scale, bounded (`"Error Max Account/User reached"`),
updated incrementally (`Adding`/`Change in`/`No change in`), and logged with a count
(`"%d user(s) parsed"`) whenever it is (re-)fetched from the cloud via `action=getforscale` or
similar. `GETUSER`/`GETACCOUNTIDS` name two related lookups: a single user's record, and the list
of account IDs (likely feeding the roster itself).

## Device-level identity/measurement upload shape

```
{"measuregrps":[
&measuregrps=
{"meastime":%ld,"algo":%u,"measures":[
```

JSON-formatted measurement groups are both sent (`&measuregrps=` as a form field) and apparently
also received/parsed (`{"measuregrps":[` — the same literal with a leading `{` suggests this is
the shape of a JSON **response** body that is parsed, not only a request body that is built) —
**inferred**, not traced to separate build-vs-parse call sites.

```
[WS][WLOG] Found %ld wlog to send (total size = %d)
[WS][WLOG] Done sending wlogs
[WS][WLOG] Error while sending wlogs
```

A separate "wlog" (weight log? Withings log?) batch-upload path exists alongside the main
measurement upload, with its own size-counted queue.

## Error/result code vocabulary (WsLib and the Connection Manager)

```
WSLIB_OK
WSLIB_HTTP_ERROR
WSLIB_JSON_ERROR
WSLIB_MEM_ERROR
WSLIB_DBLIB_ERROR
WSLIB_REBOOT_NEEDED
WSLIB_SESSION_REDIR
WSLIB_SIGNATURE_ERROR
WSLIB_SSL_CONNECT_ERROR
WSLIB_WS_ERROR
```

`WSLIB_SIGNATURE_ERROR` and `WSLIB_SSL_CONNECT_ERROR` are the two codes most relevant to
`08-tls.md`: a response-signature check distinct from the TLS/SSL connection step itself, i.e.
WsLib validates *something* about the server's response payload (a signature) in addition to
relying on the transport-level TLS handshake.

## Open questions

- No pseudocode function was individually attributed by address to any string above; everything
  here is inferred from the literal strings and their naming conventions, cross-checked only
  against each other (e.g. `hashmethod=sha256` is a literal fact; "this is the primary login
  hash" for other calls is not).
- The byte-exact construction of `auth=%s&hash=%s` (what is hashed, with what key/salt) was not
  reverse engineered in this pass.
- `WSLIB_SIGNATURE_ERROR`'s signature scheme (which key, which algorithm) was not identified
  beyond the EC/ECDSA material documented in `08-tls.md`.
