# Withings cloud protocol and TLS

Status: addresses below for the four "found by literal-pool cross-reference"
functions are **observed** (method: find the absolute VA of each string's
32-bit little-endian pointer inside `application.bin`, then find which
function's address range in `decompiled/application/decompile-index.json`
is immediately before that literal-pool location — Thumb-2 code on this
compiler places literal pools right after the function that loads them).
Everything else on this page is **inferred** from strings only, and the
TLS section is explicitly **not verified against this image's bytes** (see
below) — do not reuse its addresses without rechecking.

## Host and endpoint strings (observed, `strings.md`)

| String | Offset (section) | Note |
| --- | --- | --- |
| `ws.withings.net` | `0x663e8` | the cloud API host |
| `go.withings.com` | `0x63068` | a second host, used from a WPP setup-screen command (`'setup <id> [<msg>] : display wifi setup screen <id>'` area) — likely a short redirect/marketing URL the setup screen shows, not an API host; not independently confirmed. |
| `https://%s/%s` / `http://%s/%s` | `0x661e6` / `0x661f4` | the generic request-line builder takes the scheme as a parameter — the client can fall back to plain HTTP (**observed string**; whether it ever actually does at runtime was not traced). |
| `https` | `0x610f1` | a bare scheme token, used elsewhere (console/help text or a scheme-selection switch; not traced to a specific call site). |

## API actions (observed, `strings.md`) — the `ws.withings.net` query-string vocabulary

| `action=` value | Full query string observed | Likely purpose |
| --- | --- | --- |
| `get` (challenge) | `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` | request a login challenge/nonce for this device (by MAC address), method `sha` |
| `new` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t` | register/authenticate a session: carries the SHA-based `auth`/`hash` answer to the challenge above, plus manufacturer id, current firmware version, and battery level |
| `probe` | `action=probe` | a lightweight reachability/identity check |
| `create` | `action=create&sessionid=%s&sessionidaccount=%s` | bind a session id to an account |
| `fire` | `action=fire&sessionid=%s` | commit/trigger processing of a session |
| `store` | `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | upload one measurement record |
| `batchstore` | `action=batchstore&sessionid=%s&macaddress=%s` | upload several records (shared-scale / multi-user batch) |
| `delete` | `action=delete&sessionid=%s` | abandon a session |
| `getforscale` | `action=getforscale&sessionid=%s` | fetch data scoped to this scale for a session (for example which account slot a new weigh-in belongs to) |
| `getforecast` | `action=getforecast&sessionid=%s&short=1&enrich=t` | fetch a weather/forecast payload for the scale's "weather" screen trigger (matches `trigger=weather` in the `new` action) |

Endpoint path: `v2/certificate` (offset `0x66458`) — observed alongside the
`get`/challenge action in the same function (below); naming it
`v2/certificate` rather than `v2/once` suggests the challenge/login step is
framed as "fetch a signed certificate/ticket", not a bare nonce.

Related strings: `&userid=%ld` / `&userid=%d` (two call sites with
different integer widths), `nbid=%d, user_id=%d` (×2 — printed from two
different functions/log points), `sessionid` (bare token, likely a
parameter name used in a different serializer), `session [fwupdate=0]`
(a default/placeholder session descriptor), `[WS] Stop Session <%s>`,
`[WS] WsLib_StartSession`, `[WS] In StartSession, once <%s>` (confirms the
challenge value is called "once" internally even though the URL path is
named `v2/certificate` — **observed**, ties the `once` nonce concept
directly to the `get`/challenge request), `[WS] Session started with
sessionid <%s>`, `[WS] FW update needed at <%s>`.

## Functions located by literal-pool cross-reference (observed)

Method and result for four call sites, located by finding the absolute VA
of the string's data pointer inside the application image and matching it
to the nearest preceding function in `decompile-index.json` (the literal
pool for a Thumb function's `LDR Rd,[PC,#n]` constants is emitted right
after that function's code, in the gap before the next function starts):

| Function | Role (inferred from the strings sitting in its trailing literal pool and from the pseudocode shape) |
| --- | --- |
| `FUN_0003817c` (`decompiled/application/functions/0x3817c.c`) | References `DAT_00038278`/`DAT_0003827c`/`DAT_00038280` — its literal pool (`0x38278`-`0x38284`) sits immediately before the `ws.withings.net` host string (`0x6a3e8` absolute = file offset `0x663e8 + 0x4000`). Pseudocode does a length/substring manipulation (`FUN_00054e0e`, `FUN_00054d88`, `FUN_00054de4`) consistent with **building the request's `Host` portion** of a URL from a fixed host string. |
| `FUN_00038b14` | Its trailing literal pool (`0x38dfc`-`0x38e04`) holds both the `action=get&mac_address=...&challenge=...&method=sha&keyonly=1` string and the `v2/certificate` path string, with no other function in between — this is the single call site that builds **the `/once` challenge request to `v2/certificate`**. Pseudocode is a long `int FUN_00038b14(void)` with several local stack buffers (`auStack_1a8[64]`, `auStack_168[324]`) consistent with building a query string and a response buffer. |
| `FUN_0003a184` | Its trailing literal pool (`0x3a37c`-`0x3a384`) sits immediately before the `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t` string — this is the **`/session` login/auth-answer builder**, carrying the response to the challenge fetched by `FUN_00038b14`. |
| `FUN_00039478` | A non-contiguous function (`decompile-index.json` lists two body ranges, `0x39478`-`0x396e9` and `0x3977c`-`0x39ac5`) whose gap (`0x39784`) holds the `[WS] FW update needed at <%s>` string — i.e. **the firmware-update-check function literally wraps its own literal pool inside a non-contiguous body**, confirming a conditional branch skips over the literal pool bytes as data. Takes `(char *param_1, uint param_2, int *param_3)` and does field-reset logic on `param_1` consistent with resetting a connection/session struct's cached fields when an update is needed. |

No deeper call-graph trace (who calls these four, or what consumes their
return values) was done in this pass.

## TLS (important caveat: **not verified against this image**)

DexaFix already has a dedicated, verified analysis of stock TLS behaviour
across five HTTPS models, including **WBS06**, in
[`docs/developer/31-stock-tls-verification.md`](../../../../developer/31-stock-tls-verification.md).
That page's WBS06 section is built from the stock **v1181** image (the
baseline the WBS06 recipe patches, `pkg/yow/profile/firmware.go:56`), **not**
this v551 image. Its headline findings (restated here for context, not
re-verified):

- mbedTLS (`mbedtls_x509_crt_verify_with_profile`) is the TLS library.
- The stock ClientHello advertises Ed25519 only; the server is checked
  against one compiled-in, self-signed Ed25519 "model CA" (`CN=WBS06`,
  serial 7, valid 2019-10-24→2119-10-23), not a public root store.
- No hostname/SAN check was found.
- The encrypted-record cap is 800 bytes, sized for a single small Ed25519
  leaf plus the embedded 230-byte CA — too small for an RSA/ECDSA chain.

**What this v551 image's own strings corroborate, independent of that
page** (observed, `strings.md`, this image): the TLS/crypto OID name table
(`id-md5`, `id-sha1`/`SHA-1`, `id-sha224`…`id-sha512`,
`md5WithRSAEncryption`, `sha256WithRSAEncryption`,
`ecdsa-with-SHA256`, …) and named cipher suites
`TLS-RSA-WITH-AES-128-CBC-SHA256`, `TLS-RSA-WITH-AES-256-CBC-SHA256`,
`TLS-RSA-WITH-AES-128-CBC-SHA`, `TLS-RSA-WITH-AES-256-CBC-SHA`, plus the
generic AES mode names `AES-256-CTR` … `AES-128-ECB`. This is consistent
with the same embedded TLS library (an OID/cipher-suite name table of this
shape is a stock mbedTLS build artifact), but:

- The presence of RSA cipher-suite **names** in the string table does not
  by itself mean the stock ClientHello offers them — `31-stock-tls-
  verification.md` found the *actual* v1181 ClientHello offers Ed25519
  only, with the RSA/ECDSA names present in the library's static name
  table but unused at the TLS layer that session negotiates (the library
  ships the full table; the firmware's own `ssl_config` restricts what it
  offers). The same is **plausible but not confirmed** for v551.
- I looked for the embedded CA/certificate bytes in this v551 image (a
  ~230-byte high-entropy blob, by analogy with the v1181 finding) and did
  **not** conclusively locate it: the only byte-entropy "high" run in the
  application section (`evidence/application/000-inspect_byte_entropy.json`)
  is at file offset `0x547C0`, length 8192 bytes — far larger than a
  230-byte certificate, and its first bytes (`02 01 01 03 ce 67 67 a9 ...`)
  do not look like a DER `SEQUENCE` (`0x30`) header. This 8 KiB high-entropy
  run is more likely a compressed table, a lookup table, or packed
  constant data than the TLS trust anchor; the actual certificate location
  in v551 is **unknown** and would need the same disassembly-around-
  pinned-addresses method `31-stock-tls-verification.md` used for v1181,
  re-run against this image's own addresses (which will differ, since
  v551 and v1181 are different application builds, not a recompilation at
  a different base).

**Conclusion for this page:** treat `31-stock-tls-verification.md`'s WBS06
Ed25519/single-model-CA/no-hostname-check picture as a strong hypothesis for
v551 too (same model, same general firmware lineage, same OID/cipher-suite
string table), but **not yet confirmed** at the byte level for this specific
image. A future pass should redo that page's address-pinned disassembly
against `wbs06_551_stock.bin` specifically if v551's TLS behaviour matters
(for example, if a recipe or patch ever needs to target v551 rather than
v1181).

## Open questions

- `go.withings.com`'s actual call site was not located.
- The `probe`/`create`/`fire`/`getforscale` actions' call sites were not
  cross-referenced to specific functions (only `get`/challenge and `new`
  were, via the literal-pool method above).
- The embedded TLS trust anchor's exact location in this v551 image is
  unresolved (see above).
