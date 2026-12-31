# Plan: Withings Sleep mats (WSM02)

Status: **in progress, core not built yet**. This is the living plan for the draft pull request of the
branch `feat/wsm02`. Keep the progress table below current, so that the work can be picked up from here.

Checked against `main` at `be034f6` and, as text only, against
[OpenThings](https://github.com/nphil/openthings) at commit `8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114`.
**No mat has been set up or has synced with DexaFix.**

## Progress

| Step | Contents | State |
| --- | --- | --- |
| 0 | this page, branch and draft pull request | done |
| 1 | protocol package and simulated mat | done, no real capture yet |
| 2 | body storage | being built |
| 3 | main backend and store | store done (SQLite only); backend open |
| 4 | gateway | named sites done; WSM02 handlers being built |
| 4b | certificate, Compose | done; Docker check owed |
| 5 | firmware recipe | done: builds 129 and 105 match their pinned checksums |
| 6 | bridge sleep adapter | Bluetooth core done (simulated mat only); bridge commands open |
| 7 | pages and wizard | open |
| W0 | captures and acceptance on a real mat | open, needs a mat |
| 8 | dashboard and device management | open |
| 9a to 9f | firmware extras | 9a–9c server wiring built; 9d/9e in progress/partly built; 9f open |
| 10a to 10e | live stream | decoder done; listener, arming, UI open |
| 11 | firmware updates over HTTP | built: admin opt-in per pinned build, staging, offers and `/fw/<token>`; hardware capture owed |

**Owed before the pull request leaves draft.** Docker-based tests and builds are paused (2026-12-28). Not
run until that ends: the store and body tests on PostgreSQL, the real Valkey tests, `docker compose
config` and a Compose start, the proxy recipe, and `tools/yowcheck`.

## Context

DexaFix should take the nights of a Withings Sleep mat straight from the mat, as it does the weigh-ins of a scale. Before this work it only had BLE discovery and a read-only identity probe in the diagnostic CLI.

Two things changed since the first requirements page ([10-dexafix-support-requirements.md](../research/firmware-analysis/wsm02/6201/10-dexafix-support-requirements.md)) was written, and they simplify the plan:

1. **The public OpenThings project** (`nphil/openthings`, MIT) runs WSM02 mats fully locally in Home Assistant and has done it on real 6201/BL6 hardware (installed, updated, syncing). It documents a working **BLE first-install** (WPP `0x0401`–`0x0403` on a factory-reset mat), the exact owner-target protocol the mat uses to reach a local server, and the meaning of the `storewamhf` type IDs. That answers the biggest open questions in W0/W7: a stock mat *can* be provisioned without Withings, and the firmware route is a patch, not a redirect.
2. **OpenThings' recipes are in the same `YOW-recipe-v1` shape our recipe loader already parses** ([`pkg/yow/recipe/recipe.go`](../../pkg/yow/recipe/recipe.go)), and its BLE flash uses the same `0x0401/0x0402/0x0403` command family our bridge's scale OTA already speaks ([`pkg/yow/bridge/scale/ota.go`](../../pkg/yow/bridge/scale/ota.go)). So the patcher and the OTA loop are likely reusable with a WSM02 profile, not new code.

## Design decisions made while building

These replace the matching parts of sections 2 to 4.

- **Hour chunks.** Minutes are stored as one sealed document per mat, person and hour (`sleep_hours`), not
  as a row per minute: a mat reports about 525,000 minutes a year. Summaries and activity are rows of
  `sleep_records`. A minute from the detailed upload replaces a live one, never the other way round. There
  is no table of raw uploads or revisions.
- **One person at a time per mat, with a number of their own.** Each time another person gets the mat, the
  server tells the mat a new user number (`wire_id`) that is never used again. An upload that arrives late
  still carries the old number, so it goes to the person who slept there then.
- **Two secrets.** The one in the mat's identity signs its HTTP login. The account secret is ours, is
  installed over Bluetooth, and is what a later Bluetooth connection must prove.
- **The Wi-Fi join checks our server.** From build 116 on, the mat saves the network only after it reached
  `/once` on the server it was given. So the proxy entry, its certificate and the gateway must work before
  a mat is set up, and the wizard writes the server first and names what failed.
- **Sites on the gateway.** `pkg/gateway` gets named sites, each with its own host name, routes, body cap
  and request rate. The scales stay the default site.
- **Packages.** `pkg/withings/wsm02/` holds `proto`, `sim`, `store`, `live`, and later `api`, `gateway` and
  `backend`. The Bluetooth core is `pkg/yow/bridge/sleep`, its simulated mat `pkg/yow/yowtest/matwppsim`.

## Where things stand today

| Area | Already there | Missing |
| --- | --- | --- |
| Research | 6201 image analysis, BLE identity confirmed on a retail mat, the requirements spec, OpenThings' public findings | Hardware captures of a real session/upload (C1–C16) |
| Bridge diagnostic CLI | `dexafix-scale-diag` scans for Sleep, inspects both GATT layouts, probes `0x0101`, stops on a `0x0128` challenge | Everything past identity |
| Paired bridge | Scales only; refuses a Sleep identity ([`pkg/yow/bridge/scale/session.go:363`](../../pkg/yow/bridge/scale/session.go)); `wireModels` has no WSM02 ([`pkg/yow/bridge/proto/commands.go:57`](../../pkg/yow/bridge/proto/commands.go)) | A sleep device adapter |
| Patcher / recipes | Legacy 4-section container, YOW recipes, `yow-patch` worker, `yow-firmware` pins | WSM02 profile, stock 6201 pin and a WSM02 recipe |
| Server | Scale gateway (`serve yow`, TLS 1.2 P-256 fixed), households, unattributed weigh-ins, sealed stores | WSM02 protocol, session, storage, pages |

## Decisions

1. **Firmware route: patched firmware only (Route B).** Stock redirect (Route A) is dropped for now: OpenThings shows the stock mat validates the Withings Origin CA and the embedder's TLS stack is picotls TLS 1.3, so DNS interception fails TLS verification, and the BLE redirect `0x098b` needs a WPPS/TLS session that the observed retail layout does not offer.
2. **Use OpenThings' recipes (MIT) rather than write our own patch.** Treat them the way YOW's recipes are treated: copied recipe data with its MIT notice in `THIRD_PARTY_NOTICES` and an `upstream` entry, pinned by hash. The target is OpenThings' **latest build, 129** (decided 2026-12-28), and it follows their releases from there. Its recipe holds every extra of the stages below, so those stages need server work only. **Build 105 is kept as a fallback for set-up.** Known risks of 129: it has run on no real mat yet (128 has, since 2026-12-28), and from build 116 on the Bluetooth Wi-Fi join is changed and unproven on a reset mat.
3. **Mount WSM02 on the existing `serve yow` gateway** as a second handler package next to `pkg/withings/gateway`, behind the same `yow_secret` and mTLS role `yow` — no new process, secret, container or network. **TLS for the mat is left to the reverse proxy**, as the YOW proxy recipes already do for scales: the mat gets its own hostname on the proxy, the proxy terminates TLS 1.3 (ChaCha20-Poly1305, X25519) and forwards plain HTTP to `--yow-listen`. The gateway then needs two generic additions: route matching that sees the host (the mat's paths overlap the scales') and a per-route body cap (the CSV upload is larger than 128 KiB). Trusted proxies/PROXY protocol already exist for the client address. The direct `--yow-tls-listen` mode gets a WSM02 TLS config (TLS 1.3 + X25519) only after a capture shows what the patch accepts, and is not on the critical path. WSM02 shares the gateway's connection budget; it gets its own rate limit per route.
4. **Factory-reset or new mats only.** Mats still linked to a Withings account answer `0x0128`; supporting them needs the user's 32-character `kl_secret` pasted in (OpenThings supports that). That is not a planned stage.
5. **One non-stop project, worked in phases.** Nothing is a separate release: one branch and one draft PR go from the core (sessions, storage, gateway, bridge, firmware, setup) straight on to the full sleep dashboard and device management (phase 8), all OpenThings behavioural firmware extras (9a–9f), live interval/UDP support (10a–10e) and HTTP firmware updates (11), without pausing between phases. Until its phase lands a feature is simply absent: no `syp.blc`/`syp.sha1` before 11 (until then updates go over BLE, bed empty), no live stream before 10, and what build 129 sends for a later stage is accepted but unused before that stage. No clinical claims anywhere; sleep data stays out of DEXA calibration and the Withings model.
6. **Certificate and hostname.** The mat gets its own entry in the reverse proxy (e.g. `wsm02.dexafix.org`). `dexafix secrets init` issues a third certificate from the same deployment CA — `--wsm02-name` / `DEXAFIX_WSM02_TLS_NAMES`, same renewal and share rules — and places it in the proxy store at `./secrets/proxy/wsm02` (`fullchain.pem`, `privkey.pem`), exactly like `web` and `yow`. The admin settings get **WSM02 hostname** (`wsm02_host`): the gateway accepts only that Host, and the setup wizard writes it into the mat's owner target (`0x0170`, `https`).

## 1. Firmware alterations needed

- **Pin stock 6201** (`wsm02_6201_ecJHuz.bin`, 914,360 B, SHA-256 `d33481f3…13a3`) — already listed in [`pkg/withings/model/firmware.go:40`](../../pkg/withings/model/firmware.go) for download; promote it to a supported pin.
- **WSM02 recipe**: a legacy-container recipe (stock 6201 → patched build, pinned output SHA-256) that our `yow-patch` worker builds from the pinned stock image. The recipe keys match our `Recipe` struct; verify the build reproduces the pinned output hash byte-for-byte.
- **What the patch changes in the mat** (so the server knows what to expect): adds the owner-target protocol `WPP 0x0170` (persisted as `YOW1` host[:port] + http/https, ≤48 bytes), hooks the host resolver and HTTP/TLS paths, accepts our self-signed server certificate instead of Withings', raises the TLS read staging limit, expands the WPP command table, and fixes BLE OTA reliability (advertising window, post-flash disconnect timing). The patched mat still speaks the same `/once`, `/session`, `/maint`, `/v2/*` HTTP protocol; only *where* and *to whom* changes.
- **Profile and limits**: add WSM02 as a sleep profile (model 63, bootloader 6, firmware 6201/patched), validation in `pkg/yow/patch` and `pkg/yow/profile` (stack pointer, trailer, flash limit, resources), and keep WSM02 out of scale-only lookups. WSM02 must never become a valid `firmware.install` target on the scale path.

## 2. Bridge work needed

- **Sleep adapter in the Bluetooth core** (`pkg/yow/bridge/sleep` or a branched device profile), not in the scale session:
  - GATT: both layouts (model-specific `003f` pair and the shared WBS12/WSM02 pair), the identity reply decides — never the UUID or name alone; SMP Just Works when the CCCD write needs it; plaintext WPP first; WPPS/TLS only if capture shows it is needed.
  - Setup commands: `0x0101` probe, Wi-Fi scan/connect (`0x0102`, `0x0103`, `0x0104`), account-secret install `0x0134` (server-generated, relayed sealed, never in the browser or logs), time/`ctp`, owner target `0x0170` read/write (the existing scale `owner()` helper speaks the same op bytes — reuse it, but allow `host:port`), setup-complete `0x0113` (ends factory mode), reboot `0x0151`, disconnect `0x0110`. `0x010d` settings JSON only if a capture shows the patched path needs it.
  - **First install over BLE OTA** `0x0401` START → raw chunks → `0x0402` acks per window → `0x0403` done, then wait for the mat to drop the link itself. Same family as the scale `Install` loop; a WSM02 profile with its own window limits.
- **Bridge protocol**: `yow.bridge v1` is scale-shaped (`wireModels`, `firmware.generate`, `device.set_server` host rules). Add a sleep capability and a small command set (`device.scan`/`connect`/`probe` for a Sleep candidate, flash from a server artifact, Wi-Fi, target, account secret, complete/reboot). DexaFix supports only its own bridge since design goal 18, but an older `dexafix-bridge` must not be sent sleep commands, so the bridge announces the capability. Keep the existing `/api/v1/bridge/exchange` and `/api/v1/bridge/socket` door.
- **Enrolment record**: a versioned WSM02 record (MAC, firmware, bootloader, GATT layout, security mode, account/sleeper ids, setup state), MAC bound to one household like a scale; a MAC already bound elsewhere is refused without touching the secret.
- **Simulators**: a WSM02 device simulator in `pkg/yow/yowtest` for the wizard and agent tests, and real-radio support in `bridge/internal/radio` (discovery already recognizes Sleep names and the `003f` service).

## 3. Setup procedure and feature needed

A WSM02 wizard, alongside the scale one, driven from the household/owner page and DexaFix's own bridge:

1. **Reset hint**: hold the pinhole 5 s until the LED blinks; the mat then advertises in factory mode (NOAUTH) and returns identity on `0x0101`. An associated mat answers `0x0128` — tell the user to reset (or, later, paste its key).
2. **Scan and select** the Sleep candidate (name/service hint only).
3. **Connect, pair, probe**: model WSM02, firmware 6201, bootloader 6, factory state 1, hardware `0xffffff`.
4. **Flash** the server-built patched image (first install), progress reported, wait for the mat's own disconnect.
5. **Reconnect** and configure: owner target (our host[:port] and `https`/`http`), Wi-Fi credentials (sealed in the relay, never stored or logged), new local account secret, setup complete, then request a restart. If the mat keeps Bluetooth open, the bridge closes the link so setup can finish.
6. **Enrol**: device row `kind = wsm02-sleep` bound to the household, secret sealed, settings stored; the settings reply (`ind`: `mm`, `ps`, `apnea`, `highfreqsync`, `livezcr`, locale/tz) comes from the admin page as for YOW.
7. **Sleepers**: map the mat's device-side sleeper ids (bed sides) to active household members (accounts or profiles), time-ranged, with sleep-specific consent. Sleep data (heart, breathing, HRV, AFib probability, apnea index) is sensitive health data: start with **assign unassigned nights** only (moving nights between members can come later), owner sees assignment metadata, not another account's intervals.
8. The first verified login (`/once` + `/session`) completes enrolment; until then the device is pending and may not upload.

## 4. Server protocol and APIs needed

- **WSM02 handler package on the existing `serve yow` gateway** (`pkg/withings/wsm02/gateway`, mounted like `pkg/withings/gateway` in `cmd/serve_yow.go`), with generic additions to `pkg/gateway`:
  - a dedicated hostname for the mat from the `wsm02_host` admin setting, written by the setup wizard into the owner target (`0x0170`, transport `https`), so dispatch is by Host; behind the reverse proxy TLS is the proxy's job (TLS 1.3, ChaCha20-Poly1305, X25519, proxy serving the `wsm02` proxy-store certificate — proxy recipe plus W0 check); HTTP/1.1 only, no HTTP/2, no redirect;
  - route matching sees the host and a per-route body cap (the 128 KiB ceiling stays for scales); WSM02 gets its own rate limit;
  - for direct TLS (`--yow-tls-listen`, no proxy): a WSM02 TLS config (TLS 1.3 + X25519) selected by SNI after a capture confirms it, so the scale TLS 1.2 P-256 profile stays untouched;
  - every reply compact `{"status":0,"body":…}` with explicit `Content-Length` and `Connection: keep-alive` (the stock parser rejects `Content-Length` + `Connection: close`, and reuses the `/once` socket for `/session`);
  - `sessionid` at most 30 characters; unknown session or failed login → `status 2555`, which makes the mat log in again; unknown path → JSON status, never HTML;
  - own body caps and rate limits; dispatch by Host.
  - Routes: `/once` (`get`, `probe`), `/session` (`new`, `delete`), `/maint` (`action=store&source=1&type=1` summary JSON and `type=4` 19-column CSV), `/v2/measure` (`storewamhf`, model 63 `byvasistas`), `/v2/activity` (`store`, `update` with `activityid`), `/v2/event` (`fire`), `/v2/association`, `/v2/device`. A `/fw/<token>` range route only when updates are enabled later.
  - Internal door: the existing `yow_secret` and mTLS role `yow`, with a new route group under the YOW secret's guard (e.g. `/internal/v1/yow/wsm02/*`); no new secret; `wsm02_enabled` gates it separately from `yow_enabled`.
- **Certificate creator and proxy store** (`cmd/secrets_init.go`): add `dirProxyWsm02 = "wsm02"` and a third entry to `issuePublic`'s loop (`--wsm02-name`, CN `DexaFix WSM02`, files `wsm02_tls_cert`/`wsm02_tls_key` in the api directory, copies `fullchain.pem`/`privkey.pem` in `./secrets/proxy/wsm02` created alongside `web` and `yow`); the Compose `init` service gets `--wsm02-name=${DEXAFIX_WSM02_TLS_NAMES:-localhost}` and the `deploy/` comments and `docs/admin/05-reverse-proxy.md` certificate table gain the folder; the WSM02 proxy recipe (TLS 1.3, keep-alive) is added there. W0 checks that the patched mat accepts a CA-issued leaf (OpenThings reports a self-signed P-256 certificate); if it wants a self-signed leaf, `init` issues that form for this folder instead.
- **Pure protocol package** `pkg/withings/wsm02/proto`: form/query parsing, login hash (as below), reply builders, summary/CSV/`byvasistas`/activity parsers, validation, fuzz tests, plus an independent simulator.
- **Main backend** (`wsm02` handler group behind the secret guard): login/session issue and verify (constant-time, dummy hash for unknown or disabled MACs, `auth_failures` lockouts as for scales), session storage (hashed, bounded per device), upload validation and mapping, quotas and audit, settings `wsm02_*`: `wsm02_enabled`, `wsm02_host` (the hostname of the WSM02 proxy entry, e.g. `wsm02.dexafix.org`; the only Host the gateway answers for WSM02 and the value the wizard writes into the owner target), retention, bind address; redirect and update flags off.
- **Main store**: a WSM02 migration domain (tables `wsm02_devices`, `wsm02_sleepers`, `wsm02_once`, `wsm02_sessions`, unassigned pointers), sealed columns registered for `db rekey`/`db copy`, maintenance purge.
- **Body API** (`pkg/shared/bodyapi`): new device-scoped token scope (`device-sleep`), operations for device upload append/upsert, user night list/detail, device unassigned list, claim in one transaction. Body migration `00006_sleep.sql` (next free number): encrypted `sleep_records` (per device + record identity, nullable user), `sleep_uploads` (raw fragments), and projections for summaries/intervals/activity; idempotent by device identity, never hashing payloads; user deletion, export, rekey and copy coverage.
- **Internal routes for pages**: sleep nights for the user, unassigned assign/delete for household owners, admin device and sleeper mapping.
- **Semantics to build in** (from the 6201 research + OpenThings' matched data): minute rows (`storewamhf` types 44 stage, 11 hr, 57 rr, 66 pressure, 121 snoring, 129 breathing probability, 132 AHI, 153/154 HRV, 206 movement, 233 HRV quality) arriving every few minutes; the CSV upload every ~6 h **replaces** those live minutes and carries the fields live rows lack (`still_awake`, `afib_proba`, `mcu_temp`, `mic_rms`, `hrrr_gain`); stage 15 = empty bed (idle telemetry, no phantom night); summaries/activity; negative sentinels kept as sent and shown as missing, never as a diagnosis.

### What OpenThings' hub answers

Read from its `hub.py` at the commit above. It serves real mats, so the core follows it until our own
captures say otherwise.

- **Login.** The mat sends `action=new&auth=<mac>&hash=<digest>`. The digest is the SHA-256, in hex, of
  `<mac>:<secret>:<once>`, as on the scales. The secret is the one that the identity reply (`0x0101`)
  returns in factory mode, not the account secret set with `0x0134`. The hub also accepts MD5; we do not,
  unless a capture shows that a mat needs it.
- **Session reply.** `sessionid`, `syp.utc`, `ctp`, `ind` and `sp`. In `ind`: `lg` (`en_US`), `stp` and
  `tmp` (0), and the switches `mm` (true mutes the microphone), `ps`, `apnea` and `highfreqsync`. In `sp`:
  `accountids` with one number and `users` with one person (`id`, `fn` of at most 16 characters, `ht`,
  `sx`, `wt`). The hub sends made-up values for the height, sex and weight; which of them the mat uses is
  not known.
- **One person per mat.** The hub tells a mat of one user only, and a shared bed has two mats. The core
  does the same: one sleeper at a time per mat.
- **Refusals.** HTTP 200 with `{"status":2555}`, for a failed login as for an unknown session.
- **Commands** (`X-Yow-*` headers) go out only on answers to a proven session.

## 5. UI (core functional pages)

- `/u/{id}/sleep`: a "Sleep nights" list from the local `wsm02` source (source label `Sleep mat (label)`), night duration and stages; new night-detail page with timeline table, raw sentinel handling, collapsed quality details and a "device data, not a diagnosis" note.
- Unassigned nights on the household page (assign/delete), sleeper mapping on the admin WSM02 page, and the wizard steps above in `device-setup.js`.

## 6. Phase 8: full sleep dashboard and device management (OpenThings-style)

**Status:** the dashboard cards (per-mat bed state, last-night summary,
hypnogram and timeline, shared-bed card from consent-safe own mats), night detail
download, Sleep devices settings and no-secrets diagnostics are built; dedicated
BLE change-Wi-Fi and re-flash actions remain linked to the setup wizard and
labelled pending. Nothing is verified on a real mat.

**When:** after the core. Layout and scores are checked again on a few real nights. It needs no new protocol; it reads what the core stores. It is the phase that turns the functional pages into a proper sleep experience and device management, like OpenThings' sleep card and settings. Phases 9 and 10 then add the live state, the firmware extras and the live stream on top of it.

- **Sleep dashboard** (per mat, or per bed): a last-night hero card in our own style —
  - sleeper state (Away / In bed / Falling asleep / Asleep) from the newest synced minute (stage, `still_awake`) and bed presence; sync cadence is ~2 min awake/empty and up to ~30 min asleep. Phase 9a makes this minute-accurate with OpenThings' `v2/event` types 76/77 sleep-state push (v105 recipe level, no UDP); phase 10 adds the live stream;
  - Sleep score and Recovery score computed by us (duration, depth, regularity, interruptions, time to sleep, time to wake-up; HRV recovery, cardiac dip, breathing/acoustics, restfulness) — clearly labelled as derived, kept out of the DEXA calibration and Withings model per `AGENTS.md`;
  - hypnogram of the night's stages with gaps left empty (nothing received is not "awake"), and stayed-real indicators where data is missing;
  - timeline charts at real times: heart rate, breathing rate, HRV, pressure, snoring, AFib probability, with breaks where minutes are missing;
  - the CSV-only fields (`still_awake`, `afib_proba`, `mcu_temp`, `mic_rms`, `hrrr_gain`) appear once the next detail upload replaces the live minutes.
- **Night detail**: full timeline, stage table, per-night summary (stage durations, HR min/avg/max, breathing, AHI, AFib probability), collapsed quality/raw details, the "device data, not a diagnosis" note, export.
- **Shared bed**: two mats side by side (left/right placement from the sleeper mapping), "Anyone in bed"/"Both in bed" once two mats are enrolled.
- **Device management** (Admin → Sleep devices, and the household page for owners): every mat with label, household, firmware and bootloader, last seen, transport/secure, sleeper map with names, setup state (pending, complete, update available) and last upload; actions: rename, time zone, enable/disable, remove, **change Wi-Fi** (BLE wizard again), **re-flash firmware** (BLE, bed empty), factory-reset instructions with LED feedback, per-mat sleep settings sent in the session reply (`ind`: microphone/snoring, apnea eligibility, high-frequency sync, locale), and a diagnostics summary (versions, last check-in, recent errors, no secrets).
- **Wizard polish**: the same visual standard as the rest of the app, with progress during the BLE flash, clear Wi-Fi and pairing errors, and sleeper naming at the end.
- **History import** (OpenThings imports Withings exports): not planned.

Backed by existing data plus: the per-mat settings blob (`wsm02_devices.settings`) editable from the admin page, and the scores computed in the backend/service layer next to the night queries (tested as pure functions).

## Order of work

**Step 0, before any code:**

1. Create a git worktree on a new branch `feat/wsm02` from `main` and do the whole work there (load the `phased-work` skill first; parallel phases get their own worktrees as it says).
2. In the worktree, write this plan into the repository docs as `docs/developer/37-wsm02-sleep-plan.md` (next free number; listed in `docs/index.md`, docsite regenerated with `go generate ./pkg/frontend`, `markdownlint`), a living design page like `docs/developer/12-yow-design.md`, kept current as phases progress. This session's plan is its draft.
3. Commit it, push the branch, and open a **draft PR** to `main` (the PR description lists the phases as a checklist) before starting any implementation.
4. From then on, commit and push to the branch intermittently — at each green point, at least once per phase — so the draft PR shows progress. Test runs go through `haiku-triage` as usual; the final full test run happens before the PR leaves draft.

Things that need no mat (in parallel where files are disjoint):

| # | Package | What | Check |
| --- | --- | --- | --- |
| 1 | `pkg/withings/wsm02/proto` + `sim` | Parsers, builders, fixtures from the 6201 tables and a capture | Unit + fuzz, 100 % coverage; simulator replays `/once`→`/session`→upload sequence |
| 2 | Body storage | Migration `00006_sleep`, `bodyapi` scopes, idempotent upsert/claim/night queries, export/delete/rekey | SQLite + PostgreSQL, split mode |
| 3 | Main backend + store | WSM02 domain, login/session, upload mapping, quotas, settings, internal routes | Timing parity, lockout, replay tests |
| 4 | Gateway | WSM02 handlers mounted on `serve yow`; host-aware matching and per-route body cap in `pkg/gateway`; keep-alive framing; proxy recipe (TLS at the proxy); direct-TLS profile later | Gateway framing tests with a firmware-like client; scale listener tests unchanged |
| 4b | Init and Compose | `secrets init` third CA-issued certificate for `./secrets/proxy/wsm02` (`--wsm02-name`, `DEXAFIX_WSM02_TLS_NAMES`), Compose `init` args | `secrets init` tests (creation, renewal, kept), `docker compose config` |
| 5 | Firmware recipe | WSM02 profile/pin, build with `yow-patch`, output hash equals upstream | `yow-patch` build test against pinned stock |
| 6 | Bridge sleep adapter | Setup state machine, BLE OTA, protocol commands, enrolment, simulators | Simulator tests; `tools/yowcheck`-style walk |
| 7 | Pages | Sleep list/detail, admin page, wizard steps | Frontend + split tests |

Then, once a 6201 mat is on the bench: **W0 captures** (hash formula, minimal replies, a full session and upload, sleeper ids, retry behaviour), parameterise the reply builders from them, and run the hardware acceptance matrix H1–H12 in the requirements page. Docs (user, admin, developer protocol page, `go generate ./pkg/frontend`) follow the code.

### Phases and stages (one non-stop project, same branch and draft PR)

The table is a work order, not release boundaries: each stage continues straight into the next without waiting for a release or a pause, committing and pushing as it goes. Hardware checks are done when a mat is on the bench; stages that do not depend on them go on meanwhile.

Each stage is its own set of commits with its own tests. A stage is built on the simulated mat once the stage it depends on is built. Its hardware check stays open until a mat is available, and nothing is called supported before that check.

| Stage | What | Firmware | Server / bridge / UI work | Depends on |
| --- | --- | --- | --- | --- |
| 8 | Full sleep dashboard and device management (section 6) | — | night state and scores (pure functions), hypnogram and timeline charts, night detail, shared-bed view, Admin → Sleep devices with settings edit, diagnostics summary, BLE re-flash and Wi-Fi actions, wizard polish | 7 |
| 9a | **Sleep-state push** | recipe with v105-level `v2/event` types 76 (asleep) / 77 (awake again), sent when the real-time flag changes while in bed | handle the event, derive minute-accurate Away/In bed/Falling asleep/Asleep; no UDP; store as state transitions | 8 |
| 9b | **Command channel, Bluetooth wake, key rotation** | v112–114 (instant wake, Bluetooth login key change) | `X-Yow-Cmd` headers on the next TLS session reply (reboot, ble, live, offers); wake the mat by UDP wake when its last address is known, else wait for its next check-in; rekey the Bluetooth login key when the mat rejects the stored one (-6) | 9a |
| 9c | **Wi-Fi change over the encrypted check-in** | v115+ (offer over TLS check-in, trial, signed report) | queue an offer in the session reply, sealed; check the signed `YWFS` report (type 9 `/maint`, TLS only); confirm or roll back the network; bed-empty check; UI form and status | 9b |
| 9d | **Snoring clips** | v109+ up to the chosen build's clip recorder (16 s clips in v129) | capture the clip upload path, store clips encrypted in the body service with retention (default 7 days), scoped download route, audio player in the dashboard, microphone setting gate | 8 |
| 9e | **Calibration and the calibrated partner rule; dual-mat fusion** | v125+ (live signals in the stream, calibrated rules held by the mat) | calibration wizard over the live stream, thresholds written to the mat by command, hub-side dual-mat cross-correlation (partner's heartbeat/snoring not counted for the other sleeper), shared-bed placement and "Anyone in bed"/"Both in bed" | 10a–10c |
| 9f | **Remaining behaviour builds** | v119 durable rollback, v121 radio nap, v122 no pump at restart, v123/129 clip timing, v124 edge, v126 refill, v127–128 stay ending | pinned recommended recipe with its hash; recipe update procedure (pinned, recommended only, bed empty, never automatic, no downgrades); installed version reported by the probe/session; hardware test per build | 9a–9e |
| 10a | **Live UDP stream: listener and decoder** | — (v104+ sends it) | UDP 8446 endpoint on the `serve yow` process with a published UDP port (UDP does not pass the HTTP proxy; deployment docs and Compose port); decode the captured frame format, check the stream key from the command, source/rate/size bounds; UDP control packets to refresh the stream; forward frames to the api with `yow_secret` | 9b |
| 10b | **Arming the live stream** | — | `X-Yow-Cmd: live` header with the key and our UDP target, only on TLS session replies, re-armed at each check-in, key rotation | 10a |
| 10c | **Live consumption** | — | ephemeral frames to the browser over the existing sealed UI relay; nothing stored long-term; optional per-minute aggregates only | 10b |
| 10d | **Live view UI** | — | "Live" window with the sleeper's heart rate and breathing, experimental label; real-time presence state; tests | 10c |
| 10e | **`WPP 0x0808` BLE live interval pull** | — | capture the command's reply, bridge command, simulator | 6, 10d |
| 11 | **Firmware updates over HTTP** | `syp.blc`/`syp.sha1` as OpenThings serves on hardware | advertise a verified image in the session reply, `/fw/<token>` HEAD/GET/Range (200/206, Content-Length, Content-Range, Accept-Ranges) with the SHA-1 the mat computes and the captured chunk framing; offer only with the bed empty, expiry, retry, rollback by bootloader, version check after reboot; admin UI and audit | 9f |

Not planned as phases: stock-firmware redirect (Route A), WPPS/TLS BLE transport, a pasted `kl_secret` for mats still paired to Withings, history import (all below).

## Verification

- `gofmt`, `go vet`, the three test modes (plain, split, PostgreSQL) through `haiku-triage`; 100 % coverage for new packages and merged coverage, as always.
- Backend flow: simulated mat `once → session → summary/CSV/typed/activity → delete` on HTTP; readings land in the body store with source `wsm02`; resend is idempotent; CSV revision replaces live minutes; unknown sleeper stays unassigned and can be claimed.
- Security: the WSM02 internal routes sit behind the `yow_secret` guard and mTLS role `yow` only (service and worker secrets 401); WSM02 hosts are refused on the scale host and the reverse; wrong hash, replay, expired session, lockout; no secret in logs.
- Bridge: simulator walks scan → pair → probe → flash → target → Wi-Fi → secret → reboot → enrol; scale and Body Comp flows unchanged.
- Certificates: `secrets init` creates `./secrets/proxy/wsm02/fullchain.pem` and `privkey.pem` from the deployment CA, renews them like `web` and `yow`, and keeps the copy when nothing changed; the Compose `init` service receives `--wsm02-name`; saving `wsm02_host` in the admin page is refused when empty or malformed.
- Proxy: the WSM02 hostname behind a tested proxy recipe — TLS 1.3 with the mat's suites, `Content-Length` + `Connection: keep-alive` preserved, chunked CSV POST passed, Host and client address forwarded — checked with a firmware-like client.
- Hardware: H1–H12 on the owner's retail 6201/BL6 mat; report blocked tests as blocked.

## Items beyond the core: the stage that adds each, and what it is

- **Stock-firmware redirect (Route A)** — not planned. Keeping the stock 6201 firmware and telling it, in a session reply or over BLE (`WPP 0x098b`), to send to our host with our CA. Stock firmware verifies Withings' Origin CA in its picotls TLS stack, so DNS interception fails, and `0x098b` needs a WPPS/TLS session the retail mat did not show. Superseded by the patched firmware.
- **WPPS/TLS BLE transport** — not planned. The `00000005` characteristic (`0x098b` redirect, encrypted BLE). The observed retail layout offers it, but all setup details work over plaintext WPP (`00000004`), so it is only needed if a capture shows otherwise.
- **Firmware updates over HTTP (`CHKD`)** — phase 11. `syp.blc` + `syp.sha1` in the session reply make the mat download an image by range requests from our `/fw/<token>` route; OpenThings serves this on real mats, so the framing is captured from that flow instead of reconstructed. Until phase 11, updates go over BLE again.
- **Live interval/UDP** — phases 10a–10e. Two live-data channels the 6201 has that nightly sync does not need:
  - `WPP 0x0808` (phase 10e): a BLE command in the 6201 image for pulling recent intervals / live data while connected. Not used by stock or OpenThings setup; its reply shape is not captured.
  - **OpenThings' UDP 8446 stream** (phases 10a–10d): after a TLS check-in reply carries `X-Yow-Cmd: live` with a key and the hub's UDP target, the patched mat streams live signals (the pressure/cardiac signal and the derived live readings) to UDP port 8446: about 5 frames a second, and 10 with the calibration control packets ([extras reference](38-wsm02-extras-protocol.md)). One live command streams for 15 seconds only; keeping it going needs those UDP control packets. It feeds OpenThings' "live heart rate and breathing" window and its calibration wizard (phase 9e). It needs a UDP port published next to the reverse proxy.
  - **Until phase 10**, sleeper state comes from the newest synced minute: the mat syncs every ~2 min on an empty bed/awake and every ~30–33 min asleep (newest minute ~10 min old), so "Asleep" can lag by up to half an hour; phase 9a's sleep-state push removes that lag without UDP.
- **Withings-paired mats needing their key** — not planned. A mat linked to a Withings account answers the probe with a `0x0128` challenge; OpenThings can still set it up if the user pastes the 32-character `kl_secret`. The core handles factory-reset or new mats only.
- **OpenThings' behavioural firmware extras** — phases 9a–9f. OpenThings' recipes do more than point the mat at a local server; they change the mat's own behaviour. All are firmware changes we would own and test on hardware; each stage below brings one in:
  - **sleep-state push** (v105, phase 9a): `/v2/event` types 76 (asleep) and 77 (awake again) the minute the real-time asleep flag changes while in bed — over the normal HTTPS session, no UDP; what makes the dashboard state accurate;
  - **instant Bluetooth wake and key rotation** (v112–114, phase 9b): the hub wakes a mat for a Bluetooth window and changes the key Bluetooth login uses;
  - **Wi-Fi change over the encrypted check-in** (v115+, phase 9c): credentials offered in the TLS check-in reply, trialled and confirmed by a signed report, rolled back on failure; no Bluetooth needed;
  - **snoring clips** (v109+ up to 16 s clips in v129, phase 9d): the mat records a short microphone clip when it detects snoring and uploads it; needs recorder code in the firmware, encrypted binary storage on our server and playback in the card;
  - **calibration** (v125+, phase 9e): a hub-guided session over the live UDP stream that learns per-sleeper pressure/presence thresholds (for example when someone left while the partner lies close) and stores them as rules the mat then applies; paired with **dual-mat fusion**, a hub-side step that cross-correlates two mats on one bed so the partner's heartbeat, snoring or movement is not counted for the wrong sleeper;
  - **live view** (phase 10d): the card's "Live" button showing the selected sleeper's heart rate and breathing as they arrive over UDP;
  - **remaining builds** (phase 9f): v119 durable rollback, v121 radio power save, v122 no pump at restart, v123/129 clip timing, v124 edge-of-mat, v126 refill, v127–128 stay ending.
- **The full sleep dashboard and device management** is phase 8 (section 6), after the core. Sleep data stays out of the DEXA calibration and Withings model in every phase (`AGENTS.md`).
