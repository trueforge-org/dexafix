# DexaFix support for WSM02 6201: requirements and gaps

This page records what would be needed for DexaFix to support the
**WSM02 Sleep / Sleep Analyzer on stock firmware 6201**. It is a
requirements analysis, not an implementation plan or a hardware test.

The image analysed is [`wsm02_6201_stock.bin`](wsm02_6201_stock.bin):

- 914,360 bytes
- SHA-256 `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3`
- legacy four-section container; application version 6201, bootloader 6
- all seven CRC-32 checks in the container structure match

Evidence labels used below:

- **6201 image**: observed in the local reverse-engineering material in
  this folder (`01`–`09`, `functions.md`, `strings.md` and `decompiled/`).
- **Public 6251 evidence**: the [Withings BLE protocol study's
  SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md) and the
  public [nphil/openthings](https://github.com/nphil/openthings) project
  summarised in
  [the Withings-devices plan](../../../../developer/21-more-withings-devices-plan.md#wsm02-sleep--sleep-analyzer).
  Some captures are from firmware 6251, not 6201. They are useful for
  protocol shape, but are not proof of every 6201 detail.
- **Current DexaFix code**: the Go packages named in the tables below.

## Bottom line

The WSM02 is **not another scale profile**. It has a pressure sensor and a
sleep record pipeline, a different BLE setup flow, a different Wi-Fi upload
contract, and sleep-specific data. Treating it as a WBS model and adding one
more `models.ts`-style entry would leave three pieces missing:

1. the BLE onboarding and sleep-device profile;
2. the WSM02 cloud-sync protocol and its acknowledgements;
3. a sleep data model, body storage and pages.

The existing legacy-container inspector, firmware store, gateway skeleton,
secrets/mTLS isolation, households, and test/simulator patterns are reusable.
The existing scale protocol, bridge model registry and `sleep_hr_*` summary
import are not sufficient.

No device was contacted and no firmware was executed for this analysis.

## What the 6201 image establishes

| Area | Finding | Evidence |
| --- | --- | --- |
| Product | Under-mattress pressure sensor, converting pressure to mmHg; no load-cell, weight or body-composition pipeline | [Measurement and power](08-measurement-display-power.md) |
| Firmware | FreeRTOS, lwIP, WICED/WWD Wi-Fi, picotls TLS, and Withings WsLib cloud-sync code | [Architecture](03-architecture.md) |
| Cloud host | Hostname template `wsm02-bs%s.withings.net` | [Network protocol](05-network-protocol.md) |
| Record paths | `maint?action=store&source=1&type=1` formats a sleep summary; `type=4` formats detailed CSV rows; `v2/measure?action=storewamhf` has a typed time-series path; `v2/activity` has another formatter | [Network protocol](05-network-protocol.md) |
| Attribution | `storewamhf` sends `sessionid`, `userid` and `measuregrps`; the upload iterator distinguishes normal records from `NINBED` records | [Network protocol](05-network-protocol.md), strings |
| BLE setup | Two possible GATT layouts are built into the application: one has a model-specific WPP pair, the other separate WPP and WPPS characteristics; WPP command names cover Wi-Fi/account/owner setup, reboot and factory reset | [BLE setup](07-ble-setup.md), [strings](strings.md) |
| TLS | picotls and an Ed25519 client-certificate initializer are present; certificate-verification strings exist; exact trust policy and negotiated parameters were not observed | [TLS](06-tls.md) |
| Update | Application has a chunked update handler and HTTP `HEAD`/GET range request templates; it verifies a 20-byte digest before recording a boot mode; bootloader has first-boot, gold-recovery and two update-boot states with CRC checks | [Boot and update](04-boot-and-update.md), decompiled `0x29380` and `0x2916c` |
| Limit | Application occupies 498,260 bytes; the bootloader's region ends at `0x80000`, leaving about 9.6 KiB for growth | [Memory and reset](02-memory-and-boot.md) |

The public evidence adds useful conclusions, marked as **public 6251
evidence** rather than 6201 proof:

- SLEEP.md records a 6251 setup trace using plaintext WPP over a
  link-encrypted BLE connection (SMP Just Works), without WPPS/TLS;
- SLEEP.md's timestamp-aligned export analysis reports 60-second intervals
  for heart rate, respiration, sleep state and derived fields; that mapping
  is a semantic correlation, not proof of the upload byte layout;
- the public OpenThings documentation reports a local hub reached over
  HTTPS 8445 and HTTP 8085 and a TLS 1.3 ChaCha20-Poly1305/X25519 path
  (not vendored in this repository).

The same public work reports that the WSM02 has two BLE variants and that
only bootloader 6 is live-tested. This matches the uncertainty in
[BLE setup](07-ble-setup.md); DexaFix must test both variants rather than
assume one.

## Current DexaFix gaps

| Component | Current code | Gap for WSM02 6201 |
| --- | --- | --- |
| Model registry | `pkg/yow/profile/profile.go` has only the scale families; `Lookup`/`Profiles` have no WSM02 | Either add a sleep-device profile kind or add a sibling sleep profile registry; do not silently classify WSM02 as a scale |
| Firmware pins | `pkg/yow/profile/firmware.go` pins seven scale models; no WSM02 | Add a 6201 stock pin and, after a recipe exists, a patched pin |
| Firmware listing | `pkg/withings/model/firmware.go` lists WSM02 6201 in `otherFirmware` for admin download only | Promote 6201 to a supported, verified firmware entry; keep 1531 separate |
| Container | `pkg/yow/patch/legacy.go` understands the legacy four-section layout | WSM02 needs a recipe, profile validation (`FlashLimit`, stack pointer, runtime version offset, resources) and a tested patched output |
| Patcher registry | `pkg/yow/patch/patch.go` gets a profile from `yowprofile.Lookup` | Add the profile before `yow-patch` can inspect or build WSM02 images |
| Bridge transport | `pkg/yow/bridge/scale/transport.go` `wppServices` has only the scale service pairs; `ScaleCandidate` knows scale advertisements | Add WSM02 GATT UUIDs and both layout branches, plus a sleep-device candidate path |
| Bridge session | `pkg/yow/bridge/scale` models only WBS/WS models; probe, identity, set-server, Wi-Fi, time, firmware install are scale-shaped | Add WSM02 setup commands or a separate sleep session package; WSM02 setup is not a scale session |
| Secure BLE | Existing bridge WPP path has no WPPS/TLS-over-BLE path | Support the plain WPP variant first; add WPPS or a documented fallback for units that use the other layout |
| Gateway | `pkg/gateway` is HTTP/1.1 only; TLS is fixed to TLS 1.2, P-256 and three ECDHE-ECDSA suites; body cap 128 KiB | WSM02 needs its own TLS profile and route/payload sizing; no UDP listener exists |
| Sync protocol | `pkg/withings/{proto,gateway,backend}` implement the scale `/once`, `/session`, `/measure` protocol and `measuregrps` parser | Add WSM02 session/authentication, `maint` summary/detail upload, `v2/measure`/`v2/activity` handling and WSM02 reply/ACK semantics |
| Sleep data | `pkg/workers/withings/heart.go` imports only `/v2/sleep action=getsummary`; `pkg/models/measuretypes.go` has six `sleep_*` summary keys | Add nights, stage time series, raw detail, units/validation and storage in the body service |
| Pages | `pkg/frontend` has a sleep summary chart and a sleep measurement section | Add a WSM02 sleep-night view, timeline/series display, source and attribution |
| Firmware delivery | The firmware store can hold images and the `yow-firmware`/`yow-patch` workers exist | WSM02 update requires HTTP range delivery in addition to BLE setup; no WSM02 range-serving route is identified today |

## Required workstreams

### 1. Device profile and firmware pin

- Add a WSM02 profile with product identity (`WSM02`, model ID 63 where the
  Withings API name is relevant), bootloader expectation 6, and transport
  `BLE`.
- Pin stock 6201: URL, size and SHA-256. The image is already listed in
  `pkg/withings/model/firmware.go`, but not in the recipe-backed pins.
- Keep 1531 and later builds (6251 was observed publicly) as separate
  compatibility cases. A 6201 recipe must not silently accept a different
  stock hash or bootloader 8 firmware.
- Decide whether the profile belongs in a generic device registry or a new
  `pkg/withings/sleep` tree. The scale `Profile` contains scale-only fields
  such as `HostnameLimit`, `ExportFormat` and scale name patterns; a sleep
  profile should record the WSM02 equivalent explicitly rather than
  inventing scale values.
- Add the profile to `yowprofile.Lookup` (or the new sleep registry) before
  `recipe.Parse`, `patch.Inspect` and `patch.Apply` can accept WSM02.

### 2. Firmware container, patch and update path

The stock image is a legacy four-section container:

- header size, flag, version 6201, application start/size/CRC, radio
  duplications, header CRC and section-table CRC all validate;
- application is Cortex-M code at `0x4000` with stack pointer `0x20010000`
  and reset vector `0xDE9C`;
- Wi-Fi, Bluetooth and bootloader sections follow the application;
- the last four bytes of the file are a whole-file CRC-32.

Required work:

1. **Recipe discovery.** Locate stable 6201 patch points for an
   owner-configurable server host/transport and for the TLS/certificate
   policy. The hostname template is visible (`wsm02-bs%s.withings.net`),
   but the read/write path, storage record and serialization format for a
   changed host are not yet documented. Do not reuse WBS patch offsets
   merely because the container family is the same.
2. **Same-or-smaller patch.** Only about 9.6 KiB of application space is
   free. Prefer in-place byte writes and small trampolines over an
   expansion-based patch, or justify the expansion against the exact
   `FlashLimit`.
3. **Preserve all sections.** Keep bootloader 6 and the Wi-Fi/Bluetooth
   radio sections unchanged unless a radio change is explicitly in scope.
   Recompute application version, section CRCs, header CRCs and the
   whole-file CRC; verify the application's own version word/trailer.
4. **Recipe and pins.** Add a WSM02 recipe with stock/output size and
   hashes, resources, stack pointer, runtime version offset, expansion and
   write locations. A generic model entry is not enough: `yow-patch` must
   recognize the model and cleanly refuse unknown stock versions.
5. **Update acceptance.** Public evidence identifies a SHA-1-style 20-byte
   digest check in the application's chunked update path and a CRC-based
   bootloader install. Do not assume the complete image is signed or that
   every integrity check has been identified. Test a byte-identical stock
   image and a built image on a BL6 unit before pinning the output.
6. **Vendor update suppression or ownership.** The stock path can accept a
   firmware checksum and URL from the service. Either serve the update
   endpoint from DexaFix or make the patched image ignore the stock offer;
   otherwise a mat may replace the local firmware with Withings' image.
7. **Image delivery.** The 6201 code contains `HEAD` and `GET` requests and
   `Range: bytes=...` templates, a chunked update state machine and retry
   logging. DexaFix needs a firmware route that supports `HEAD`, `GET`,
   byte ranges, `Content-Length`, retries and a stable URL/token for the
   device. The existing firmware store can hold the bytes; a range-serving
   route and update metadata contract are new.
8. **Recovery and failure modes.** Model bootloader state `FIRST_BOOT`,
   `GOLD_BOOT`, `UPDATE_BOOT_1` and `UPDATE_BOOT_2`; a failed download must
   not leave the device booting a partial image. Keep a known-good stock
   and patched image available and document how a recovery/first-boot unit
   is enrolled. No confirmed BLE recovery command exists in the current
   6201 analysis.

The legacy inspector's default `FlashLimit` (0x80000) is consistent with
the WSM02 address map, but the recipe must set it explicitly and check the
application's version trailer and its own runtime version word; these are
not interchangeable with the container's `detail` field.

### 3. BLE onboarding and the DexaFix bridge

The bridge cannot treat WSM02 as a `WBSxx` device with a renamed model.

- **Discovery.** Add both GATT layouts from
  [BLE setup](07-ble-setup.md):
  - zero branch: base
    `00000000-5749-5448-003f-000000000000`, service `00000020-...`,
    WPP v3 RX/TX `00000024-...`;
  - nonzero branch: base
    `00000000-0000-5749-5448-494e47530000`, service `00000000-...`,
    WPP v3 RX/TX `00000004-...`, WPPS `00000005-...`.
  A single BLE advertisement may use only one; the bridge must detect the
  layout after connecting and record which one was used.
- **Pairing and security.** Public 6251 evidence shows an initial CCCD
  authentication failure followed by SMP pairing (Just Works on that unit)
  before plaintext WPP setup. Add bonding/SMP handling and do not assume
  that every WSM02 uses WPPS/TLS. The WPPS path is present in 6201 code but
  has not been exercised in the local material; support it as a separate
  transport branch if hardware shows it is active.
- **WPP setup sequence.** The setup contract is WSM-specific, not the
  scale call sequence. At minimum it must cover:
  - probe/identity (`WPP_CMD_PROBE`, identity response with firmware
    version);
  - time/time-zone (`WPP_CMD_*` time exchange);
  - Wi-Fi scan/join using the existing Wi-Fi credential flow, with the
    password sealed and never logged;
  - WSM general settings or equivalent (`WPP_CMD_WSM_GENERAL_SETTINGS`),
    account/owner host/secret, gateway address, bootstrap and redirect
    settings as appropriate;
  - setup completion and disconnect.
  The 6251 capture gives a candidate 43-frame sequence; every command must
  be checked against 6201 and the bridge's WPP payload limits.
- **Enrolment.** The existing `YOW-BLE-device-v1` record is scale-shaped.
  Add a sleep-device record or extend the enrolment contract with a device
  kind, firmware 6201, bootloader 6, MAC, setup secret and the chosen GATT
  layout. Do not reuse scale slots, roster or body-composition fields.
- **Firmware install path.** Public onboarding describes staging the image
  on a hub and the mat downloading it on a later check-in; the 6201 BLE
  material does not establish a BLE firmware-transfer command. The bridge
  should provision the host/Wi-Fi/time and allow an HTTP range download;
  a BLE OTA path is a separate, unverified requirement.
- **Simulator and tests.** Extend the bridge simulator with a WSM02 BLE
  device, both UUID layouts and the setup state machine. Test the 6201
  and 6251/BL6 profiles, not just one synthetic capture.

### 4. Sync protocol at the DexaFix gateway

The WSM02 cloud protocol is WsLib-like but is not the scale protocol. Add a
separate parser/session package rather than forcing it through
`pkg/withings/proto`.

- **Host and routing.** A patched WSM02 must be pointed at the DexaFix host.
  The stock hostname is `wsm02-bs%s.withings.net`; the substituted value
  and the exact URL/port are not documented for a local server. Decide the
  WSM02 URL scheme (the public local hub used HTTPS 8445 and HTTP 8085) and
  the path/port mapping. DexaFix's scale gateway only binds two listeners;
  either reuse the YOW listener with WSM02 routes or add a dedicated
  listener, but keep the same no-database gateway boundary.
- **Session and authentication.** Implement the WSM02 `session` create/delete
  and authentication form, device identity and firmware fields. Do not
  assume the scale's `/once` plus `/session action=new` SHA-256 flow is
  identical. Parse and validate the 6201 form fields, session lifetime,
  replay behavior, and the 30-character session-id limit reported by the
  6251 capture.
- **Upload endpoints.** Implement at least:
  - `maint?action=store&source=1&type=1...` for the summary;
  - `maint?action=store&source=1&type=4...` for detailed rows;
  - `v2/measure?action=storewamhf...` for typed measurement groups only if
    the WSM02 payload format is understood; do not reuse the scale
    `measuregrps` parser without a separate schema;
  - `v2/activity` and event/session endpoints that the device actually calls
    in the captured flow.
  Capture the exact response bytes the device expects. A `200` is not
  enough if the firmware checks a body/status that controls local record
  deletion and retry.
- **Acknowledgement and retention.** The firmware has separate last-sent
  timestamps for normal and debug records, retries and local-bank cleanup
  rules. The server must acknowledge only after durable storage and must be
  idempotent by device, night/record identity and revision. A re-upload of
  a revised night must replace or merge according to the WSM02 semantics,
  not blindly append.
- **Sizes and timing.** The gateway's current 128 KiB body cap may be too
  small for a detailed night upload, especially with a time series or CSV.
  Measure a real payload first and set a per-route cap, then test replay and
  retry under the gateway's connection/rate limits.
- **Attribution.** `userid` in `storewamhf` and bed/person/room settings in
  the setup data suggest a two-sleeper mat. Define how each side maps to a
  household member or profile, what happens for `NINBED`/unassigned
  records, and whether an owner can reassign a night. This has not been
  proven for 6201; it is a protocol and product decision, not a scale slot
  reuse.
- **Time and status.** Sleep records carry timestamps and periods outside
  bed; validate trusted time, timezone and untrusted-clock cases using the
  existing device-attribution principles. Do not silently drop a record the
  device will retry forever; return a defined status and store an
  explicitly unattributed record where appropriate.

### 5. Sleep data model, body service and UI

Existing sleep support is only one `Measurement` per night with six values
(`pkg/workers/withings/heart.go`, `pkg/models/measuretypes.go`):

- `sleep_hr_average_bpm`, `sleep_hr_min_bpm`, `sleep_hr_max_bpm`;
- `sleep_rr_average`, `sleep_rr_min`, `sleep_rr_max`.

WSM02 needs a sleep domain object, not just more measurement keys.

- **Model.** A `SleepNight`/`SleepSeries` (or equivalent) keyed by user,
  device, night start/end, source and revision; include sleep stage,
  awake/light/deep/REM durations, sleep latency, wake count and score where
  present; keep summary and detailed rows linked; store raw upload payload
  so derived values can be recomputed.
- **Time series.** Support 60-second intervals (the public 6251 analysis
  aligns arrays to 60-second steps) with stage codes, heart-rate median,
  respiration median, movement, snoring, HRV fields, apnea/hypopnea index
  and breathing-event probability. Treat negative AHI/event values and
  missing/quality codes as explicit invalid or unknown values, not as zero
  or a clinical diagnosis.
- **Units.** Raw pressure, heart/respiration, snoring and HRV fields need
  documented units and validation ranges before entering `pkg/models`.
  Do not infer clinical thresholds or replace the raw code with a guessed
  stage label.
- **Storage and key handling.** Store in the body service, encrypted with
  the body key, behind a new body API type/series scope if needed. Keep
  attribution and raw payload non-plaintext where the existing body rules
  require it. Add migration parity, retention/deletion, export and the same
  100% coverage/boundary-test rules as other body data.
- **Import/update semantics.** A device resend or a revised night must be
  idempotent and deterministic; a one-night import must not create
  duplicate nights or overwrite a different source silently.
- **UI.** Extend the sleep page with a night list, source label and
  timeline/series view; do not present sleep stages or apnea indices as a
  medical diagnosis. Existing `sleep_hr_*`/`sleep_rr_*` summary pages can
  remain for Withings cloud imports.

### 6. Transport, TLS and deployment

- The current `pkg/gateway.TLSConfig` is fixed to TLS 1.2, P-256 and three
  ECDHE-ECDSA suites. Public OpenThings documentation reports TLS 1.3 with
  X25519 and ChaCha20-Poly1305 against a local hub. The 6201 image contains picotls,
  certificate-request/verification code and an Ed25519 client-certificate
  initializer. Therefore:
  - verify the exact TLS versions, curves, signature schemes and ciphers
    6201 offers and accepts;
  - add a WSM02 TLS profile or a separate listener instead of changing the
    scale profile that existing WSM02/WBS devices depend on;
  - decide whether a client certificate is required by the patched 6201,
    and how the server presents/validates its own certificate;
  - if the patch makes the WSM02 accept a local certificate or skips
    verification, state the security trade-off exactly as for YOW scales.
- Public local-hub traffic also mentions UDP 8446 live calibration.
  Cloud sleep sync does not require it. If live calibration is in scope,
  add a UDP listener/service and its own limits; the existing gateway has
  no UDP path.
- Keep the existing process boundaries: the gateway holds no database or
  encryption key, the api makes no outgoing calls, and workers perform
  firmware downloads. A new WSM02 listener must get its own secret/mTLS
  route or reuse the YOW door with explicit route checks.
- Update `deploy/` and admin docs only after the listener, ports and TLS
  requirements are tested. Do not assume port 443/80 is sufficient; the
  local reference uses configurable 8445/8085.

### 7. Security, limits and compatibility

- Keep the device setup secret, Wi-Fi password and any account/owner secret
  sealed at rest and out of logs, following the existing YOW bridge/relay
  patterns. The 6201 firmware includes account-secret and gateway-MAC
  setup commands; do not log their values.
- Limit session creation, upload frequency, per-device stored bytes,
  detailed series size, retry loops and range requests. Sleep uploads can
  be larger and more frequent than one scale weigh-in; the device may
  retry until it gets the expected acknowledgement.
- Validate every form/CSV/JSON field at the boundary; the WSM02 parser
  should be pure and fuzz-tested. Do not trust `userid`, timestamps,
  lengths or record counts as ownership or authorization.
- Preserve stock compatibility and clearly version deviations. A 6251/BL6
  unit and a 6201/BL6 unit must be tested separately; do not promise 1531,
  Sleep Rx, bootloader 8, or a different hardware revision without a test.
- Keep the current `otherFirmware` download entry for 6201 until the recipe
  and pins replace it; do not remove the stock URL or hash.

## Suggested delivery order

The order minimizes unknown hardware assumptions before code is pinned.

| Phase | Work | Done when |
| --- | --- | --- |
| 0. Capture and contract | Obtain 6201 and 6251/BL6 units; capture BLE onboarding, TLS handshake, session create/delete and one full night upload; record exact response bytes and sizes | Fixtures and protocol notes describe the real request/reply contract; TLS and both GATT layouts are known |
| 1. Profile and image recipe | Add WSM02 profile, stock pin, recipe and legacy-container validation; identify patch points and build a repeatable patched image | Stock and patched hashes/sizes pinned; image validates and refuses wrong version/BL; no hardware claim until phase 5 |
| 2. Firmware delivery | Firmware-store entry, HTTP `HEAD`/`GET`/range route, update metadata, retries and recovery rules | A test client can download the image with ranges and resumes; bootloader/CRC rules are documented |
| 3. BLE onboarding | WSM02 GATT layouts, SMP/WPP setup, Wi-Fi/time/host/owner settings, sleep enrolment record and simulator | Simulated and real bridge complete setup on 6201 and 6251/BL6 units |
| 4. Sync and storage | WSM02 session/auth, `maint` summary/detail, `v2/*` endpoints, parsers, sleep night/series body storage, attribution and pages | One night survives retry/reboot/duplicate upload and appears on the sleep page; no raw secret in logs |
| 5. Hardening and acceptance | TLS profile, caps/quotas/audit, split-mode and boundary tests, hardware update/recovery matrix, docs | Requirements tested on real BL6 hardware; documented limits and known deviations |

The existing Withings cloud worker's `getsummary` sleep import is useful as
a **partial** path today, but it does not cover stages, detailed series or
local firmware sync and should not be counted as WSM02 6201 support.

## Open questions that block implementation

1. Which of the two BLE GATT layouts is used by retail 6201 units, and does
   either require WPPS/TLS after pairing?
2. What exact TLS configuration and certificate/trust policy does 6201
   accept when pointed at a non-Withings host? Does any valid unit have
   bootloader 8 or a newer application such as 6251?
3. What are the exact WSM02 session, `maint`, `v2/measure` and `v2/activity`
   request/reply contracts, including the ACK that causes local record
   deletion?
4. Where is the server host stored or read in 6201, and what is the
   smallest reliable patch that makes it owner-configurable without
   exceeding the ~9.6 KiB application growth limit?
5. Is firmware installed over BLE, over an HTTP range download after BLE
   provisioning, or both? What is the exact digest algorithm/expected
   length and the bootloader's acceptance rule for a patched image?
6. How are the two bed sides assigned to users, and how are `NINBED` and
   ambiguous records attributed?
7. What are the units, scale factors and invalid-value encodings for the
   detailed sleep, HRV, snoring and apnea fields?
8. Is the public UDP 8446 live channel required for the first supported
   version, or is nightly HTTP sync enough?

## References

- [6201 container map](01-container.md)
- [Memory and reset](02-memory-and-boot.md)
- [Architecture](03-architecture.md)
- [Boot and updates](04-boot-and-update.md)
- [Network protocol](05-network-protocol.md)
- [TLS and binary tables](06-tls.md)
- [BLE setup and WPP](07-ble-setup.md)
- [Measurement and power](08-measurement-display-power.md)
- [Radio images](09-wifi-bluetooth-coprocessors.md)
- [Withings-devices plan: WSM02](../../../../developer/21-more-withings-devices-plan.md#wsm02-sleep--sleep-analyzer)
- [Withings BLE protocol study: SLEEP.md](../../../withings-ble-protocol-study/docs/SLEEP.md)
- Current code: `pkg/yow/profile`, `pkg/yow/patch`, `pkg/yow/recipe`, `pkg/yow/bridge/scale`, `pkg/gateway`, `pkg/withings/model`, `pkg/withings/proto`, `pkg/withings/backend`, `pkg/workers/withings/heart.go`, `pkg/backend/body`, `pkg/frontend`.

## Status and evidence limits

This is a firmware-analysis requirements page. It uses static 6201
evidence, public 6251 and OpenThings-derived observations, and current
DexaFix code. It does not establish that a 6201 unit boots a patched image,
accepts a particular TLS configuration, supports a particular BLE GATT
layout, or uploads to a local server. Those require the phase 0 captures
and phase 5 hardware acceptance tests above.
