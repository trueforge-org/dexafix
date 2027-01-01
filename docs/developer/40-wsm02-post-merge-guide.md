# Withings Sleep mats (WSM02): what is left after PR #124 merges

Status: **reference; nothing here ran on a real mat.** PR #124 is the draft pull request on `feat/wsm02` that
adds the Sleep mat core: patched firmware built from OpenThings' recipes, BLE setup through DexaFix's own
bridge, the WSM02 site on the `serve yow` gateway, the HTTP sync routes (`/once`, `/session`, `/maint`,
`/v2/*`), encrypted storage in the body service, the Sleep nights page, night detail, sleeper mapping,
unassigned-night claim/delete, the Admin Sleep devices page, the live UDP listener and decoder, calibration
over the live stream, and optional firmware updates over Wi-Fi (`/fw/<token>`). None of it has been tried
on a retail WSM02 6201/BL6 mat.

This page is the work order for everything still to do after PR #124 merges into `main`. It is practical,
not a proposal: each phase lists exactly what is missing, what test to run, what command to use, and what
counts as pass or fail. Nothing in it is a medical diagnosis, and sleep data stays out of the DEXA
calibration and the Withings model in every phase (`AGENTS.md`).

## What PR #124 already contains

Before reading the open work, confirm the merged state by reading these pages:

- `docs/developer/37-wsm02-sleep-plan.md` — the living plan and its progress table (steps 0–11).
- `docs/developer/38-wsm02-extras-protocol.md` — the wire contract of the OpenThings extras (builds,
  command headers, live stream, push, wake, key change, Wi-Fi change, clips, calibration, OTA).
- `docs/developer/39-wsm02-sleep-analysis.md` — how minutes become nights, naps, scores and bed state
  (pure package `pkg/sleepnight`, synthetic nights only).
- `docs/admin/13-wsm02-sleep-mats.md` — deployment, hostname, certificate, limits, privacy and pending
  extras for operators.
- `docs/admin/05-reverse-proxy.md` — the WSM02 proxy entry (`wsm02.example.com`, TLS 1.3, UDP live port).

Built and unit-tested with simulated traffic only:

- `pkg/withings/wsm02/proto`, `sim`, `gateway`, `api`, `backend`, `store`, `live`, `extras`, `ota`,
  `extrasbackend`, `extrasstore`, `livehub` — protocol, gateway, backend flow and storage code plus tests.
- `pkg/frontend` sleep pages and templates (`sleep.html`, `sleep_night.html`, `sleep_live.html`,
  `sleep_calibration.html`, `admin_sleep.html`), `sleep-live.js`, the Admin WSM02 settings card, the
  device-setup wizard Sleep mat option, and the Firmware page Sleep mats card.
- `pkg/sleepnight` — night cutting and scores on synthetic input.

Not built yet (this page):

- The sleep-state push (`/v2/event` types 76/77), minute-accurate bed state, the command channel
  (`X-Yow-Cmd`), UDP Bluetooth wake, key rotation, Wi-Fi change over the encrypted check-in.
- Snoring clips upload route, encrypted storage, retention, playback.
- Calibration's live-session wire behaviour beyond what is wired, dual-mat fusion, shared-bed view.
- A browser set-up wizard for Sleep mats (the wizard has a Sleep mat option, but no mat-specific steps).
- Device actions to change Wi-Fi or re-flash firmware over Bluetooth, per-mat sleep settings form, a
  diagnostics summary, the full OpenThings-style sleep dashboard.
- History import from Withings (not planned).

## Phases left after the merge

The plan keeps one branch and one draft PR until everything lands. After PR #124 merges, continue on
`feat/wsm02` from `main`, commit per stage, and push as each phase goes green. Hardware checks are done
when a mat is on the bench; nothing is "supported" before its hardware check.

| Phase | What | Depends on |
| --- | --- | --- |
| 8 | Full sleep dashboard and device management: night state and scores, hypnogram and timeline charts, night detail, shared-bed view, a page per mat with settings edit, diagnostics summary, BLE re-flash and Wi-Fi actions, wizard polish | core (PR #124) |
| 9a | Sleep-state push: handle `/v2/event` types 76/77, derive minute-accurate Away/In bed/Falling asleep/Asleep, store as state transitions | 8 |
| 9b | Command channel, Bluetooth wake, key rotation: `X-Yow-Cmd` headers (reboot, ble, live, offers), UDP wake to the mat's last address, rekey the Bluetooth login key on `-6` | 9a |
| 9c | Wi-Fi change over the encrypted check-in: sealed `X-Yow-Wifi` offer, signed `YWFS` report on type 9 `/maint`, confirm/rollback, bed-empty check, UI form | 9b |
| 9d | Snoring clips: capture the clip upload path, encrypted body-service storage (7-day retention), scoped download route, audio player, microphone setting gate | 8 |
| 9e | Calibration and calibrated partner rule; dual-mat fusion: calibration wizard over the live stream, thresholds to the mat by command 4, cross-correlate two mats on one bed | 10a–10c |
| 9f | Remaining behaviour builds (119 durable rollback, 121 radio nap, 122 no pump at restart, 123/129 clip timing, 124 edge, 126 refill, 127–128 stay ending), pinned recommended recipe, hardware test per build | 9a–9e |
| 10a | Live UDP stream: listener and decoder on `serve yow` (UDP 8446, published port, no proxy), frame decode, stream-key check, rate/size bounds, control packets, forward to api over `yow_secret` | 9b |
| 10b | Arming the live stream: `X-Yow-Cmd: live` with key and UDP target on TLS session replies, re-arm at check-in | 10a |
| 10c | Live consumption: ephemeral frames to the browser over the sealed UI relay, nothing stored long-term | 10b |
| 10d | Live view UI: heart rate and breathing as they arrive, experimental label, real-time presence state | 10c |
| 10e | `WPP 0x0808` BLE live interval pull: capture reply, bridge command, simulator | 6, 10d |
| 11 | Firmware updates over HTTP: `syp.blc`/`syp.sha1` offers, `/fw/<token>` HEAD/GET/Range with SHA-1 and chunk framing, bed-empty offer, expiry, retry, rollback by bootloader | 9f |

Not planned as phases: stock-firmware redirect (Route A), WPPS/TLS BLE transport, pasted `kl_secret` for
mats still paired to Withings, history import.

## Full test commands

Do not run these now — write and document them, execute only when all implementation is done and a test
run is explicitly asked for. Test output is noisy JSON log lines; filter with
`| grep -v '^{'` or redirect to a file and grep for `^(ok|FAIL|--- FAIL|panic)`.

### Plain mode (in-memory SQLite)

```bash
go build ./... && go vet ./...
gofmt -l .
go test -count=1 ./pkg/withings/wsm02/... ./pkg/sleepnight/... ./pkg/frontend ./pkg/backend/...
```

`-race` made `pkg/estimate` take about an hour, so CI runs `pkg/estimate` without `-race`:

```bash
go test -race -count=1 -timeout 60m $(go list ./... | grep -v '/pkg/estimate$')
go test -count=1 ./pkg/estimate
go test -race -count=1 -run '^TestConcurrentCalls$' ./pkg/estimate
```

### Split mode (frontend ↔ backend over real TCP)

The frontend has no database; it talks to a separate `serve api` over TCP. This covers every internal
route that crosses the process boundary, including the WSM02 internal door
`/internal/v1/yow/wsm02/*`:

```bash
DEXAFIX_TEST_SPLIT=1 go test -race -count=1 ./pkg/backend/... ./pkg/frontend
```

### Coverage (merged, 100% required)

Measure after any change to a `.go` file. Plain run, split run, and (when a PostgreSQL server is
available) the store run:

```bash
S=$(mktemp -d); mkdir $S/plain $S/split
go test -count=1 -cover -coverpkg=./... ./... -args -test.gocoverdir=$S/plain
DEXAFIX_TEST_SPLIT=1 go test -count=1 -cover -coverpkg=./... ./pkg/backend/... ./pkg/frontend -args -test.gocoverdir=$S/split
go tool covdata textfmt -i=$S/plain,$S/split -o=$S/merged.out
go tool cover -func=$S/merged.out | grep -v '100.0%'
```

A line that is not `100.0%` in a package you touched means more tests are needed. New or changed code
comes with its tests in the same commit, at the level where it can fail: unit test, backend flow test,
split test when it crosses the process boundary. Do not add a seam to production code only to reach a
line. Cover an error branch by making the real thing fail (wrap the store so one method fails, close
the body service, point the client at a fake server answering 500 or garbage), and assert what a person
would notice (status code, message, a row that is or is not there).

### PostgreSQL (when Docker returns)

```bash
docker run -d --rm --name dexa-pg -e POSTGRES_PASSWORD=x -p 5432:5432 postgres:18
DEXAFIX_TEST_POSTGRES_DSN='postgres://postgres:x@localhost:5432/postgres?sslmode=disable' \
  go test ./pkg/store/sqlstore/
```

If the Docker daemon is on another host than your shell, use the container's IP instead of `localhost`.
Add a third coverage directory for the store and `cmd` run and merge it too (see
`docs/developer/01-development.md`, section "Measuring"). Each test gets its own schema; the shared
roles/database run holds the advisory lock `provisionLockKey`.

### Valkey (when Docker returns)

Valkey holds failed-attempt counters, single-use nonces and sessions, with `--maxmemory-policy
noeviction`. Wrong passwords are counted in Valkey and none in `auth_failures`. Stop Valkey: sign-in is
refused and `/status` shows it down; start it again and sign-in works. There is no Compose-driven
Valkey-only matrix; test `pkg/store/valkeystate` directly plus the plain `go test ./...` run with
`DEXAFIX_VALKEY_URL_FILE` set where the code path reads it.

### Compose

```bash
docker compose -f deploy/docker-compose.yaml config -q
```

Set `DEXAFIX_IMAGE` and `DEXAFIX_VERSION` if needed; create temporary empty secret files in a scratch
copy, never in the repository. Then run for real from a fresh state with a plain
`docker compose up -d` and no other step: `db-setup` exits 0, sign-up, a reading through web → api →
body, isolation between the database roles, stopping and starting `body`, a wrong body key refused, and
a second `up` that changes nothing. For UDP 8446, publish it in a `docker-compose.override.yaml`:

```yaml
services:
  yow:
    ports:
      - "127.0.0.1:8446:8446/udp"
    environment:
      DEXAFIX_YOW_LIVE_LISTEN: ":8446"
```

Do not publish the internal API port (8081). The YOW gateway is on profile `yow`:
`docker compose --profile yow up -d`.

### tools/yowcheck

`tools/yowcheck/run.sh` walks the set-up wizard with `tools/yowbridge` against `tools/yowsim` and checks
what the scale received, what the panel got and what the server holds. It needs Docker (YOW's code runs
only inside its container) and reads the pinned commit from `pkg/yow/upstream/UPSTREAM.md`. It is for
scales; there is no Sleep-mat equivalent yet. When a mat is on the bench, adapt `run.sh`'s walk to the
Sleep wizard (scan → pair → probe → flash → target → Wi-Fi → secret → reboot → enrol) and report the
gaps it exposes.

### Bridge module

`bridge/` is its own Go module (`replace => ../`). Run inside it:

```bash
go vet ./... && go test ./...
```

CI job `bridge` runs on Linux, Windows and macOS. The Bluetooth core is `pkg/yow/bridge/sleep`; its
simulated mat is `pkg/yow/yowtest/matwppsim`.

### What stays blocked until Docker returns

Per the plan's "Owed before the pull request leaves draft" note (2026-12-28): the store and body tests
on PostgreSQL, the real Valkey tests, `docker compose config` and a Compose start, the proxy recipe,
and `tools/yowcheck`. List them as blocked in any status report; do not mark them passed from simulation
alone.

## Manual hardware / acceptance plan for a retail WSM02 6201/BL6 mat

**Do not claim anything ran on hardware.** Every test below is written as an explicit pass/fail test;
a blocked test is reported as blocked, never as passed. The owner's retail mat is the only source of
truth for the capture questions (`C1`–`C16` in `docs/research/firmware-analysis/wsm02/6201/
10-dexafix-support-requirements.md`).

### Safety steps (do first, every time)

1. **Bed empty.** The mat must have nobody and nothing on it before any flash, calibration, update or
   BLE operation. A person in bed changes Wi-Fi behaviour, presence state and calibration.
2. **Record the baseline.** Before changing anything, note the firmware (`currentfw`), bootloader,
   model, hardware revision, GATT layout, security mode and last successful sync state. Use the same
   anonymous run id in radio and server notes, never a real MAC address.
3. **Backup / recovery.** The stock 6201 image is pinned (`wsm02_6201_ecJHuz.bin`, 914,360 bytes,
   SHA-256 `d33481f3…13a3`). Keep a copy of it off the mat. A failed flash can leave the mat unable to
   start; recovery is a factory reset (pinhole, 5 s until the LED blinks) and re-flash over BLE, not a
   DexaFix function. `0x0123` is a factory-reset command, not evidence that a failed installation can be
   recovered.
4. **Use a disposable network.** Run the test server on a hostname and certificate you control, on a
   network nothing important depends on.
5. **No medical claims.** Everything shown is device data, not a diagnosis. The sleep and recovery scores
   are DexaFix's own simple formulas from 0 to 100, not Withings' score, not tuned or validated on real
   nights. AFib probability, AHI, apnea index and HRV are shown as sent with missing/sentinel handling,
   never interpreted clinically.

### Test environment

- A retail WSM02 6201/BL6 mat, factory-reset or new (mats still linked to a Withings account answer the
  identity probe with `0x0128`; DexaFix does not support those yet).
- A computer with Bluetooth near the mat, running DexaFix's own bridge (`dexafix-bridge`, its own Go
  module in `bridge/`).
- A running DexaFix stack: `serve body`, `serve api` (with `--body-url`), `serve web`, `serve worker`,
  and `serve yow` (profile `yow`), or the single-process `dexafix serve` with `--yow-listen` and
  `--yow-tls-listen`.
- A reverse proxy terminating TLS 1.3 for the mat hostname (`wsm02.example.com`), forwarding plain
  HTTP/1.1 to `--yow-listen` (8090 in Compose), preserving `Host`, `Content-Length`,
  `Connection: keep-alive` and chunked CSV POST bodies. UDP 8446 is published directly (the proxy does
  not pass UDP).
- `tools/yowsim` (simulated scale or bridge against a running server) and `tools/yowbridge` (bridge
  without a window or Bluetooth) for pre-checks; neither replaces a real mat.
- `tools/yowcheck` for the scale walk; adapt to the Sleep wizard only when a mat is available.

### H1–H12 acceptance matrix

| ID | Test | Pass condition |
| --- | --- | --- |
| H1 | Discover and pair retail 6201/BL6 with DexaFix bridge | Both GATT layouts handled or exact layout identified; SMP Just Works pairing succeeds; no secret in logs; identity on `0x0101` returns WSM02, model 63, firmware 6201, bootloader 6 |
| H2 | Complete Sleep setup (Wi-Fi, time, config, completion) | Mat reports connected and completed, survives disconnect/reboot; setup state recorded; Wi-Fi credentials absent from logs; account secret installed sealed |
| H3 | First successful normal session | `/once` + `/session action=new` + delete complete with exact captured replies; no login failure; status `2555` only on wrong hash/unknown session |
| H4 | Summary upload | A real summary appears in DexaFix; mat advances its cursor/deletes local record only after success |
| H5 | Detailed intervals upload | A real night's rows parse/store exactly (count, timestamps, stages, signed fields, tenths) and appear in the night view |
| H6 | Retry / reboot / idempotency | Pull Wi-Fi or the server during upload; mat retries; after recovery no duplicates and no data loss; revised-record policy verified |
| H7 | Typed / activity / event / device endpoints | Every endpoint actually called is recorded, handled and acknowledged; unsupported optional commands do not loop |
| H8 | Unassigned / NINBED and sleeper attribution | Unknown ids stay pending; `NINBED` is not a sleeper; verified mappings route to the correct member |
| H9 | Firmware update over Wi-Fi (if enabled) | `HEAD`/GET Range and `CHKD` framing download succeeds, digest matches, boot succeeds, `currentfw` shows the target build; failure path recovers to the known-good image |
| H10 | Regression | Existing YOW/scale protocols, Withings imports, DEXA calibration and tests pass unchanged |
| H11 | Live stream (phase 10) | `X-Yow-Cmd: live` reaches the mat, UDP 8446 frames arrive, SipHash tag verifies, replay checks reject old frames |
| H12 | Calibration (phase 9e) | Empty-bed and occupied phases collect 50 frames spanning ≥10 s each, limits computed and clamped, control operation 4 echoed on frames, stored only after echo |

### Step-by-step procedure

1. **Reset / factory state.** Hold the pinhole about 5 s until the LED blinks. The mat advertises in
   factory mode (NOAUTH) and returns identity on `0x0101`. An associated mat answers `0x0128` — tell the
   user to reset (or, later, paste its 32-character `kl_secret`; not planned).

2. **Debug probe.** Scan with the bridge, connect to the Sleep candidate (name/service hint only — never
   the UUID or name alone), probe `0x0101`, inspect both GATT layouts (model-specific `003f` pair and
   the shared WBS12/WSM02 pair), confirm model WSM02, firmware 6201, bootloader 6, factory state 1,
   hardware `0xffffff`. Stop on a `0x0128` challenge.

3. **Flash 105 for factory set-up, 129 as the target.** OpenThings sets factory-reset mats up over
   Bluetooth on build 105, not on 116 or newer whose Bluetooth Wi-Fi join is unproven. The wizard
   preselects 105; 129 remains the target and recommended OTA build and can be chosen deliberately.
   Build the patched image from OpenThings' recipe with `yow-patch` against the pinned stock image;
   verify the build reproduces the pinned output SHA-256 byte-for-byte. Flash over Bluetooth OTA
   (`0x0401` start, raw chunks, `0x0402` acks per window, `0x0403` done), report progress, wait for
   the mat to drop the link itself. 105 is known to have run on a real mat since 2026-12-28; 129 has not.

4. **Host / TLS proxy setup.** The mat gets its own DNS name (at most 48 ASCII characters, no scheme,
   port or path, not an IP, different from the YOW scales' host), e.g. `wsm02.example.com`. Put it in
   `DEXAFIX_WSM02_TLS_NAMES` in the `.env` next to the Compose file; `dexafix secrets init` issues a
   certificate from the deployment CA to `./secrets/proxy/wsm02/fullchain.pem` and `privkey.pem`.
   Terminate TLS 1.3 at the reverse proxy (ChaCha20-Poly1305, X25519 — not checked on a real mat by
   DexaFix) and forward plain HTTP/1.1 to `--yow-listen`. Preserve `Host`, `Content-Length`,
   `Connection: keep-alive`; accept chunked CSV POST; no redirects. On the Admin page, Integrations →
   Withings Sleep mats, enter the same name in **WSM02 hostname**, select **Accept Sleep mat traffic**.

5. **First login / sync.** The mat joins Wi-Fi (from build 116 it saves the network only after reaching
   `/once` on the server it was given), POSTs `/once` (`get`, `probe`), then `/session action=new` with
   the SHA-256 hex digest of `<mac>:<secret>:<once>` (the factory login secret from `0x0101`, not the
   account secret). Expect compact JSON `{"status":0,"body":…}` with `sessionid`, `syp`, `ctp`, `sp`,
   `ind`, explicit `Content-Length` and `Connection: keep-alive`. Unknown session or failed login →
   `status 2555`; the mat logs in again. The first verified login completes enrolment; until then the
   device is pending and may not upload.

6. **Uploads.** Minute rows arrive every few minutes; the CSV (`type=4`) every few hours replaces live
   minutes and carries `still_awake`, `afib_proba`, `mcu_temp`, `mic_rms`, `hrrr_gain`. Summaries
   (`type=1`) and activity are kept as records. Stage 15 means empty bed; negative sentinels are kept as
   sent and shown as missing.

### Failure points and expected symptoms / logs

| Symptom | Expected cause / where to look |
| --- | --- |
| Wrong hash / session `2555` | The login hash (`<mac>:<secret>:<once>`) did not match; the mat logs in again. Check the secret in use (factory login secret vs account secret) and the once-value pool (single use, 120 s, bounded). |
| Missing pin | A mat still linked to Withings answers `0x0128`; DexaFix does not support pasted `kl_secret`. Reset the mat. |
| Bad host / cert / TLS record size | TLS 1.3 handshake fails. The proxy must offer TLS 1.3; the exact accepted suites are unchecked on a real mat. The gateway's direct-TLS profile (TLS 1.2 P-256) is the scale profile and is not used for WSM02. |
| Wi-Fi join fails | From build 116 the mat saves the network only after reaching `/once`. The proxy, its certificate, the Host forwarding and the gateway must all work first. A failed move never been seen; recovery is Bluetooth setup after a pinhole reset. |
| UDP NAT / no live data | UDP 8446 does not pass the HTTP proxy. Publish it directly, set `wsm02_live_target` to an IPv4 address the mat can reach, start the gateway with `--yow-live-listen :8446`. A mat in bed drops Wi-Fi after a sync unless a stream runs, so a `START` control packet may not reach it (OpenThings bug B26). |
| OTA offer failures | `wsm02_offer_updates` off, no selected pinned build, image not stored/verified, or bed not empty. Offers are limited to three per stage, expire after two hours, retry after partial transfer or bootloader rollback. No background job installs anything. |
| Bed occupied | Flash, calibration and Wi-Fi change require the bed empty; a mat in bed refuses `X-Yow-Cmd: ble` and drops Wi-Fi after sync. |
| State push | `/v2/event` types 76 (asleep) / 77 (awake again) sent when the real-time asleep flag changes while in bed. A push can get lost; later minute rows are the check. Leaving the bed sends type 75, not 77. |
| Clips | Off until `X-Yow-Cmd: clips_on`; at most 6 clips a night, ≥10 minutes apart, recorded in bed with Wi-Fi off; 16 s clips from 129 on no mat yet. Upload is acknowledged `{"status":0,"body":{}}` and dropped; any other answer makes the mat resend. |
| Calibration | Needs firmware 104+, `wsm02_live_target` set, empty bed then one person, 50 frames spanning ≥10 s per phase. Not verified on hardware; fixed exit ticks 15, partner limits off. |
| Rollback / firmware update | The bootloader takes an image only if checksums match; no signature check. Offer only with both sides of the bed empty. Version check after reboot; rollback by bootloader. A successful download is not a successful installation. |

### Tools and commands

- `dexafix-bridge` — scan, pair, probe, flash, Wi-Fi, secret, enrolment; `bridge/internal/radio` for real
  radio support (simulated mat only today).
- `tools/yowsim` — simulated scale or bridge against a running server; `tools/yowbridge` — bridge without a
  window or Bluetooth on `yowsim wpp`. Use both for pre-checks before hardware.
- `tools/yowcheck` — `tools/yowcheck/run.sh` walks the wizard with `yowbridge`; needs Docker; adapt to
  Sleep when a mat is available.
- `tools/yowfirmware` — inspects and patches firmware images with recipes, seals a new recipe.
- `tools/yowsync -commit <sha>` — what changed in YourOwnWeigh since the pinned commit (network, writes
  what is copied from YOW).
- `dexafix secrets init` — creates the third certificate for `./secrets/proxy/wsm02` (`--wsm02-name`,
  `DEXAFIX_WSM02_TLS_NAMES`), renews it like `web` and `yow`.
- `dexafix db provision` — makes the PostgreSQL roles, database and schema `body` (includes sleep tables).
- `dexafix healthcheck <url>` — `/healthz` and `/readyz` on the container's loopback listener.
- `dexafix tls-check <host[:port]>` — checks a YOW TLS endpoint as a scale sees it (scale profile; no
  WSM02 profile yet).

### What constitutes pass / fail

- **Pass:** the behaviour above happens on a real retail 6201/BL6 mat, with sanitized captures kept as
  fixtures (`pkg/withings/wsm02/proto/testdata/`, `pkg/yow/bridge/sleep/testdata/`), and the code paths
  are covered by unit, store, backend-flow and split tests at 100% merged statement coverage.
- **Fail:** any H1–H12 item that does not happen as described, or any test that reveals a mismatch
  between the code and the mat (hash formula, reply fields, CSV header, TLS profile, OTA framing).
- **Blocked:** anything that needs a mat and no mat is available. Report it as blocked; never mark it
  passed from simulation alone. PostgreSQL, Valkey, Compose, proxy recipe and `tools/yowcheck` are
  blocked until Docker returns.

### Limitations and warnings

- **No mat has been set up or synced with DexaFix.** All protocol facts come from OpenThings (MIT,
  commit `8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114`) and the 6201 image analysis, not from DexaFix
  hardware captures.
- **TLS 1.3 suites for the mat (ChaCha20-Poly1305, X25519) are reported by OpenThings, not checked by
  DexaFix on a real mat.** Whether the patched mat accepts a CA-issued leaf is unchecked; OpenThings
  reports a self-signed P-256 certificate.
- **Sleep data is sensitive health data.** Night detail is visible only to the person it belongs to; a
  household owner sees only unassigned-night metadata (when and how many minutes, no health values);
  an administrator manages devices, sleeper mappings and assignment metadata, not another account's
  night detail.
- **No medical diagnosis.** Sleep and recovery scores are DexaFix's own formulas from 0 to 100, not tuned
  or validated on real nights. Stage codes, ranges and timing assumptions are unverified on a mat.
  Sleep data stays out of the DEXA calibration and the Withings model.
- **A failed Wi-Fi change can strand a mat.** Recovery is Bluetooth setup after a pinhole reset. Key
  change writes flash in two non-atomic steps and failed on real mats with builds 112 and 113.
- **Build 129 has run on no real mat yet; build 105 is the set-up build the wizard preselects.**
  From build 116 the Bluetooth Wi-Fi join changed and is unproven on a factory-reset mat.

## Link from the documentation index

The page is listed in `docs/index.md` under "Developing DexaFix" and the admin page
`docs/admin/13-wsm02-sleep-mats.md` points to it from its pending-extras section. The in-app docs are
regenerated with:

```bash
go generate ./pkg/frontend
```

`TestGeneratedDocsAreUpToDate` fails if the committed `pkg/frontend/docsite/` does not match
`tools/docsgen`'s output. Do not edit `docsite/` by hand; the generator fails on a link to a missing
page or heading.

## Omissions

This page deliberately does not cover:

- The exact hash operand order, minimal session reply fields, CSV header semantics, activity-ID rules or
  any capture-gated wire detail (`C1`–`C16` in `10-dexafix-support-requirements.md`) — these require a
  real mat.
- The CHKD / chunk framing of firmware updates over HTTP — not recorded by OpenThings; captured only
  from hardware in phase 11.
- Stock-firmware redirect (Route A), WPPS/TLS BLE transport, pasted `kl_secret` and history import — not
  planned.
- Any statement about a retail mat's behaviour — nothing here ran on hardware.
