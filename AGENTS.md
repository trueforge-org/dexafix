# AGENTS.md

These are the instructions for AI coding agents working in the DexaFix repository, including GitHub Copilot, OpenAI Codex/ChatGPT, Claude Code and any other tool that reads `AGENTS.md`.

- **`AGENTS.md`** (this file) is the canonical, tool-agnostic source.
- **`CLAUDE.md`** imports this file for Claude Code. It is copied daily from `trueforge-org/.github`, so put Claude-only rules in `.claude/rules/dexafix.md`. The scoped files below are symlinked into `.claude/rules/`, where Claude Code loads each one by its `paths:` frontmatter. Keep `paths:` in sync with `applyTo:`, and add a symlink with the same file name for every new scoped file (`ln -s ../../.github/instructions/<name>.instructions.md .claude/rules/`), so relative links resolve from both places. `guidance_test.go` checks this.
- **`.github/copilot-instructions.md`** is a short, self-contained summary for Copilot surfaces that only read that file.
- **`.github/instructions/*.instructions.md`** hold the area-specific rules. Copilot applies them automatically through `applyTo`. Other agents **must read the matching file before editing**:

| When you change files in | Read first |
| --- | --- |
| `pkg/frontend/**` (pages, listeners) | [`frontend.instructions.md`](.github/instructions/frontend.instructions.md), plus [templates and static files](.github/instructions/frontend-templates.instructions.md) for `templates/**` and `static/**` |
| `pkg/backend/**` (the main backend) | [`backend.instructions.md`](.github/instructions/backend.instructions.md), plus [the internal API](.github/instructions/backend-internal-api.instructions.md) for `internal*.go` and `pkg/shared/apiclient/**` |
| `pkg/backend/body/**` (readings, scans, estimates) | [`body.instructions.md`](.github/instructions/body.instructions.md), and [`shared.instructions.md`](.github/instructions/shared.instructions.md) for the contract `pkg/shared/bodyapi` |
| `pkg/shared/**` (what both sides use) | [`shared.instructions.md`](.github/instructions/shared.instructions.md) |
| `pkg/store/**` (interfaces, SQL, migrations) | [`store.instructions.md`](.github/instructions/store.instructions.md) |
| `cmd/**`, `main.go`, `pkg/app/**` (flags, processes) | [`process-wiring.instructions.md`](.github/instructions/process-wiring.instructions.md) |
| `pkg/estimate`, `pkg/mailer`, `pkg/models` | [`domain-libraries.instructions.md`](.github/instructions/domain-libraries.instructions.md) |
| `pkg/yow/**`, `pkg/withings/**`, `pkg/gateway/**`, `bridge/**`, the YOW mount files, `tools/yow*/**` | [`yow.instructions.md`](.github/instructions/yow.instructions.md), plus the file of the layer the code belongs to |
| `pkg/workers/**` (workers for Withings, Strength Level, ...) | [`workers.instructions.md`](.github/instructions/workers.instructions.md), and [`shared.instructions.md`](.github/instructions/shared.instructions.md) for the contract `pkg/shared/workerapi` |
| any `*.go` (coverage) and every `*_test.go` | [`tests.instructions.md`](.github/instructions/tests.instructions.md) |
| `docs/**`, `README.md`, `tools/docsgen/**` | [`docs.instructions.md`](.github/instructions/docs.instructions.md) |
| `deploy/**`, `Dockerfile.ci` | [`deploy.instructions.md`](.github/instructions/deploy.instructions.md) |
| `.github/workflows/**`, `.goreleaser.yaml`, `codecov.yml` | [`ci-release.instructions.md`](.github/instructions/ci-release.instructions.md) |

When you change a rule, update `AGENTS.md` and the scoped files first, then keep `.github/copilot-instructions.md` in sync.

## Repository overview

DexaFix corrects smart-scale body-composition readings with DEXA scan results. The server is one Go binary (`github.com/trueforge-org/dexafix`) that runs as one process (`dexafix serve`) or as separate ones (`dexafix serve web` and `dexafix serve api`, plus `dexafix serve body` for the readings, scans and estimates, and any number of `dexafix serve worker`; scales on [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) firmware are faced by a gateway of their own, `dexafix serve yow`), so that a flood of requests on one cannot take down the other. The one other program is the desktop bridge `dexafix-bridge` (the module `bridge/`), which sets up scales over Bluetooth.

```text
browser ──> web (pkg/frontend, no database) ──internal API, service secret (+ mutual TLS)──> api (pkg/backend/main)
                                                                                                   │ signed token per call
                                                                                                   └──> body (pkg/backend/body): readings, scans, estimates
scale ──────────YOW listeners──> yow (serve yow, pkg/gateway, no database) ──/internal/v1/yow, yow secret (+ mutual TLS)──> api
bridge (dexafix-bridge) ──WebSocket /api/v1/bridge/*──> api (or web --api-upstream)
scripts ──────────────── public JSON API /api/v1 ───────────────────────────────────────────> api ──> SQLite or PostgreSQL
                                                                                               ^
worker (pkg/workers, no database) ──worker API /internal/v1/worker, worker secret (+ mutual TLS)┘
   └─> Withings (also yow-capture, yow-firmware), Strength Level, sign-in providers (oidc), SMTP (mail) ... (the only process that talks to them);
       yow-patch patches and checks scale firmware and talks to nobody else
```

| Path | Contents |
| --- | --- |
| `pkg/frontend/` | The web process: HTML pages (Go templates and htmx), static files, the plain/HTTPS/HTTP3 listeners, request limits. **Has no database access**; it asks the backend through `pkg/shared/apiclient`. |
| `pkg/backend/main/` | The main backend (package `mainbackend`): store, keys, every security decision, the internal API (`/internal/v1`) and the public API (`/api/v1`), the job queue and its scheduler, the backend side of each provider, households, shared devices and guest or child profiles, the relay between the browser and a setup helper, maintenance. `pkg/backend/` itself has no Go files: it is the parent folder, with a service in each subfolder. |
| `pkg/backend/body/` | The body service (package `bodybackend`): a user's scale readings, DEXA scans and the other measurements an import returns (blood pressure, temperature, ...; ECG signals and the heart rate through a day as series; all encrypted with a key of their own), the estimates computed from them and their cache, the weigh-ins of a shared scale that nobody is assigned to yet, moving readings between people, and the rules for importing readings from a source. It knows nothing about people: the main backend calls it with a short-lived signed token for one user and one scope (`pkg/shared/bodyapi`). It runs inside the api process unless `serve api` gets a `--body-url`; then `dexafix serve body` runs it with its own database, key and secret (`bodybackend.NewInProcess` is the in-process form). |
| `pkg/shared/` | What both sides need, as small packages named by function: `apiclient` (the contract between the web and the api), `workerapi` (the contract between the api and the workers), `bodyapi` (the contract between the api and the body service, with its tokens), `inproc` (the in-process transport), `socketproxy` (WebSocket upgrades passed on to the api), `bridgeapi` (the DexaFix bridge's routes and invitation type), `edge` (proxy headers, PROXY protocol, limiter, security headers), `mtls`, `netguard` (what an outgoing connection may reach), `yowapi` (the path and header of the YOW gateway's door), `units`, `jobs`, `must`, `timezones`, `tlsutil`. |
| `pkg/app/` | The single-process mode: `app.New` wires a backend and a frontend together in memory (and the YOW gateway when a YOW listener is given). |
| `pkg/gateway/` | The generic process skeleton for devices that talk to us: listeners, Host check, limits. No database, keys or YOW code. |
| `pkg/store/` | The `Store` interface and `sqlstore` (bun; SQLite and PostgreSQL; migrations; encryption of sensitive columns), and `valkeystate` (the optional Valkey home of the failed-attempt counters, single-use nonces and sessions). |
| `pkg/workers/` | The workers: processes **without a database** that talk to Withings, Strength Level, the sign-in providers (`oidc`), the mail server (`mail`) and the like for the backend. One package per provider (`withings`, `strengthlevel`), the generic loop (`runner`) and the built-in list (`builtin`). Their jobs come from the queue in the backend's database, over `pkg/shared/workerapi`. |
| `pkg/estimate`, `pkg/mailer`, `pkg/models` | Domain libraries (estimation maths, SMTP, data types). |
| `pkg/yow/` | What is [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh)'s: our bridge's protocol with the server, the `yow-firmware` worker, the firmware profiles, recipes and patcher (the `yow-patch` worker; only it, `tools/yowfirmware` and the bridge program's agent parse an image) and enrolment record, our own bridge program's core (`bridge/scale`, `bridge/agent`, `bridge/client`, `bridge/ble`), the backup reader, and the copied files (`upstream/`). Never imports `pkg/withings` (only its test simulator does). |
| `pkg/withings/` | The Withings scale protocol and what serves it (gateway, backend, store, capture worker, simulator). Outside these two trees only the mount files (`cmd`, `pkg/app`, `pkg/backend/main`, `pkg/workers/builtin`) and the `tools/yow*` developer tools import them (`pkg/yow/boundary_test.go`). Only copies and direct translations of YOW code carry `// yow:mirror` and are credited, not what Withings' protocol dictates nor our own designs; see [`12-yow-design.md`](docs/developer/12-yow-design.md) section 16. |
| `cmd/`, `main.go` | The command line (`serve`, `serve web`, `serve api`, `serve body`, `serve worker`, `serve yow`, `db`, `user`, `settings`, `secrets`, `info`, `tls-check`, `healthcheck`). |
| `bridge/` | The `dexafix-bridge` desktop program, a **Go module of its own** (`replace => ../`) so that its window (Gio) and Bluetooth libraries stay out of the server and the root `go build ./...`. Run `go vet ./... && go test ./...` inside it (CI job `bridge`, on Linux, Windows and macOS). `internal/app` is the program without its window, `internal/radio` the Bluetooth of each system, `internal/ui` only draws. |
| `tools/yowsim/` | Developer tool: a simulated scale or bridge against a running server. |
| `tools/yowbridge/` | Developer tool: our own bridge without a window or Bluetooth, on the simulated scale of `yowsim wpp`. |
| `tools/yowcheck/` | DexaFix against YourOwnWeigh's own scale check and firmware patcher, in containers (CI job `yow`); walks the wizard with our bridge. |
| `tools/yowsync/` | Developer tool (`go run ./tools/yowsync -commit <sha>`): what changed in YourOwnWeigh since the pinned commit, and takes over what is copied from it ([`UPSTREAM.md`](pkg/yow/upstream/UPSTREAM.md)). |
| `tools/yowfirmware/` | Developer tool: inspects and patches firmware image files with the recipes, and seals a new derived recipe. |
| `tools/docsgen/` | Build-time generator for the in-app docs (goldmark lives only here; the binary imports no markdown library). |
| `deploy/` | The recommended Docker Compose deployment (web, api, body, workers, PostgreSQL from ContainerForge). One Compose file with PostgreSQL and Valkey. Its `init` container is `dexafix secrets init` (`cmd/secrets_init.go`), which makes every secret and the mutual TLS certificates into volumes, and its `db-setup` container is `dexafix db provision` (`sqlstore.Provision`), which makes the database roles and the schema `body`. |
| `certificates/` | Certificates and keys recovered from Withings firmware and devices, in a folder for each type, each with a README that lists every file and where it comes from. Only what is useful for future work is kept: `device-client` (one scale's TLS client identity, used to fetch its firmware from Withings; the files are a per-device credential, kept locally and gitignored) and `signing-keys` (public keys that check a firmware image's signature). Research only: no code reads them. |
| `docs/` | Documentation in three folders, `user/`, `admin/` and `developer/`, with an `index.md`, and `research/`: copies of research by others, which are never edited. It is rendered at build time by `tools/docsgen` into `pkg/frontend/docsite/` and served in the app at `/docs` (run `go generate ./pkg/frontend` after a change). |

The dependency rules are enforced by tests (`go list -deps`), see [`shared.instructions.md`](.github/instructions/shared.instructions.md): the frontend and `pkg/shared` never import the backend, the store, a database library or anything that talks to the outside; the backend never imports the frontend, the workers or the body service (it uses `pkg/shared/bodyapi`); the body service never imports the backend, the frontend, the workers, the mailer or a sign-in library; the workers never import the backend, the frontend, the store or a database library. The YOW gateway
(`pkg/gateway` and the gateway packages of the two YOW trees) imports no backend, store, database
library, frontend or worker. Only the mount files, the tools `yowsim`, `yowsync`, `yowfirmware` and `yowbridge`, and the module `bridge/` (which takes `pkg/yow` only) import `pkg/yow` and
`pkg/withings` (`pkg/yow/boundary_test.go`, which also holds the layers inside the trees).

## Households and profiles

A **household** (main store) is a group of users, with owners and members, who share devices; a device
belongs to at most one. A **guest or child profile** is a row of `users` with `profile_household_id`
set: a person who is on a scale and has readings, but **can never sign in** and is not an account. So
**every query over `users`, and every way to authenticate or to name a user, must decide whether it
means accounts or profiles** (`foundUser`, `models.User.IsProfile`). The rules are in section 24 of
[`12-yow-design.md`](docs/developer/12-yow-design.md).

## Shares

An account can let another one read chosen metrics (`data_shares`, `pkg/backend/main/shares*.go`,
[`42-sharing-design.md`](docs/developer/42-sharing-design.md)). Besides an owner of a household and its
profiles, this is **the only way one person reads another's data**. The api checks the share on every
request and copies the shared keys into the DTOs of `pkg/shared/apiclient/shares.go`; never pass a struct of
the body service on. A new metric that may be shared goes in `pkg/models/sharemetrics.go`, with the test that
shares it alone and looks for everything else in the answer.

## Body composition: measurements and algorithms

Three different things are easily mixed up. They have different code, different pages and different
documents. **Do not merge them**: keep DEXA, offsets and calibration out of the Withings model and its
page, and keep the Withings model's formulas out of the calibration, even though the second may use
what the first finds.

**What is measured and what is calculated.** A Withings scale measures weight and electrical
impedance. The Withings cloud API never gives the impedance (a WBS13 on YOW firmware does: types 177, 178
and 189, the phases 201 to 203 and the status 207; its readings have source `yow` and get the same estimates and Withings model
fit as `withings` ones, `models.WithingsFamily`). The water values (`hydration_kg` = total body water, code
77; `extracellular_water_kg`, 168; `intracellular_water_kg`, 169) are derived from it and are the
closest thing to an input. Fat-free mass (5), fat mass (8), fat % (6), muscle (76), bone (88; a fixed
5 % of fat-free mass), visceral fat (170), the segmental values (173 to 175), BMR and metabolic age
(226, 227) are all calculated by Withings; they carry no new measurement. The codes and keys are in
`pkg/models/measuretypes.go`. Athlete mode, a setting of the person, changes Withings' fat and muscle
formulas. The undocumented `fm` of a value is the fat method selected for the person (3/131 standard,
4 athlete, 5 standard plus 5; `models.FatMethodOf`, written as `fat_method`; the user confirmed this
for the cloud API). An imported reading's `athlete_mode` follows it (`ApplyFatMethod`, on every read
and write) unless a person gave it (`athlete_set`); the estimates and the Withings model keep 4 and 5
apart from 3. A change of mode reaches the values late, by an unknown time: assume no delay. It is not
the login reply's `ind.fm` (a device feature mask).

**Where the values live.** A reading's scale fields are a `models.ScaleReading`; every value a
Withings group returns is a `models.Measurement`: `Values` by key, the metadata of each value in
`Meta` (the version of the algorithm that calculated it, the `fm` fat method, the body
position, the relaying app), the `Device` and `Raw`, the group as sent. A reading carries its `Device`
and the `Meta` of its weight. The devices Withings lists are `models.Device`. All of it is in the body
service, encrypted with the body key. What each Withings field means, and what is only observed, is in
`docs/developer/09-withings-api-notes.md`. The height, the sex and the birth date are on the user in the main store (sealed except the
height). DEXA scans are `models.DexaScan`, also in the body service.

| Topic | What it is | Code | Document | Status |
| --- | --- | --- | --- | --- |
| Estimates today | One estimated value per day: the first reading of each day after 04:00 (guest readings left out; a scan with a time is compared with the reading nearest to it), averaged over 7 days for every field but the fat-free mass; the fat-free mass is estimated by the Kalman smoother (below, the scale's weight stays the basis), and fat mass and body fat % are calculated from it. The DEXA factors are still returned, for information only. Two settings of a user, on by default, take parts out: weight smoothing (the 7-day average, `Options.NoWeightSmoothing`) and DEXA calibration (the smoother, the factors and bone from scans, `Options.NoDexaCalibration`) | `pkg/estimate/estimate.go`, `pkg/backend/body/estimates.go`, the Estimates page | `docs/developer/03-estimation-details.md` | implemented |
| The Withings model | Guessing how Withings calculates its numbers from the scale's own readings, month by month, and when its formulas change. **Every user is fitted on their own readings, never pooled** (athlete mode is unknown and would blur a shared fit). **No DEXA, no offsets** | `pkg/estimate/withingsmodel.go`, `pkg/backend/body/withingsmodel.go`, `pkg/backend/main/withings_model.go`, `pkg/frontend/handlers_withings_model.go`, the admin-only Withings model page; the algorithm versions and the firmware guess (`pkg/models/versions.go`, `pkg/backend/body/versions.go`) belong to this topic too | `docs/developer/07-withings-model-design.md`, `docs/developer/09-withings-api-notes.md`, `docs/developer/10-withings-algorithm.md` | page, fit and known changes (scale or algorithm version) implemented; the rest proposed |
| DEXA calibration | Better ways to correct the scale with scans (slope, Kalman smoother, ...) | bone mass from the scans (idea 5) is in `pkg/estimate/estimate.go` (`boneAt`); the Kalman smoother of the fat-free share (idea 7, with 6) is `pkg/estimate/kalman.go`, the only method of calibration (there is no setting to choose another; a user can only switch DEXA calibration off; it replaced the factor, the blend, the 7-day average and the scan-wins-its-day rule for the fat-free mass and what follows from it, and adds `sd`; the bone mass has an `sd` always; a copy of the old method is kept in `pkg/estimate/timemethod_test.go` as the backtest baseline). The weight stays the basis and is not a state. The Forbes prior (idea 8, `pkg/estimate/forbes.go`) and the correction of readings for the hour, the weekday and the water (idea 9, `pkg/estimate/covariates.go`) are part of the calibration, with no setting of their own for the Forbes prior, and the correction of readings is always on (tests that need the plain smoother set the unexported `noForbes` and `noCovariates`). The prior makes the smoother predict a weight change as Forbes' rule splits it, with a strength fitted per user and a 28-day weight trend | `docs/developer/08-calibration-ideas.md`, `docs/developer/11-kalman-smoother.md` | bone, the smoother, the Forbes prior and the covariates implemented; a slope per scale (idea 3) and a bias that ages with the body (idea 15) were tried in the smoother and not kept; the rest ideas only |

A user is on the Withings model page only while an administrator allowed their Withings details and
they switched them on. The fit is a maintenance task of the main backend (daily, or **Fit now**); the
body service computes it and the latest result is one sealed setting (`withings_model_fit`). When you
change one topic, update its own document and this section, and not the other topics' documents,
except to fix a link.

## Golden rules

1. **Keep changes minimal.** Stay within the requested area. Do not reformat, reorder or "clean up" unrelated files.
2. **Only the backend touches the database or a key; only workers touch the outside.** The frontend and the workers have no database access. Anything that reads or writes data, checks a password, seals or opens a cookie, or decides who may do something belongs in the backend, behind an internal API endpoint. **The backend makes no outgoing connection**: sending mail and talking to a provider or a sign-in provider (OIDC discovery, keys, code exchange) are jobs for a worker (`pkg/workers/oidc`, `pkg/workers/mail`), and the backend verifies what comes back (an ID token against the keys a worker stored). A boundary test keeps `net/smtp` out of the backend. The compiler and the boundary tests enforce this; do not work around them.
3. **The backend trusts nothing from the frontend.** It authorises every request again (own data only or a share that is active now, admin role, step-up proof), validates every value again, and never takes ownership or roles from a request body.
4. **State that must agree across processes lives in the database, or in Valkey when one is configured.** The job queue (queued, running and finished jobs, leases, schedules, worker liveness) is in tables always. Single-use nonces, failed-attempt counters and sessions are in tables (`used_nonces`, `auth_failures`, `sessions`) or, with `--valkey-url` on `serve api`, in Valkey (`pkg/store/valkeystate`), so that a flood of wrong passwords or of signed-in visitors costs the database nothing; the two are never mixed, and Valkey runs with `maxmemory-policy noeviction`. Memory is for caches only (estimate cache, OIDC discovery cache, audit-noise de-duplication). Security checks that cannot reach the database **or Valkey** **fail closed**. Sessions in Valkey are ended on purpose (sign-out, password change or reset, a deleted account), never left to a cache, and the user row (role) is read from the database on every request.
5. **Settings live in the admin UI, not in flags or environment variables.** Runtime settings (base URL, trusted proxies, PROXY protocol, TLS, SMTP, retention, provider credentials) are stored in the database and applied without a restart. A new flag or variable is only for what must be known before the database is open or before the backend is reachable (listen addresses, database, key and secret files, backend URL, mutual TLS files).
6. **Secrets never appear on a command line or in a URL.** Flags carry paths to files; values come from files or the environment. Tokens travel in headers. Do not log secrets, keys, tokens, passwords or full cookies.
7. **Released schemas change only by a new migration.** v0.0.1 is out, so never edit `00001_init.sql`. Add a numbered migration with the same file name in `pkg/store/sqlstore/migrations/{sqlite,postgres}/` (a working `Down` section too), and test the upgrade of existing data. `TestMigrationParity` checks that the two agree.
8. **Keep behaviour, strings and status codes** when you move or refactor code: tests and users depend on them.
9. **Keep the documentation true.** A change to a flag, setting, route, cookie, header or deployment step updates `docs/` (the right folder for its reader; then `go generate ./pkg/frontend` for the in-app copy) and, if it changes how agents should work, these instructions. Document only what you ran.
10. **Do not change CI workflows, release config or repository-wide tooling** unless the task is about them.
11. **Never commit secrets,** real credentials, private keys or certificates of ours or of a user's server. (The recovered Withings material in `certificates/` is research; the one real credential among it, a scale's TLS client identity and private key in `certificates/device-client/`, is kept locally and gitignored.) The `deploy/secrets` directory is created locally and must stay out of git.

## Build, test, validate

```bash
go build ./... && go vet ./...        # also: gofmt -l . must print nothing
go test -race -count=1 ./...          # SQLite in memory
DEXAFIX_TEST_SPLIT=1 go test -race -count=1 ./pkg/backend/... ./pkg/frontend   # every browser-level test against a real TCP split
```

- CI runs `pkg/estimate` apart from the race run, because `-race` makes that package take about an hour. To match it: `go test -race -count=1 -timeout 60m $(go list ./... | grep -v '/pkg/estimate$')`, then `go test -count=1 ./pkg/estimate` and `go test -race -count=1 -run '^TestConcurrentCalls$' ./pkg/estimate`.
- PostgreSQL: `docker run -d --rm --name dexa-pg -e POSTGRES_PASSWORD=x -p 5432:5432 postgres:18`, then `DEXAFIX_TEST_POSTGRES_DSN='postgres://postgres:x@localhost:5432/postgres?sslmode=disable' go test ./pkg/store/sqlstore/` (each test gets its own schema). If the Docker daemon is on another host than your shell, use the container's IP instead of `localhost`.
- Test output is noisy JSON log lines. Filter with `| grep -v '^{'` and redirect long output to a file.
- Run the real thing before you call a deployment change done: build the binary, start `serve body`, `serve api` (with `--body-url`), `serve web` and `serve worker` with generated secrets (see [`docs/admin/06-split-deployment.md`](docs/admin/06-split-deployment.md) and [`docs/admin/07-workers.md`](docs/admin/07-workers.md)), and use it.
- YOW tools: `go run ./tools/yowsync -commit <40 hex digits> [-dry-run]` (needs the network, writes what
  is copied from YOW), `go run ./tools/yowsim scale|bridge ...` (against a running server) and
  `tools/yowcheck/run.sh` (needs Docker; YOW's code runs only inside its container).
- CI also runs `go mod tidy` (no diff allowed), `govulncheck`, `tools/yowcheck` and a build matrix.

## Security

- Report vulnerabilities privately, not in public issues or PRs.
- Password checks are expensive on purpose and capped; failed attempts are counted per login name and client address, per login name overall (much higher, so one client cannot lock the owner out) and per client address (IPv6 per /64), under a fixed-size key whatever the login name is, in the database; the answers for unknown and known accounts look the same.
- Sessions and personal access tokens are stored hashed. Sealed cookies (second step, passkey ceremony, provider state, admin step-up) are HMAC-sealed with a key that only the backend holds, and carry a single-use nonce.
- Personal access tokens, Basic credentials and provider ID tokens work on `/api/` only, never on the internal API or the web forms.
- The api has **four secrets, one per door**, which must all differ (`serve api` refuses to start otherwise): the service secret (web), one worker secret per provider, the body secret (api to body) and the YOW secret (gateway).
- A profile (above) never gets a session, token, passkey, password, address or role; the database, the store and the api each refuse it.
- The workers' endpoints (`/internal/v1/worker`) take the **worker secret** only, and the web frontend's service secret does not open them (and the reverse).
- The YOW gateway's endpoints (`/internal/v1/yow`) take the fourth secret, **`yow_secret`** (`--yow-secret-file`), only: the service and worker secrets get 401 there and `yow_secret` gets 401 on every other route. Every door of the api matches the mutual TLS role exactly (`web`, `worker`, `yow`; a certificate without a role opens any). The gateway has its own load budget on the internal listener and in Compose lives on `yow-public` and `yowlink` only, never on the inner networks (`link`, `workerlink`, `data`, `bodylink`, `state`) or `egress`. `link` is web and api only; the workers reach the api on `workerlink`. A worker sees a user's (or a scale's) credentials only inside the lease of one job, and every call about a job carries its lease token.
- `X-Dexafix-*` request headers are believed only after the service secret checked out, and never on the public listener.
- Public traffic gets at most half of the database connections, so the pages keep working under an API flood. Do not raise limits without a reason.

## Commits and pull requests

- Conventional prefixes as in the history: `feat:`, `fix:`, `refactor:`, `docs:`, `perf:`, `ci:`, `build:`, `chore:`, followed by a short summary in the imperative. Describe the why in the body when it is not obvious.
- One logical change per commit; keep the tree building and the tests green at each commit.
- A PR description says what changed, how you tested it (which of the commands above) and what you did not test.

## Definition of done

1. `gofmt -l .` is empty; `go build ./... && go vet ./...` pass.
2. `go test -race -count=1 ./...` passes, and the split mode and PostgreSQL runs pass when you touched the store, the internal API or the frontend.
3. New and changed code has tests next to it, at the level where it can fail: unit test, backend flow test, and a split test when it crosses the process boundary. The merged coverage of the test modes stays at 100% of statements; [`tests.instructions.md`](.github/instructions/tests.instructions.md) says how to measure it and how to cover an error branch.
4. Docs and the in-app docs are updated; user-visible strings are unchanged unless the task changes them.
5. No new dependency from the frontend or `pkg/shared` on forbidden packages (the boundary tests say so).
