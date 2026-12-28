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
| BPM Pro 2 / **BPM Vision** (same FCC filing and hardware; Vision is the consumer retail name launched 2025, Pro 2 adds a cellular daughtercard for the clinical channel — [`rworne` `BPM_VISION.md`](https://github.com/rworne/withings-ble-protocol-study/blob/main/docs/BPM_VISION.md), **web**, confirmed directly, section 2) | WPM07 (reference WPM07-08; the firmware/protocol namespace uses **WPM08**, a different spelling in a different namespace — same source) | [XNAWPM07](https://fccid.io/XNAWPM07) (2024) | **confirmed** Wi-Fi + BLE, no TLS-over-BLE in the captured setup ([Withings BPM Vision product guide](https://support.withings.com/hc/en-us/article_attachments/40009329405841); `rworne`, section 3) | unconfirmed | blood pressure, ECG | not supported | not supported — see section 10.3, now with a real public teardown (this page previously said "no public teardown found"; that was wrong, corrected here) |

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
| Thermo | SCT01 | [XNASCT01](https://fccid.io/xna) (2015) | **Wi-Fi or Bluetooth, user's choice at setup** ([Withings support](https://support.withings.com/hc/en-us/articles/224764607-Thermo-Should-I-install-my-device-in-Wi-Fi-or-Bluetooth)) | body temperature | single-value device; low priority |
| **BeamO** (a 4-in-1 health "multiscan": contactless thermometer, ECG, digital stethoscope, SpO2 oximeter, optional LTE‑M cellular) — **correction**: an earlier revision of this page filed `SCT02` under "Thermo" by number proximity to SCT01 alone; it is a different, far more capable product, confirmed by its own FCC filing and product guide, not a second Thermo | SCT02 | [XNASCT02](https://fccid.io/XNASCT02) (2024) | Wi-Fi + BLE, optional LTE‑M cellular daughtercard ([Withings BeamO product guide](https://media.withings.com/kits/guides/2025/beam-o/AW_PRODUCT_GUIDE_SCT02_ALL_US_G.pdf); [FCC XNASCT02](https://fccid.io/XNASCT02)) | contactless temperature, single-lead ECG, digital stethoscope, SpO2 | not a body-composition device, but has real public reverse-engineering documentation (unlike most rows in this table) — see section 10.5 |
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

## 10. Security, Withings-API/DexaFix changes, firmware patches, limits and known firmware files, per device

This section goes device by device, for every row of section 1's tables, and adds: the wire security
(HTTP/HTTPS, TLS, certificates, authentication, firmware signing, OTA), what `pkg/withings` or
`pkg/yow` would need, what a firmware patch would need, limits unique to that device, and every known
firmware-file URL found, with version, size and hash where known. Marks: **code** (read in YOW's or our
own code), **doc** (this repository's own design pages), **web** (a public page, issue or repository
read for this page — second-hand unless a direct quote is given, and several of the `web` findings below
were retrieved through an automated page-summarising tool rather than the raw page text, so exact
numbers from them should be treated as provisional until re-read directly; flagged inline as
**web, summarised**), and **unknown** where nothing was found. Nothing here was probed against a live
Withings server; every URL is one someone else already published.

**The single most important cross-device finding of this section**: Withings' firmware signing is not
one scheme. The scale generation YOW has disassembled (WBS13, WBS06, WBS04, WBS05, WBS05S, WBS03/WS‑30,
WBS02/WS‑50) checks a firmware image's **container structure and CRCs, not a cryptographic signature**
(`docs/developer/20-ota-firmware-plan.md` section 2, from YOW's own bootloader emulation). A newer
generation does not: [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study)
(**web**, its own `docs/BODY_SCAN_2.md`, `docs/BEAMO.md` and `docs/BPM_VISION.md`, re-read directly at
commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc` for this update, plus
**web, summarised** for [`TomAnthony/YourOwnWeigh` issue #36](https://github.com/TomAnthony/YourOwnWeigh/issues/36))
reports that Body Scan 2 (WBS15), BeamO (SCT02) and BPM Vision/BPM Pro 2 (WPM07) all use the **same**
challenge-bound, Ed25519-signed update flow, now pinned down precisely by direct static analysis: the
server's approval signature covers exactly **102 bytes** — `SHA-512(firmware)[64] || device MAC[6] ||
fresh device-update challenge[32]` — verified with a 32-byte raw Ed25519 public key embedded in the
firmware itself (identical across the WBS15 revisions read for this page), and a signature over that
message is not a signature over the firmware file directly, so checking a file's hash against a reused
signature from a different device or challenge does not work. The scale "will refuse to accept any
firmware that is not properly signed with that key" (quoted from issue #36, **web, summarised**) — and
that BPM Connect's (WPM05) *older* firmware package is independently confirmed Ed25519-signed too (its
signature was directly verified by `rworne` against the embedded key, **web**), while BPM Connect's own
setup capture shows no `0x09B2`/`0x09C1` challenge-bound exchange, unlike WBS15/BeamO/BPM Vision — so
BPM Connect's generation of this scheme may be signed-but-not-challenge-bound, not fully resolved either
way. A nuance worth keeping distinct from the signature itself: on **BPM Vision and BeamO specifically**,
`rworne` found no public-key signature check in the *on-device bootloader's* flashing path either (it is
CRC-32 only there too, same as the older scales) — the Ed25519 check happens earlier, when the device
asks Withings' server to *approve* an update and receive the download URL, not when it flashes a file it
already has. That distinction does not reopen a YOW-style patch path: obtaining a validly-signed,
challenge-bound approval and URL in the first place is what is blocked, not the bootloader. **This means
the OTA mechanism [`20-ota-firmware-plan.md`](20-ota-firmware-plan.md) describes — an unsigned,
CRC-checked image accepted from whatever server completed the session — is a property of the older scale
generation specifically, and must not be assumed for any device below that this research could not
disassemble.** Where a device's generation is unknown, that is stated as unknown, not assumed either way.

### 10.1 Already-supported scale models (no new Withings-API/DexaFix work; firmware already patched)

These seven models are already supported by YOW and by `pkg/withings`/`pkg/yow`
([section 2](#2-what-yow-has-per-model-it-already-supports) above, [the YOW
design](12-yow-design.md#2-supported-models) and [the OTA plan](20-ota-firmware-plan.md)), so this
subsection only adds detail those pages do not already spell out per model, plus the full set of known
firmware URLs. No further `pkg/withings/proto` or body-service change is needed for any of them; the
only open DexaFix work for this group is the optional OTA-push feature `20-ota-firmware-plan.md` itself
plans, not covered again here.

#### WBS13 Body Smart

- **Security.** HTTP or HTTPS, fixed ports 80/443; login hash SHA‑256 of
  `<auth>:<secret>:<once>` (**code**, `12-yow-design.md` section 6.3). The
  patched TLS does not authenticate the server certificate
  ([section 2 of the design doc](12-yow-design.md#2-supported-models)); a
  certificate must keep the handshake at or under 4096 bytes and be ECDSA
  P‑256. The stock image embeds its **server trust anchor** (a 230-byte
  self-signed Ed25519 CA, `CN=WBS13`, valid 2022‑11‑03 to 2122‑11‑02, at
  application VA `0x080A9BF7`, offset `0xA1BF7`; see
  [the WBS13 TLS notes](../research/firmware-analysis/wbs13/1311/09-tls.md)).
  The scale's factory TLS **client** certificate and key are provisioned in
  DBLIB items `0x12B`/`0x12C`, not in the public image, and one of Withings'
  own hosts (`wbs13-ws.withings.net`) demands that client certificate with a
  `CertificateRequest`, while the ordinary sync host (`scalews.withings.net`)
  does not — so the client certificate matters only for the vendor path YOW
  bypasses, never for an owner server (**code**, YOW's
  `firmware/wbs13/v1311/README.md`, read directly in this repository's checkout
  of the YOW source, and our static analysis).
  Firmware is **checksummed, not signed**: the bootloader accepts any image whose container CRCs,
  **Vendor Wi-Fi OTA is present in stock firmware** (`body.syp.blc`/`body.syp.sha1`, chunked download)
  and is **conditionally suppressed** by YOW's patch: passed through only when no owner record is set,
  cleared to `(0,0)` once one is (`20-ota-firmware-plan.md` section 1).
- **Withings-API/DexaFix changes needed.** None; fully supported.
- **Firmware patches already made.** TLS/host redirect, startup-screen swap, the conditional OTA-offer
  gate above (`patch_tls.py`, `patch_startup.py`, `patch_owner_target.py` in YOW's tree).
- **Unique limits.** Hostname ≤48 bytes; handshake ≤4096 bytes; the richest offer/retry implementation
  of any model (`20-ota-firmware-plan.md` section 3), which is also why it is that plan's first
  candidate.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 1311 | 1,213,984 B | `e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217` | `http://cdnfw.withings.net/wbs13/wbs13_1311_lb2w93.bin` | **code**, `pkg/yow/profile/firmware.go` (`// yow:mirror` of `WBS13.json`); same file, byte-identical, also served from `https://wbs13-fw.withings.net/wbs13/wbs13_1311_lb2w93.bin` under the vendor client-certificate path (**code**, YOW's `wbs13/v1311/README.md`); the same SHA-256 and filename are independently reported by `rworne/withings-ble-protocol-study`'s `docs/BODY_SMART.md` (**web**), and the URL was crawled and archived by the Wayback Machine ([2026-11-07 snapshot](https://web.archive.org/web/20261107143832/http://cdnfw.withings.net/wbs13/wbs13_1311_lb2w93.bin), **web**, archive.org CDX API) |
  | Patched (YOW) | 103 | 1,222,176 B | `c04427e3ce4278334ae8ef34874c4e69b8936917add8f6f5dc0255df6edf45e4` | n/a (built locally by the bridge from the stock image) | **code**, `pkg/yow/profile/firmware.go` |

#### WBS06 Body

- **Security.** HTTP or HTTPS, SHA‑256 login hash, same unauthenticated-TLS and 4096-byte handshake
  limit as WBS13 ("The TLS patch does not authenticate the server certificate or CertificateVerify
  signature... an active impersonator can establish a connection," **code**, YOW's
  `firmware/wbs06/v1181/README.md`, quoted directly). Firmware is checksummed, not signed (same bootloader
  family as WBS13, inferred by analogy; not independently disassembled for this page). Vendor Wi-Fi OTA
  is present and **unconditionally** disabled by the patch, unlike WBS13's conditional gate
  (`20-ota-firmware-plan.md` section 1's table).
- **Withings-API/DexaFix changes needed.** None; fully supported. It needs captured settings/screen
  fixtures before a session completes (`12-yow-design.md` section 6.3), already implemented.
- **Firmware patches already made.** TLS/host redirect, startup-screen swap, OTA-offer no-op, captured
  `/v2/screen` and `/v2/summary` replays.
- **Unique limits.** Hostname ≤48 bytes. `20-ota-firmware-plan.md` section 3 flags this model's
  Bluetooth radio as "the least settled of the set" from YOW's own v551 instability notes — a caution on
  the *bootstrap* flash, not on the Wi-Fi mechanism. Withings has also been observed serving the older
  v551 image to some WBS06 units instead of v1181 (`TomAnthony/YourOwnWeigh` issue #22, **web**, found by
  a GitHub code search for the CDN URL pattern), which is why a second stock image is pinned below; YOW's
  own `docs/wbs06-v551.md` (**code**, read directly) reports Withings' release notes for v551 at
  `support.withings.com` describing it as adding features for "Comme J'aime" (Weight Watchers partner)
  users, i.e. a targeted rollout, not a universal upgrade.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 1181 | 897,172 B | `3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3` | `http://cdnfw.withings.net/wbs06/wbs06_1181_XFUxfc.bin` | **code**, `pkg/yow/profile/firmware.go`; same URL independently quoted in YOW's `wbs06/v1181/README.md`; also crawled and archived by the Wayback Machine ([2026-10-29 snapshot](https://web.archive.org/web/20261029203013/http://cdnfw.withings.net/wbs06/wbs06_1181_XFUxfc.bin), **web**, archive.org CDX API) |
  | Stock (older, still served to some units) | 551 | 838,532 B | `670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27` (SHA-1 `287f68d1be30a137dbe4ed75d97f6ecfe055bf68`) | `http://cdnfw.withings.net/wbs06/wbs06_551_z7Q6Dr.bin` | **code**, YOW's `docs/wbs06-v551.md`, read directly; build timestamp `2019-01-18 14:32:41+01:00`; bootloader, Wi-Fi image and (per the same doc) the Bluetooth payload are byte-identical to older/other WBS06 builds it compares against |
  | Patched (YOW) | 127 | 905,364 B | `419aeafa0ab3a60197dfc6909b27381477498ac3688cd147ae0d675cf5a6b808` | n/a | **code**, `pkg/yow/profile/firmware.go` |

#### WBS04 Body Cardio

- **Security.** HTTP or HTTPS, SHA‑256 login hash. TLS behaviour not independently quoted in its own
  README the way WBS06's and WBS05S's are, but is the same patch family (`patch_tls.py`,
  `patch_tls_http_read.py`, `patch_tls_fragments.py` all present in `firmware/wbs04/v2231/`, **code**) —
  treat the "no server authentication" finding as applying here too, by construction, not independently
  confirmed in prose. OTA offer unconditionally disabled, as WBS06 (`20-ota-firmware-plan.md` section 1).
- **Withings-API/DexaFix changes needed.** None; fully supported. The user list is **optionally** copied
  from Withings first (`12-yow-design.md` section 2), the only model with that choice among the
  supported set.
- **Firmware patches already made.** TLS/host redirect, startup-screen swap, URL-target patch
  (`patch_owner_target.py`), OTA-offer no-op.
- **Unique limits.** Hostname ≤48 bytes; sends the birth date (`bd`) in the roster, which no other model
  does (`12-yow-design.md` section 6.3); carries pulse wave velocity and vascular age, which no other
  supported model measures.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 2231 | 973,212 B | `9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1` (SHA-1 `8052ad37991f5eb32ed1e57c9553160f905c4f9f`, independently quoted in `TomAnthony/YourOwnWeigh` issue #8, **web**) | `http://cdnfw.withings.net/wbs04/wbs04_2231_1xHtQN.bin` | **code**, `pkg/yow/profile/firmware.go` |
  | Patched (YOW) | 101 | 981,404 B | `1596278ebdf4ba09bc22e7b519087add8f2e5548f630fad235cbdb2f24681a6d` | n/a | **code**, `pkg/yow/profile/firmware.go` |

#### WBS05 / WBS05S Body+

- **Security.** HTTP or HTTPS, SHA‑256 login hash. **WBS05** (v1651) stock firmware carries a factory
  client certificate and Ed25519 signature-scheme negotiation against `wbs05-ws.withings.net/cgi-bin`,
  needed only for that vendor path, not for an owner server (**code**, YOW's `firmware/wbs05/v1651/README.md`,
  which also records the login material as "SHA-256 over `MAC:secret:nonce`" and the offer fields as
  "`syp.blc` / `syp.sha1`", quoted directly). **WBS05S** (v171) stock firmware is stricter still before
  patching: Ed25519-only `ClientHello`, a built-in root-CA chain check, a 534-byte HTTP-reader limit and
  `max_fragment_length` 512 (**code**, `firmware/wbs05s/v171/README.md`); the patch removes the chain
  check for the owner path only ("Owner HTTPS only" rows in that README) and, unlike every other model
  documented in this repository, **raises its TLS record limit to 8192 bytes, not 4096** — the general
  4096-byte figure in `12-yow-design.md` section 2 does not hold for WBS05S once patched, because a real
  CA-issued chain (tested against a live Let's Encrypt/Traefik deployment) did not fit under 4096
  (**code**, same README, "Limits" section, confirmed on hardware). Both models' firmware is checksummed,
  not signed, and OTA is unconditionally disabled.
- **Withings-API/DexaFix changes needed.** None; both fully supported.
- **Firmware patches already made.** TLS/host redirect (model-specific hooks per README), startup-screen
  swap, OTA-offer no-op; WBS05S additionally needed the fragment/record-size rework above.
- **Unique limits.** WBS05S's 8192-byte handshake-record ceiling (above) is unique among the documented
  models; a server whose TLS chain or reply exceeds that for this model specifically will fail where it
  would not on WBS13/WBS06/WBS04.
- **Known firmware files:**

  | Model | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- | --- |
  | WBS05 | Stock | 1651 | 919,180 B | `6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc` | `http://cdnfw.withings.net/wbs05/wbs05_1651_LJ24pf.bin` | **code**, `pkg/yow/profile/firmware.go`; same URL quoted in YOW's `wbs05/v1651/README.md` |
  | WBS05 | Patched (YOW) | 100 | 923,276 B | `0fb9543739ca4c17eadcb2225ae3b1ee0d48b136bdf57507b1f9c2206ed1b483` | n/a | **code**, `pkg/yow/profile/firmware.go` |
  | WBS05S | Stock | 171 | 983,600 B | `70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a` | `http://cdnfw.withings.net/wbs05s/wbs05s_171_jm1oTs.bin` | **code**, `pkg/yow/profile/firmware.go`; same URL quoted in YOW's `wbs05s/v171/README.md` |
  | WBS05S | Patched (YOW) | 100 | 987,696 B | `09522bfa560739ce43d976076562f1324046948540092dc92830e73a38b4751e` | n/a | **code**, `pkg/yow/profile/firmware.go` |

#### WBS03 / WS-30

- **Security. HTTP only, no TLS at all.** Login hash is **MD5**, not SHA‑256, of `<auth>:<secret>:<once>`
  with no `hashmethod` marker on the wire (**code**, `12-yow-design.md` section 6.3). Every sync,
  including the one-time code and the reply, is plain text on the LAN. Firmware is checksummed, not
  signed (YOW's own disassembly; `20-ota-firmware-plan.md` section 2 names WS‑30/WBS03 explicitly as
  disassembled alongside WBS13). Vendor OTA offer present; `20-ota-firmware-plan.md` section 3 rates this
  model "plausible" for a pushed OTA but flags that, being HTTP-only, both the offer and the download
  travel in clear text, so the MITM concern in that plan's section 6 is immediate here, not conditional
  on DNS or routing control.
- **Withings-API/DexaFix changes needed.** None; fully supported.
- **Firmware patches already made.** WPP command `0x170` owner-hostname write, startup bitmap swap
  (`patch.py`, `owner_patch.c` in YOW's tree).
- **Unique limits.** Hostname ≤59 bytes (longer than the SHA‑256 models' 48); HTTP-only, so no HTTPS
  option exists at all, unlike every scale above.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 921 | 742,812 B | `4eb3f9a5390faae2c11421ac388e5450bddc31449f3153f59daca1b10b0eaf48` | `http://cdnfw.withings.net/wbs03/wbs03_921_dR7wKb.bin` | **code**, `pkg/yow/profile/firmware.go`; same URL quoted in YOW's `ws30/v921/README.md`; also crawled and archived by the Wayback Machine ([2026-10-29 snapshot](https://web.archive.org/web/20261029203013/http://cdnfw.withings.net/wbs03/wbs03_921_dR7wKb.bin), **web**, archive.org CDX API) |
  | Patched (YOW) | 102 | 746,908 B | `97d0bbd2cbbdfb81872f05aa6a395d2c3c856553ec3ecf89e679a1fc6dabb34a` | n/a | **code**, `pkg/yow/profile/firmware.go` |

#### WBS02 / WS-50

- **Security.** HTTP only, MD5 login hash, same shape as WS‑30 (**code**, `12-yow-design.md` section
  6.3). Firmware checksummed, not signed. OTA offer present.
- **Withings-API/DexaFix changes needed.** None; fully supported.
- **Firmware patches already made.** WPP `0x170` owner-hostname write, startup bitmap swap, same pattern
  as WS‑30 (`ws50/v1721/patch.py`, `owner_patch.c`).
- **Unique limits.** Hostname ≤59 bytes; HTTP-only.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | SHA-1 | URL | Source |
  | --- | --- | --- | --- | --- | --- | --- |
  | Stock | 1721 | 752,448 B | `4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86` | `6f3af68e8a9b063322eb0ff45245fa2e8c5357bc` (matches the vendor firmware offer) | `http://cdnfw.withings.net/wbs02/wbs02_1721_qrH14m.bin` | **code**, `pkg/yow/profile/firmware.go` (SHA-256) and YOW's `ws50/v1721/README.md` (URL and SHA-1) |
  | Stock (older, no hash published) | 1701 | 752,636 B | unknown | unknown | `cdnfw.withings.net/wbs02/wbs02_1701.bin` (plain HTTP, no random suffix on this older filename, unlike every build above) | **web**, `SaeYoshizaki/Quarant` (a public academic-traffic re-analysis repository), citing a packet capture of the device fetching its firmware over HTTP in a public IoT-traffic research dataset (the `iotraffic`/UNSW "Withings Smart Scale" capture referenced by Ren et al., *Network-Level Security and Privacy Control for Smart-Home IoT Devices*, 2015); no SHA-256 or SHA-1 was published for this older build, and the file is not known to be archived anywhere this page could reach, so it was not independently verified |
  | Patched (YOW) | 1023 | 756,544 B | `3ed6bcf5d282f84d022644a21d78f577650bd55e9f354607fcdcd5d3938dff4e` | unknown | n/a | **code**, `pkg/yow/profile/firmware.go` |

### 10.2 Scales not yet supported

| Model | Security | Withings-API/DexaFix changes needed | Firmware patches needed | Unique limits | Known firmware files |
| --- | --- | --- | --- | --- | --- |
| WBS01 | **unknown** — too old for any source read here to cover; no FCC exhibit or teardown found | a new `pkg/withings/model` entry and a from-scratch YOW model, if ever pursued; nothing planned | unknown; would start from zero, no prior firmware analysis exists | unknown | none found. Looked: GitHub code search for `cdnfw.withings.net/wbs01`; the Wayback Machine's CDX index of every archived path under `cdnfw.withings.net` and `withings.net` generally (6 firmware files total archived there, none for this model); general web search. All came up empty |
| WS-40 | **unknown**; even Wi-Fi itself is only presumed (same generation as WBS01/WS-30) | same as WBS01 | unknown | child-specific UI; otherwise unknown | none found. Looked: the same three methods as WBS01 above (GitHub code search for `ws40`/`ws-40` CDN paths was rate-limited mid-research and not retried; the Wayback and general-web legs came up empty) |
| WBS09 Body Pro | **unknown**; connectivity itself only presumed | unknown | unknown | professional/clinic scale; unknown if it differs from WBS13's generation | none found. Looked: GitHub code search for `cdnfw.withings.net/wbs09`; Wayback Machine CDX index of `withings.net`; general web search for the model code alongside "firmware"/"cdnfw" |
| WBS08 Body Scan | DexaFix already reaches it, but **only over the public cloud API** (`POST /measure action=getmeas`, OAuth2, ordinary public-CA HTTPS — a different, already-authenticated channel from the scale wire protocol this page is about; `docs/developer/09-withings-api-notes.md` "What DexaFix asks for"). Its **wire** protocol to a server (if any, as opposed to only the cloud sync this scale is known to use) is unconfirmed | none for the cloud importer (already implemented); a wire-protocol importer would need the same per-model work as section 2's table, starting from zero | unknown; no firmware obtained or disassembled for this page | sends segmental values, nerve-health score, ECG/AFib — richer than any YOW-supported model, all only via the cloud path today | none found. The only `wbs08` string found anywhere in this research is a **fake test fixture** in `TomAnthony/YourOwnWeigh`'s own `server/ts/tests/withings_protocol.test.ts` (a mocked `http://cdnfw.withings.net/wbs08/wbs08_1181.bin` with a placeholder SHA-1 of all `a`s and session data literally named `"private"`) — this is unit-test scaffolding reusing a plausible-looking URL, not evidence of a real firmware file, and is explicitly **not** cited as one. Beyond that: Wayback Machine CDX index of `withings.net`, general web search — both empty |
| WBS12 Body Comp | **unknown**; may share hardware with WBS13 by name/number but not confirmed (section 1) | unknown | unknown | unknown | none found. Looked: GitHub code search for `cdnfw.withings.net/wbs12`; Wayback Machine CDX index of `withings.net`; general web search |
| WBS14 Body Pro 2 | **unknown**; presumed same line as WBS09 | unknown | unknown | unknown | none found. Looked: GitHub code search for `cdnfw.withings.net/wbs14`; Wayback Machine CDX index of `withings.net`; general web search |

#### WBS15 BodyScan 2

- **Security.** Materially different from every YOW-supported model, and now documented in detail by
  [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study)'s
  `docs/BODY_SCAN_2.md` (**web**, re-read directly at commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc`
  for this update, superseding the earlier **web, summarised** reading of this device). Body Scan 2 uses
  **TLS 1.3 over BLE**, with the scale acting as the TLS **client** and the companion app as the TLS
  **server**, negotiating `TLS_CHACHA20_POLY1305_SHA256`; a connection succeeds only with "a valid,
  existing account-specific Ed25519 certificate" issued by Withings, and a self-signed certificate is
  rejected with a `bad_certificate` alert (same rejection reported for WBS16 and BeamO). Separately from
  that TLS identity, the device also completes an Ed25519 **device-proof** exchange (`0x09B2`, a 32-byte
  challenge/response, distinct from the TLS certificate) and an authenticated, device-bound firmware
  **approval** exchange (`POST https://scalews.withings.net/cgi-bin/v2/firmware`, `action=getupdate`,
  carrying the device's session id and a fresh challenge). The approval response, when granted, returns a
  `url`, `version`, `md5`, `sha1`, `signature` and `sha512`; the signature is verified with a **32-byte
  raw Ed25519 public key embedded in the firmware itself** (identical across the three revisions below)
  over exactly **102 bytes**: `SHA-512(firmware)[64] || device MAC[6] || fresh update challenge[32]` — not
  a signature over the firmware file directly. `rworne` reports this message layout and key as
  cryptographically confirmed against a real 1831 approval. Firmware updates are therefore
  **challenge-bound and Ed25519-signed**, not CRC-only (see the cross-device finding above).
- **Withings-API/DexaFix changes needed.** A wire-protocol import, if pursued, would need an entirely new
  transport (BLE with TLS 1.3, not the scale's HTTP(S) sync protocol `pkg/withings/proto` implements) and
  is not a fit for the gateway's current HTTP-only model at all; this is new ground, not an extension.
- **Firmware patches needed.** None are known to exist. The challenge-bound Ed25519 approval above is the
  same family already reported for this device's siblings (WBS16, BeamO, BPM Vision/BPM Pro 2) and is the
  reason no YOW-style unsigned-rebuild patch is known to be possible: the blocker is obtaining a validly
  signed, device-bound approval and URL in the first place, not the on-device flashing step. `rworne`
  notes no public-key signature check in the *bootloader's* own flashing path on the newer devices it
  examined (CRC-32 only, same as the older scales) — but that does not reopen a patch path, because the
  signed approval step gates getting a URL and an authorized image at all.
- **Unique limits.** TLS over BLE (not Wi-Fi HTTP) is itself the unique property; nothing about a
  Wi-Fi-side limit was found. The main/BLE MCU is identified from FCC internal-photo exhibits as an
  **STM32WBA62PG** (Arm Cortex-M33 with TrustZone, up to 100 MHz, 1 MiB flash, 256 KiB SRAM,
  [ST part page](https://www.st.com/en/microcontrollers-microprocessors/stm32wba62pg.html)), and the same
  FCC exhibits show an **unpopulated cellular connector footprint** (`J1100`/`CELL`) — a hardware
  provision, not an announced cellular variant, per `rworne` (**web**, citing
  [the XNAWBS15 filing](https://fccid.io/XNAWBS15) directly).
- **Known firmware files.** No complete, usable download URL was found (the CDN path's final filename
  component — the access-bearing random suffix every other model's known URL has — is deliberately
  redacted in the only source that has it). What *is* now known, from `rworne`'s direct static analysis of
  a physical unit's SPI flash (two complete reads, byte-for-byte matching, every container/component CRC
  passing), corrects this page's earlier "packages 1831 and 1811 by number only, no file, size or hash
  published":

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 1781 | 1,709,844 B | `e1dd0b8378189ed357370f122159477a1781784c4e885516c017ae6f08d92b16` | `https://cdnfw.withings.net/wbs15/wbs15_1781_[REDACTED].bin` (final suffix withheld by the source) | **web**, `rworne/withings-ble-protocol-study` `docs/BODY_SCAN_2.md`, direct firmware extraction from a physical unit's flash, re-read directly for this update |
  | Stock | 1811 | 1,710,148 B | `3fde0abb7c648f8f44c8c8ef8834260f101877e93eee230222d62ae38372caf8` | same pattern, suffix withheld | **web**, same source; retained in flash bank 1 alongside 1831 on the tested unit |
  | Stock | 1831 (current at analysis time) | 1,710,660 B | `0add0af1bcf825c4c1c23996d017449c5550edee2bbc62606332393e86c1a519` | same pattern, suffix withheld | **web**, same source; retained in flash bank 0; the source's own server-response example (quoted above) shows this exact filename pattern and version, confirming the CDN host and path structure even though the random suffix itself is not published |

  No independent source supplied the missing suffix, and this page does not guess it. A device owner with
  a unit in hand could, per `rworne`'s own method, complete the authenticated approval flow and capture
  the real URL themselves; that is firmware-specific fieldwork, not something a web search finds.

#### WBS16 BodyFit

- **Security.** The most thoroughly documented of the unsupported devices, from
  [`rworne/withings-ble-protocol-study` issue #5](https://github.com/rworne/withings-ble-protocol-study/issues/5)
  and [`TomAnthony/YourOwnWeigh` issue #36](https://github.com/TomAnthony/YourOwnWeigh/issues/36)
  (**web, summarised** for both — quotes below are as extracted by an automated page summary, not a
  direct read of the raw issue text, so treat exact wording as approximate):
  - BLE pairing uses "the proprietary Withings GATT service and communication characteristic
    `00000005`", then a WPP probe that returns a valid TLS `ClientHello` for **TLS 1.3**, with
    **X25519** key exchange, **Ed25519** certificates and **`TLS_CHACHA20_POLY1305_SHA256`**.
  - A self-signed Ed25519 certificate is rejected with a `bad_certificate` alert; only "the
    Withings-issued private key and cert" are accepted. That credential is "assigned during initial
    pairing of the scale" and "requires a live Internet connection" the first time; Withings reportedly
    "never seem to rotate the cert or keys" afterwards.
  - It has a **BLE-only mode** (no Wi-Fi configured at setup) in which local measurements still reach
    the official app with the phone in airplane mode, Bluetooth only.
  - **Firmware is Ed25519-signed and challenge-bound, not CRC-only**: "You cannot request firmware
    without having a scale in your possession to generate the secrets," the scale completes a
    challenge/response against a key "stored on the scale during factory provisioning" that "is not in
    the firmware images," the server then returns "a download URL, a digital signature, and a series of
    hashes," and the scale validates the signature and hash before flashing. This blocked YOW from
    adding support: the feature request was closed "not planned" for exactly this reason.
  - A firmware string "441" was reported for one unit in BLE-only mode, but no corresponding image,
    size or hash was found in what this page could read.
- **Withings-API/DexaFix changes needed.** Same conclusion as WBS15: a BLE+TLS-1.3 transport is not an
  extension of `pkg/withings/proto`'s HTTP(S) scale protocol; it is a different kind of device
  integration altogether, and the signed/challenge-bound firmware above means the firmware side of a
  YOW-style approach (TLS/host redirect by re-flashing) has no known path in, as of this research.
- **Firmware patches needed.** None known to be possible with public information; the maintainers of
  the issue above treat this as blocked pending a debug-console or other hardware entry point, not a
  firmware-analysis task.
- **Unique limits.** The Ed25519/challenge-response firmware gate is itself the limiting factor; no
  Wi-Fi-side limit (hostname length, record size) was found because no one has reached that layer yet.
- **Known firmware files.** None found. No image, URL or hash was published in either source read for
  this page.

### 10.3 Blood pressure monitors

| Model | Notes |
| --- | --- |
| WPM02 (original BPM) | **unknown**; even Wi-Fi vs. Bluetooth-only is unconfirmed (section 1). No security, firmware or OTA information found. No firmware files found. Looked: GitHub code search for `cdnfw.withings.net/wpm02`; the Wayback Machine's CDX index of `withings.net`; general web search — all empty |
| WPM06 BPM Connect Pro | presumed Wi-Fi + BLE (section 1); no reverse-engineering source found for this specific SKU. No firmware files found. Looked: GitHub code search for `cdnfw.withings.net/wpm06`; Wayback Machine CDX index of `withings.net`; general web search — all empty |

#### WPM05 BPM Connect

- **Security.** Wi-Fi 2.4 GHz plus BLE, confirmed by Withings' own marketing (section 1). Withings'
  **own support site**, not a reverse-engineering source, documents firmware delivered **wirelessly
  through the Health Mate app** rather than a direct download — see "BPM Connect – New firmware release
  1501" and the "1581 Release Note (U.S. Only)" at `support.withings.com` (**web**, official Withings
  pages, found by search; fetched only as search-result summaries, not read in full for this page).
  [`rworne/withings-ble-protocol-study`](https://github.com/rworne/withings-ble-protocol-study)'s
  `docs/BPM_CONNECT.md` (**web**, re-read directly at commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc`
  for this update) reports an unresolved existing-association `0x0128` authentication exchange that
  returned error `−6` during repeated pairing attempts in its capture, a completed setup that uses plain
  WPP frames directly over BLE with **no TLS wrapper observed** (unlike WBS15/BeamO/BPM Vision), and that
  firmware **1501 is independently verified Ed25519-signed**: "signature verification confirmed the
  integrity of the signed package content for the examined revision" against the embedded verification
  key — i.e. this device, unlike the YOW-supported scales, is **not** a CRC-only-checked image even on
  this firmware. The same document is explicit that this does **not** demonstrate the newer
  challenge-bound (`0x09B2`/`0x09C1`) approval sequence on this device: "the observed setup uses older
  association/configuration operations," so whether BPM Connect's signing is challenge-bound like
  WBS15/BeamO/BPM Vision, or signed-but-static like the scheme itself may allow, is unresolved for this
  model specifically. Bootloader version in the captured unit: 7.
- **Withings-API/DexaFix changes needed.** A new, from-scratch wire-protocol parser in `pkg/withings`
  (nothing today speaks to a BPM over Wi-Fi) or, more likely given Ed25519 signing, no wire-protocol
  path at all; and resolution of the `model_id` ambiguity already flagged in section 1 (42, observed by
  our own cloud importer, vs 45, quoted from Withings' SDK docs) before any cloud-side work either.
- **Firmware patches needed.** Given the Ed25519-signed firmware reported above, **a YOW-style
  unsigned-rebuild patch is not known to be possible** for this device; this differs from every
  YOW-supported scale and should not be assumed solvable the same way.
- **Unique limits.** None found beyond the signing gate above.
- **Known firmware files.** No complete URL found (Withings' support articles name only version numbers —
  1501, 1581; an earlier report mentions 1261 — delivered through the app, never a direct file). The
  filename and a full hash for one revision are now known from direct firmware extraction, though still
  without a working download URL:

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 1501 | 950,756 B | `ba5daa1fc92e6dbc246f73ef57170d4ce175b1e687206c7af751a5283889b307` | `cdnfw.withings.net/wpm05/wpm05_1501_[REDACTED].bin` (final suffix withheld by the source) | **web**, `rworne/withings-ble-protocol-study` `docs/BPM_CONNECT.md`, direct firmware extraction, re-read directly for this update |

#### WPM07 BPM Pro 2 / BPM Vision

**Correction to this page's section 1 and section 6**: this model previously said "2024 filing, no
public teardown found at all." That was wrong — `rworne/withings-ble-protocol-study`'s `docs/BPM_VISION.md`
(**web**, read directly at commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc`) is a substantial, dated
2026-12-20 teardown of this exact model, found during this update's research specifically because the
task asked to check that repository's per-device docs rather than only its issue tracker. The device is
sold under two names on the same hardware: **BPM Pro 2** (the medical/clinical channel, with an added
cellular daughtercard) and **BPM Vision** (the consumer retail product, launched at CES 2025, on sale in
the US from 2025-04-02 and the EU from 2025-10-06, FDA-cleared,
[Withings press release](https://media.withings.com/press/press-releases/bpm-vision-launch/BPM-Vision-US-Availability.pdf)).
Regulatory model: **WPM07**, reference **WPM07-08**, FCC ID **XNAWPM07** (the filing index itself is
titled "BPM Pro 2"). Confusingly, the **firmware and wire-protocol namespace spells the model `WPM08`**
(and `WM08` in one firmware-internal context) — a different spelling in a different namespace from the
regulatory code, which `rworne` flags explicitly and this page preserves rather than "fixing."

- **Security.** The captured setup uses plain WPP frames directly over BLE with **no TLS wrapper**
  (unlike WBS15/BeamO) — this device's protocol is structurally closer to BPM Connect's than to Body
  Scan 2's. It does use the same **challenge-bound, Ed25519-signed firmware-approval scheme** as
  WBS15/BeamO (see the cross-device finding above): a `0x09B2` device-proof exchange, a separate `0x09C1`
  secure-update negotiation, and a signed approval over the firmware's SHA-512, the device's MAC and a
  fresh challenge. No public-key check was found in the *bootloader's* own flashing path (CRC-32 only,
  same note as WBS15/BeamO), but obtaining the signed approval and URL in the first place is still gated.
  The main MCU is an **STM32WB55VGY6** (the same WB55VG variant BeamO uses, in a different package),
  identified from an FCC internal-photo exhibit. A type-12 firmware component is **byte-for-byte
  identical** to the corresponding BeamO 781 component (the encrypted STM32WB55 wireless-coprocessor
  image), and a type-13 component matches the Wi-Fi firmware already documented for WBS15/BeamO — i.e.
  this device shares bundled sub-components with the other newer-generation devices, not just the signing
  scheme.
- **Withings-API/DexaFix changes needed.** A new, from-scratch wire-protocol parser (closer in shape to a
  single-reading BPM than to a scale's `measuregrps`, same reasoning as section 3), or — given the
  Ed25519 signing above — more likely no wire-protocol path at all; `model_id` was not independently
  resolved by this research for this specific model.
- **Firmware patches needed.** None known to be possible, for the same reason as WBS15/BeamO/BPM Connect:
  the challenge-bound signed approval blocks obtaining an authorized URL and file in the first place.
- **Unique limits.** The clinical "BPM Pro 2" variant adds a cellular daughtercard (hardware difference,
  not a protocol one); the device stores two complete firmware packages across its two flash banks
  (a current one and one retained older one), the same pattern `rworne` found on WBS15 and BeamO.
- **Known firmware files.** No complete URL found (same redacted-suffix limitation as every other
  newer-generation device above). Filename, size and hash for the current revision, plus size for the
  retained older one, are known from direct firmware extraction:

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock (current at analysis time) | 221 | 1,247,316 B | `51c582f252c52ddb15185970cf0d39986c8b6d5aff6fb086ecc1da8de55e1830` | `cdnfw.withings.net/wpm08/wpm08_221_[REDACTED].bin` (final suffix withheld by the source; note the `wpm08` firmware-namespace spelling) | **web**, `rworne/withings-ble-protocol-study` `docs/BPM_VISION.md`, direct firmware extraction, matched byte-for-byte against the downloaded file |
  | Stock (retained older build, bank 1) | 121 | 1,240,996 B | not published (only a component header CRC, `31441CCD`, is given — that is not a file hash) | not published | **web**, same source; component-level diff shows Italian-language UI added and ECG wording changed between 121 and 221 |

#### WPM04 BPM Core

- **Security.** Dual Wi-Fi/BLE, setup needs a phone (section 1). No reverse-engineering project or
  protocol study was found that covers this model specifically (the `rworne` study and the web search
  for this page both came up empty for BPM Core).
- **Withings-API/DexaFix changes needed.** Unknown; closer in shape to BPM Connect than to the sleep
  mat (one reading, plus ECG and stethoscope channels), per section 3's reasoning, but nothing confirms
  whether its firmware-signing story matches BPM Connect's or a newer, fully challenge-bound one.
- **Firmware patches needed.** Unknown; no firmware obtained or analysed for this page.
- **Unique limits.** Adds ECG and digital-stethoscope channels, richer than BPM Connect; no protocol-level
  limit found.
- **Known firmware files.** None found. Looked: GitHub code search for `cdnfw.withings.net/wpm04`; the
  Wayback Machine's CDX index of `withings.net`; general web search alongside "firmware"/"cdnfw" — all
  empty.

### 10.4 Sleep trackers

#### WSM02 Sleep / Sleep Analyzer

- **Security.** The richest source for this family is
  [nphil/openthings](https://github.com/nphil/openthings) (**web**, its own `README.md`, re-read
  directly for this page, and **web, summarised** for the issue tracker quotes below). Its `README.md`
  states the mat is reached over "HTTPS on port `8445`, HTTP on `8085`, live data on UDP `8446`" — more
  specific than, and a refinement of, this page's earlier "daily local HTTPS telemetry" wording in
  section 3, which did not have the exact ports. The project's firmware is "configured so the mat will
  accept that server's certificate instead of Withings' cloud," but no exact certificate-validation
  policy (full chain check vs. host-only vs. accept-any) was stated in what this page could read, and no
  BLE GATT characteristic UUID for onboarding was found in the README text itself (only in
  `rworne/withings-ble-protocol-study`, which names "the proprietary Withings GATT service and
  communication characteristic `00000005`" for the newer TLS-over-BLE devices — whether the same
  characteristic number applies to this older, non-TLS-over-BLE mat is **unconfirmed**). Firmware
  signing was not discussed for this device by any source read for this page; treat as unknown, not as
  "CRC-only" by assumption, since WSM02 (bootloader 6) is a different hardware generation from the
  disassembled scales (bootloaders 2–15 per section 6 of the earlier revision of this page) and from the
  newer BLE-TLS devices alike.
- **Withings-API/DexaFix changes needed.** As section 4 already describes: a new sleep-report endpoint
  and parser in `pkg/withings`, a new series-shaped storage model in the body service, a per-side
  (not per-user) recognition rule, and, if the UDP channel is ever supported, an entirely new listener
  kind under `serve yow`. Nothing in this new research changes that conclusion; the port numbers above
  refine it, they do not simplify it.
- **Firmware patches needed.** `nphil/openthings` reports a working, custom patched firmware at version
  **104** (superseded by **105**, "v104 still works") built from a **stock v6201** image, on
  **bootloader 6** (**web**; the version numbers are a direct quote from the issue thread, see the
  firmware-file table below). The project explicitly ships no proprietary binaries, only patch recipes
  a user applies to their own dumped image — the same shape as YOW's own approach, but a different
  codebase and licence, consistent with what this page already said in section 6.
- **Unique limits.** Two reported BLE hardware variants of the same model code (section 1; unconfirmed
  which is more common); the UDP 8446 channel, which no scale this repository supports has an equivalent
  of.
- **Known firmware files:**

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock | 6201 | 914,360 B | `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3` — **resolved**: this page's earlier revision flagged a one-character discrepancy in the openthings thread's own text (`eeb` vs `ecb` at one position). A second, independent source now agrees with the `ecb` reading: `rworne/withings-ble-protocol-study`'s own `docs/SLEEP.md` and its machine-readable `docs/examples/SLEEP_FIRMWARE_6201_INVENTORY.json` (**web**, read directly at commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc`) both give this exact `...ecb87c6cea...` digest independently of the openthings thread. Two independent sources agreeing meets this page's own bar for treating a value as corroborated rather than unverified, though neither is this page independently hashing the file itself | `https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin` | **web, summarised**, [`nphil/openthings` issue #1](https://github.com/nphil/openthings/issues/1), quoting the maintainer's own reply, corroborated by **web**, `rworne/withings-ble-protocol-study` as above |
  | Patched (openthings) | 104 (superseded by 105) | unknown | unknown | not published (built locally from the stock image, per the project's own policy) | **web, summarised**, same issue |

#### WSD01 Smart Sleep Dock (companion to WSM01, not a row in section 1)

The original 2014 Aura system (section 1's "Aura Smart Sleep Sensor," WSM01) is actually **two** devices:
the under-mattress sensor pad (WSM01) and a bedside **dock** — an alarm clock with a wake-up light and
sound system, marketed as "Aura Connected Alarm Clock" — that is the Wi-Fi-connected half of the pair.
Its model code, **WSD01**, was not in section 1's table (added here, not there, to keep this page's
per-row scope matching the original tables).

- **Known firmware file.** The Wayback Machine's CDX index of `withings.net` (queried for this update)
  lists one crawled, HTTP-200 capture of
  `http://cdnfw.withings.net/wsd01/wsd01_1008.bin`, dated 2025-08-17 (the file itself reports an
  HTTP `Last-Modified` of 2017-03-14, i.e. it was served unchanged for years before being crawled). This
  page downloaded that one Wayback Machine snapshot directly (not Withings' own server) to verify it,
  computed its SHA-256, and deleted the local copy afterwards: **21,713,072 bytes**, SHA-256
  `dc87331354d10246f2731a6f8422dc764501bc2233e444af1f72c9a153bcfdbb`. The file's first bytes contain the
  ASCII container magic `fpkg` followed by an embedded `WSD` model marker, consistent with a genuine
  Withings firmware container rather than an unrelated file served from the same path. No security,
  OTA or patch information was found for this device; it was not part of this page's or any
  reverse-engineering project's analysis, and is listed here only because the firmware file itself
  turned up while searching the same CDN host for every other model in this section.

#### Sleep Rx

- **Security, API/DexaFix and firmware needs.** No source read for this page — including the new web
  research done for this section — found anything specific to the Rx SKU beyond what section 1 and its
  caution paragraph already say: it is **unconfirmed** whether it is hardware- or firmware-identical to
  the consumer WSM02 above. Until that is confirmed, treat every finding in the WSM02 subsection as
  **inapplicable** to Sleep Rx, not merely unconfirmed for it.
- **Unique limits.** The FDA 510(k) clearance (K231667) and prescription/clinician-only distribution
  (section 1) are the only confirmed unique facts.
- **Known firmware files.** None found. Looked: the same three methods as WBS01 above (GitHub code
  search, Wayback Machine CDX, general web search), plus specifically checking whether Sleep Rx has its
  own FCC filing or model code distinct from WSM02 (it does not appear to; section 1) — all empty.

### 10.5 Other Wi-Fi products (not a priority; see section 1)

#### BeamO (SCT02; not in section 1's original tables under its own name — see the correction there)

- **Security.** [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study)'s
  `docs/BEAMO.md` (**web**, read directly at commit `16937cdc9d1a4769c9b052b7826b2a387f57c5cc`) is a
  substantial teardown. The captured factory-reset pairing and regional-setup exchanges use plain WPP
  directly over BLE with **no TLS wrapper observed** in those captures, but static analysis of firmware
  781 shows BeamO **ships a complete embedded WPPS (TLS 1.3 over BLE) stack** based on `picotls`, sharing
  the same architecture documented for Body Scan 2 — conditionally registered as a GATT characteristic
  only once a client TLS certificate is provisioned, using `TLS_CHACHA20_POLY1305_SHA256` and Ed25519
  client certificates (scheme `0x0807`). Firmware updates use the same **challenge-bound, Ed25519-signed**
  scheme as WBS15/BPM Vision (102-byte signed message, see the cross-device finding above); the
  bootloader (component 4, v4) itself does CRC-32 checks only, same caveat as the other newer devices.
  Main MCU: **STM32WB55VGQ6** (Cortex-M4 + Cortex-M0+ wireless core, no TrustZone), identified from an FCC
  internal-photo exhibit; a cellular-equipped variant exists per the same FCC filing (grant references
  transmitter `2AAGMGM02SA`), not necessarily populated on every retail unit.
- **Withings-API/DexaFix changes needed.** None planned; this is not a body-composition device (section
  1's "out of scope" framing for Thermo/baby-monitor-class products applies equally here), so no wire
  protocol or storage work is proposed for it on this page.
- **Firmware patches needed.** None known to be possible, same blocker as WBS15/BPM Vision/BPM Connect:
  the challenge-bound signed approval, not the bootloader, is what is gated.
- **Unique limits.** A type-13 Wi-Fi-firmware component is byte-for-byte identical to the one documented
  for WBS15's 1831 package; a type-12 component is byte-for-byte identical to BPM Vision's. Both firmware
  banks on the one unit `rworne` examined were retained and independently CRC-valid (revisions 691 and
  781), the same "two live packages at once" pattern as WBS15 and BPM Vision.
- **Known firmware files.** No complete URL found (same redacted-suffix limitation as the rest of this
  generation):

  | Build | Version | Size | SHA-256 | URL | Source |
  | --- | --- | --- | --- | --- | --- |
  | Stock (current at analysis time) | 781 | 1,326,820 B | `e1da7439eda074c924e853d2c57ab178d8b36a6f1222d688c224f56484449052` | `cdnfw.withings.net/sct02/sct02_781_[REDACTED].bin` (final suffix withheld by the source) | **web**, `rworne/withings-ble-protocol-study` `docs/BEAMO.md`, direct firmware extraction, matched byte-for-byte against the downloaded file |
  | Stock (retained older build, other bank) | 691 | 1,291,680 B | not published (only a component CRC, `64FF91C4`, is given for the main application — that is not a file hash) | not published | **web**, same source |

#### Everything else in this table: no new information

No new security, API, firmware-patch or firmware-file information was found for any of the remaining
rows beyond what section 1 already states, despite specifically searching for each this time (GitHub
code search for `cdnfw.withings.net/<model>`, the Wayback Machine's CDX index of the whole `withings.net`
domain — which lists only six firmware-like paths total, all already covered above or out of scope — and
general web search): Smart Baby Monitor (WBP01), IP CAM (WBP02), Thermo (SCT01, whose Wi-Fi-or-Bluetooth
choice is already documented via Withings' own support page in section 1 — SCT02 is BeamO, covered
above, not Thermo; see the section 1 correction), U-Scan Station (SWPA01), U-Scan Reader (WPA02) and Data
Hub (WUP01). No firmware URL, hash or OTA/signature detail was found for any of them.

## Sources consulted

- [fccid.io/XNA](https://fccid.io/xna) (Withings SA's FCC grantee-code listing), and specific per-model
  filings read directly for this update: [XNAWPM07](https://fccid.io/XNAWPM07) (BPM Pro 2/BPM Vision,
  including its internal-photo exhibit), [XNASCT02](https://fccid.io/XNASCT02) (BeamO, including its
  internal-photo exhibit and cellular-schematic grant), [XNAWBS15](https://fccid.io/XNAWBS15) (Body Scan
  2, including both internal-photo exhibit parts)
- [device.report/withings](https://device.report/withings)
- `tomanthony/YourOwnWeigh` at commit `d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5` (`README.md`,
  `firmware/README.md`, `firmware/wbs13/v1311/README.md`, `docs/architecture.md`,
  `bridge/src/yow_bridge/models/registry.py`, `contracts/withings/README.md`)
- [nphil/openthings](https://github.com/nphil/openthings) and its issue tracker, including
  [issue #1](https://github.com/nphil/openthings/issues/1) (stock WSM02 v6201 firmware URL/size/hash)
- [rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study), re-cloned
  and read **directly** (not through a summarising fetch) at commit
  `16937cdc9d1a4769c9b052b7826b2a387f57c5cc` for this update: `docs/BODY_SCAN_2.md`, `docs/BEAMO.md`,
  `docs/BPM_VISION.md`, `docs/BPM_CONNECT.md`, `docs/SLEEP.md`, `docs/BODY_SMART.md`,
  `docs/SECURITY_DESIGN.md`, `docs/PROTOCOL.md`, `docs/COMMAND_REFERENCE.md`, `docs/TLDR.md`, and the
  machine-readable `docs/examples/*.json` inventories — this repository explicitly redacts the
  access-bearing suffix of every firmware filename it quotes and states its policy of not publishing
  usable download URLs, so every URL cited from it in section 10 above is incomplete by the source's own
  design, not by this page's choice. Its
  [issue #5](https://github.com/rworne/withings-ble-protocol-study/issues/5) (WBS16 BLE/TLS findings) was
  only read as a page summary, not directly, and is marked **web, summarised** accordingly. A copy of
  the study at a later commit, and a direct reading of issue #5, are in
  [our documentation](../research/01-about-the-withings-ble-study.md)
- [`TomAnthony/YourOwnWeigh` issue #36](https://github.com/TomAnthony/YourOwnWeigh/issues/36) (WBS16
  firmware-signing discussion, cross-referencing `rworne`'s research, **web, summarised**); its
  [issue #8](https://github.com/TomAnthony/YourOwnWeigh/issues/8) (WBS04 firmware offer/SHA-1, **web**,
  found by a `gh search code` query and read directly) and
  [issue #22](https://github.com/TomAnthony/YourOwnWeigh/issues/22) (Withings serving WBS06 v551 instead
  of v1181, **web**, found the same way); its own `docs/wbs06-v551.md`, `CONTRIBUTING.md` and
  `server/ts/tests/withings_protocol.test.ts` read directly via `gh api`/`gh search code` (the last of
  these is a **fake test fixture** for a `wbs08` URL, explicitly **not** cited as a real firmware file —
  see the WBS08 row in section 10.2)
- `gh search code` (GitHub's code-search API) for `cdnfw.withings.net/<model>` across every model code in
  section 1's tables, to find any project — not just YOW or `rworne` — that has leaked, mirrored or
  quoted a real firmware URL; this is how the WBS06 v551 and WBS04 issue-#8 findings above were found,
  and how several other models (listed as "none found" above) were confirmed to have no hits
- The Wayback Machine's CDX API (`web.archive.org/cdx/search/cdx`), queried for every archived path under
  `cdnfw.withings.net` and the whole `withings.net` domain, which turned up the WSD01 (Smart Sleep Dock)
  firmware file and independent archived copies of three already-known URLs (WBS03, WBS06, WBS13); the
  WSD01 file was downloaded from its Wayback Machine snapshot (not from Withings' own server), hashed
  directly by this page, and the local copy was deleted afterwards
- `SaeYoshizaki/Quarant` (a public repository re-analysing published academic IoT-traffic research),
  specifically `docs/claims/sweep-results.md` and `docs/claims/sweep/candidates.tsv`, for a captured, older
  WBS02 firmware file (v1701) in a public academic packet-capture dataset (`iotraffic`/UNSW, cited there
  to Ren et al., *Network-Level Security and Privacy Control for Smart-Home IoT Devices*, 2015) — found by
  `gh search code` for `cdnfw.withings.net`, not purpose-built for Withings research
- Withings' own support site: "[BPM Connect – New firmware release
  1501](https://support.withings.com/hc/en-us/articles/4483012382609-BPM-Connect-New-firmware-release-1501)"
  and the BPM Connect 1581 (U.S.) release note, found by search and read as search-result summaries;
  the [BPM Vision product guide](https://support.withings.com/hc/en-us/article_attachments/40009329405841)
  and [press release](https://media.withings.com/press/press-releases/bpm-vision-launch/BPM-Vision-US-Availability.pdf);
  the [BeamO product guide](https://media.withings.com/kits/guides/2025/beam-o/AW_PRODUCT_GUIDE_SCT02_ALL_US_G.pdf)
- Withings product/spec pages and retailer-quoted spec sheets for BPM Connect, BPM Core, Sleep
  Analyzer, Thermo (cited inline per row above)
- [AASM: FDA clears Sleep Rx mat for OSA diagnosis](https://aasm.org/fda-clears-sleep-rx-mat-for-osa-diagnosis/);
  FDA 510(k) number K231667
- `wearipedia` sample Withings Sleep API response; `joostlek/python-withings` pull requests #888 and
  #910, and issue #864 (community-maintained Python client, used here only for `model_id` values it
  quotes from captured data or Withings' own documentation, not for its code)
- This repository: `docs/developer/09-withings-api-notes.md`, `docs/developer/12-yow-design.md`
  (sections 2, 6, 16), `docs/developer/17-yow-feature-parity.md`, `docs/developer/20-ota-firmware-plan.md`,
  `pkg/models/measuretypes.go`, `pkg/models/device.go`, `pkg/withings/model/models.go`,
  `pkg/yow/profile/*.go` (including `pkg/yow/profile/firmware.go`'s pinned hashes), `AGENTS.md`, and the
  `tomanthony/YourOwnWeigh` firmware-model READMEs read directly in the checkout at commit
  `d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5` (`firmware/README.md` and each
  `firmware/<model>/<version>/README.md`)

**Section 10 marks** reused from this page's section headers: **code** (read in YOW's or our own
code/docs), **doc** (this repository's own design pages), **web** (a page read directly for this page,
including this update's direct GitHub-API/`gh` reads, archive.org fetches and FCC exhibits),
**web, summarised** (a page read through an automated summarising fetch rather than its raw text — treat
exact numbers and quotes from these as provisional), **unknown** (nothing found).
