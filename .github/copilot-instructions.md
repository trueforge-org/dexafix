# Copilot instructions for DexaFix

This is a condensed summary. The full, canonical instructions are in [`AGENTS.md`](../AGENTS.md). Area-specific rules are in [`.github/instructions/`](instructions/), one file per area (frontend, backend, internal API, shared, store, workers, command line, domain libraries, tests, docs, deployment, CI). Keep this file in sync with them.

## Repository

DexaFix's server is one Go binary that corrects smart-scale readings with DEXA scans. It runs as one process (`serve`) or as separate ones (`serve web`, `serve api`, optionally `serve body`, any number of `serve worker`, and `serve yow` for YourOwnWeigh scales). The one other program is the desktop bridge `dexafix-bridge` (the Go module `bridge/`, with its own `go.mod`; test it inside that folder):

- `pkg/frontend`: the web process. Pages (Go templates and htmx), static files, HTTP/HTTPS/HTTP3 listeners. **No database access.**
- `pkg/backend/main`: the main backend. Store, keys, every security decision, internal API (`/internal/v1`), public API (`/api/v1`).
- `pkg/backend/body`: the body service. A user's scale readings, DEXA scans and other imported measurements (encrypted with a key of their own), estimates and the import rules. It knows nothing about people and trusts only the short-lived signed token the main backend sends (`pkg/shared/bodyapi`).
- `pkg/workers`: the workers, processes **without a database** that talk to Withings, Strength Level, the sign-in providers (`oidc`) and the mail server (`mail`); `yow-patch` patches and checks scale firmware. The backend itself makes no outgoing connection. They lease jobs from the backend's queue and report back; nothing else touches those services.
- `pkg/shared`: what they need in common (`apiclient` is the web/api contract, `workerapi` the api/worker contract, `bodyapi` the api/body contract, `edge`, `mtls`, small helpers).
- `pkg/store`: the `Store` interface and the SQL implementation for SQLite and PostgreSQL.
- `pkg/gateway`: the generic skeleton of the YOW gateway. **No database, keys or decisions.**
- `pkg/app`, `cmd`: the single-process mode and the command line.
- `pkg/yow` (YourOwnWeigh: our bridge's protocol with the server, firmware profiles, copied files) and `pkg/withings` (the Withings scale protocol and what serves it): only the mount files, `tools/yowsim`, `tools/yowsync`, `tools/yowfirmware`, `tools/yowbridge` and `bridge/` import them; firmware images are parsed only by the `yow-patch` worker, `tools/yowfirmware` and the bridge's agent (`pkg/yow/patch`), never by the api; `// yow:mirror` marks copies and direct translations of YOW code only.

- Households share devices. A guest or child profile is a row of `users` that **can never sign in**: every query over users must decide whether it means accounts or profiles.
- A share (`data_shares`) is the only way, besides a household owner and its profiles, that one person reads another's data. The backend checks it on every request and answers with an allow-list of the shared metrics (`docs/developer/42-sharing-design.md`).

## Body composition: three separate topics

Do not mix them. (1) The estimates today (`pkg/estimate/estimate.go`; a user can switch off the 7-day average and the DEXA calibration, both on by default): the fat-free mass estimated by a Kalman smoother from the scale and DEXA scans (the factors are returned for information only), with fat mass and body fat % calculated from it. (2) The Withings model (`pkg/estimate/withingsmodel.go`, the admin-only Withings model page, `docs/developer/07-withings-model-design.md`, `docs/developer/10-withings-algorithm.md`): how Withings calculates its numbers from weight and the water values, fitted **per user on their own readings, never pooled**, to see when its formulas change; no DEXA, no offsets. (3) DEXA calibration ideas (`docs/developer/08-calibration-ideas.md`): idea 5 is built (bone mass comes from the scans, not from the scale, in `estimate.go`), and idea 7, the Kalman smoother of the fat-free share (`pkg/estimate/kalman.go`, `docs/developer/11-kalman-smoother.md`), is the only method for the fat-free mass (it replaced the factor, the blend and the 7-day average), and idea 8, the Forbes prior (`pkg/estimate/forbes.go`), is always on in it, together with the correction of readings for the hour and the water (`pkg/estimate/covariates.go`), with no setting; ideas 3 and 15 were tried in the smoother and not kept; the rest is not built. A scale measures weight and impedance; the water values come from the impedance and everything else (fat-free mass, fat, muscle, bone, ...) is calculated by Withings. YOW readings (source `yow`) count like Withings ones, and the `fm` of a value (the fat method) sets the athlete mode of an imported reading. The full explanation is in `AGENTS.md`.

## Rules

- Keep changes minimal and within the requested area.
- The frontend never imports the backend, the store, a database library, `go-oidc` or `go-webauthn` (tests enforce it). Data comes through `pkg/shared/apiclient` from an internal API endpoint.
- The backend authorises and validates every request again and never trusts the frontend or a worker; it never imports the frontend, the workers or the body service. The body service never imports the backend. It never calls an outside service: it queues a job. Workers never import the backend, the store or a database library, and see a user's credentials only inside one job's lease.
- State that must agree across processes lives in the database, not in memory: the job queue always; single-use nonces, failed-attempt counters and sessions in the database or, with `--valkey-url` on `serve api`, in Valkey (`pkg/store/valkeystate`, never both). Security checks fail closed, with Valkey down nobody signs in. Sessions in Valkey are ended explicitly (sign-out, password change or reset, deleted account) and the user row is read from the database on every request.
- Settings live on the Admin page (stored in the database), not in flags or environment variables. A flag is only for boot-critical things: addresses, database, key and secret files, backend URL, TLS files.
- The api has four secrets that must differ, one per door: service (web), worker (per provider), body and yow (the YOW gateway, `/internal/v1/yow` only). Each door matches the mutual TLS role exactly. The gateway container is on `yow-public` and `yowlink` only; `link` is web and api only, the workers use `workerlink` and `egress`. `yow.instructions.md` has the rules of the YOW code.
- Secrets are never flag values or URL parts; flags take file paths. Do not log secrets, tokens or cookies.
- v0.0.1 is released: never edit `00001_init.sql`. Every schema change is a new numbered migration, same file name for both SQLite and PostgreSQL, with a working `Down`.
- Keep user-visible strings and status codes. Keep `docs/` true (user, admin and developer folders; never edit the copies in `docs/research/`) and run `go generate ./pkg/frontend` so the in-app docs follow.
- Do not weaken a test to make it pass.
- Keep the merged coverage of the test modes at 100% of statements: new and changed code comes with tests in the same commit, and error branches are covered by making the real thing fail (see `tests.instructions.md`).

## Validate

```bash
gofmt -l .                                   # prints nothing
go build ./... && go vet ./...
go test -race -count=1 ./...
DEXAFIX_TEST_SPLIT=1 go test -race -count=1 ./pkg/backend/... ./pkg/frontend
```

Test logs are noisy JSON lines: filter with `grep -v '^{'`. For SQL changes also run `go test ./pkg/store/sqlstore/` against PostgreSQL 18 (`DEXAFIX_TEST_POSTGRES_DSN`).

## Commits

Conventional prefixes (`feat:`, `fix:`, `refactor:`, `docs:`, `perf:`, `ci:`, `build:`, `chore:`), one logical change per commit, tests green at each commit.
