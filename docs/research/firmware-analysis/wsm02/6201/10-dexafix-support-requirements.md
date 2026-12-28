# DexaFix support for WSM02 6201: requirements and implementation specification

This page is the working specification for adding support for the
**WSM02 Sleep / Sleep Analyzer on stock firmware 6201** to DexaFix. It
contains the requirements, the observed firmware contract, the proposed
DexaFix architecture, concrete schema and API drafts, the code layout,
work packages and acceptance tests.

This is a plan, not a completed integration. Sources of evidence:

- **Owner hardware observations**: [two macOS runs](11-bridge-research.md#two-mat-comparison)
  on separate mats running 6201. The owner confirmed the associated
  mat’s version; the unassociated mat returned it over WPP.
- **6201 image**: observed in the local reverse-engineering material in
  this folder (`01`–`09`, `functions.md`, `strings.md` and
  `decompiled/`).
- **Public SLEEP.md**: the vendored
  [Withings BLE protocol study's SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md)
  at pinned commit `4cdb5099fcb6badb68ccd69a292af85ed61a634f`. It
  analyses 6201 and records a live setup capture on firmware 6251.
- **Secondary public report**: the public
  [nphil/openthings](https://github.com/nphil/openthings) project. It is
  not vendored here and is not proof of 6201 behavior.
- **Current DexaFix code**: the Go packages named in this page.
- **Proposed**: a DexaFix implementation choice, not a fact established
  from the mat. Proposed values remain decisions until the named test or
  capture confirms them.

The image analysed is `wsm02_6201_stock.bin`:

- 914,360 bytes
- SHA-256 `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3`
- legacy four-section container; application version 6201, bootloader 6
- all seven CRC-32 checks in the container structure match

Image analysis was offline. The separate Bluetooth observations below
confirm identity on one 6201 mat, not setup or Wi-Fi synchronization.

## How to use this specification

1. Read [Recommendation and decision gates](#recommendation-and-decision-gates)
   and [Scope](#scope-and-non-goals).
2. Run the hardware capture in [Work package W0](#w0-captures-and-route-decision)
   before committing to Route A (stock redirect) or Route B (firmware
   patch). Everything else is required on both routes.
3. Use [Observed wire contract](#observed-wire-contract) and the linked
   [network](05-network-protocol.md) and [BLE](07-ble-setup.md) pages as
   the reference while writing the pure parser and simulator.
4. Use the [work package dependencies](#work-packages) to separate
   offline development from work that needs a mat.
5. A field marked **capture** in the tables must be recorded in a
   sanitized fixture before production code relies on it. Do not replace
   a capture with a guessed value.

## Recommendation and decision gates

The WSM02 is **not another scale profile**. It has a pressure sensor and
a sleep record pipeline, a different BLE setup flow, a different
Wi-Fi upload contract, and sleep-specific data. Adding a model row to
the scale registry would leave the protocol, storage and UI missing.

A deeper reading of 6201 found a **built-in service-redirect mechanism**.
A firmware patch may be unnecessary. A stock mat must
first reach and trust a server before a session response can redirect
it. There are two routes:

1. **Route A, stock redirect candidate.** Keep the stock firmware, use
   setting `0x141` through the session response or
   `WPP_CMD_BOOTSTRAP_REDIRECT`, and provide `domain`, `ws`, `wpp` and a
   redirect CA. This requires a working initial-contact path:
   - local DNS for `wsm02-bsws.withings.net` and/or
     `wsm02-bswpp.withings.net` plus a certificate the stock mat accepts;
   - a WPPS/TLS bootstrap connection using `0x098b` during setup; or
   - another way to preload setting `0x141`.
2. **Route B, patched firmware fallback.** Add a recipe and small patch
   that points the mat at DexaFix, chooses the URL/port/TLS policy and
   controls firmware offers. The legacy container is understood and has
   about 9.6 KiB of application growth headroom.

**Both routes need the rest of the work:** a sleep-device profile, BLE
onboarding and enrolment, a separate WSM02 HTTP sync protocol, sleep
data storage in the body service, and sleep-night UI. Firmware patching
is conditional, not an assumed prerequisite.

### Proposed decisions and defaults

These are the defaults to implement unless a hardware result or the
owner changes them. They are proposals, not observed firmware behavior.

| Decision | Proposed default | Reason | Change when |
| --- | --- | --- | --- |
| Integration route | Decide in W0; keep the profile able to select redirect or direct host | Avoids building an unnecessary patcher while preserving the fallback | W0 proves one route unsuitable |
| Gateway process | New `dexafix serve wsm02` using `pkg/gateway`, with a fifth `wsm02_secret` and exact mTLS role | Avoids path/body/TLS changes to the scale gateway and gives sleep traffic its own budget and door | Review prefers the lower-deployment alternative of adding routes to `serve yow` behind `yow_secret`; record that deviation |
| Data source | `wsm02` | Keeps local mat data distinct from Withings cloud imports and YOW scales | A shared source is explicitly decided |
| Firmware updates served by DexaFix | Off initially; omit `syp.blc` and `syp.sha1` | Acceptance is unproven; `CHKD` framing is unresolved | W0 captures a real update and W7 passes hardware tests |
| BLE setup path | DexaFix bridge only in the first release | Same setup-helper pattern as YOW, no browser Bluetooth | A simpler provisioning tool is sufficient for phase 1 |
| Supported first target | WSM02 6201 with bootloader 6 | Only image analysed and pinned | 6251 hardware is tested separately |
| Sleep UI | Extend the existing Sleep page with a night list and add a night-detail page | Reuses existing navigation and measurement styling | Design review chooses a separate page |
| 6201 delivery | Nightly Wi-Fi sync and stored nights; no live streaming in phase 1 | Live `0x0808`/UDP channel is not required for nightly sleep records | Live mode is explicitly scoped |
| Device ownership | Sleep mat is a household shared device of kind `wsm02-sleep`; sleepers map to active household members | Reuses household, consent and assignment model | Product chooses a single-user mat only |

## Scope and non-goals

### In scope for the first implementation

- One locally networked WSM02 6201/BL6 mat that syncs to DexaFix over
  HTTPS (or HTTP only if a hardware capture proves the mat accepts it).
- BLE provisioning of Wi-Fi, time, owner/account credentials, server
  redirect or patched host, Sleep settings and sleepers.
- Local `/once`, `/session`, `maint`, `v2/measure`, `v2/activity`,
  `v2/event`, `v2/association` and `v2/device` handling as required by
  the captured call flow.
- Storage of sleep summaries, detailed intervals, typed series, activity
  summaries and raw uploaded payloads in the body service, encrypted
  with the body key.
- Sleep-night display, source labels, unassigned-night claim/assignment
  and admin device management.
- Stock firmware 6201 pin and compatibility checks. A patch recipe and
  HTTP update delivery are conditional work packages.
- Tests at unit, store, body, gateway, backend-flow, split and hardware
  levels, with 100% merged statement coverage as required by the
  repository.

### Out of scope unless separately decided

- WSM02 1531, 6251, other hardware revisions or bootloaders other than
  6. They are tested as compatibility cases but not promised initially.
- Live interval pull (`WPP 0x0808`) and the public OpenThings UDP 8446
  live channel.
- Medical interpretation of apnea, AFib, HRV or sleep stages. Store and
  show raw values with clear missing/sentinel handling; do not display
  a clinical diagnosis.
- Feeding sleep data into DEXA calibration, the Withings body model or
  scale estimates. Those topics remain separate under `AGENTS.md`.
- BLE firmware OTA. No WSM02 BLE update command is established.
- Reusing the scale slot, roster, body-composition or firmware-copy
  semantics. Create Sleep-specific data types and records.

## Observed wire contract

The detailed reverse-engineering tables remain in the linked pages. The
following is the contract a developer needs to implement against.

### Summary of 6201 findings

| Area | Finding | Where |
| --- | --- | --- |
| Product | Under-mattress pressure sensor converting pressure to mmHg; no load-cell, weight or body-composition pipeline | [Measurement and power](08-measurement-display-power.md) |
| Firmware | FreeRTOS, lwIP, WICED/WWD Wi-Fi, picotls TLS, Withings WsLib cloud-sync code | [Architecture](03-architecture.md) |
| Service host | Without setting `0x141`: `wsm02-bsws.withings.net` for type 1 (`ws`), `wsm02-bswpp.withings.net` for type 2 (`wpp`), `wsm02-bs.withings.net` otherwise. With setting `0x141`: `<ws>.<domain>` or `<wpp>.<domain>` | [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| Redirect (session) | Session JSON root is `{"status":N,"body":{...}}`; `body.domain`, `body.ws`, `body.wpp`, `body.ca` feed the MPFM redirect routine `0x23328`. Limits: domain 31 chars, ws/wpp 23 chars, CA 280 decoded bytes | [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| Redirect (BLE) | `WPP_CMD_BOOTSTRAP_REDIRECT` (`0x098b`) parses TLVs `0x09a3` (4-byte mode plus `ws`/`wpp`/`domain` strings), `0x09a4` (CA fragments) and `0x0100`. It requires WPPS/TLS state 2 and otherwise answers `-5` | [BLE setup](07-ble-setup.md#bootstrap-redirect-over-wpp) |
| HTTP client | HTTP/HTTPS host URLs with `?`/`&appliver=...&appname=WSM02&apppfm=device`; chunked POST bodies, Keep-Alive, form/JSON content types; `HEAD` and `GET` with `Range` for firmware | [Network protocol](05-network-protocol.md#http-request-format) |
| Session forms | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d`; extended form adds `&httpslink=2&hashmethod=sha256&withaccids=1&redir=1`; optional `&final=true` and `&gw_mac=...`; delete uses `action=delete&sessionid=%s` | [Network protocol](05-network-protocol.md#http-request-format) |
| Session response | Root parser has `status` and `body`. `body` has `domain`, `ws`, `wpp`, `ca`, `sessionid`, `syp{blc,sha1,utc}`, `ctp{goff,dst,ngoff}`, `sp{accountids,users}`, `ind{lg,stp,tmp,mm,ps,apnea,highfreqsync,livezcr}`, `clu`, `wclu` | [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| ACK rule | Callers parse JSON and treat `status:0` as success. A nonzero status affects retry, cursor advance or activity deletion | [Network protocol](05-network-protocol.md#response-status-and-acknowledgements) |
| Sleep summary | `maint?action=store&source=1&type=1&sessionid=%s&mac=%s&data=` with JSON fields listed in [the payload section](05-network-protocol.md#summary-detail-and-activity-payloads) | 05 |
| Sleep detail | `maint?action=store&source=1&type=4&sessionid=%s&mac=%s&data=` with a 19-column CSV header and packed-record extraction in `0x47524` | 05 |
| Typed series | `v2/measure?action=storewamhf&sessionid=%s&userid=%d&measuregrps=` with `model:63`, `format:"byvasistas"` and 11 type IDs | 05 |
| Activity | `v2/activity` `store`/`update` forms and JSON fields in [the payload section](05-network-protocol.md#summary-detail-and-activity-payloads) | 05 |
| Update | Session `syp.blc` and `syp.sha1` (40 hex characters decoded to 20 bytes); staging cap `0xfa000`; `0x100` chunks; `CHKD` magic; stream envelope unresolved | [Boot and update](04-boot-and-update.md#native-service-update-path) |
| BLE layouts | Model-specific `003f` WPP pair and WITHINGS-base WPP + WPPS pair; the nonzero service/RX UUID pair is the same as the existing WBS12 bridge entry | [BLE setup](07-ble-setup.md) |
| TLS | picotls with TLS 1.3 code, Ed25519 client-certificate helper, and redirect/origin CA verification diagnostics; negotiated profile and trust policy not observed | [TLS](06-tls.md) |

### Evidence limits and public findings

- Public SLEEP.md records a **6251** setup on bootloader 6: plaintext WPP
  over SMP legacy Just Works encrypted GATT (handle `0x000c`, CCCD
  `0x000d`), with no WPPS/TLS. It is evidence for 6251 and protocol
  shape, not proof for 6201.
- Its 6251 setup trace used `0x0101`, `0x0111`, `0x0503`, `0x0104`,
  `0x0102`, `0x0103`, `0x0134`, `0x0502`, `0x0131` (returned `-3`),
  `0x010d` (542-byte JSON), `0x0109`, `0x0113` and `0x0110`. It did not
  use `0x098b`, `0x0808`, `0x080b`, `0x09b2`, `0x09c3` or regional
  feature-tag commands.
- The live-confirmed Sleep settings keys are `mm`, `ps`, `apnea`,
  `highfreqsync` and `livezcr`. The public sample carries them inside
  the `0x010d` configuration JSON.
- Public SLEEP.md says `hr_median`, `rr_median` and `mcu_temp` are scaled
  by 10 and that `breathing_event_probability`,
  `apnea_hypopnea_index` and `afib_proba` are signed 16-bit integers
  with unresolved negative sentinels. It notes that `mcu_temp` is an
  internal acquisition field, not core-body temperature.
- Its export analysis reports 60-second intervals and a 2001-01-01
  database epoch in the supplied export. That describes the exported
  database, not necessarily the HTTP row timestamp format; capture the
  HTTP `start_time` values before relying on either epoch.
- Secondary OpenThings claims HTTPS 8445, HTTP 8085, TLS 1.3
  ChaCha20-Poly1305/X25519, UDP 8446 and custom BL6 firmware versions.
  Treat those as leads, not requirements.
- The `ed25519` references in 6201 are picotls TLS client-certificate
  support, not established firmware signing. The complete update
  signature/acceptance policy and the streamed `CHKD` envelope remain
  unresolved.

## Current DexaFix gaps

| Component | Current code | Gap for WSM02 6201 |
| --- | --- | --- |
| Model registry | `pkg/yow/profile/profile.go` has only scale profiles; `Lookup("WSM02")` has no entry | Add a sleep-device profile kind or sibling profile registry; do not classify WSM02 as a WBS/WS scale |
| Firmware pins | `pkg/yow/profile/firmware.go` pins seven scale models; no WSM02 | Add a 6201 stock pin and, only if Route B or update serving is built, a patched pin |
| Firmware listing | `pkg/withings/model/firmware.go` lists WSM02 6201 and 1531 in `otherFirmware` for admin download only | Promote 6201 to a supported verified entry where the profile requires it; keep 1531 separate |
| Container/patcher | `pkg/yow/patch/legacy.go` understands the four-section layout; default `FlashLimit` is `0x80000`; `pkg/yow/patch/patch.go` gets profiles from `yowprofile.Lookup` | Add profile validation (stack pointer, version trailer/runtime word, radio limits, resources) before `yow-patch` can inspect or build WSM02 |
| BLE discovery | [The diagnostic CLI](11-bridge-research.md) can scan unfiltered, list GATT metadata and request identity only. Discovery recognizes Sleep names and the `003f` service. | Confirm each layout on hardware. The shared service and RX UUIDs also match WBS12. Discovery is not provisioning. |
| Bridge session | `pkg/yow/bridge/scale` models scale sessions, scale slots and scale firmware | WSM02 setup is a sleep setup: `0x010d` session JSON, Sleep settings, different identity/probe fields and a WPPS/TLS branch; add a sleep session or clearly branched device profile |
| Secure BLE | No WPPS/TLS-over-BLE path is implemented in DexaFix's bridge | Support plaintext WPP first; add WPPS/TLS if hardware or Route A requires `0x098b` |
| Gateway and routing | `pkg/gateway` is HTTP/1.1 only with fixed TLS 1.2, P-256, three ECDHE-ECDSA suites, 128 KiB body cap and 256/8 connection limits. `pkg/withings/gateway` owns scale paths | WSM02 uses overlapping paths (`/once`, `/session`, `/v2/measure`, `/v2/*`) and different bodies. Add WSM02 dispatch/listener and TLS profile; do not break scales |
| Sync protocol | `pkg/withings/{proto,gateway,backend}` implement the scale protocol and `measuregrps` parser | Add a separate pure WSM02 package for forms, session/auth, `maint`, `v2/measure`, `v2/activity`, `v2/event`, `v2/association`, `v2/device` and status replies |
| Sleep data | `pkg/workers/withings/heart.go` imports only `/v2/sleep action=getsummary` into six summary keys. `pkg/models/series.go` `Series` supports only `ecg` and `hr_intraday` with one scalar per point | Add sleep nights/intervals/summaries/activity/raw payloads, validation, idempotency and storage; do not force 19-column rows into `Series` |
| Pages | `pkg/frontend` has Sleep measurement sections and charts only | Add a WSM02 night list/timeline/summary view, source label, unassigned-night workflow and careful sentinel display |
| Firmware delivery | Firmware store and `yow-firmware`/`yow-patch` workers exist; no WSM02 range-serving/update route or `CHKD` framing | If updates are offered, add a range-capable image route and exact stream framing; otherwise omit `syp.blc`/`syp.sha1` |

## Target architecture and code layout

### Process and data flow

```text
WSM02 mat
  │ BLE WPP (plain or WPPS/TLS)
  ▼
dexafix-bridge
  │ sealed setup commands through bridge relay
  ▼
dexafix serve api ── main store (devices, sleepers, sessions, settings)
  │ signed body token
  ▼
dexafix serve body ── body store (encrypted sleep summaries/intervals)

WSM02 mat
  │ HTTPS / HTTP: /once, /session, /maint, /v2/*
  ▼
dexafix serve wsm02 (no database, no encryption key)
  │ wsm02_secret + mutual TLS, /internal/v1/wsm02/* only
  ▼
dexafix serve api (every decision) ──> dexafix serve body
```

The gateway has no database, encryption key or security decision. The
api checks device identity, session, ownership, quotas and every value
again. The body service knows nothing about people; it receives signed
tokens and stores encrypted documents under opaque user/device ids.

### Proposed package map

The following is the proposed code layout. Names are not yet
implemented; update `pkg/yow/boundary_test.go` and
`.github/instructions/` in the same change that adds the packages.

| Proposed package | Layer | Contents |
| --- | --- | --- |
| `pkg/withings/wsm02/proto` | Pure protocol; standard library and pure shared packages only | HTTP form/query parsing, JSON reply structures, CSV/JSON parsers, session/auth helpers, validation, pure state machines, test vectors |
| `pkg/withings/wsm02/api` | Shared gateway–api contract | DTOs and client for `/internal/v1/wsm02/*`; gateway only imports this contract |
| `pkg/withings/wsm02/gateway` | Frontend/gateway layer; no backend, store, database or key | HTTP/1.1 handlers, Host/`appname` dispatch, response framing, WSM02 TLS profile, request caps; reuses `pkg/gateway` |
| `pkg/withings/wsm02/backend` | Backend layer | WSM02 login/session, once-token issuing/verification, redirect response construction, upload validation and mapping, quota/audit hooks, service interfaces |
| `pkg/withings/wsm02/store` | Store domain | Optional `wsm02` migration domain and tables, sealed columns, rekey/copy registration; interfaces implemented by sqlstore-style bun code |
| `pkg/yow/bridge/sleep` | Pure BLE setup core | WPP framing/TLV codec, both UUID layouts, setup state machine, redirect TLV construction, probe identification, no I/O |
| `pkg/withings/wsm02/sim` | Test support | Independent simulated mat for HTTP/BLE flows; must not import `proto` or production protocol code |
| `cmd/serve_wsm02.go`, `cmd/wsm02_mount.go`, `pkg/app/wsm02_mount.go`, `pkg/backend/main/wsm02_mount.go` | Mount files | Compose gateway, backend routes, store domain and in-process mode; only these files import the new tree |

Existing files that will need changes:

| File/area | Change |
| --- | --- |
| `pkg/yow/profile/profile.go`, `firmware.go` | Add a sleep profile/pin (or a sibling registry) while keeping WSM02 out of scale-only lookups; only add fields that make sense for a sleep mat |
| `pkg/yow/patch/legacy.go`, `pkg/yow/patch/patch.go`, `pkg/yow/recipe/recipe.go` | Conditional: accept WSM02 profile and verify its limits/trailer |
| `pkg/yow/bridge/scale/transport.go` | Keep `003f` discovery and the shared WBS12 pair separate from eligibility for setup |
| `pkg/yow/bridge/scale/session.go` or new bridge sleep adapter | Branch setup by device kind; do not send scale roster/slot commands to WSM02 |
| `bridge/internal/radio`, `bridge/internal/app`, bridge protocol/agent files | Expose WSM02 scan/probe/setup commands and WPPS/TLS transport as required by hardware |
| `pkg/models` | New sleep types/constants and source `wsm02` if not kept only in WSM02 package; shared only what frontend/bodyapi need |
| `pkg/shared/bodyapi` | New DTOs, client methods and scopes for sleep upload/read/assign |
| `pkg/backend/body/service.go`, new `sleep.go`/`sleep_store.go` | Handlers, validation, storage, idempotency, export/delete hooks |
| `pkg/store/sqlstore/migrations/body/{sqlite,postgres}/` | New numbered sleep migration; next free number is `00006` |
| `pkg/backend/main/body.go`, new `internal_sleep.go`/`sleep.go` | Signed-token wrappers, internal API routes, household assignment/ownership checks |
| `pkg/frontend` | Sleep night list/detail pages, admin WSM02 pages and setup UI; register templates in `server.go` and match `docs.instructions.md` |
| `cmd`, `pkg/app`, `deploy/`, `docs/admin/02-configuration.md`, `docs/admin/03-commands.md`, `docs/admin/06-split-deployment.md`, `docs/admin/07-workers.md`, `docs/admin/12-yow-scales.md` or a new WSM02 admin page | New process/secret/TLS/settings/deployment docs after implementation is tested |
| `pkg/yow/boundary_test.go` and scoped instructions | Add WSM02 packages to the allowed tree/layers; keep new gateway packages free of DB/backend imports; keep simulators test-only |

### Proposed gateway composition and settings

Proposed default: a separate `dexafix serve wsm02` process built on
`pkg/gateway`, with its own `wsm02_secret` and mutual TLS role `wsm02`.
This follows the existing one-secret-per-door model and prevents WSM02
traffic from consuming the scale gateway's budget or sharing its route
matching. A lower-deployment alternative is to add WSM02 dispatch to the
existing `serve yow` gateway behind `yow_secret`; if chosen, document
the shared-budget and naming consequences and test both protocols on
that listener.

Proposed flags (boot-critical only):

| Flag | Env | Purpose |
| --- | --- | --- |
| `--wsm02-listen` | `DEXAFIX_WSM02_LISTEN` | Plain HTTP listener for capture/Route A if required |
| `--wsm02-tls-listen` | `DEXAFIX_WSM02_TLS_LISTEN` | HTTPS listener for the mat |
| `--wsm02-secret-file` | `DEXAFIX_WSM02_SECRET_FILE` | Gateway door secret; also requires mTLS files like other gateways |
| `--backend-url` and backend mTLS flags | existing | Same api internal address/client flags |

Proposed admin settings (runtime, database-backed; names final at
implementation):

| Setting | Default | Meaning |
| --- | --- | --- |
| `wsm02_enabled` | off | Accept WSM02 sessions/uploads |
| `wsm02_hosts` | empty | Allowed `Host`/SNI names for WSM02 routes, including redirect `ws.<domain>` and any capture-observed alternate host; exact-match list |
| `wsm02_public_origin` | empty | Optional URL used to build `syp.blc`/setup values |
| `wsm02_tls_cert`, `wsm02_tls_key` | empty | Dedicated WSM02 server certificate/key (key sealed), separate from YOW/scale certificates |
| `wsm02_redirect_ca` | empty | Root CA encoded for the stock redirect path; check decoded size <= 280 bytes before saving |
| `wsm02_redirect_enabled` | off | Allow server-driven session redirect fields; off by default until W0 confirms the response |
| `wsm02_offer_updates` | off | Include `syp.blc`/`syp.sha1` in session replies; off until W7 capture passes |
| `wsm02_firmware_url` | empty | Base/path or full URL policy for update delivery; only configured image, never arbitrary |
| `wsm02_bind_address` | off | Bind one-time codes/sessions to client address, like YOW's optional setting |
| `wsm02_sleep_days` | proposed 90 | Retention of unassigned sleep nights; 0 means keep; assigned/user data follows user retention rules |

`wsm02_secret` must differ from the service, worker, body and YOW
secrets, as `serve api` enforces for the existing four. `secrets init`,
the Compose `init` service, `deploy/`, `docs/admin/06-split-deployment.md`
and `docs/admin/07-workers.md` must create the secret and gateway mTLS
certificate only if the dedicated process is kept.

## Observed wire contract for implementation

### HTTP transport and URI rules

- Target HTTP/1.1 for capture. Expect sync `POST` requests with an
  `application/x-www-form-urlencoded` body, `Connection: Keep-Alive`,
  `User-Agent: Mozilla/4.0`, and possibly
  `Transfer-Encoding: chunked`. The gateway must accept chunked bodies
  but reject ambiguous framing and duplicate credentials. Parse query
  and body separately; reject conflicting actions or identifiers. Decode
  form escapes once only. Confirm how CSV newlines and `+` travel in C7.
- The firmware appends a query fragment beginning with `?` or `&`
  containing `appliver=<fw>&appname=WSM02&apppfm=device` to its request
  path. Dispatch must tolerate both ordering and absence/presence of
  other query parameters. The exact normalized query rules belong in a
  pure parser with fixtures.
- Host construction: type-1/`ws` service host and type-2/`wpp` host are
  built by `0x23278`. Native HTTP uses `https://%s/%s` or
  `http://%s/%s`. No port is embedded in the format string. If a
  non-443 port is ever used, verify the firmware accepts `host:port` in
  the host field and sends it as expected; do not assume it.
- Proposed server response framing: HTTP/1.1 with compact JSON,
  `Content-Type: application/json`, accurate `Content-Length`,
  `Cache-Control: no-store` and requested `Connection` behavior. Do
  not use chunked responses or HTTP/2. A capture must confirm the exact
  minimal headers the mat accepts.
- The path strings in the binary are relative (`session`, `once`,
  `maint`, `v2/measure`, `v2/activity`, `v2/event`, `v2/association`,
  `v2/device`). The server serves them with a leading `/` at the root.
  Unknown paths must return a parsable JSON status body, not an HTML
  error page.

### Response envelope

The session JSON parser's root object has two keys:

```json
{"status": 0, "body": {}}
```

The parser tables show the fields below. Types are inferred from the
handlers/public sample and must be confirmed by a sanitized capture.

| Location | Recognized keys | Observed type/limit | Purpose |
| --- | --- | --- | --- |
| root | `status` | signed integer; `0` ordinary success; redirect routine recognizes modes `0x125`, `0xdf`, `0xcf` | Parsed and checked by callers; nonzero generally retry/error |
| `body` | `domain`, `ws`, `wpp` | strings; max stored lengths 31/23/23 chars | Redirect host parts |
| `body` | `ca` | encoding unknown; decode into max 280 bytes, 282-byte allocation | Redirect root CA |
| `body` | `sessionid` | string; copied up to 31 chars plus NUL | Session identifier |
| `body.syp` | `blc`, `sha1`, `utc` | `blc` URL string; `sha1` 40 hex chars; `utc` integer/timestamp | Update URL/digest and server time |
| `body.ctp` | `goff`, `dst`, `ngoff` | integers | Time-zone/clock triplet |
| `body.sp` | `accountids`, `users` | arrays; `users` entries parsed for `id`, `fn`, `ht`, `sx`, `wt` | User/roster information |
| `body.ind` | `lg`, `stp`, `tmp`, `mm`, `ps`, `apnea`, `highfreqsync`, `livezcr` | `lg` string; `stp`/`tmp` likely ints; remaining flags booleans | Locale/step/temperature and Sleep settings |
| `body` | `clu`, `wclu` | handlers `0x56b0b`, `0x56b0d`; exact shape capture | Unknown; preserve if sent |

**Capture requirement C1:** obtain a real successful session response
from a 6201 (or a minimal accepted variant emitted by a test server)
before freezing the reply builder. The table tells us what the parser
recognizes; it does not prove minimal required values or type coercion.

### Endpoint matrix to implement

| Route and action | Request | Required server behavior | Capture gates |
| --- | --- | --- | --- |
| `/once` `action=get` | `action=get` plus query | Issue a fresh one-time value, store with TTL/issuer limit, return success JSON with the token field the mat expects | C2: exact JSON key/shape and token length; `0x3223c` rejects empty/over-31-character values |
| `/once` `action=probe` | `action=probe` | Return success; used as reachability check | C2 |
| `/session` `action=new` | form from [network page](05-network-protocol.md#http-request-format), including `auth`, `hash`, `mfgid`, `currentfw`, `batterylvl`, `duration`, `wstarget`, `enrich`, `trademark`, `network`, optional `httpslink`, `hashmethod=sha256`, `withaccids`, `redir`, `final`, `gw_mac` | Validate device identity and login hash, create bounded session, return `status`/`body` with `sessionid`, `syp`, `ctp`, `sp`, `ind` and (if configured) redirect/update fields | C3: hash formula/order and accepted form variants; C4: minimal required reply |
| `/session` `action=delete` | `action=delete&sessionid=%s` | Validate session/device, delete/expire session, return success | C5: whether delete requires body/status |
| `/maint` `action=store&source=1&type=1` | `sessionid`, `mac`, `data=<JSON summary>` | Parse and validate summary, durably upsert idempotently, return `{"status":0}`-style success | C6: exact summary JSON wrapper/types and any response fields |
| `/maint` `action=store&source=1&type=4` | `sessionid`, `mac`, `data=<CSV header + rows>` | Parse CSV with exact column count/order, validate, store intervals by `(device, sleeper, start_time)`, return success | C7: row values, epoch/timezone, batch sizes, negative sentinels |
| `/maint` raw | `action=store&source=%d&type=%d&format=%s`, headers `Content-Type: application/x-binary`, `Binary-Param: data`, `Session-Id: %s` | Accept only captured/log upload forms if called; otherwise return a valid JSON status response | C8: whether enabled 6201 calls it |
| `/v2/measure` `action=storewamhf` | `sessionid`, `userid`, `measuregrps=<JSON byvasistas>` | Validate model 63/format/types/row shapes, store raw and normalized if semantics known, return success | C9: meaning of 11 type IDs and two row templates |
| `/v2/activity` `action=store`/`update` | form action and activity JSON fields | Store activity/summary and return expected `status`; handle update/activityid semantics | C10: required reply fields, activity ID behavior, non-transient status codes |
| `/v2/event` `action=fire` | `sessionid`, `type`, `epoch`, `userid`, `ttl_app`, `data` default `{}` | Validate and accept/drop safely; optional audit counter; never reflect user data to other households | C11: event types/data needed for first release |
| `/v2/association` `action=create` | `sessionid`, `sessionidaccount` | Map account association if used; return success/error per capture | C12: when 6201 calls it and account meaning |
| `/v2/device` `action=getgatewayinfo` | `sessionid`, `mac_addresses=["..."]` | Return expected JSON if called | C13: response schema by capture |
| Firmware URL from `syp.blc` | `HEAD`, `GET`, `Range: bytes=...` | Serve configured pinned image with correct 206/200, `Content-Length`, `Accept-Ranges`; exact body framing per C14 | C14: `CHKD` envelope vs flat `.bin`; enabled only when updates advertised |

For every implemented route, a request with a bad/missing session must
not reveal whether a MAC exists or whether another device's session is
present. Errors must still use the JSON shape the firmware parses, not
plain text, once a capture confirms that shape.

### Session lifecycle and authentication

Implement the Sleep flow separately from the scale login.

1. **Issue.** `/once` produces a one-time value. Keep it in the main
   database or Valkey-backed shared state (never process memory alone)
   with a short TTL. Proposed starting values, matching the scale model:
   120 seconds, single use, per-client-address issue rate limit, bounded
   pool, oldest dropped by busiest address. Exact token length/format is
   C2.
2. **Verify.** `/session action=new` computes the expected hash from the
   device identity, stored device secret and the once value. The
   firmware contains the format string `%s:%s:%s` and an extended
   `hashmethod=sha256` form; public SLEEP.md reports a 64-hex-character
   SHA-256 output. **The exact operand order and whether `auth`/MAC or
   another identifier is first must be captured (C3).** Do not deploy a
   verifier that accepts any hash as a fallback.
3. **Device lookup.** Authenticate by canonical MAC/identity from the
   captured form. Unknown and disabled devices must follow the same
   failure path and timing shape (use a dummy secret/hash) so the
   response does not enumerate enrolled mats. Follow the repository's
   lockout and constant-time comparison rules in
   `pkg/backend/main` similar to YOW scale login.
4. **Session.** Store a hashed session token, device id, issue/expiry
   times and optional bound address. Proposed lifetime 1 hour, renewed
   or reissued per session; bind uploads to the session's device and
   check `mac`/device identity on each upload. Exact expiry/reuse
   behavior is C5.
5. **Session reply construction.**
   - `sessionid`: the issued session string (length <= 31 observed).
   - `syp.utc`: server time. `syp.blc`/`syp.sha1` only when update
     serving is enabled.
   - `ctp`: triplet for the device/user time zone. Reuse existing
     time-zone calculation helpers from `pkg/withings/proto` or a pure
     equivalent; test DST transitions.
   - `sp`: construct from configured sleepers/household members. Only
     fields the device uses are needed; `id`, `fn`, `ht`, `sx`, `wt`
     are the parser-recognized fields. Do not invent values for missing
     profile fields; capture which fields are mandatory (C4).
   - `ind`: device-level Sleep settings, including `lg`, `stp`, `tmp`,
     `mm`, `ps`, `apnea`, `highfreqsync` and `livezcr`. Store these in
     main-store device settings and expose them on the admin page.
     Defaults must be safe and confirmed by capture; do not infer
     regional apnea eligibility.
   - `status`: `0` for normal success unless the redirect path below is
     deliberately in use.

### Route A: redirect provisioning (stock firmware)

This path is code-evident but not hardware-proven. Implement it behind
a feature flag and test it before declaring the stock mat supported.

#### Redirect via session reply

The session response root has `status` and `body`. The redirect fields
live inside `body`. This example shows **field placement only**. Zero
is ordinary success, not a confirmed redirect instruction:

```json
{
  "status": 0,
  "body": {
    "domain": "<domain>",
    "ws": "<ws-prefix>",
    "wpp": "<wpp-prefix>",
    "ca": "<CA encoding>"
  }
}
```

The expected hostnames are `<ws>.<domain>` and `<wpp>.<domain>` when
setting `0x141` is present. Parser limits are observed:

- `body.domain`: maximum 31 characters plus NUL.
- `body.ws`: maximum 23 characters plus NUL.
- `body.wpp`: maximum 23 characters plus NUL.
- `body.ca`: decoded output at most 280 bytes (handler allocates 282
  bytes for a 2-byte length plus data). An invalid or oversized CA logs
  `"Redirect: invalid/too big rootca"`.

`0x23328` has code paths for redirect modes seen as `0x125`, `0xdf` and
`0xcf`, with diagnostics `"Session redirect"`, `"Clear redirect"`,
`"Env-only redirect: domain/CA are set !"` and `"Redirect: no CA !"`.
It requires a CA on the session-redirect path and checks default-target
state. The exact mapping from the JSON `status` value and query flags
to these modes is C4.

**Implementation steps:**

1. Save the CA in a format that a W0 capture proves the mat decodes;
   reject configurations whose encoded/decoded form exceeds the observed
   limit.
2. Configure both `ws` and `wpp` and `domain` as non-empty, even if one
   hostname is only used during bootstrap.
3. During a redirect test, return the status/mode and `body` fields that
   the hardware capture proves, with `sessionid`/ordinary fields omitted
   or present as required by that response.
4. Confirm whether the response must only be sent while the mat is on
   the default target, and whether `redir=1` in the query is required.
   Do not send redirect fields on ordinary sessions after persistence
   until tested.
5. Test clearing with the clear mode and verify the mat returns to the
   default Withings hostname and still boots after reboot.
6. Keep the feature flag off in production until W0 passes and the CA
   lifecycle (rotation, trust, expiry) is documented.

#### Redirect via BLE `WPP_CMD_BOOTSTRAP_REDIRECT`

The local 6201 handler is `0x2339c`. It checks `0x1cc4c`, which tests
byte `+0x54c == 2`; the same byte is the WPPS TLS state and becomes `2`
after `[WPPS] Handshake success`. It returns error `-5` if not in that
state. It then reads the target's default-target flag via `0x1cc60` and
passes it to `0x23328`.

TLV payloads:

| TLV | Payload | Meaning |
| ---: | --- | --- |
| `0x09a3` | 4-byte value, then three length-prefixed strings | First string retained as `ws` (24 bytes), second as `wpp` (24 bytes), third as `domain` (32 bytes). Each source string is parsed with a 64-byte cap |
| `0x09a4` | One length-prefixed CA fragment; may repeat | Fragments concatenate into the redirect CA buffer; each source fragment is capped at 64 bytes |
| `0x0100` | Empty terminator | Runs `0x23328`; success sends acknowledgement command `0x098b`; redirect failure sends error `-9`; malformed TLV sends error `-8` |

The 4-byte value in `0x09a3` is the mode passed to `0x23328` (known
modes `0x125`, `0xdf`, `0xcf`). The mode selection, exact CA fragment
encoding and target-state precondition are W0 experiments.

**Important limit:** because `0x098b` requires WPPS/TLS state 2, it
cannot be assumed to work over the plaintext WPP transport seen in the
public 6251 capture. If a retail 6201 has no WPPS characteristic, the
BLE redirect path is unavailable and Route A must use DNS/session
redirect or Route B must patch the host.

### First contact: when to stop

Use an owner-controlled test mat, a disposable network and a service
whose hostname and certificate you control. Record the initial firmware,
bootloader and configuration state before changing anything. Distinguish
three observations: DNS resolution, an authenticated transport, and an
accepted application reply. Each proves only its own step.

| Observation | Decision |
| --- | --- |
| Only default vendor DNS names appear | Local DNS alone cannot establish trust. Record the destinations. Without a supported provisioning path, mark first contact blocked. |
| A secure provisioning channel is exposed | Verify it can be used by the intended bridge with authorized credentials. A GATT characteristic or successful pairing alone is not enough. |
| Setup acknowledges the new destination | Reboot without the bridge. Require the configured service to receive a fresh authenticated session, then a second session after another power cycle. Record which host each operation used. |
| Local login works only after another service provisions the mat | Label this **assisted provisioning**, not standalone stock support. Document that dependency and repeat from an unconfigured unit before claiming standalone support. |
| No supported path works | Mark Route A blocked. Investigate Route B feasibility separately; a buildable image does not establish a way to install it. |

Do not infer the contents of encrypted requests from a packet trace.
Use endpoint-side observations from an authorized setup for application
fixtures. If those are unavailable, record **not observed**, not an empty
request or a negative result.

### Upload formats and server handling

#### Summary (`maint`, source 1, type 1)

Body prefix:

```text
action=store&source=1&type=1&sessionid=%s&mac=%s&data=
```

`data` is the JSON object assembled from the firmware fragments. The
recognized/emitted fields, in order, are:

| Field | Firmware format | Store as |
| --- | --- | --- |
| `startdate` | `%d` | interval/night start epoch; confirm epoch unit (C6) |
| `enddate` | `%d` | interval/night end epoch |
| `awake` | `%d` | duration/quantity in capture-confirmed unit |
| `sleep_light` | `%d` | duration/quantity |
| `sleep_deep` | `%d` | duration/quantity |
| `sleep_rem` | `%d` | duration/quantity |
| `durationtobedout` | `%d` | duration/quantity |
| `completed` | `%d` | completion flag/status |
| `mic_muted` | `%d` | microphone mute flag |
| `in_progress` | `%d` | in-progress flag |
| `snoring_episodes` | `%d` | count/quantity |
| `sdann` | `%d` | HRV field |
| `sdnn` | `%d` | HRV field |
| `sdnn_1` | `%d` | HRV field |
| `sdnn_5` | `%d` | HRV field |
| `rmssd` | `%d` | HRV field |
| `apnea_medical_result` | `%f` | floating-point stored value |
| `apnea_medical_status` | `%ld` | status code; do not assign clinical meaning |
| `ahi_asleep_sum` | `%d` | apnea/hypopnea accumulator |
| `ahi_awake_sum` | `%d` | apnea/hypopnea accumulator |

The fragment table proves field names and format types; it does not
prove the outer punctuation or numeric units. Accept the exact captured
JSON shape, preserve the raw object, and reject missing required keys
or wrong types with a firmware-understood error after C6.

#### Detailed CSV (`maint`, source 1, type 4)

Body prefix:

```text
action=store&source=1&type=4&sessionid=%s&mac=%s&data=
```

Header (19 columns, exact order):

```text
userid,start_time,sleep_stage,sleep_stage_bef_rewrite,still_awake,hr_median,rr_median,snoring,hrrr_gain,press_mean,mcu_temp,mic_rms,breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd,afib_proba,mvt_score,hrv_quality_score
```

The parser must:

- require the exact 19-column header and counts per row;
- read `hr_median`, `rr_median` and `mcu_temp` as integer/fraction
  (`%d.%d`) pairs representing tenths, preserving negative signs and
  rejecting a non-digit after the decimal point;
- read `breathing_event_probability`, `apnea_hypopnea_index` and
  `afib_proba` as signed 16-bit values, preserving negative values
  rather than coercing them to zero;
- keep `sleep_stage`, `sleep_stage_bef_rewrite` and `still_awake`
  distinct; the local formatter extracts them from packed bits
  (`0x47524`: stage `(u16 at +6 & 0x7ff) >> 7`, rewritten stage
  `(byte at +0x13 & 0x3f) >> 2`, still awake
  `(byte at +0x13 & 0x7f) >> 6`)—this is a generator reference, not
  the wire parser;
- preserve `mcu_temp` as an internal acquisition value, not a clinical
  temperature;
- store raw row text and parsed values so unresolved sentinels/units
  can be revisited;
- parse `start_time` only after C7 confirms epoch and timezone rules.

#### Typed `byvasistas` (`v2/measure`, `storewamhf`)

Body prefix:

```text
action=storewamhf&sessionid=%s&userid=%d&measuregrps=
```

The formatter at `0x47208` emits:

```json
[{"model":63,"format":"byvasistas","types":[44,11,57,66,121,129,132,153,154,206,233],"dates":[...],"vasistas":[...]}]
```

Rows are eleven integers; the second row shape is
`[%d,0,0,%d,0,0,0,0,0,0,0]`. The meanings of the type IDs and row shapes
are unresolved. Store the raw group, model, format, dates and rows; do
not map them to named metrics until C9 identifies them.

#### Activity (`v2/activity`)

The formatter emits JSON fields:

`wakeupduration`, `lightsleepduration`, `remsleepduration`,
`deepsleepduration`, `wakeupcount`, `durationtowakeup`, `hr_average`,
`hr_min`, `hr_max`, `rr_average`, `rr_min`, `rr_max`, `snoring`,
`snoringepisodecount`, `durationtosleep`, `breathing_event_probability`,
`apnea_activated`, `apnea_hypopnea_index` (`%.2f`),
`mvt_score_avg`, `mvt_active_duration`, `rmssd_start_avg`,
`rmssd_end_avg`.

Requests use `action=store&model=%d&subcategory=%d` or
`action=update&activityid=%s` with optional `sessionid`, `userid`,
`completed`, `startdate`, `enddate`, `inprogress`, `snoring_enabled`
and `debug_data`. A short `{"snoringepisodecount":%d}` form also exists.
C10 determines which fields are required, whether the response must
return an activity id, and which error statuses make the mat delete the
local activity. Store the raw activity and normalized summary fields
that have confirmed semantics.

### Acknowledgements, retries and idempotency

**Proposed ingestion algorithm.** A successful HTTP exchange and a
successful device operation are different. Do not send `status:0` until
every record has a durable outcome, including any unassigned records.

1. Authenticate the session and check the device is enabled. Derive
   `device_ref` from the server's device id, never a body parameter.
   Check the supplied MAC if present. Reject conflicting identities.
2. Validate the entire bounded request before writing. Split CSV by row,
   not by the first `userid`. Extract only the measurement payload for
   each record. Never retain the form, URL, session id, cookies, headers,
   login material or another sleeper's rows in a user's document.
3. Resolve the sleeper at measurement time using C16. Partition by
   authorized subject or unassigned device. Each partition is one body
   transaction with its own signed token. Never use one user's token to
   store a mixed batch. Leave an indivisible mixed group device-scoped.
4. In that transaction, reserve the record identity from the table below.
   Compare the opened record with prior revisions. An exact replay does
   nothing, even after a new session, rebatching or a manual claim. A
   genuinely new revision is sealed with its raw measurement fragment.
   Update the projection and user data version only on a real change.
5. If any partition fails or times out, withhold success for the whole
   request. Previously committed partitions stay committed. On retry,
   use the same identities and write only the missing records. The main
   database's unassigned pointers are rebuildable from the body store;
   never use pointer presence to decide whether data was saved.
6. Return the captured reply for that action. A repeated activity create
   must return the original activity id if C10 requires one. For each
   failure class, confirm the mat will retry before choosing a status.
   Do not guess a permanent error: it may discard the local activity.

Use a unique, readable identity per device, independent of the current
DexaFix user, session and arrival time. Do not hash payloads. Treat these
as candidate identities until C6–C10 establish uniqueness:

| Kind | Candidate per-device identity | Conflict rule |
| --- | --- | --- |
| Detail | `v1:detail:<wire-sleeper>:<raw-start>` | Preserve changes to stage or values as revisions. If the device supplies no ordering evidence, flag conflicting revisions rather than overwriting by arrival time. |
| Summary | `v1:summary:<wire-sleeper-or-none>:<raw-start>` | End time can grow. Prefer a confirmed completed revision over an in-progress one. Never assume a missing sleeper is user zero. |
| Typed | `v1:typed:<wire-sleeper>:63:<raw-date>` | Preserve type order and all eleven values. Split only if C9 confirms the date-to-row relation. Otherwise retain the bounded group unassigned. |
| Activity | Stable device activity id if present, otherwise a C10-confirmed create key | Bind updates to the same device and original subject. Store the create result with the record. |

If an identity is ambiguous, keep both distinct fragments sealed under
the device for review. Do not join by time alone across people. Until a
safe retry response and a durable representation exist for a required
route, keep that route out of production.

#### Worked replay case for W1 and W5

Synthetic C7 parser input, following the header above. The times are
opaque wire integers; the values do not establish units or stage names.

```csv
7,1700000000,2,1,0,61.2,14.0,0,3,420,31.5,12,-1,-2,18,24,-3,4,80
8,1700000060,0,0,1,72.0,15.3,1,2,410,31.6,14,0,0,16,20,0,7,70
```

Assume device `device:42`, a trusted test clock, sleeper 7 mapped to A
and sleeper 8 unmapped. Expect two identities. A receives one row with
integer tenths `612`, `140`, `315` and signed values `-1`, `-2`, `-3`.
The device queue receives the other row. A's export must not contain it.

| Injected change | Expected result |
| --- | --- |
| Truncate the second row to 18 fields | Reject before writing either row. |
| Fail the second partition after A commits | No success reply. Retry creates only the pending row; A's version does not advance twice. |
| Lose the reply after both commits, then retry in reverse order | Two records total, no extra revisions or notices. |
| Assign row 8 to B, then replay the upload | Still one row for B, none waiting. No copy for A. |
| Change only row 7's stage from 2 to 3 | One identity with two revisions, not two intervals. Replaying the first revision cannot undo a confirmed correction. |
| Change the session's device but keep the original MAC | Reject before any body call. |

### Firmware update delivery (conditional, off by default)

The mat stores `syp.blc` URL and `syp.sha1` digest only when the session
response supplies them. It performs `HEAD` and `GET` with `Range`,
retains 40-character hex digest decoding to 20 bytes, stages up to
`0xfa000` bytes, and compares a SHA-1 digest after chunk processing.

To offer updates later:

- Advertise only a verified image in `yow_firmware`/the configured
  WSM02 image store; identify it by SHA-256 internally.
- Return `HEAD` with length/range support and `GET` with `200`/`206`,
  `Content-Length`, `Content-Range` and `Accept-Ranges: bytes`.
- Match the exact `CHKD`/chunk framing captured in W0/C14. Do not assume
  the flat package bytes are sufficient until tested.
- Ensure the advertised `syp.sha1` matches the bytes the mat actually
  digests (including any streamed envelope). Pin the image and refuse to
  serve an image that fails size/hash checks.
- Leave `syp.blc`/`syp.sha1` out of ordinary sessions when updates are
  disabled, so a stock mat does not replace DexaFix's firmware with a
  vendor image.
- Test download failure, interrupted range, retry, reboot, first-boot
  recovery and a second successful boot before enabling by default.

## BLE onboarding and bridge contract

### GATT layouts and discovery

| Branch | Base UUID | Primary service | WPP RX/TX | WPPS |
| --- | --- | --- | --- | --- |
| Zero | `00000000-5749-5448-003f-000000000000` | `00000020-5749-5448-003f-000000000000` | `00000024-5749-5448-003f-000000000000` | not registered |
| Nonzero | `00000000-0000-5749-5448-494e47530000` | `00000000-0000-5749-5448-494e47530000` | `00000004-0000-5749-5448-494e47530000` | `00000005-0000-5749-5448-494e47530000` |

The nonzero branch shares its service and RX UUID with the existing
WBS12 entry in `pkg/yow/bridge/scale/transport.go`. The bridge must:

- continue to identify WBS12 correctly;
- use the name only as a scan hint. Require an unambiguous identity
  probe before any model-specific write. If the result is ambiguous,
  disconnect without changing either device;
- recognize Sleep names if the service UUID is absent from the
  advertisement;
- record which layout and security path was used in the enrolment
  record.

### Security and pairing

The public 6251 capture saw an initial CCCD write (`0x000D = 01 00`)
return ATT `0x05` and then SMP legacy Just Works pairing. After link
encryption, plaintext WPP ran on handle `0x000C` with CCCD `0x000D`.
Implementation requirements:

- Support bonding/Just Works and report pairing failure clearly.
- Do not require a PIN or display; the mat has no established display.
- Try plaintext WPP first and detect whether WPPS is available and
  usable. If WPPS/TLS is required for Route A, implement the TLS client
  or server role exactly as hardware capture determines; the local
  `0x1c830` state machine is WPPS-specific and must be characterized
  before coding the wrapper.
- Support both layouts in the simulator and tests, with a security-mode
  field in the device record.

### WPP setup commands and sequence

The 6201 application-specific handler table at `0x43a0` registers:

| Command | Name | Notes |
| ---: | --- | --- |
| `0x0134` | `WPP_CMD_ACCOUNT_SECRET_SET` | Account/owner key installation, sensitive |
| `0x0123` | `WPP_CMD_FACTORY_RESET` | Recovery/setup reset |
| `0x098c` | `WPP_CMD_BOOTSTRAP_REBOOT` | State-changing |
| `0x098b` | `WPP_CMD_BOOTSTRAP_REDIRECT` | Requires WPPS/TLS state 2; TLVs `0x09a3`, `0x09a4`, `0x0100` |
| `0x0157` | `WPP_CMD_RAW_DATA` | Raw data channel |
| `0x0997` | `WPP_CMD_GATEWAY_MAC_GET` | Gateway MAC retrieval |
| `0x0156` | `WPP_CMD_WUP_DEVICE_SET` | WUP setting |
| `0x0155` | `WPP_CMD_MTU_EXCH` | MTU exchange |

Generic WPP setup commands used by Sleep (from public 6251 evidence;
verify on 6201 before relying on their replies):

| Step | Command | Direction / request | Expected reply and handling |
| ---: | ---: | --- | --- |
| 1 | `0x0101` | Host probe with TLVs observed in capture | Identity including firmware/bootloader/hardware; parse model as WSM02 and show setup status |
| 2 | `0x0111` | Empty request | Connection reason TLV `0x0118`; log only, do not expose secrets |
| 3 | `0x0503` | Empty request | Time/time-zone reply; align before time setting |
| 4 | `0x0104` | Empty request | Stored Wi-Fi state; empty reply means no stored settings |
| 5 | `0x0102` | Empty request | Repeated `0x0103` scan entries until empty `0x0100`; present networks to user |
| 6 | `0x0103` | Wi-Fi credentials TLV `0x0104`: `[len ssid][ssid][len pass][pass]` | `0x0106` `p_wifi = 0x00` success; never log password; handle auth failure |
| 7 | `0x0134` | Account/ownership key TLVs `0x0135`, `0x0136` | Install DexaFix-generated account secret/key material; payload layout capture C15 |
| 8 | `0x0502` | Empty request | Clock drift info; use for time sync |
| 9 | `0x0131` | Empty request | Public 6251 returned error TLV `0x0110` with `-3`; treat unsupported as non-fatal |
| 10 | `0x010d` | Session/config JSON in `0x0112` chunks; public trace: 8×63 + 38 = 542 bytes, then empty `0x0100` | Device acknowledgement; generate JSON with the exact captured structure and Sleep settings |
| 11 | `0x0109` | `0x010d` (6 zero bytes), `0x010e` (`0x01`) per public trace | Empty reply; purpose unresolved, verify on 6201 |
| 12 | `0x0113` | Empty request | Setup completion ack |
| 13 | `0x0110` | Empty request | Disconnect cleanly |
| optional | `0x098b` | Redirect TLVs over WPPS/TLS | Route A only; observe persisted setting and reboot behavior |

The public 6251 setup JSON (`0x010d`) has root `status`/`body`, with
`body` carrying `sessionid`, `deviceid`, `sp.users[]`, `ind`, `syp`,
`ctp`, `duration`, `creation_time`. The live-confirmed Sleep keys are
`mm`, `ps`, `apnea`, `highfreqsync`, `livezcr`. Generate synthetic
identifiers only in tests/fixtures; never bake a real MAC/account into
the sample.

### Bridge protocol and enrolment

Proposed integration with the existing DexaFix bridge:

- Keep the desktop bridge on the api public listener's existing
  `/api/v1/bridge/exchange` and `/api/v1/bridge/socket`. The proposed
  WSM02 listener handles mat traffic only. Negotiate a Sleep capability
  on DexaFix pairings; do not extend the vendored YOW command schema or
  send Sleep commands to a Python bridge. Keep BLE operations in
  `pkg/yow/bridge/sleep` so the bridge need not import `pkg/withings`.
- Bind the pending operation to the paired owner, household, helper,
  connection generation and probed mat. Check ownership again on the
  result. Require recent second-factor verification when enabled for
  pairing, changing the destination and enrolment, not another password.
  Reject a MAC already bound elsewhere without rotating its secret.

- Add a device kind (for example `sleep`) to the bridge capability and
  enrolment model. Existing scale/YOW bridge behavior stays unchanged.
- Extend the setup-helper command surface with a minimal sleep set:
  `device.scan`/`connect`/`probe` for WSM02, `device.connect_wifi`,
  `device.set_time`, a sleep-config command, a server/redirect command,
  a secret installation/enrolment command and `device.complete_setup`.
  Names and stable command versioning must be chosen before coding;
  update the bridge protocol schema/tests and both the browser wizard
  and `dexafix-bridge` implementation.
- The api generates any owner/account secret that the mat must install
  and sends it only inside the sealed bridge relay/setup operation.
  The browser must not receive it; logs/audit must not contain it.
- Store Wi-Fi password only in the sealed relay until delivered, as the
  existing YOW bridge setup does.
- Persist the chosen layout, security mode, firmware/bootloader
  versions, account/sleeper identifiers and setup result in the
  enrolment record.

Proposed enrolment record (final schema to be versioned and validated
by backend tests):

```json
{
  "format": "DEXAFIX-WSM02-device-v1",
  "model": "WSM02",
  "name": "Sleep",
  "mac": "<canonical mac>",
  "firmware": 6201,
  "bootloader": 6,
  "hardware": null,
  "gatt_layout": "model-63",
  "security": "smp-just-works",
  "account_id": "<opaque id>",
  "setup_ref": "<opaque pending operation id>",
  "created_at": 0
}
```

The reference identifies pending state, not a credential. C15 must
establish whether an installed account secret is related to the HTTP
login secret at all. Never assume they are interchangeable. Keep a
pending enrolment disabled until setup completes and the first verified
login succeeds. Permit only that verification for pending devices, not
uploads. Expire unfinished operations and clear temporary secrets.

On disconnect, probe again before retrying a write. Do not automatically
repeat key installation or reset. `0x0123` is a factory-reset command,
not evidence that a failed firmware installation can be recovered.

## Storage and API design

### Household and attribution model

Proposed:

- A WSM02 is a row in the existing generic `shared_devices` table with
  `kind = 'wsm02-sleep'`, bound to a household through the existing
  household membership/consent model. The consent text must mention
  sleep data (heart/respiration-related fields and sleep stages are
  sensitive health data) before owners can see or assign another
  member's nights.
- A WSM02 device has one or more **sleepers**, each with a device-facing
  numeric identifier (`userid` in detail CSV) and
  a mapping to an active household member (account or profile). The
  exact numeric convention and how the mat chooses a sleeper are
  unresolved (C16); the schema must support multiple mapping rows and
  an unmapped state.
- C16 must distinguish a device, a bed side and a sleeper. Start with
  one explicitly consenting sleeper per mat. Store mapping validity as
  half-open time ranges. Never use today's mapping for an older backlog.
  Missing, zero, conflicting or unknown ids and untrusted times remain
  unassigned. The summary template has no established `userid`; do not
  infer one from the last CSV row. `NINBED` is not a proven user id or
  a person to assign. Preserve it as context pending C7.
- Consent to scale sharing is not consent to share sleep data. Default
  to self-only night detail. An owner sees only metadata needed for
  assignment, not another account's intervals. Admin rights alone grant
  no health-data access. Recheck active membership and sleep consent
  before each claim. Profiles cannot sign in. Removing and enrolling a
  mat elsewhere creates a new device id, never access to old nights.

- Moving/claiming sleep data must use signed body tokens scoped to user
  and/or device, never a user id in a browser request. Decide whether
  owners can move individual nights or only assign unassigned nights;
  the first release should start with **assign unassigned nights** and
  add moves only with the same consent/audit rules as scale readings.
- Never store raw sleep data or plaintext account secrets in the main database.
  Main store keeps device/session/ownership pointers and sealed setup
  secrets; body store keeps encrypted sleep documents.

### Main-store WSM02 domain (proposed)

Use a new migration domain under `pkg/withings/wsm02/store` with version
table `goose_wsm02_version`, or add equivalent numbered migrations to
the main set if the repository review prefers one store. Add sealed
column registration so `db copy`/`db rekey` cover the new fields.

Proposed tables:

| Table | Columns (proposed) | Notes |
| --- | --- | --- |
| `wsm02_devices` | `device_id` PK/FK `shared_devices` cascade; `mac` unique; `firmware`, `bootloader`, `hardware` nullable; `gatt_layout`, `security_mode`; `secret` sealed; `account_id` sealed or opaque; `settings` sealed JSON (`ind` values); `redirect_state` sealed JSON or fields; timestamps | Keep enabled, time zone and last seen on `shared_devices` only. MAC is an identifier, not a secret; validate canonical form |
| `wsm02_sleepers` | `device_id`, `sleeper_id`, `valid_from` PK; `valid_until` nullable; `user_id` FK | Serialize edits on the device row. Reject overlapping ranges and close the mapping when membership ends |
| `wsm02_once` | `addr_key`, recoverable `code`, `issued_at`, `expires_at`; index expiry/address | Single-use scope; bounded pool; database or Valkey implementation behind one interface |
| `wsm02_sessions` | `token_hash` PK, `device_id`, `addr_key` nullable, `issued_at`, `expires_at`; index expiry/device | Session token hashed; fails closed when state store unavailable |
| `wsm02_upload_cursors` | `device_id` PK plus per-endpoint timestamps/counters as needed | Only if server needs cursor tracking; the mat keeps its own cursor; keep minimal |
| `wsm02_unassigned_sleep` | pointer id, `device_id`, body `sleep_uid`/external id, `start_at`, `created_at`, sealed candidate ids if needed | Main DB holds no sleep values; body owns encrypted record |

`wsm02_*` runtime names match the existing `yow_*` convention. Add
`Copy`, rekey and maintenance purge coverage. Failed-attempt counters
use existing `auth_failures` with fixed-size keyed identifiers, never
plain MACs.

### Body-store sleep model (proposed)

Add a body migration `00006_sleep.sql` in both
`pkg/store/sqlstore/migrations/body/sqlite/` and `.../postgres/`, with a
working Down section. Follow the existing `scale_readings` and `series`
pattern: identifiers and ordering columns plain, document data encrypted
with the body key and a context naming the user and row uid.

Proposed tables:

| Table | Plain columns | Encrypted `data` document |
| --- | --- | --- |
| `sleep_records` | `id`, `device_ref`, `external_id`, nullable `user_id`, `start_at`, `row_uid`, `current_revision`; unique `(device_ref, external_id)` | Attribution evidence, warnings and selected revision metadata. A null user denotes unassigned data. |
| `sleep_uploads` | `record_id`, `revision`, `received_at`, `row_uid`; PK `(record_id, revision)` | One credential-free raw measurement fragment per revision, including typed data. Never the entire HTTP request. |
| `sleep_summaries` | `record_id` PK/FK, `end_at`, `row_uid` | Summary fields and completion state |
| `sleep_intervals` | `record_id` PK/FK, `row_uid` | All parsed interval fields |
| `sleep_activity` | `record_id` PK/FK, `end_at`, `row_uid` | Activity id, create result and normalized fields |

Use `sleep_records` as the single ownership index for assigned and
unassigned rows. On claim, lock or conditionally update the row by
`device_ref`, id and `user_id IS NULL`. Check the device in the sealed
document too. Re-seal every revision and projection from the device
context to the target user context in the same transaction. Exactly one
claim wins. A failed re-seal rolls back ownership and all child writes.
Delete children with the parent. Order pages by `(start_at, id)` with a
matching index prefixed by user or device. Use the record id as the
stable detail link, not an end time that can change.

Also:

- Add indexes for user/time and device/time queries and paging.
- Add all new tables to the body store `Copy`, rekey/encryption
  migration and user-deletion paths (`DeleteUserBodyData`/orphan sweep).
- Bump `body_user_state.data_version` on every write in the same
  transaction.
- Keep reports/queries bounded; never load all intervals for all
  history to render a page.
- If a summary and intervals cannot be linked by an explicit wire id,
  store both independently and derive a night view by time overlap; do
  not invent a foreign key from the mat that does not exist. Proposed
  grouping: group intervals by device/sleeper where gaps and/or
  `NOT_IN_BED`/presence records separate sessions; verify against a
  captured night before fixing the threshold. Display a summary when one
  covers the interval range, and show standalone interval data when no
  summary exists.

### Proposed Go data types

Final names must follow repository style; these fields capture the
semantic requirements and wire types:

```go
// SourceWSM02 identifies locally synced WSM02 data.
const SourceWSM02 = "wsm02"

type SleepSummary struct {
    Start, End int64 // raw wire timestamps; epoch verified by capture
    Awake, SleepLight, SleepDeep, SleepRem int64
    DurationToBedOut int64
    Completed, MicMuted, InProgress int64
    SnoringEpisodes int64
    SDANN, SDNN, SDNN1, SDNN5, RMSSD int64
    ApneaMedicalResult float64
    ApneaMedicalStatus int64
    AHIAsleepSum, AHIAwakeSum int64
    Raw map[string]any // preserve unknown/new fields
}

type SleepInterval struct {
    WireUserID int64 // device-facing only; not a DexaFix account id
    Start   int64
    SleepStage uint8
    SleepStageBeforeRewrite uint8
    StillAwake bool

    // Store wire tenths as integers; convert for display, not parsing.
    HRMedianTenths int
    RRMedianTenths int
    MCUTempTenths  int

    Snoring int
    HRRRGain int
    PressMean int
    MicRMS int

    BreathingEventProbability int16
    ApneaHypopneaIndex        int16
    AFibProba                 int16

    HRVSDNN1, HRVRMSSD int
    MVTScore int
    HRVQualityScore int

    RawRow string
}

type SleepActivity struct {
    Start, End int64
    WakeupDuration, LightSleepDuration, REMSleepDuration, DeepSleepDuration int64
    WakeupCount, DurationToWakeup int64
    HRAverage, HRMin, HRMax int64
    RRAverage, RRMin, RRMax int64
    Snoring, SnoringEpisodeCount int64
    DurationToSleep int64
    BreathingEventProbability int64
    ApneaActivated bool
    ApneaHypopneaIndex float64
    MVTScoreAvg, MVTActiveDuration int64
    RMSSDStartAvg, RMSSDEndAvg int64
    Raw map[string]any
}
```

Do not map raw sleep-stage integers to labels until the stage-code table
is captured. Keep fields as raw integers when their unit is unresolved.
If the API presents bpm/breaths per minute, convert tenths in a named,
tested helper and retain the raw values.

### Body API additions (proposed)

Add DTOs and client methods in `pkg/shared/bodyapi`; add handlers behind
`guard` in the body service; add wrappers in `pkg/backend/main/body.go`.
Suggested contract (names can be refined, semantics must stay):

| Method and body route | Request/response | Scope |
| --- | --- | --- |
| `POST /users/{id}/sleep/uploads` | source, device_ref, sleeper_id, endpoint, credential-free fragments, parsed batch; returns accepted/updated counts and ids | `write` for that user |
| `POST /devices/{device}/sleep/uploads` | same but no user id; stores device-scoped unassigned sleep | new `device-sleep` scope bound to device |
| `GET /users/{id}/sleep/nights` | page range; returns summaries with interval counts/quality, no raw data by default | `read` |
| `GET /users/{id}/sleep/nights/{night}` | one night plus intervals and/or raw upload references | `read` |
| `GET /devices/{device}/sleep/unassigned` | list device-scoped nights/records | `device-sleep` |
| `POST /devices/{device}/sleep/unassigned/{record}/claim` | target user token + device token; move in one transaction | device scope + user token |
| `DELETE /users/{id}` / export | include sleep data | existing admin/export paths |

- The backend creates short-lived signed tokens for exactly the user or
  device and scope. The body service validates source, device ref,
  sleeper id, timestamps, row counts, numeric bounds, batch quotas and
  ownership of token subject again.
- Main backend internal routes (for web pages) should expose sleep
  nights/detail and unassigned assignment through the existing
  `/internal/v1/users/{id}/…` and household routes; the frontend never
  talks to the body directly.
- Add cleanup of user sleep data to `deleteBodyData`, key rotation
  tests, body DB copy tests and user export tests.

## Frontend and administration

### User pages

- Extend the existing `/u/{id}/sleep` page with a "Sleep nights" card or
  list from the local WSM02 source:
  - night date/start/end, duration, summary stages where present;
  - source label (for example `Sleep mat (label)`), firmware/source
    distinction from Withings cloud summary;
  - link to `/u/{id}/sleep/nights/{night}` detail.
- New draft route `/u/{id}/sleep/nights/{night}` and template
  `sleep_night.html`:
  - summary values and interval timeline using table/accessible markup;
  - raw stage codes until mapping is known; show missing/sentinel
    values explicitly (never turn negative sentinel into 0 or
    diagnosis);
  - collapsed raw/quality details and a disclaimer that values are
    device data, not a medical diagnosis.
- Register the template in `pkg/frontend/server.go` `pages`, add route
  handlers under `pkg/frontend` via `apiclient` only, and add nav/tests.
- Unassigned sleep nights appear on the household/user devices page
  with assign/delete actions consistent with the existing unassigned
  weigh-in flow; add consent copy to the household invitation text if
  owners can view/assign them.
- No inline scripts; follow `frontend.instructions.md`,
  `frontend-templates.instructions.md`, and accessibility/CSP rules.
  Reuse existing curve/chart helpers only if data is numeric and
  semantically confirmed.

### Admin pages and setup UI

- Add WSM02 device management (list/enable/label/firmware/bootloader/
  transport/sleeper mappings/last seen/setup state) under the existing
  device/admin structure or a new `admin_wsm02.html` page.
- Add settings for `wsm02_enabled`, hosts, TLS cert/key, redirect CA,
  update serving and retention using the existing admin settings
  framework. Keep runtime settings in the database; flags only for
  listening/secret files.
- Add sleep setup steps to the household/device wizard or a dedicated
  page. The wizard must:
  1. pair/connect bridge and scan WSM02;
  2. probe identity and choose layout/security mode;
  3. Wi-Fi credentials (send only through sealed relay);
  4. install generated account/session secret;
  5. set time/time zone;
  6. choose redirect (Route A) or direct host (Route B) and run
     `0x010d` config;
  7. complete/disconnect and enroll the record;
  8. create sleeper mappings/member selection.
- The admin page must display capture-required states (for example, no
  WPPS, redirect not supported, update framing untested) rather than
  pretending success.

## Security, TLS, limits and deployment

### TLS and certificate requirements

- Do not reuse `pkg/gateway.TLSConfig` blindly: it is fixed to TLS 1.2,
  P-256, three ECDHE-ECDSA AEAD suites, ALPN `http/1.1`, no tickets and
  no renegotiation. The 6201 image contains picotls TLS 1.3 code and
  client-cert helpers; its actual ClientHello and server behavior must
  be captured in W0.
- Build a WSM02 TLS profile/certificate setting separate from the
  scale/YOW certificates. Start with a broad standard Go server profile
  for capture testing (TLS 1.2/1.3, ECDSA P-256 certificate, P-256 and
  X25519 curves as supported), then narrow to the captured accepted
  configuration. Test the exact offered cipher/curve, SNI for `ws` and
  `wpp` hosts, certificate subject/SAN and validation behavior.
- For Route A, serve a redirect CA that the mat accepts and that fits
  the decoded 280-byte redirect CA limit. Test whether the certificate
  must chain to it, its key type/signature algorithm, and whether the
  mat checks the hostname. Store the CA/certificate publicly as needed;
  private keys are sealed and never logged.
- If a client certificate is required, model it as device/setup secret
  material and include its rotation/removal rules. Do not assume the
  Ed25519 client-certificate helper means firmware signing.
- Set `wsm02_hosts` allow-list to the captured hostnames. Host/SNI
  checks and trusted proxy/PROXY protocol behavior follow the existing
  `pkg/gateway` rules; do not believe `X-Dexafix-*` headers before the
  secret and mTLS check.

### Limits and validation (proposed starting values)

| Item | Proposed limit | Validation rule |
| --- | --- | --- |
| Session/once identifier | <= 31 chars observed; token format capture | non-empty; exact format from capture; store hashed where bearer |
| Once lifetime | 120 s, single use | reject expired/reused; per-address issuance bounded |
| Session lifetime | 1 h proposed | device-bound; address-bound only if setting on; clean expiry |
| HTTP body default | per route, capture first | reject > cap with firmware-readable status/413 as applicable |
| Detail upload | proposed 512 KiB, <= 10,000 interval rows/request | exact CSV header; row count and total bytes bounded |
| Summary upload | proposed 64 KiB, <= 200 summary records/batch | JSON shape, numeric types, timestamp bounds |
| Typed/activity | proposed 128 KiB each, bounded rows | model 63/types validated after capture; preserve unknown fields |
| Raw/binary upload | proposed 512 KiB | only enable after confirming endpoint use |
| Timestamp | between 2000-01-01 and now + 1 day considered trusted | untrusted records kept explicitly; never auto-attribute on bad time |
| Rate limit | proposed 10 req/s burst 60 per device, plus address budget | separate from scale budgets; return firmware-readable 429/status |
| Firmware Range | bounded concurrent ranges per device | Content-Range validation; no arbitrary path traversal; configured image only |
| Unassigned retention | 90 days proposed (`wsm02_sleep_days`) | maintenance purge; owners notified/filtered as designed |

Where firmware treats an error as permanent (for example activity
non-transient status), tests must pin that behavior from C10. Never
return success before storage; never reject an unknown future field
when preserving raw data is safe.

### Encryption, privacy and audit

- Main store: device setup secret, account secret and
  any client key are sealed with explicit row contexts and covered by
  rekey/copy. MAC may be plain for lookup; log device id/label, not
  setup secrets.
- Body store: raw uploads, summaries and intervals are sealed with the
  body key, context naming user and row uid. Keep `data_version`
  consistent and add Copy/rekey/delete/export coverage.
- Sleep data includes heart/respiratory, HRV, AFib probability, apnea
  and movement fields: treat it as sensitive health data. Do not log
  full rows/payloads at default log level; do not include raw values in
  errors returned to other users; keep owner access limited to the
  household device and consent.
- Audit at least: device enrolment/setup, redirect/host changes,
  firmware offer/enable, session failures summarised, upload counts and
  rejected records, admin settings/certificate changes, unassigned
  assignment/delete. Do not log secrets or Wi-Fi credentials.
- Add no new process or network path outside the existing security
  model. If `serve wsm02` is added, its only inner network link is to
  the api's internal listener; it has no database, body, state, egress
  or public web network access. Update `deploy/` and security docs
  only after the listener/secret/TLS path is tested.

## Work packages

These are implementation milestones, not a strict sequence. Start with
[Bluetooth discovery and probing](11-bridge-research.md) for W0.

| Work that can start now | What must wait |
| --- | --- |
| W1: synthetic CSV, JSON, size and retry cases | Freeze the login and reply builders only after C1–C5. |
| W2: discovery and read-only identity on an explicitly selected mat | Do not enable provisioning until W0 confirms the layout and C15, and W3 can bind the setup to the right owner. |
| W3 and W5: device records, consent, encrypted storage and claim transactions | Automatic attribution requires C7 and C16. |
| W4: private listener with synthetic traffic | Require W3 authentication and W5 durable storage before acknowledging a real upload. |
| W6: fixture-driven night list and setup states | Enable real actions only after W2–W5 and the household checks. |
| W7: assess first installation separately from subsequent updates | A working initial installer is mandatory for Route B. C14 is mandatory for serving updates, not for a stock-only release. |
| W8: deployment and acceptance | Report H1–H12 per observed hardware variant. A blocked test is not a pass. |

### W0: Captures and route decision

**Goal:** remove the unknowns that decide architecture and protocol.

Start with a retail 6201/BL6 mat. Keep results from 6251 in a separate
run. Record the OS, bridge revision, pairing state, firmware, bootloader
and last successful step for each attempt. Use the same anonymous run id
in radio and server notes, not a MAC address.

1. Follow the [bridge research procedure](11-bridge-research.md). Stop at
   identity first. Record the layout, subscription result and security
   state independently. C15 covers the subsequent authorized setup:
   command order, acknowledgement, field lengths and which credential
   purpose is documented. Never export actual credential bytes.
2. Apply [first-contact criteria](#first-contact-when-to-stop). Collect
   C1–C5 only on an authorized working channel. Record the negotiated
   TLS profile separately from the offered profile. Do not copy a scale
   login formula into the mat implementation without an accepted vector.
3. For C6–C13, record each observed action, sanitized payload shape,
   body size, response and next action. Compare one normal sync with a
   retry. C16 needs a known sleeper, a known time window and a later
   mapping change. Compare identifiers across endpoints and replay an
   older backlog to see which mapping applies. Use synthetic data for
   public fixtures.
4. Leave C14 pending unless update delivery is in scope. Follow W7
   before any installation. Do not change the baseline mat merely to
   collect an update trace.

Exit record: `run | observation | capture ID | fixture | blocked by |
next action`. Classify each route as verified, blocked or untested.
List the first missing prerequisite for blocked routes. If neither
route works, continue offline W1/W5 work without claiming local support.

### W1: Pure protocol package, fixtures and simulator

**Goal:** encode the captured contract without I/O.

Files: proposed `pkg/withings/wsm02/proto/*`, its fuzz tests and
`testdata/`, proposed `pkg/withings/wsm02/sim/*`, plus boundary test
updates.

Deliver:

- Types/parsers/builders for HTTP query/form parameters, session
  request/reply, redirect JSON, `once`/session lifecycle helpers, CSV
  detail rows, summary/activity JSON, typed series and validation
  errors.
- Error taxonomy distinguishing malformed input, unsupported future
  fields, unknown endpoint, expired/reused credential and retryable
  storage failure.
- Independent simulator implementing the mat's request flows from
  fixtures; it must not import the production parser.
- Unit/fuzz tests for every parser/builder, malformed/oversized/truncated
  input, exact 19-column CSV, signed/negative values, redirect limits
  and all captured response shapes. Coverage of new packages through
  normal repository modes is 100%.

### W2: Profile, firmware pin, BLE core and bridge integration

**Goal:** provision a mat from DexaFix's bridge.

Files: profile/pin changes, boundary updates, proposed
`pkg/yow/bridge/sleep/*`, bridge radio/agent/protocol additions,
bridge simulator and tests.

Deliver:

- WSM02 profile identity/model 63/bootloader 6/firmware 6201 and stock
  pin; reject incompatible versions.
- GATT discovery handling both layouts and resolving the WBS12 UUID
  collision; SMP Just Works; plain WPP setup; WPPS/TLS only if W0
  requires it.
- Sleep setup state machine with exact setup commands, Wi-Fi/time/
  account-secret/config/redirect handling, error recovery/factory reset.
- Versioned enrolment record and sealed secret/Wi-Fi relay handling.
- Simulator scenarios for setup success, Wi-Fi failure, SMP failure,
  unsupported command, redirect rejection and both layouts. Hardware
  test H1/H2.

### W3: Main-store WSM02 domain and backend session/setup

**Goal:** persist device/sleeper/session state and authorize requests.

Files: proposed `pkg/withings/wsm02/store/*`, main migration mounts,
`pkg/backend/main/wsm02_mount.go` and related handlers/tests.

Deliver:

- Migration domain/tables for devices, sleepers, once tokens, sessions,
  sealed columns, rekey/copy/purge; SQLite/PostgreSQL parity and upgrade
  tests.
- Device enrolment validation, canonical MAC, secret sealing, household
  binding, sleeper mapping, admin settings.
- `/internal/v1/wsm02/*` routes behind the dedicated secret/mTLS role:
  session create/delete, device config, redirect settings, upload
  authorization, quota accounting, audit, session verification.
- Dummy-hash timing parity and failed-login lockout tests analogous to
  scale/YOW security tests; fixed-size failed-login keys in
  `auth_failures` or Valkey-backed state.

### W4: WSM02 gateway, TLS, routes and redirect

**Goal:** face the mat and carry requests to the backend API.

Files: proposed `pkg/withings/wsm02/{api,gateway}/*`,
`cmd/serve_wsm02.go`, `pkg/app/wsm02_mount.go`, `pkg/gateway` TLS profile
support if needed, Compose/secrets/mTLS tests.

Deliver:

- HTTP/1.1 listener with chunked request handling, query/appname
  dispatch, Host allow-list, compact JSON replies, body caps and own
  load budget.
- WSM02 TLS profile and certificate reload from API like other gateways;
  ClientHello-compatible tests once captured.
- `/once`, `/session`, upload route dispatch to API; invalid/unknown
  routes/status behavior; rate limits and 429/503 paths.
- Route A redirect response builder with parsed/validated CA and field
  length checks; Route B direct-host operation.
- optionally firmware Range route after C14/W7.
- Tests: gateway unit tests, TLS emulation client, chunked requests,
  Host mismatch, body cap, secret/mTLS isolation, split-mode flows and
  no-db import boundary.

### W5: Body sleep storage, API and attribution

**Goal:** durably and idempotently store sleep data under the body key.

Files: `pkg/models` sleep types (if shared), `pkg/shared/bodyapi`
DTO/client, `pkg/backend/body/sleep.go`/`sleep_store.go`/migration,
sqlstore BodyStore methods, `pkg/backend/main/body.go` and internal
handlers.

Deliver:

- Body migration `00006_sleep.sql` for both dialects with Up/Down,
  indexes, encrypted documents, row uid and unique identities; tests
  for upgrade, migration parity, key rotation, Copy, user deletion and
  orphan sweep.
- Validation and normalization from raw summary/CSV/typed/activity
  payloads; retain raw uploads; unknown fields preserved; timestamp/
  units/sentinel policy as specified.
- Signed-token upload and read APIs; device-scoped unassigned sleep
  scope and claim/assign transaction; batch/idempotency tests with
  concurrent duplicate uploads and exactly one winner.
- Night grouping/query ordering and page limits; tests for retries,
  revised nights, duplicates, out-of-order timestamps, NINBED, unknown
  user, bad values and storage failures (503 before success).
- Export/delete/key handling for sleep data.

### W6: Frontend and admin UI

**Goal:** make setup, nights and operations visible to people.

Files: `pkg/frontend` handlers/templates/static/tests; admin routes via
`apiclient`; household consent text if needed.

Deliver:

- Sleep night list and detail pages, summary/timeline/raw-quality
  display, source label, missing/sentinel presentation and disclaimer.
- Unassigned sleep assignment/delete UI, sleeper mapping and device
  admin page; setup wizard steps with sealed Wi-Fi/secret handling.
- Frontend tests for navigation, handlers, templates, CSP/no inline
  script, empty/error states, split-mode tests; docs in the right
  reader folders and `go generate ./pkg/frontend` after doc edits.

### W7: Firmware patch and update delivery (conditional)

**Goal:** distinguish first installation from subsequent upkeep. A local
update URL cannot install the first image on a mat that cannot yet log
in locally. No WSM02 BLE installer is established by the setup commands.
Do not route the image through the scale transfer simply because it fits
under the bridge size limit.

| Decision | Required evidence before proceeding |
| --- | --- |
| Can we install the first image? | Identify a supported installer, its accepted input format and its compatibility check for this hardware and BL6. Record how the installer is reached from untouched stock. If unknown, Route B stays blocked. |
| Can we recover? | Identify a documented restore path independent of the new application and local server. Confirm the original image, hardware match and power requirements. Do not equate setup reset or a boot-state string with restoration. |
| What actually arrived? | For C14 record the total object length, each requested byte range, inclusive response bounds, response length and retry order. Compare the reconstructed representation with the pinned file. Distinguish HTTP transfer chunks, byte ranges, update framing and flash writes. |
| Did it work? | After a supported installation, probe the reported model, firmware and bootloader again, then verify a fresh login and upload after a cold start. A successful download is not a successful installation. |

Deliver:

- WSM02 recipe and `pkg/yow/patch` profile/limit/trailer validation;
  stable patch point(s) for host/transport/TLS and update behavior;
  pinned stock/patched size and hashes; inspect/build tests and
  byte-for-byte container validation.
- HTTP `HEAD`/`GET`/Range update route matched to the captured
  `CHKD`/chunk and SHA-1 framing; image store safety and admin controls.
- Stock and patched download/failure/reboot/first-boot recovery tests on
  hardware; update offer omitted by default until tested.
- Never claim the update hash proves a signature.

### W8: Hardening, deployment, docs and acceptance

**Goal:** finish the feature as a supported, documented part of DexaFix.

Deliver:

- Rate/body/session/storage quotas finalized from measured hardware
  payloads; load/isolation tests; timing/security tests.
- Dedicated process/secret/mTLS (or documented YOW-gateway reuse)
  wired through `serve`, `secrets init`, Compose and admin docs.
- Docs for users (sleep nights, assignment, privacy), admins
  (configuration, TLS/CA, gateway, setup, update) and developers (this
  spec/protocol reference). Update `AGENTS.md` tables/rules if scopes,
  secrets, packages or device kinds changed.
- Full repository test modes as required by `tests.instructions.md`,
  including PostgreSQL migration tests, split-mode gateway/backend/body
  tests, fuzz targets, `gofmt`, vet, `go mod tidy`, `govulncheck`, and
  the project's coverage checks. Run these during implementation, not
  merely when documenting.
- Record hardware results, known deviations and untested combinations in
  this folder and in the final PR description.

## Test and acceptance plan

### Test levels

| Level | What must be covered |
| --- | --- |
| Pure protocol unit/fuzz | Query/form parsing, JSON root/body and subtables, redirect TLV encode/decode, CSV 19 columns and signs, summary/activity/typed parsing, limits, malformed/truncated/oversized inputs |
| Bridge/wizard unit and simulator | Both GATT layouts, WBS12/WSM02 collision, SMP/security paths, setup commands/TLVs, Wi-Fi/secret sealing, redirect rejection, retry/factory reset |
| Store (SQLite + PostgreSQL) | New migration Up/Down, parity, upgrade from prior body/main schema, sealed column rekey/copy, unique races, expiry/purge, user deletion and orphan sweep |
| Body service | Guard/token scopes, wrong secret/user/device, validation, idempotent duplicate and revised upload, concurrent claims, storage failure before ACK, night queries/paging, raw payload retention, export |
| Backend flow (plain) | Simulated mat `once`→session→summary/detail/activity→delete; sleeper mapping; unassigned claim/assign; admin settings; session failure/timing/lockout; household consent checks |
| Split mode (`DEXAFIX_TEST_SPLIT=1`) | Gateway→api→body over real TCP with `wsm02_secret`, mutual TLS and signed tokens; every new internal route; restart/reload of certificate/settings |
| Gateway/listener | HTTP/1.1 chunked request bodies, Keep-Alive, Host/`appname` dispatch, response headers, body caps, connection/rate limits, scale routes unaffected, TLS profile against a firmware-like client |
| Boundary/static | New packages obey tree/layer rules; gateway has no DB/store/key/backend imports; backend makes no outgoing connections; simulator is test-only; no production import of patch/protocol violations |
| Documentation generation | `go generate ./pkg/frontend` succeeds; generated docs links/anchors resolve; user/admin/developer docs match tested flags/settings/routes |

### Hardware acceptance matrix

**H1 partial:** [the diagnostic CLI](11-bridge-research.md#two-mat-comparison)
confirmed the shared layout and two successful WPP identity exchanges on
an unassociated 6201/BL6 mat. Start with the ordinary 15-byte request.
A new pairing and the wizard remain unverified. H2 is not implied.

Every item is written as an explicit pass/fail test in the final PR.
Do not mark a row passed from simulation alone.

| ID | Test | Pass condition |
| --- | --- | --- |
| H1 | Discover and pair retail 6201/BL6 with DexaFix bridge | Both required layouts handled or exact layout identified; SMP pairing succeeds; no secret in logs |
| H2 | Complete Sleep setup (Wi-Fi, time, config, completion) | Mat reports connected/completed and survives disconnect/reboot; setup state recorded; Wi-Fi credentials absent from logs |
| H3 | Route A local contact without patch | Mat contacts test server via DNS/redirect bootstrap, validates certificate and completes a session; otherwise mark H3 failed or blocked, not passed |
| H4 | Redirect persistence and clearing | Configured redirect is used after reboot; clear/reset returns mat to default host as expected |
| H5 | First successful normal session | `/once` + `/session action=new` + delete complete with exact captured replies and no login failure |
| H6 | Summary upload | A real summary appears in DexaFix and mat advances its cursor/deletes local record only after success |
| H7 | Detailed intervals upload | A real night's rows parse/store exactly (count, timestamps, stages, signed fields, tenths) and appear in night view |
| H8 | Retry/reboot/idempotency | Pull Wi-Fi or server during upload; mat retries; after recovery no duplicates and no data loss; revised record policy verified |
| H9 | Typed/activity/event/device endpoints | Every endpoint actually called is recorded, handled and acknowledged; unsupported optional commands do not loop |
| H10 | Unassigned/NINBED and sleeper attribution | Unknown ids stay pending; NINBED is not a sleeper; verified mappings route to the correct member |
| H11 | Firmware update (if enabled) | `HEAD`/GET Range and `CHKD` framing download succeeds, digest matches, boot succeeds; failure path recovers to known-good image |
| H12 | Regression | Existing YOW/scale protocols, Withings imports, DEXA calibration and tests pass unchanged; 6251 result recorded separately |

### Fixture layout and sanitization

Proposed fixture locations:

- `pkg/withings/wsm02/proto/testdata/` for sanitized JSON/CSV/TLV/HTTP
  contract vectors with source/evidence comments.
- `pkg/yow/bridge/sleep/testdata/` for WPP frame/TLV pairs and setup
  state traces.
- `pkg/withings/wsm02/sim/testdata/` for independent end-to-end
  scenarios.
- This folder for human-readable capture notes and links to approved
  fixtures; do not put firmware images or derived binaries in the
  catalog.

Sanitize every fixture:

- replace MACs with a consistent synthetic value; keep identifier shape
  where it matters;
- replace SSIDs/passwords/keys/account ids/user names with synthetic
  values of matching lengths where length affects parsing;
- remove or uniformly shift private timestamps/dates when not needed;
- keep raw wire structure and numeric test values where they do not
  identify a person;
- never commit client private keys, CA private keys, setup secrets or
  full cookies/tokens.

## Open capture questions and blocking decisions

Ordered by whether they block starting code:

1. **Initial-contact route:** can stock 6201 reach a local server via
   DNS + accepted certificate, via WPPS/TLS `0x098b`, or must Route B
   patch it? Blocks W0 decision and any patcher recipe.
2. **Redirect contract:** exact root `status`/mode (`0x125`, `0xdf`,
   `0xcf`), JSON `body` fields and `redir=1` requirement, CA encoding
   and certificate profile within 280 decoded bytes, persistence/clear
   behavior. Blocks Route A gateway and CA setup.
3. **WPPS/TLS:** which retail layout exposes `00000005-...`, TLS
   version/cipher/curve/certificate validation, client certificate need,
   TLS role and SNI behavior for `ws`/`wpp`. Blocks Route A setup and
   WSM02 TLS profile.
4. **WPP `0x098b`:** four-byte mode, CA fragment encoding/order,
   default-target gate and error behavior on real 6201. Blocks BLE
   redirect provisioning.
5. **Session/auth contract:** exact `once` token shape/length, hash
   operand order/formula, `session` request response nesting/types,
   session expiry/delete behavior. Blocks login implementation.
6. **Sync calls and replies:** which endpoints 6201 actually calls,
   exact JSON `status`/body for each, minimal required reply fields,
   transient vs permanent errors, activity ID/update behavior. Blocks
   full gateway acceptance.
7. **Upload semantics:** summary/detail/activity epoch, timezone,
   duration units, batch limits, sentinel meanings, `NOT_IN_BED` and
   two-sleeper `userid` mapping. Blocks data validation and correct
   night grouping.
8. **Typed series:** meaning of type IDs and both row templates, and
   whether typed path is mandatory or only legacy/extra. Blocks typed
   normalization beyond raw storage.
9. **Update framing:** exact `CHKD`/0x100 stream envelope, digest input,
   bootloader acceptance/recovery behavior. Blocks serving updates.
10. **Live commands and UDP:** whether `0x0808`/`0x080b` and UDP 8446
    are needed for first release; they are out of scope until decided.
11. **Household/privacy choices:** confirm owners may see sleep data of
    household members, consent wording and whether individual nights
    can be moved in addition to assigning unassigned nights.

## References

- [6201 container map](01-container.md)
- [Memory and reset](02-memory-and-boot.md)
- [Architecture](03-architecture.md)
- [Boot and updates](04-boot-and-update.md)
- [Network protocol and sleep uploads](05-network-protocol.md)
- [TLS and binary tables](06-tls.md)
- [BLE setup and WPP](07-ble-setup.md)
- [Measurement and power](08-measurement-display-power.md)
- [Radio images](09-wifi-bluetooth-coprocessors.md)
- [Withings-devices plan: WSM02](../../../../developer/21-more-withings-devices-plan.md#wsm02-sleep--sleep-analyzer)
- [Withings BLE protocol study: SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md)
- Public BLE study repository: <https://github.com/rworne/withings-ble-protocol-study>
- Secondary public report: <https://github.com/nphil/openthings>
- Current code checked: `pkg/yow/profile`, `pkg/yow/patch`,
  `pkg/yow/recipe`, `pkg/yow/bridge/scale`, `pkg/gateway`,
  `pkg/withings/model`, `pkg/withings/proto`, `pkg/withings/gateway`,
  `pkg/withings/backend`, `pkg/withings/store`, `pkg/workers/withings/heart.go`,
  `pkg/models/series.go`, `pkg/shared/bodyapi`, `pkg/backend/body`,
  `pkg/store/sqlstore`, `pkg/frontend`, `bridge/`.

## Status and evidence limits

This is a firmware-analysis and implementation specification. It uses
static 6201 evidence, owner-reported BLE results, the public 6251 trace,
secondary OpenThings claims, and the current DexaFix code. It does not
establish that a stock 6201 boots to a local server, accepts a
particular TLS configuration, completes a WPPS handshake, accepts a
redirect CA, exposes the `003f` layout on either mat, or uploads a full night
to DexaFix. Those require the W0 captures and the hardware acceptance
matrix above. Proposed schemas, flags, limits and package names are
design defaults, not existing behavior.
