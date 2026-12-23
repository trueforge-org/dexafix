# Plan: more Withings devices with Wi-Fi

Status: **proposal, not implemented**. This page plans how DexaFix and [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh)
(YOW) could add support for Withings Wi-Fi devices beyond the seven scale models already covered by
[the YOW design](12-yow-design.md) and listed as "Done" in [the feature-parity tables](17-yow-feature-parity.md#supported-models):
sleep trackers (Sleep, Sleep Analyzer, Sleep Rx) first, since the user asked about them by name, and
blood pressure monitors and the newer scales as the other Wi-Fi families. It only plans; it changes no
code. "YOW" below means the upstream project read for this page at commit
`d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5` (`tomanthony/YourOwnWeigh`); "our server" or "DexaFix" means
this repository.

## 1. Every Withings product with Wi-Fi

No single official page lists every Withings model code. The table below combines three kinds of
source, each marked:

- **FCC**: the grantee-code listing for Withings SA, code `XNA` ([fccid.io/XNA](https://fccid.io/xna)), which gives a
  model code, a filing date and a short description, but never says which radios a device has.
- **Product/support pages**: Withings' own marketing and support pages, and third-party reviews that
  quote the spec sheet. These are the only confirmation of Wi-Fi (the FCC listing alone is not,
  because a filing can cover Bluetooth, Wi-Fi or both; Withings does not publish RF exhibits in a way
  this research reached).
  Note: the FCC ID uses the grantee code `XNA` for Withings' own filings; `2ABPQ` (ZHC Limited, Cambridge, UK) is a contract
  manufacturer and did not have a useful Withings-specific listing.
- **`device.report`/community databases and reverse-engineering projects**: `device.report`, YOW's own
  `README.md`/`firmware/README.md`, and [nphil/openthings](https://github.com/nphil/openthings) (a
  from-scratch, YOW-adjacent reverse-engineering project for the Sleep mat).

Model codes are never invented: a row with no code says so. Withings' Wi-Fi scale family runs `WBS..`,
blood pressure monitors `WPM..`, sleep mats `WSM..`, and a few one-off codes (`WS-30`, `WS-40`,
`WS-50`, pre-`WBS` naming; `SCT..` thermometers; `WBP..`, `WPA..`, `WUP..` for the rest). **Do not read
a model/API number as confirmation of a feature**: Withings reused `model_id` 5 and 13 for the same
Body+ scale on different firmware (`docs/developer/09-withings-api-notes.md` "A measure group"), so the
API number is a hint, not a proof.

### Scales

| Marketing name | Model code | FCC ID | Connectivity | API `model`/`model_id` | Measures | YOW support | DexaFix support |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Wireless Body Scale (Withings' first product) | WBS01 | [XNAWBS01](https://fccid.io/XNAWBS01/User-Manual/Manual-Part-1-1158538) (2009) | Wi-Fi only | unconfirmed | weight, BMI | not supported | not supported |
| Wireless Scale / WS-30 | WBS03 (WS-30) | [XNA-WS-30](https://fccid.io/xna) (2012) | Wi-Fi (HTTP only) + Bluetooth Classic for setup | unconfirmed | weight | **supported**, v102, plain HTTP, MD5 login (`pkg/yow/profile/firmware.go`, `YOW:firmware/ws30/v921`) | **supported** (`pkg/withings/model`, `models.go` `Model` table; [17-yow-feature-parity.md](17-yow-feature-parity.md#supported-models)) |
| Smart Kid Scale | WS-40 | [XNA-WS-40](https://fccid.io/xna) (2012) | unconfirmed (same generation as WBS01/WS-30, presumed Wi-Fi) | unconfirmed | weight (child-specific UI) | not supported | not supported |
| Smart Body Analyzer / WS-50 | WBS02 (WS-50) | [XNA-WS-50](https://fccid.io/xna) (2013) | Wi-Fi + Bluetooth Classic for setup | unconfirmed | weight, body composition | **supported**, v1023, MD5 login (`YOW:firmware/ws50/v1721`) | **supported** |
| Body | WBS06 (/ WBS06S) | [XNAWBS06](https://fccid.io/XNAWBS06) (2017) / [XNAWBS06S](https://fccid.io/xna) (2022, permissive change) | Wi-Fi + BLE | unconfirmed | weight, body composition | **supported**, v127 (`YOW:firmware/wbs06/v1181`) | **supported** |
| Body Cardio | WBS04 | [XNAWBS04](https://fccid.io/XNAWBS04) (2016) | Wi-Fi + BLE | unconfirmed | weight, body composition, pulse wave velocity | **supported**, v100–102 | **supported** |
| Body / Body+ | WBS05 / WBS05S | [XNAWBS05](https://fccid.io/XNAWBS05) (2016) / [XNAWBS05S](https://fccid.io/XNAWBS05S) (2022) | Wi-Fi + BLE | `5` per OpenAPI; `13` observed (same physical product; see `09-withings-api-notes.md`) | weight, body composition | **supported**, v100 | **supported** |
| Body Pro | WBS09 | [XNAWBS09](https://fccid.io/xna) (2021) | unconfirmed (professional/clinic scale, presumed Wi-Fi) | unconfirmed | weight, body composition | not supported | not supported |
| Body Scan | WBS08 | [XNAWBS08](https://fccid.io/xna) (2023, permissive change) | Wi-Fi + BLE | `model_id` 10, name "Body Scan", observed (`09-withings-api-notes.md`) | weight, body composition, segments, ECG/AFib, nerve health score, vascular age | not supported | not supported (own cloud importer only; see `09-withings-api-notes.md`) |
| Body Comp | WBS12 | [XNAWBS12](https://fccid.io/xna) (2022) | Wi-Fi + BLE (same family as WBS13) | unconfirmed (may share name/number with WBS13) | weight, body composition | not supported | not supported |
| Body Comp / Body Smart | WBS13 | [XNAWBS13](https://fccid.io/XNAWBS13) (2023) | Wi-Fi + BLE | unconfirmed over the cloud API; wire protocol reverse-engineered by YOW | weight, body composition, impedance (types 177, 178, 189; phases 201–203; status 207) | **supported**, v100–103 (`YOW:firmware/wbs13/v1311`) | **supported** |
| Body Pro 2 | WBS14 | [XNAWBS14](https://fccid.io/xna) (2024) | presumed Wi-Fi + BLE (same line as WBS09/Body Pro) | unconfirmed | weight, body composition | not supported | not supported |
| BodyScan 2 | WBS15 | [XNAWBS15](https://fccid.io/xna) (2026 filing) | unconfirmed | unconfirmed | presumed weight/body composition, successor to Body Scan | not supported | not supported |
| BodyFit | WBS16 | [XNAWBS16](https://fccid.io/xna) (2026 filing) | unconfirmed | unconfirmed | unconfirmed; name suggests a fitness-oriented scale | not supported | not supported |

### Blood pressure monitors

| Marketing name | Model code | FCC ID | Connectivity | API `model`/`model_id` | Measures | YOW support | DexaFix support |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Blood Pressure Monitor (original) | WPM02 | [XNAWPM02](https://fccid.io/xna) (2013) | unconfirmed (early product, era suggests Bluetooth-only to a phone dock; not verified either way) | unconfirmed | blood pressure, heart rate | not supported | not supported |
| BPM Connect | WPM05 | [XNAWPM05](https://fccid.io/xna) (2019) | **Wi-Fi (2.4 GHz) + BLE, Wi-Fi works without a phone present** ([Withings product page](https://www.withings.com/us/en/bpm-connect), [review](https://thetestedhub.com/reviews/withings-bpm-connect/)) | `model_id` 45 (`developer.withings.com` setup WebView docs, quoted by a [python-withings PR](https://github.com/joostlek/python-withings/pull/888)) | blood pressure, heart rate | not supported | not supported, API only (`09-withings-api-notes.md` lists the model seen in one export as "Withings Blood Pressure Monitor V2", `model_id` 42 — a different number from the WebView doc's 45; **unresolved**, see open questions) |
| BPM Core | WPM04 | [XNAWPM04](https://fccid.io/xna) (2019) | Wi-Fi + BLE, both used (setup needs a phone; daily sync is Wi-Fi or BLE) ([Withings spec sheet](https://media.withings.com/kits/guides/2023/bpm-core/AW_PRODUCT_GUIDE_WPM04_INT_A.pdf)) | unconfirmed | blood pressure, single-lead ECG, digital stethoscope (valve sounds) | not supported | not supported |
| BPM Connect Pro | WPM06 | [XNAWPM06](https://fccid.io/XNAWPM06) (2021) | presumed Wi-Fi + BLE (clinic/professional variant of BPM Connect) | unconfirmed | blood pressure, heart rate | not supported | not supported |
| BPM Pro 2 | WPM07 | [XNAWPM07](https://fccid.io/xna) (2024) | presumed Wi-Fi + BLE | unconfirmed | blood pressure, heart rate | not supported | not supported |

### Sleep trackers (the family the user asked about)

| Marketing name | Model code | FCC ID | Connectivity | API `model`/`model_id` | Measures | YOW support | DexaFix support |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Aura Smart Sleep Sensor | WSM01 | [XNAWSM01](https://fccid.io/xna) (2014) | Wi-Fi via an included bedside dock/sensor pad pair ([TechCrunch review](https://techcrunch.com/2014/10/14/withings-aura-review)) | unconfirmed | sleep stages, heart rate, breathing rate, room light/noise/temperature | not supported | not supported |
| Sleep / Sleep Analyzer (two marketing names, one mat) | WSM02 | [XNAWSM02](https://fccid.io/XNAWSM02) (2018) | **Wi-Fi (2.4 GHz b/g/n, WEP/WPA/WPA2), no Bluetooth after setup** ([spec sheet quoted by multiple retailers](https://sleepco.nz/products/withings-sleep-analyzer-under-mattress-sleep-tracker)) | API name reported as "Aura Sensor V2", `getdevice` `type` "Sleep Monitor", `model_id` **63** ([sample response quoted by a Withings SDK notebook](https://wearipedia.readthedocs.io/en/latest/notebooks/withings_sleep.html); also used by [nphil/openthings](https://github.com/nphil/openthings)) | sleep stages, heart rate, breathing rate, snoring, under-mattress pressure for sleep apnea detection (consumer version) | **not in YOW's own tree**, but a **separate, YOW-adjacent community project exists**: [nphil/openthings](https://github.com/nphil/openthings) reports working BLE onboarding, custom firmware v104 (bootloader 6) built on Tom Anthony's YOW patches and [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study), daily local HTTPS telemetry and UDP port 8446 live calibration — see section 4 | not supported |
| Sleep Rx | WSM02 (same hardware as Sleep/Sleep Analyzer; no distinct FCC filing found) | none found under a distinct code | **unconfirmed**: a third-party source treats it as the same Wi-Fi mat as the consumer Sleep Analyzer, but Withings' own page for Sleep Rx was not reached in this research and no connectivity spec for the Rx SKU specifically was found | unconfirmed | the "Withings index" used in the FDA clearance for obstructive sleep apnea screening | not supported | not supported |

Sleep Rx needs its own caution, not covered by the table: it received **FDA 510(k) clearance
K231667** (announced 2024-09-09) for assisting diagnosis of obstructive sleep apnea, is **prescription
and clinician-channel only** (distributed through Withings Health Solutions, not retail), and this
research found no confirmation of whether its hardware, firmware or network behaviour differ from the
consumer Sleep Analyzer mat. Treat it as a **different regulatory product on possibly the same or a
closely related board**, not as a confirmed hardware twin of WSM02, until someone with one in hand (or
its FDA filing's technical exhibits) confirms otherwise.

### Other Wi-Fi products (for completeness, not a priority for body composition work)

| Marketing name | Model code | FCC ID | Connectivity | Measures | Notes |
| --- | --- | --- | --- | --- | --- |
| Smart Baby Monitor | WBP01 | [XNAWBP01](https://fccid.io/xna) (2012) | Wi-Fi (IP camera) | video, room temperature/air quality, sound | no overlap with body composition; out of scope |
| IP CAM (second baby-monitor generation) | WBP02 | [XNAWBP02](https://fccid.io/xna) (2014) | Wi-Fi | video | same as above |
| Thermo | SCT01 / SCT02 | [XNASCT01](https://fccid.io/xna) (2015) / [XNASCT02](https://fccid.io/xna) (2024) | **Wi-Fi or Bluetooth, user's choice at setup** ([Withings support](https://support.withings.com/hc/en-us/articles/224764607-Thermo-Should-I-install-my-device-in-Wi-Fi-or-Bluetooth)) | body temperature | single-value device; low priority |
| U-Scan Station | SWPA01 | [XNASWPA01](https://fccid.io/xna) (2025) | Wi-Fi (the station is the home hub) | hub for the U-Scan Reader's urine-analysis results | not a body-composition device |
| U-Scan Reader | WPA02 | [XNAWPA02](https://fccid.io/xna) (2025) | unconfirmed, presumably short-range to the Station, not Wi-Fi itself | urine analysis (ketones, pH, vitamin C, specific gravity depending on cartridge) | pairs with the Station above |
| Data Hub | WUP01 | [XNAWUP01](https://fccid.io/xna) (2021) | Wi-Fi/cellular hub, "Class II Permissive Change" filing | relays data from other (BLE) Withings devices for remote patient monitoring programmes | Withings Health Solutions product; unclear fit for an individual DexaFix user |

### Bluetooth-only products (out of scope for this page)

Withings also sells devices that use Bluetooth/BLE only and never speak Wi-Fi to a server directly:
the step trackers and watches (Pedometer WAM01, Go WAM02, Pulse HR WAM03, Steel HR HWA03, Move HWA06,
Move ECG HWA08, ScanWatch HWA09/HWA10/HWA11), and the original Blood Pressure Monitor WPM02 if later
confirmed Bluetooth-only. None of these are covered further here; a scale-style Wi-Fi server has
nothing to connect to on them, and supporting them would mean a Bluetooth gateway of a different kind
entirely (more like openScale than like YOW).

## 2. What YOW has, per model it already supports

Section 2 of [the YOW design](12-yow-design.md#2-supported-models) already tables the seven scales'
wire behaviour (login hash, `/session` reply shape, roster source). What that section does not spell
out, and this page adds from reading the upstream tree directly, is **everything that has to exist
before a model reaches that table**:

| Need | Where it lives in YOW, per model | Example (WBS13) |
| --- | --- | --- |
| A pinned stock firmware image | `firmware/<model>/<stock-version>/`, with its hash and CDN URL recorded | `firmware/wbs13/v1311/`, `image.py`; the two independently dumped images matched byte-for-byte, SHA-256 recorded in the model's `README.md` |
| Static analysis of that image | A `README.md` per model/version folder: container/TLV layout, disassembly notes, which original routines were emulated (in Unicorn) to confirm a patch is safe | `firmware/wbs13/v1311/README.md`, `BODY_COMPOSITION.md` (independently reproduced the body-fat formula), `OWNER_PROTOCOL.md` (the Bluetooth command that writes the server hostname) |
| A TLS/host patch | A `patch_tls*.py` and `tls_http_read.c`/`owner_target.c` pair: redirect the stock host-lookup to an owner-configurable one, and relax (not forge) the TLS trust check so our self-signed-style certificate is accepted | `firmware/wbs13/v1311/patch_tls.py`, `tls_http_read.c`, `owner_target.c` |
| A startup-screen patch (cosmetic, but doubles as a "is this YOW firmware" check) | `patch_startup*.py` plus a hand-drawn `.bin`/`.c` bitmap | `startup_artwork.py`, `startup_face.c` |
| A build and validation pipeline | `build.py` (assembles the patched image, recomputes CRCs), `verify_analysis.py`, `test_*.py` (pytest, run against the image bytes, not live hardware) | `firmware/wbs13/v1311/build.py`, `test_build.py`, `test_tls.py`, `test_bluetooth_protocol.py` |
| A compiler-free recipe for end users | `bridge/src/yow_bridge/firmware/recipes/<MODEL>.json`, generated from the maintainer build by `tools/package_firmware.py`, with pinned stock/output hashes (`pkg/yow/profile/firmware.go` mirrors exactly these hashes) | `recipes/WBS13.json` |
| A model entry in the bridge | `bridge/src/yow_bridge/models/registry.py`: transport (BLE/Classic), the probe's advertised-name regex, required `bootloader`, MTU, hostname limit, and the firmware versions the bridge will enrol (`owner_firmware`) vs. merely recognise (`known_firmware`) | the `"WBS13": ModelSpec(...)` entry quoted above |
| Enrolment/import support | The bridge reads the scale's existing MAC/secret and (for WBS06/WBS04/WS-50) its Withings-registered users over Bluetooth, before any firmware change | `application.py`, `models/session.py` |
| A hardware acceptance record | A real device actually flashed and exercised: OTA, reconnect, setup completion, HTTP capture, live sync | `docs/hardware-acceptance.md`, the WBS13 "Evidence and Scope" list quoted in its `README.md` |
| Server-side wire support | `server/ts/scale_api.ts` (`SCALE_MODELS`, login hash dispatch, roster shape per model) and, on our side, `pkg/withings/model`'s `Model` table (`models.go`) | the `"WBS13": {...}` row in `pkg/withings/model/models.go` |

Every one of these steps needs a **physical unit of that exact model**, or at minimum firmware pulled
from Withings' CDN for it: no step above was done, or could be done, from documentation alone.

## 3. What a new, non-scale device family needs upstream in YOW

The sleep mat (and, with caveats, a blood pressure monitor) differs from every model YOW supports
today in ways that reach past "add one more row to a table":

- **No scale protocol reuse is guaranteed.** YOW's wire protocol (`server/ts/scale_api.ts`) is
  Withings' *scale* sync protocol: `/once`, `/session`, `/measure action=batchstore`,
  `measuregrps`/`meastype` values. A sleep mat's nightly report is a different shape (a time series of
  sleep stages, heart rate and breathing rate over a night, not a single weigh-in group) and may use
  different paths (see `/v2/sleep action=getsummary` in DexaFix's own `getmeas`-based Withings
  *cloud* importer, `docs/developer/09-withings-api-notes.md`) — but that is the **cloud** API's shape,
  not necessarily what the mat itself sends over Wi-Fi to a server, which is unconfirmed (open question,
  section 6).
- **Enrolment is BLE-first, then Wi-Fi-only.** `nphil/openthings`'s report on the WSM02 (model 63)
  describes BLE onboarding to write server/Wi-Fi settings, after which the mat talks only "daily local
  HTTPS telemetry" and, separately, "UDP port 8446 live calibration". If that holds, a YOW-style bridge
  would need: a new `ModelSpec` with `transport="ble"`, the mat's advertised name and GATT
  characteristics (the openthings issue tracker already reports **two BLE variants** of the WSM02 — one
  exposing a `00000004-…` characteristic, the other only `00000024-…-003f`, so one model code may need
  two bridge probes), a firmware recipe built from a WSM02 stock image (`v6201` is the version the
  openthings project requires users to have), and a TLS/host patch equivalent to the scales' (unknown
  whether the mat even checks a certificate; unconfirmed, section 6).
- **A live calibration channel, not just batch uploads.** The UDP 8446 channel openthings reports
  sounds like a continuous (per-second or per-minute) stream used while someone is in bed, separate from
  the once-a-night HTTPS report. YOW's architecture (`server/ts/scale_api.ts`, `pkg/withings/gateway`)
  has nothing like it today: every existing model speaks HTTP(S) request/reply only. Supporting a sleep
  mat upstream would need a **new listener kind** (UDP, likely still behind the scale-only host and rate
  limits of `serve yow`), which is new protocol work, not a recipe.
- **Per-bed-side identity, not per-userid.** A scale picks one person per weigh-in (`userid` in
  `/measure`); a sleep mat is usually shared by two people on either side of a bed and almost certainly
  reports per-side, not per-registered-user (no public source read for this page confirmed the exact
  field). The roster/recognition design in [section 6.3 of the YOW
  design](12-yow-design.md#63-login-session-actionnew) (profile completeness, the reference weight used
  to recognise a person) has no equivalent for "which side of the bed", so a new recognition rule (most
  likely a fixed left/right assignment per household member, set once on the household's sleep-mat
  page, not guessed per night) would be new upstream and server work together.
- **Firmware acquisition and static analysis from scratch.** None of YOW's existing per-model analysis
  (container layout, TLS patch points, startup-screen offset) carries over to a sleep mat's firmware,
  which is a different board and, going by `nphil/openthings`' bootloader number (6, versus the scales'
  2–15), a different embedded platform family. This is the same kind of work as the WBS13 analysis
  (section 2 above), starting over.
- **BPM Core is the one device with a dock-free, cuff-only wire protocol closer to a scale's**, if
  Withings reused their sync stack across product lines (plausible, unconfirmed): a single-reading
  upload (blood pressure, heart rate, optionally ECG/stethoscope) is structurally closer to a scale's
  `measuregrps` than a night of sleep stages is. This is a guess from product shape, not from any read
  firmware, and is listed as a reason to try BPM Connect before BPM Core (section 7).

## 4. What DexaFix would need

Independent of what YOW gains, our server side needs its own new work, following the layering in
[section 16 of the YOW design](12-yow-design.md#16-code-layout-the-withings-protocol-and-yow-code-kept-apart-from-ours):

- **Protocol endpoints beyond `/measure`.** `pkg/withings/proto`, `pkg/withings/gateway` and
  `pkg/withings/backend` would need a sleep-report endpoint (whatever path the mat actually calls; see
  open questions) parsed into a new shape, not `measuregrps`: a night's worth of sleep stages at some
  resolution, plus the per-night summary fields DexaFix's *cloud* importer already models as
  measurements (`sleep_hr_average_bpm`, `sleep_rr_average`, etc. — `pkg/models/measuretypes.go`; the
  sleep **summary** fields exist today only for the cloud `getsummary` path, not for anything arriving
  over the wire protocol). A live UDP calibration channel, if DexaFix chose to support it at all, is a
  new listener kind under `serve yow`, with its own rate limits and host checks — and arguably out of
  scope for a correction tool like DexaFix, which only needs the nightly summary, not real-time
  calibration telemetry.
- **A sleep data model and storage in the body service.** `pkg/backend/body` has no sleep-series type
  today: `models.Measurement` and `models.ScaleReading` are shaped around one timestamp and one set of
  values. A night of sleep stages is a **series** (like the existing ECG signal and intraday heart-rate
  series, `docs/developer/09-withings-api-notes.md` "What DexaFix asks for"), so the natural fit is a
  new series kind alongside those, not a new `Measurement` key. This needs its own encryption, retention
  and estimate-cache rules (none of which currently reference sleep at all: `pkg/estimate` has no sleep
  input).
- **Households and per-bed-side users.** [Section 6.5 of the YOW
  design](12-yow-design.md#65-scale-owners-and-members) already gives households, owners and members for
  scales; a sleep mat reuses that household/shared-device model (`models.Device`,
  `pkg/backend/main/internal_devices.go`) but needs a **side** attribute alongside (or instead of) the
  scale's `userid`-based recognition — most likely a per-household setting ("left side = Alex, right
  side = Sam") rather than per-night recognition, since nothing read for this page suggests the mat can
  tell people apart by weight the way a scale does.
- **Pages.** A sleep-specific page (comparable to the existing Scales page) to show nights, not weighs,
  and to let an owner assign a side to a household member — new frontend work in
  `pkg/frontend/handlers_devices_*.go`'s sibling territory, not a reuse of the scale wizard as-is.
- **Simulators.** `pkg/withings/scalesim` (section 23 of the design) would need a sleep-mat counterpart
  that can play back a plausible night of readings against the new endpoint(s), the same way the scale
  simulator exercises `/measure` today — essential, because (as with the scales) none of this can be
  tested against real hardware in CI.

## 5. What can only be learned with real hardware or a traffic capture

This page is written entirely from public sources; none of the following can be settled by more
reading:

- **The sleep mat's actual wire protocol to a server**: path names, request/reply shape, whether it
  reuses `/once`→`/session`-style auth or something else, and whether the "UDP 8446 live calibration"
  `nphil/openthings` reports is accurate and necessary for basic nightly summaries.
- **Which WSM02 hardware/firmware variant a given unit has** — the two BLE profile variants openthings'
  issue tracker reports (`00000004-…` vs `00000024-…-003f`) may need different onboarding code paths, or
  may be the same protocol exposed differently; only testing against physical units resolves this.
- **Whether Sleep Rx (the FDA-cleared SKU) is the same board, firmware and wire protocol as the
  consumer Sleep/Sleep Analyzer**, or a different unit entirely (cellular? different clearance-driven
  firmware lock?). No source read for this page confirmed this either way.
- **BPM Connect's and BPM Core's wire protocol over Wi-Fi**: whether it is close enough to the scale
  protocol to reuse `pkg/withings/proto`'s parser and login-hash scheme, or wholly different. Even the
  `model_id` is unresolved from public sources alone (see open questions).
- **Whether the newer scales (WBS08 Body Scan, WBS09/WBS14 Body Pro/Pro 2, WBS12, WBS15, WBS16) use the
  same TLV firmware container and update mechanism as WBS13**, which would make them easier to extend
  to than starting a sleep mat from zero. Nothing public confirms this.
- **FCC exhibits** (block diagrams, internal photos, test reports) were not retrieved for any model in
  this research; they could confirm or refute several "unconfirmed"/"presumed" rows above (which radios
  a device actually has) without needing a physical unit, and are a cheaper next step than buying
  hardware.

## 6. Feasibility judgement, per family

| Family | Feasibility | Why |
| --- | --- | --- |
| Sleep / Sleep Analyzer (WSM02) | **Moderate**, helped by prior art | A real, working, YOW-adjacent reverse-engineering project already exists (`nphil/openthings`) with a reported end-to-end result (BLE onboarding, custom firmware, nightly HTTPS telemetry). That lowers the cost of a first attempt a great deal compared to starting blind, but it is a different codebase, license and author than YOW, built on a different (UDP-involving) protocol than any scale YOW supports, and needs its own from-scratch firmware analysis inside *our* trees even if we learn from it. Two BLE hardware variants reported adds real work |
| Aura Smart Sleep Sensor (WSM01) | **Low priority** | Discontinued since roughly 2016–2018, dock-based (adds a whole extra device to model), and no reverse-engineering project was found for it at all |
| Sleep Rx | **Not recommended to pursue directly** | Prescription, clinician-channel, FDA-cleared device for a medical diagnosis (obstructive sleep apnea screening). Even if its hardware turns out to be identical to the consumer Sleep Analyzer, treating a cleared medical device's output as ordinary body-composition/sleep data invites a different kind of risk than a scale does, and no source here confirms the hardware is even the same. If the consumer Sleep/Sleep Analyzer is supported first and later shown (with a unit in hand) to be hardware-identical to Sleep Rx, revisit; do not start with the Rx SKU |
| BPM Connect / BPM Connect Pro | **Moderate, plausibly easier than the mat** | A single-reading device (closer in shape to a scale's one `measuregrp` than to a night of sleep stages), confirmed Wi-Fi-capable by Withings' own marketing, with a confirmed (if inconsistent across sources — 42 vs 45) `model_id`. No reverse-engineering project was found, so firmware analysis starts from zero; no prior-art discount like the sleep mat has |
| BPM Core | **Moderate**, slightly harder than BPM Connect | Same single-reading shape, but adds ECG and a digital stethoscope channel (richer, more fields to decode); dual Wi-Fi/Bluetooth design adds surface area |
| BPM Pro 2 | **Unknown** | 2024 filing, no public teardown found; likely similar to BPM Connect Pro once that family is understood, but unverified |
| Newer scales (Body Scan WBS08, Body Pro/Pro 2 WBS09/WBS14, Body Comp WBS12, BodyScan 2 WBS15, BodyFit WBS16) | **Unknown, but a smaller leap than a new family** | These are scales, so the *existing* YOW architecture (BLE OTA, scale-protocol wire format) is the right shape; the open question is purely firmware-level (container format, TLS patch points), which WBS13's precedent suggests is tractable for Withings' *current* scale generation, but WBS08 onward have no reverse-engineering project found at all |

## 7. Suggested order and why

1. **Confirm connectivity and get an FCC exhibit pull** for the "presumed"/"unconfirmed" rows above
   (BPM Connect Pro, BPM Pro 2, Body Pro/Pro 2, the 2026-filed WBS15/WBS16) — cheap, needs no hardware,
   and removes several guesses from this plan before committing engineering time.
2. **Sleep (Sleep Analyzer, WSM02) first**, specifically *because* `nphil/openthings` already exists:
   reviewing (not copying — a different license) its BLE onboarding and protocol findings is the
   fastest way to learn whether a YOW-style approach is viable for this device at all, before any
   firmware is bought or dumped for our own trees. If its reported UDP calibration channel turns out
   to be unnecessary for a nightly summary, this family gets substantially simpler.
3. **BPM Connect next**: no prior art, but the simplest new protocol shape (one reading, confirmed
   Wi-Fi, no live-telemetry channel reported anywhere), and the most immediately useful to DexaFix's
   existing blood-pressure measurement types (`pkg/models/measuretypes.go` already has blood-pressure
   keys from the cloud importer).
4. **BPM Core**, once BPM Connect's protocol is understood, since it very likely shares it and mainly
   adds fields.
5. **The newer scales** (Body Scan WBS08 onward) as a lower-risk, higher-effort-per-unit track that can
   run in parallel with the above, since it needs no new protocol shape in YOW or DexaFix — only new
   per-model firmware analysis, exactly like WBS13's precedent.
6. **Sleep Rx: do not pursue independently.** Revisit only after the consumer Sleep/Sleep Analyzer is
   supported and someone confirms (hardware in hand, or a leaked FDA exhibit) that it is the same board.

## 8. A phased plan

- **Phase 0 — research only, no hardware purchase.** Pull FCC exhibits for the unconfirmed rows;
  read (do not copy) `nphil/openthings` in full to extract its protocol claims as citable facts rather
  than summary; try to find Sleep Rx's actual connectivity (its own product page, or the FDA 510(k)
  technical section, were not reached in this research) before any hardware decision.
- **Phase 1 — one sleep mat, one BPM Connect, bought and in hand.** Reproduce a traffic capture (the
  mat's and the cuff's own Wi-Fi requests to Withings' servers, using a controlled network capture, the
  same spirit as the WBS13 UART/BLE work already documented for scales) to get ground truth on wire
  format, instead of relying on openthings' account for the mat.
- **Phase 2 — protocol and storage design**, written up the way [section 6 of the YOW
  design](12-yow-design.md#6-scale-protocol-wire-format) is: exact endpoints, request/reply shapes,
  validation rules, and the new body-service series type for sleep, following
  [section 16's layering](12-yow-design.md#16-code-layout-the-withings-protocol-and-yow-code-kept-apart-from-ours)
  (a `pkg/withings/model` sibling or a new `pkg/withings/sleep` tree — to decide once the protocol is
  known — mirrors go in the two trees only).
- **Phase 3 — firmware analysis and a recipe**, the same steps as section 2's table, for whichever
  device came out of phase 1 looking more tractable.
- **Phase 4 — bridge, gateway, backend, pages, simulators**, in that order, matching how the seven
  existing scale models were built (per [the YOW design's order of
  work](12-yow-design.md#13-order-of-work)).
- **Phase 5 — hardware acceptance**, a documented real-device record like `docs/hardware-acceptance.md`
  and the WBS13 "Evidence and Scope" list, before calling either family supported.

## 9. Open questions

- Does the Sleep/Sleep Analyzer mat's Wi-Fi protocol resemble the scale protocol at all (HTTP, similar
  auth), or is it structurally different (the UDP channel `nphil/openthings` reports suggests it may
  be)?
- Is Sleep Rx hardware- and firmware-identical to the consumer Sleep Analyzer, or a distinct product
  (possibly with a locked-down/clinician-only firmware, or different connectivity such as cellular)?
- What is BPM Connect's real `model_id` — 42 (observed by DexaFix's own cloud import, named "Withings
  Blood Pressure Monitor V2") or 45 (quoted from Withings' SDK documentation)? These may be two
  different hardware revisions under one marketing name, exactly as Body+ was observed to use two
  numbers (5 and 13) for one product.
- Do the newer scale generations (WBS08 onward) share WBS13's firmware container format and TLS patch
  approach, or did Withings change it again?
- Does the U-Scan Station/Reader pair, or the Data Hub (WUP01), have any plausible DexaFix use at all,
  or are they too far from body composition to be worth tracking here?
- Which WSM02 BLE hardware variant (per the two profiles `nphil/openthings`' issue tracker reports) is
  more common among currently-sold units, if either has stopped shipping?

## Sources consulted

- [fccid.io/XNA](https://fccid.io/xna) (Withings SA's FCC grantee-code listing)
- [device.report/withings](https://device.report/withings)
- `tomanthony/YourOwnWeigh` at commit `d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5` (`README.md`,
  `firmware/README.md`, `firmware/wbs13/v1311/README.md`, `docs/architecture.md`,
  `bridge/src/yow_bridge/models/registry.py`, `contracts/withings/README.md`)
- [nphil/openthings](https://github.com/nphil/openthings) and its issue tracker
- [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study) (named by
  `openthings` as a protocol source)
- Withings product/spec pages and retailer-quoted spec sheets for BPM Connect, BPM Core, Sleep
  Analyzer, Thermo (cited inline per row above)
- [AASM: FDA clears Sleep Rx mat for OSA diagnosis](https://aasm.org/fda-clears-sleep-rx-mat-for-osa-diagnosis/);
  FDA 510(k) number K231667
- `wearipedia` sample Withings Sleep API response; `joostlek/python-withings` pull requests #888 and
  #910, and issue #864 (community-maintained Python client, used here only for `model_id` values it
  quotes from captured data or Withings' own documentation, not for its code)
- This repository: `docs/developer/09-withings-api-notes.md`, `docs/developer/12-yow-design.md`
  (sections 2, 6, 16), `docs/developer/17-yow-feature-parity.md`, `pkg/models/measuretypes.go`,
  `pkg/models/device.go`, `pkg/withings/model/models.go`, `pkg/yow/profile/*.go`, `AGENTS.md`
