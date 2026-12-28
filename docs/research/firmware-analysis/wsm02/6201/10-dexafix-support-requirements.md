# DexaFix support for WSM02 6201: requirements and gaps

This page records what DexaFix needs to support the **WSM02 Sleep /
Sleep Analyzer on stock firmware 6201**. It separates what the firmware
supports, what the public hardware evidence says, what DexaFix has
today, and which facts still need a capture or a test on hardware.

The image analysed is [`wsm02_6201_stock.bin`](wsm02_6201_stock.bin):

- 914,360 bytes
- SHA-256 `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3`
- legacy four-section container; application version 6201, bootloader 6
- all seven CRC-32 checks in the container structure match

Evidence labels used below:

- **6201 image**: observed in the local reverse-engineering material in
  this folder (`01`–`09`, `functions.md`, `strings.md` and
  `decompiled/`).
- **Public SLEEP.md**: the vendored
  [Withings BLE protocol study's SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md)
  at pinned commit `4cdb5099fcb6badb68ccd69a292af85ed61a634f`. It
  analyses the same 6201 package and documents a live setup capture on
  firmware 6251. The latest upstream file observed during this
  investigation had the same SHA-256 as the vendored copy.
- **Secondary public report**: the public
  [nphil/openthings](https://github.com/nphil/openthings) documents local
  hub ports and TLS details. It is not vendored here and is not treated
  as proof of 6201 behaviour.
- **Current DexaFix code**: the Go packages named in the tables below.

## Bottom line

The WSM02 is **not another scale profile**. It has a pressure sensor and
a sleep record pipeline, a different BLE setup flow, a different
Wi-Fi upload contract, and sleep-specific data. Adding a model row to
the scale registry would leave the protocol, storage and UI missing.

A deeper reading of 6201 found a **built-in service-redirect
mechanism**. This means a firmware patch may not be unavoidable. It does
not yet prove that a retail 6201 can be moved to a local server without a
patch, because the stock device must first reach and trust a server
before the redirect can take effect. There are therefore two routes:

1. **Route A, no-patch redirect candidate.** Start the mat on its stock
   firmware, use the stock redirect setting (`0x141`) through either the
   session response or `WPP_CMD_BOOTSTRAP_REDIRECT`, and supply the host
   fields and CA. This needs a working initial-contact path. The
   `WPP_CMD_BOOTSTRAP_REDIRECT` handler is gated on an established
   WPPS/TLS session, which the public 6251 capture did not use.
2. **Route B, patched firmware fallback.** Add a recipe and small patch
   that points the mat at DexaFix, chooses the URL/port/TLS policy and
   controls update offers. The legacy container is understood and has
   about 9.6 KiB of application growth headroom.

**Either route needs the rest of the work:** a sleep-device profile,
BLE onboarding and enrolment, a separate WSM02 HTTP sync protocol,
sleep data storage in the body service, and sleep-night UI. Firmware
patching is now a conditional workstream, not an assumed prerequisite.

No device was contacted and no firmware was executed for this analysis.

## What the 6201 image establishes

| Area | Finding | Where |
| --- | --- | --- |
| Product | Under-mattress pressure sensor, converting pressure to mmHg; no load-cell, weight or body-composition pipeline | [Measurement and power](08-measurement-display-power.md) |
| Firmware | FreeRTOS, lwIP, WICED/WWD Wi-Fi, picotls TLS, and Withings WsLib cloud-sync code | [Architecture](03-architecture.md) |
| Service host | No setting: `wsm02-bsws.withings.net` for type 1 and `wsm02-bswpp.withings.net` for type 2 (`wsm02-bs%s.withings.net`). With setting `0x141`: `<ws>.<domain>` or `<wpp>.<domain>` | [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| Redirect (session) | The session JSON accepts `domain` (31 chars), `ws` and `wpp` (23 chars each) and a CA (280 decoded bytes); `0x3223c` passes them to the MPFM redirect routine `0x23328` | [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| Redirect (BLE) | `WPP_CMD_BOOTSTRAP_REDIRECT` (`0x098b`) parses TLVs `0x09a3`, `0x09a4` and `0x0100`; requires WPPS/TLS state 2 and returns `-5` otherwise | [BLE setup](07-ble-setup.md#bootstrap-redirect-over-wpp) |
| HTTP client | HTTP/HTTPS host URLs, appended `appliver`, `appname=WSM02`, `apppfm=device`; chunked form/JSON requests, Keep-Alive, `HEAD`/`GET` Range for updates | [Network protocol](05-network-protocol.md#http-request-format) |
| Session and ACK | Session create/delete forms, hash material `%s:%s:%s`, extended `hashmethod=sha256` form; callers require a numeric JSON `status:0`, not merely HTTP 200 | [Network protocol](05-network-protocol.md#response-status-and-acknowledgements) |
| Sleep uploads | Summary `maint` type 1; detailed CSV `maint` type 4; typed `v2/measure` `storewamhf` with model 63 and 11 type IDs; `v2/activity` activity JSON | [Network protocol](05-network-protocol.md#summary-detail-and-activity-payloads) |
| Firmware update | Session fields `syp.blc` and `syp.sha1` (40 hex chars decoded to 20 bytes); staging up to `0xfa000`; `0x100`-byte chunks; `CHKD` magic; `HEAD`/`GET` Range | [Boot and update](04-boot-and-update.md#native-service-update-path) |
| BLE | Two GATT layouts, one with a model-specific `003f` WPP pair, one with WITHINGS base and separate WPPS; eight model-specific WPP handlers; plain WPP and WPPS/TLS paths both exist | [BLE setup](07-ble-setup.md) |
| TLS | picotls with TLS 1.3 handshake code and Ed25519 client-certificate helper; CA-verification diagnostics and redirect-CA paths; exact trust policy and negotiated parameters not observed | [TLS](06-tls.md), [Network protocol](05-network-protocol.md#service-host-and-redirect-setting) |
| Growth limit | Application 498,260 bytes; bootloader region ends at `0x80000`; about 9.6 KiB free | [Memory and reset](02-memory-and-boot.md), [Container](01-container.md) |

### What is public evidence, not 6201 hardware proof

- The public SLEEP.md records a **6251** setup on bootloader 6. The host
  used plaintext WPP over a link-encrypted GATT connection after SMP
  legacy Just Works pairing, with no WPPS/TLS. It saw the setup commands
  `0x0101`, `0x0111`, `0x0503`, `0x0104`, `0x0102`, `0x0103`, `0x0134`,
  `0x0502`, `0x0131` (which returned `-3`), `0x010d` (542-byte JSON),
  `0x0109`, `0x0113` and `0x0110`. It did not see `0x098b`, `0x0808`,
  `0x080b`, `0x09b2` or the feature-tag commands.
- The same file confirms the Sleep session JSON keys `mm`, `ps`,
  `apnea`, `highfreqsync` and `livezcr`, and reports that the detailed
  upload's three fractional columns are scaled by 10 and that
  `breathing_event_probability`, `apnea_hypopnea_index` and `afib_proba`
  are signed 16-bit values with unresolved negative sentinels.
- Its export analysis reports 60-second intervals for the stored
  interval series. That is a semantic correlation of exported data, not
  by itself the upload byte layout.
- The secondary OpenThings report describes a local hub on HTTPS 8445
  and HTTP 8085, a TLS 1.3 ChaCha20-Poly1305/X25519 path, two BLE
  variants and custom BL6-derived firmware versions. These are leads to
  verify, not requirements the 6201 image proves.

The public SLEEP.md also says the newer devices' Ed25519 approval over
SHA-512 + MAC + challenge was not established in the Sleep path; the
`ed25519` symbols in 6201 are picotls client-certificate support. It
further says the complete streamed update envelope around the `CHKD`
magic remains unresolved. Both cautions matter for DexaFix.

## Current DexaFix gaps

| Component | Current code | Gap for WSM02 6201 |
| --- | --- | --- |
| Model registry | `pkg/yow/profile/profile.go` has scale profiles only; `Lookup("WSM02")` has no entry | Add a sleep-device profile kind or a sibling sleep profile registry; do not classify WSM02 as a WBS/WS scale |
| Firmware pins | `pkg/yow/profile/firmware.go` pins seven scale models; no WSM02 | Add a 6201 stock pin and, only if Route B or update delivery is built, a patched pin |
| Firmware listing | `pkg/withings/model/firmware.go` lists WSM02 6201 and 1531 in `otherFirmware` for admin download only | Promote 6201 to a supported verified entry where the profile requires it; keep 1531 separate |
| Container/patcher | `pkg/yow/patch/legacy.go` understands the four-section layout; default `FlashLimit` is `0x80000`; `pkg/yow/patch/patch.go` gets profiles from `yowprofile.Lookup` | Add profile validation (stack pointer, version trailer/runtime word, radio limits, resources) before `yow-patch` can inspect or build WSM02; the container alone is not a recipe |
| BLE discovery | `pkg/yow/bridge/scale/transport.go` `wppServices` has scale pairs, including WBS12 `00000000-0000-5749-5448-494e47530000`/`00000004-...`. `ScaleCandidate` matches those service UUIDs or a `"body"` name prefix | WSM02's nonzero branch uses the **same service and RX UUID as the WBS12 entry**; discovery must distinguish WSM02 from WBS12 by probe/identity instead of the UUID pair alone. Add the `003f` pair and Sleep name handling |
| Bridge session | `pkg/yow/bridge/scale` models scale sessions, scale slots and scale firmware | WSM02 setup is a sleep setup: `0x010d` session JSON, Sleep settings, different identity/probe fields, WPPS/TLS branch; add a sleep session or a clearly branched device profile |
| Secure BLE | No WPPS/TLS-over-BLE path is implemented in DexaFix's bridge | Support plaintext WPP first; add WPPS/TLS if 6201 hardware or Route A needs `0x098b` |
| Gateway and routing | `pkg/gateway` is HTTP/1.1 only with fixed TLS 1.2, P-256, three ECDHE-ECDSA suites, 128 KiB body cap, 256 connections / 8 per address. `pkg/withings/gateway` routes scale paths | WSM02 uses overlapping paths (`/once`, `/session`, `/v2/measure`, `/v2/*`) with different bodies and query `appname=WSM02`; add WSM02 dispatch without breaking scales. Add a WSM02 TLS profile and measure payload limits |
| Sync protocol | `pkg/withings/{proto,gateway,backend}` implement scale `/once`, `/session`, `/measure`, `measuregrps` and replies | Add a separate pure WSM02 package for forms, session/auth, `maint`, `v2/measure`, `v2/activity`, `v2/event`, `v2/association`, `v2/device` and status replies. Do not reuse the scale `measuregrps` parser |
| Sleep data | `pkg/workers/withings/heart.go` imports `/v2/sleep action=getsummary` into six summary keys (`sleep_hr_*`, `sleep_rr_*`). `pkg/models/series.go` `Series` supports only `ecg` and `hr_intraday`, one scalar sample per point | Add sleep nights, summaries, interval rows with their distinct typed fields, raw payload retention, idempotency and validation; the existing `Series` type cannot carry 19-column interval rows without loss |
| Pages | `pkg/frontend` has a simple sleep-summary chart | Add a WSM02 source label, night list/timeline/summary view and careful presentation of sentinel/untrusted values; keep the Withings cloud summary view separate |
| Firmware delivery | Firmware store and `yow-firmware`/`yow-patch` workers exist; no WSM02 range-serving/update route or `CHKD` framing | If updates are offered, add a range-capable image route and the exact stream framing. Otherwise ensure WSM02 session replies omit `syp.blc`/`syp.sha1` |

## Required workstreams

### 0. Reachability spike: decide Route A or Route B first

This is the first hardware task, because it changes every later
deliverable. It needs a 6201 unit (and a check of any 6251 unit available).

1. **Inventory BLE transport and GATT layout.** Connect with each layout
   from [BLE setup](07-ble-setup.md). Record the advertised name, service
   and characteristic UUIDs, the WPP identity response and whether the
   WPPS characteristic (`00000005-...`) is present. Check SMP pairing and
   the exact CCCD path.
2. **Test stock redirect without a patch.**
   - Establish a WPPS/TLS connection, complete the TLS handshake, and
     send `0x098b` with TLVs `0x09a3` (mode plus `ws`/`wpp`/`domain`),
     `0x09a4` (CA fragments) and `0x0100`. Observe whether the device
     acknowledges, persists setting `0x141`, and uses `<ws>.<domain>` and
     `<wpp>.<domain>` on the next sync and after reboot.
   - Test the session-response route separately: point the device's
     initial names at a local server through DNS (or a proxy) and try the
     candidate `redir=1` extended session and the redirect status values
     `0x125`, `0xdf` or `0xcf` with `domain`, `ws`, `wpp` and `ca`.
     Observe which reply shape is actually accepted.
   - Test the CA: determine whether `ca` is base64 DER, what certificate
     profile and chain fit the 280-byte decoded limit, and whether the
     mat validates the hostname, the origin CA or only the redirected
     CA.
3. **If stock redirect fails, establish the smallest patch.** Test a
   patched image that points at DexaFix (with no update offer), first on
   the bench. Record whether the patch changes the hostname only or also
   URL port, TLS verification and update handling.
4. **Write the result down as fixtures.** Save sanitised BLE, TLS,
   session and HTTP request/reply traces; never commit real secrets,
   Wi-Fi keys, account identifiers or client keys. These fixtures are
   the contract for the parser, gateway and simulator.

**Decision rule.** If stock 6201 completes setup, follows the redirected
host, accepts DexaFix's certificate and syncs across a reboot, implement
Route A and leave the patcher/update recipe for later. Otherwise
implement Route B. In both cases the WSM02 profile, BLE onboarding,
protocol, body storage and UI are required.

### 1. Device profile, model identity and firmware pin

- Add a WSM02 profile that records the product family, model code (`63`),
  bootloader `6`, stock firmware `6201`, GATT layouts, WPP command
  profile and transport capabilities. Keep scale-only fields out of the
  sleep path instead of inventing `HostnameLimit`/export/name patterns
  that mean something else for a scale.
- Pin stock 6201 with its URL, size 914,360 and SHA-256. The image is
  already listed in `pkg/withings/model/firmware.go`; move or duplicate
  its verified metadata into the supported profile only when the profile
  can serve it.
- Keep **1531** (older application, bootloader 4), **6251** (observed
  live in public evidence, bootloader 6) and unknown later images as
  separate compatibility cases. A 6201 recipe or pin must reject a
  different stock hash or bootloader instead of silently accepting it.
- Add a sleep enrolment record, or a versioned extension with a device
  kind, carrying at least MAC, model, firmware, bootloader, chosen GATT
  layout, setup/owner secret reference and redirect/host state. Do not
  reuse scale slots, roster fields or body-composition settings.
- Add a distinct data source for locally synced WSM02 sleep data (or
  explicitly justify reusing an existing source). It must not make the
  existing Withings cloud sleep summary look like local mat data.

### 2. Firmware handling and update path

The stock container is compatible with the legacy inspector, but a
recipe is a separate deliverable and is conditional on Route B or on
offering firmware updates.

- **Container validation.** Confirm header version 6201, bootloader 6,
  section sizes/CRCs, whole-file CRC, application stack pointer
  `0x20010000`, reset vector and application version trailer. Set
  `FlashLimit` explicitly (`0x80000`) and check the runtime version word
  and trailer independently of the container's version field.
- **Patch recipe, only if needed.** Prefer in-place writes and small
  trampolines inside the roughly 9.6 KiB growth headroom. Identify the
  exact host/hostname read and URL construction patch point, and any
  port/path or certificate-verification change. Preserve the bootloader
  and radio sections unless a radio change is explicitly in scope.
  Recompute all section CRCs, headers and the whole-file CRC. Do not
  reuse WBS patch offsets just because the container family matches.
- **Patch output validation.** Add pins for stock and patched size/hash,
  resource list, stack pointer, version offsets, expansion and write
  locations. Refuse unknown stock versions. Verify the patched image
  with inspect and on hardware before treating its hash as a release.
- **Update offers.** Stock sessions can supply `syp.blc` and `syp.sha1`
  and the application will follow them. If DexaFix is not serving
  firmware, omit both fields from session replies. If it is, implement
  the route and digest/framing contract below; otherwise a mat may
  download an unintended image or reboot to first boot.
- **Native update delivery.** The client uses `HEAD` and `GET` with
  Range requests and handles chunks of `0x100` bytes, staging up to
  `0xfa000` bytes. `syp.sha1` is exactly 40 hex characters decoded to a
  20-byte SHA-1 digest. The application and bootloader check digests and
  CRC-32s, not a proven firmware signature. The `CHKD` magic (`CHKD` as
  big-endian `0x43484b44`) appears in the chunked-update code, and the
  public analysis says the complete streamed envelope is unresolved:
  capture a real update response before claiming that serving the flat
  `.bin` over Range is enough.
- **Recovery.** Model `FIRST_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`,
  `UPDATE_BOOT_2` and the normal boot path. A failed download must not
  leave a partially staged image selected. Keep a known-good stock image
  and a recovery procedure for a first-boot unit; no BLE firmware
  recovery command has been established for WSM02.

### 3. BLE onboarding and the DexaFix bridge

The bridge cannot treat WSM02 as a renamed WBS scale.

- **Discovery and collision handling.** Add both GATT layouts:
  - zero branch: base `00000000-5749-5448-003f-000000000000`, service
    `00000020-5749-5448-003f-000000000000`, WPP v3 RX/TX
    `00000024-5749-5448-003f-000000000000`;
  - nonzero branch: base `00000000-0000-5749-5448-494e47530000`, service
    `00000000-0000-5749-5448-494e47530000`, WPP v3 RX/TX
    `00000004-0000-5749-5448-494e47530000`, WPPS
    `00000005-0000-5749-5448-494e47530000`.

  The nonzero pair is the existing WBS12 pair in
  `pkg/yow/bridge/scale/transport.go`. A candidate selected by that UUID
  must be probed as WSM02 or WBS12 and must not enter a scale session on
  the wrong assumption. Also cover Sleep names if advertisements do not
  include the service UUID.
- **Pairing and security.** The 6251 capture needed SMP legacy Just Works
  after an ATT insufficient-authentication error on the CCCD. Support
  bonding in the bridge and record the security mode. Do not assume
  WPPS/TLS is absent (the 6251 capture) or present (the 6201 code has
  it); test both and expose which path was used.
- **Setup sequence.** Implement the Sleep setup contract, not the scale
  call order. The minimum is:
  - probe/identity (`0x0101`) and capture firmware, bootloader, hardware
    and identity fields;
  - connection reason (`0x0111`) and time/time-zone (`0x0503`/`0x0502`);
  - Wi-Fi scan/join (`0x0102`/`0x0103`) with SSID and password never
    logged or stored in plain text;
  - account/owner key installation (`0x0134`) with secret material kept
    sealed and out of logs;
  - session/configuration JSON through `0x010d`; the public 6251 schema
    confirms `mm`, `ps`, `apnea`, `highfreqsync` and `livezcr` alongside
    the user/time/session fields;
  - setup completion (`0x0113`) and disconnect (`0x0110`), with clean
    error handling for unsupported commands (for example `0x0131`
    returned `-3` on 6251).
- **Redirect vs patch setup.** Under Route A, complete the WPPS/TLS
  session and use `0x098b` with its four-byte mode, `0x09a3` host
  strings and `0x09a4` CA fragments. Remember the handler rejects the
  command with `-5` unless WPPS/TLS is in state 2. Under Route B, set
  the patched host/transport and apply the local certificate policy.
- **Enrolment record.** Write a versioned record for the sleep device
  and its setup metadata. Validate it at the api; never trust a record
  from a browser alone.
- **Simulator and tests.** Extend the bridge simulator with a WSM02
  device, both UUID layouts, SMP/security state, plaintext WPP and WPPS
  branches, the setup sequence, redirect acceptance/rejection and
  malformed/oversized TLVs. Test both a 6201 profile and a 6251-shaped
  identity capture; do not make one synthetic trace prove the other.

### 4. WSM02 HTTP sync protocol at the gateway

Add a pure WSM02 protocol package rather than forcing the sleep mat
through `pkg/withings/proto`.

- **Routing and separation.** Paths overlap the scale gateway
  (`/once`, `/session`, `/v2/measure`, other `/v2/*`), so dispatch by
  `appname=WSM02` (the client appends `appname=WSM02&apppfm=device`) or a
  dedicated listener/host. The gateway keeps its no-database/no-key rule,
  own connection/rate budget, Host validation and `yow_secret`/mTLS
  boundary if it reuses the YOW process. The main web/api listeners must
  not accidentally serve WSM02 routes.
- **HTTP framing.** Support HTTP/1.1 Keep-Alive and chunked request
  bodies as sent by the client. Replies must be the firmware's compact
  JSON shape with a numeric `status`; success is `status:0`, not merely
  HTTP 200. Match the response headers/body framing to captured 6201
  sessions. Do not assume the scale's response framing/status codes.
- **Session and identity.** Implement `once` (`action=get`, `action=probe`),
  `session` `action=new` and `action=delete`, the `auth`/`hash`/device/
  firmware fields and optional `final`, `gw_mac`, `httpslink`,
  `hashmethod=sha256`, `withaccids` and `redir` parameters. Record the
  authentication material and hash policy from a capture before
  deciding how a stock mat authenticates; the public SLEEP.md describes a
  64-hex-character SHA-256 session hash. Enforce the bounded session/once
  identifier length (the `0x3223c` path rejects empty and over-31-char
  values).
- **Redirect reply (Route A).** When the session reply must redirect,
  provide `domain`, `ws`, `wpp` and `ca` only in the exact placement and
  status path captured from hardware. Respect the parser limits:
  `domain` at most 31 characters, `ws`/`wpp` at most 23, and CA decoded
  at most 280 bytes. The stock redirect routine is stateful: it checks
  whether the current target is default `BS`, logs `no CA !` when a
  session redirect lacks a CA, and has clear/environment-only paths. Do
  not send redirect fields on every ordinary session until the
  persistence and repeat behaviour are tested.
- **Upload endpoints.** Implement the paths actually used by the
  firmware, with captured reply bodies:
  - `maint?action=store&source=1&type=1...` for the summary;
  - `maint?action=store&source=1&type=4...` for detailed CSV;
  - `v2/measure?action=storewamhf...` for typed `byvasistas` series;
  - `v2/activity` store/update;
  - `v2/event`, `v2/association` and `v2/device?action=getgatewayinfo`
    if the device calls them in the enabled flow.
  An unhandled endpoint must return a well-formed status reply that the
  firmware recognises; a 404 alone may make it retry. Use capture, not
  guesses, for optional endpoints.
- **Payload parsing.** The detailed payload is a 19-column CSV with the
  header in [Network protocol](05-network-protocol.md#detail-csv-maint-type-4).
  Preserve raw values; validate field counts, numeric syntax, signed
  ranges and timestamp bounds. Treat the three tenths columns as scaled
  integers, not binary floats. Keep `sleep_stage`, rewritten stage and
  `still_awake` separate; do not translate stage codes into clinical
  labels without evidence. Parse summary JSON, typed `byvasistas` JSON
  (model 63 and the 11 type IDs) and activity JSON separately; their
  fields are not interchangeable and the type meanings are unresolved.
- **Acknowledgement, idempotency and cursors.** Only reply success after
  durable storage. The mat advances normal/debug cursors only after
  success and may retry for a long time. Make writes idempotent by
  device, night/record start, field set and revision; a retransmitted or
  revised record must update deterministically, not create duplicate
  nights. Model `NINBED`/`NOT_IN_BED` records explicitly. Map `userid` to
  a household member/profile only where the identity is trustworthy;
  keep unknown or unassigned sleep data in the body service under a
  device-bound record until claimed, following the household design.
- **Payload and connection limits.** Measure real summary, CSV, typed
  and activity payload sizes before choosing caps: the gateway default
  of 128 KiB may be exceeded by a long night or debug CSV. Add a
  per-route cap, bounded streaming/read and explicit 413/status handling;
  keep separate rate and daily quotas per device so a retry loop cannot
  starve scale traffic.

### 5. Sleep data model, body service and UI

The six existing `sleep_hr_*`/`sleep_rr_*` summary values imported from
Withings cloud are not enough.

- **Model.** Add a sleep-night domain object (for example `SleepNight`
  with summary, interval rows and raw payload) keyed by user, device,
  source, night start/end and revision. Include stages and durations,
  awake/light/deep/REM totals, latency, wake count, microphone-muted and
  completion state, HR/HRV/RR/snoring/movement/breathing fields, and
  keep summary and detailed interval representations linked but
  distinct. Preserve the original uploaded payload so derived values
  can be recomputed.
- **Time series.** Represent the detailed rows as structured samples,
  not as one generic float series. Each interval carries its own stage,
  rewritten stage, still-awake flag, HR, RR, snoring, gain, pressure,
  MCU temperature, microphone RMS, breathing probability, AHI, HRV
  values, AFib probability, movement and quality fields. Keep missing
  values distinct from zero and from negative sentinels; public evidence
  says the negative meaning is unresolved.
- **Units and validation.** Document units for heart/respiratory rates,
  pressure, temperature and HRV fields before writing them to body
  models. The CSV `%d.%d` fields encode tenths; public evidence confirms
  this for `hr_median`, `rr_median` and `mcu_temp`. Validate the
  record's timestamp, duration and values. Do not present apnea indices
  or AFib probabilities as a diagnosis.
- **Storage and API.** Use the body service and body key. Existing
  `models.Series` supports only `ecg` and `hr_intraday`, one numeric
  sample per point, so add new sleep types or an explicit extension
  rather than forcing 19 fields into it. Add SQLite/PostgreSQL migrations
  in both sets, body API DTO/client routes with signed user/device
  scopes, retention and deletion, export, and the repository's boundary
  and 100% coverage rules. Follow the household consent rules for
  owners viewing or moving another member's sleep data.
- **Idempotency and attribution.** A resend or revised night replaces or
  merges deterministically. An unassigned or ambiguous `userid` record
  must not be silently lost or attributed to a random person. The
  public sample shows one user object; two-sleeper/bed-side attribution
  is not established and needs a product decision after capture.
- **UI.** Add a sleep source label and a night view with summary,
  duration/stage timeline and expandable quality/raw fields. Show
  unknown/sentinel values explicitly, not as zero or a clinical result.
  Keep the existing Withings cloud summary page working unchanged.

### 6. TLS, security, deployment and compatibility

- **TLS profile.** `pkg/gateway.TLSConfig` is fixed to TLS 1.2,
  P-256, three ECDHE-ECDSA AEAD suites, ALPN `http/1.1`, no tickets and
  no renegotiation. The 6201 image has picotls with TLS 1.3 handshake
  code, an Ed25519 client-certificate helper and verification
  diagnostics. Public OpenThings claims a TLS 1.3 ChaCha20-Poly1305/X25519
  path; no live 6201 handshake was recorded here. Capture the real
  ClientHello and negotiated parameters, then add a WSM02 TLS profile or
  a separate listener; do not change the scale profile and do not
  weaken certificate checks by default.
- **Certificate path.** The session redirect supplies a root CA (up to
  280 decoded bytes), and code has `[verify_cert] redir CA`, `origin CA`
  and `rootca only CA` diagnostics. Determine the required certificate
  type, chain length, key type and hostname/SAN rules from a hardware
  test. If a client certificate is needed, its private key belongs in
  the device/setup secret model, not in logs or plain database columns.
- **Secrets.** Setup/account secrets, Wi-Fi passwords and client keys
  are sealed and never logged. The gateway holds no database or
  encryption key; the api re-authorises every device request and does
  not trust `userid`, session ids or timestamps as ownership. Rate limits
  cover login, session creation, each upload path, per-device daily data
  and range requests. Audit device enrolment, redirect changes,
  firmware updates, uploads and owner moves.
- **Firmware update safety.** Store images by SHA-256, check size/hash
  before serving, allow only configured/image-store URLs rather than
  arbitrary remote fetches, and keep the stock SHA-1/CRC limitations
  explicit. Serve only after the image and update framing were tested on
  a real mat; never advertise a patched image from a stock mat's session
  until the update contract is proven.
- **Deployment.** Add new listener/route settings through the admin UI
  where runtime-configurable; flags only for boot-critical listen
  addresses and secret files. If a new process or listener is added,
  give it its own network/secret boundary and limits consistent with the
  YOW gateway. The public hub's ports 8445/8085 or UDP 8446 are not
  requirements until the HTTP contract and hardware path are tested;
  443/80 with hostname redirect may suffice, and a non-standard port
  must prove it is accepted by the firmware's URL parser.
- **Compatibility.** Do not change existing scale routes, TLS settings,
  Withings cloud sleep import or YOW firmware behavior. Test 6201 BL6
  and, if available, 6251 BL6 separately. Do not promise 1531 BL4,
  bootloaders other than 6, newer hardware, or the secondary public
  claims without tests. Resolve the WBS12 UUID collision before adding
  WSM02 to `wppServices`.

## Suggested delivery order

The first phase is deliberately a reachability spike, not a recipe or
parser built on an untested assumption.

| Phase | Work | Done when |
| --- | --- | --- |
| 0. Capture and route choice | Capture 6201 (and any 6251) BLE, TLS, redirect, session and upload traffic; test both integration routes; sanitise fixtures | A signed-off decision records Route A or B, both GATT layouts, actual TLS profile, redirect/CA format, update framing status and exact request/reply contract |
| 1. Profile, pins and sleep schema | Add WSM02 profile, stock pin, sleep enrolment record, pure protocol types and body sleep model/API design; add contract tests from fixtures | Profile and schema are reviewed; stock 6201 is pinned; pure parser/simulator parses captured summary, CSV, typed and activity payloads without hardware |
| 2. BLE onboarding | Discovery collision fix, SMP bonding, plain WPP and WPPS/TLS path as required, Sleep setup sequence, redirect/CA or patched host provisioning, enrolment, simulator | Simulated and real bridge complete setup on 6201 BL6; no secret/SSID/key appears in logs; 6251 differences documented |
| 3. Gateway and sync | WSM02 dispatch and listener/route boundary, session/auth, reply framing, redirect reply if Route A, upload endpoints, durable idempotent storage, attribution, limits and quotas | A simulated WSM02 session uploads a summary, detail rows, typed series and activity; retries/reboots create no duplicates; payload size and TLS tests pass |
| 4. Body storage, API and UI | Sleep night/interval storage, body API, pages, owner/assignment behavior, retention/export, source label, sentinel-aware display | A full night survives retry, duplicate and revised upload and appears correctly on the sleep page; old scale/Withings pages unaffected |
| 5. Firmware route, hardening and hardware acceptance | Route B recipe/patch if needed; HTTP HEAD/GET/Range and CHKD framing if updates offered; TLS profile, limits, audit, split-mode/boundary tests, docs | Real BL6 6201 completes the matrix: setup, reboot, upload, update/no-update, recovery, and no regression on 6251 or scales; docs state tested limits and remaining unknowns |

The existing Withings cloud worker's `getsummary` sleep import remains a
partial path only; it does not provide local WSM02 sync, detailed stages
or sleep interval storage and must not be counted as WSM02 support.

## Open questions and experiments that block implementation

These are ordered by their effect on the architecture:

1. **Initial contact:** can a stock 6201 reach a local server for its
   first session through DNS + an accepted certificate, or must setup use
   WPPS/TLS `0x098b`, or is a firmware patch required?
2. **Redirect contract:** which session response status/mode
   (`0x125`, `0xdf`, `0xcf`), JSON nesting and `redir=1` query make the
   stock redirect routine persist a local host? What is the exact CA
   encoding/format and why is the decoded limit 280 bytes? Does the
   redirect survive reboot and how is it cleared?
3. **WPPS/TLS:** which 6201 retail layout exposes WPPS, what TLS version,
   cipher, curve, certificate and verification path does it negotiate,
   and does the 6201 use a client certificate? The 6251 capture used
   plain WPP without TLS; that cannot be extrapolated to 6201.
4. **WPP bootstrap:** what four-byte mode belongs in TLV `0x09a3`, how
   are CA fragments formatted and spread over `0x09a4`, and what does
   the default-target/`+0x5a8` gate require on real hardware?
5. **Firmware update wire format:** what exact HTTP response and body
   framing does the `CHKD`/`0x100`-byte chunk parser consume, what bytes
   does `syp.sha1` digest, and does a flat `.bin` over Range work? What
   is the bootloader's complete acceptance rule and recovery behavior on
   a failed update?
6. **Device identity and discovery:** how are WSM02 advertisements named,
   and how should the bridge distinguish its nonzero UUID pair from
   WBS12 without starting the wrong session?
7. **Sync endpoints and status codes:** which of `session`, `once`,
   `maint`, `v2/measure`, `v2/activity`, `v2/event`, `v2/association`
   and `v2/device` does 6201 call in the normal flow, what exact JSON
   `status` and body does each expect, and which errors are transient vs
   record-deleting?
8. **Batching and attribution:** what are the real maximum upload sizes,
   how do cursors/retries behave after partial failure, and how are
   `NINBED`, unused bed sides and multiple people represented by
   `userid`?
9. **Typed series:** what do the 11 `byvasistas` type IDs and the two
   row templates mean, and how do they relate to the CSV and summary?
10. **Units and sentinels:** what are the complete stage-code, signed
    sentinel, HRV/AFib/apnea and MCU-temperature encodings, and which
    values are account/region-gated?
11. **TLS and certificate limits:** what certificate chain/key type and
    hostname checks does 6201 accept for a custom CA, and how do native
    service HTTPS and WPPS TLS differ?
12. **Scope:** is the 60-second interval series enough for a first
    release, or must `0x0808`/`0x080b` live commands and the public
    UDP 8446 live channel also be supported? These are separate from
    nightly HTTP sync.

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
  `pkg/withings/model`, `pkg/withings/proto`, `pkg/withings/backend`,
  `pkg/workers/withings/heart.go`, `pkg/models/series.go`,
  `pkg/backend/body`, `pkg/frontend`.

## Status and evidence limits

This is a firmware-analysis requirements page. It uses static 6201
evidence, the public 6251 live capture and SLEEP.md analysis, secondary
OpenThings claims, and the current DexaFix code. It does not establish
that a stock 6201 boots to a local server, accepts a particular TLS
configuration, exposes WPPS on a retail unit, accepts a redirect CA,
supports a particular BLE layout, or uploads a full night to DexaFix.
Those require the phase 0 captures and phase 5 hardware acceptance tests.
