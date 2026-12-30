---
applyTo: "cmd/**,main.go,pkg/app/**"
paths:
  - "cmd/**"
  - "main.go"
  - "pkg/app/**"
description: "Rules for the command line and process wiring: flags and environment variables, secrets handling, the serve modes, and the combined app."
---

# Command line and process wiring

`cmd/` is the cobra command line, `main.go` sets up logging, `pkg/app` builds the single-process mode.

## Flags and environment variables

- **A flag is for what must be known before the database is open or the backend is reachable**: listen addresses, database driver and DSN, key and secret files, the backend URL, TLS files. Runtime settings are Admin-page settings stored in the database; do not add flags or variables for them. (Removed variables such as `DEXAFIX_TRUSTED_PROXIES` only log a warning.)
- Every flag has an environment variable `DEXAFIX_<NAME>` through `envOr`; a flag on the command line wins.
- **Secrets are never flag values.** Flags take a path (`--dsn-file`, `--encryption-key-file`, `--service-secret-file`, `--internal-tls-key-file`, ...); a DSN with a password given as a flag is refused. Do not print secrets; commands that print data (`secrets service-secret`) print only that data on stdout. The startup banner goes to stderr so output can be redirected.
- Container-mounted secret files (`/run/secrets/...`) are exempt from the file-permission warning (`mountedSecret`).
- Validate flag combinations early with clear messages (`mTLS files without an https:// URL`, `one TLS file but not all three`).

## The modes

| Command | What runs |
| --- | --- |
| `dexafix serve` | Both halves and the workers in one process through `app.New` (in-process transport, a random service secret and one worker secret per provider). |
| `dexafix serve web` | `frontend.NewFrontend`: needs `--backend-url` and a service secret file, waits up to 60 s for the backend, follows its settings. No database flags. |
| `dexafix serve api` | `mainbackend.NewBackend`: public listener (`--listen`, may be empty), internal listener (`--internal-listen`, may be empty; requires the service secret), optional worker secrets (`--worker-secret-file PROVIDERS=FILE`, repeated: one secret per provider, which opens that provider's kinds only; `DEXAFIX_WORKER_SECRET_FILES`), optional mutual TLS, `--maintenance`. The body service runs inside this process unless `--body-url` is set (then `--body-secret-file` and `--body-token-key-file` are required, the main database is opened `WithoutBody`, and an `https://` address needs the three `--body-*` mutual TLS files). Optional `--yow-secret-file` (the YOW gateway's door, `/internal/v1/yow`; needs the internal listener). The service, worker, body and yow secrets must all differ (`distinctSecrets`); `--without-body` needs `--body-url`. |
| `dexafix serve body` | `bodybackend.New` over `sqlstore.OpenBody`: its own database (`--dsn`, `--db-driver`), its own key (`--encryption-key-file`, checked by `body_meta`), `--body-secret-file`, `--body-token-public-key-file` (public keys only: a private key is refused), optional `--body-tls-*` mutual TLS. No maintenance loop. |
| `dexafix serve worker` | `runner.Runner` with the built-in providers (`--providers`): needs `--backend-url` and a worker secret file, no database flags, the same mutual TLS client flags as `serve web`. |
| `dexafix serve yow` | `scalegateway.Start` (`pkg/withings/gateway`, mount file `cmd/serve_yow.go`) over `pkg/gateway`: the process that faces the YOW scales, without a database or keys. Needs `--backend-url`, `--yow-secret-file` (the yow door, `/internal/v1/yow`, via `pkg/withings/api`), the same mutual TLS client flags as `serve web`, and `--yow-listen` / `--yow-tls-listen` (at least one; the single-process `serve` takes them too and runs the gateway through `app.StartYow`). Its settings are pulled from the api every 30 s. |

`secrets init --device-name MODEL=HOST` (repeatable; Compose `DEXAFIX_DEVICE_TLS_NAMES`) puts a device model's own host name in its certificate under `devices/` and in `yow_tls_cert`; models without one keep the gateway's names. `serve_yow.go` and `yow_mount.go` are mount files of the YOW trees ([`yow.instructions.md`](yow.instructions.md)). `secrets init` also makes `yow_secret` and the gateway's certificate, and issues the default web, YOW and WSM02 certificates from its own CA (`--web-tls-*-file`, `--yow-tls-*-file`, `--wsm02-tls-*-file` and `--tls-ca-file` of `serve api`; the CA's key is given to no process); `dexafix tls-check <host[:port]>` checks a YOW TLS endpoint as a scale sees it.

`serveCmd` has `Args: cobra.NoArgs` so that a typo (`serve wbe`) cannot start the combined server.

## Health

`serve api`, `serve body`, `serve worker` and `serve yow` take `--health-listen` (`cmd/health.go`): a listener that answers `/healthz` and `/readyz` only, off unless set, for the container health check `dexafix healthcheck <url>` (the image has no shell). Its readiness is a function the command passes in (`srv.Ready`, the store's `Ping`, `runner.Ready`); a reason goes to the debug log, never to the answer. A new process type gets the flag and a test.

## The body service flags

`bodyClient` (`cmd/body.go`) validates the `--body-*` client flags: without `--body-url` any of the others is an error; with it the secret and the signing key are required, `https://` needs the three TLS files and `http://` refuses them. The management commands (`db`, `user`, `settings`) open the main database through `dbOptions`, which adds `sqlstore.WithoutBody` for `--without-body`: a new command that opens the main database must use it, or on a deployment with a body service it creates empty body tables there. `db rekey --body` and `serve body` use `loadCipherFor` with `HasEncryptedBodyValues`. Tests that set flags on the shared commands must reset them with `t.Cleanup` (cobra keeps flag values between runs).

## When you change a flag

Update the table in `docs/admin/02-configuration.md`, the commands in `docs/admin/03-commands.md`, `docs/admin/06-split-deployment.md` if it affects the two-process setup, and, after `go generate ./pkg/frontend`, the generated in-app docs, and `Dockerfile.ci` or `deploy/` if a default changes. Add a test in `cmd/` for the validation rules.

## `pkg/app`

`app` is the only package that imports both halves and the workers for serving (and `app.StartYow` runs the YOW gateway in process). Keep it thin: construct, wire, expose `Handler`, `Close`, `SetVersion`, `WrapListener`. Behaviour belongs in the frontend or the backend.
