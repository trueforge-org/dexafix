# Commands

## Server commands

| Command                   | Description                                                                 |
| ------------------------- | --------------------------------------------------------------------------- |
| `serve`                   | Run everything in one process: pages, API, database and keys.               |
| `serve web`               | Run the frontend of a [split deployment](06-split-deployment.md): pages, static files and the public HTTP, HTTPS and HTTP/3 listeners. No database. |
| `serve api`               | Run the backend of a split deployment: database, keys, public API, internal API and maintenance. |
| `serve worker`            | Run a [worker](07-workers.md): it talks to Withings, Strength Level, the sign-in providers and the mail server for the api process, and patches YOW firmware. No database. |
| `serve yow`               | Run the YOW gateway: it listens for YOW scales (`--yow-listen`, `--yow-tls-listen`) and Withings Sleep mats (`--yow-listen`, with a TLS 1.3 reverse proxy) and passes their requests to the api process with the yow secret; `--yow-live-listen` is the optional UDP listener for the Sleep mat live stream. No database, no keys. See [Split deployment](06-split-deployment.md#the-yow-gateway) and [Withings Sleep mats](13-wsm02-sleep-mats.md). |
| `serve body`              | Run the [body service](08-body-service.md): scale readings, DEXA scans and estimates, in a database of its own. |
| `healthcheck URL`         | Make one GET request and exit 0 if the answer is 2xx, 1 otherwise. For the container health check: the image has no shell and no curl. See [Status and health checks](06-split-deployment.md#status-and-health-checks). |
| `tls-check HOST[:PORT]` | Connect to a TLS server the way a firmware scale does and check that it is small enough for one. See [tls-check](#tls-check). |
| `secrets service-secret`  | Print a new service secret of 64 hexadecimal characters for `serve web` and `serve api`. |
| `secrets worker-secret`   | Print a new worker secret of 64 hexadecimal characters for `serve api` and the workers of one provider (make one for each provider). It must differ from the service secret and from the other providers' secrets. |
| `secrets body-secret`     | Print a new body secret of 64 hexadecimal characters for `serve api` and `serve body`. It must differ from the service and worker secrets. |
| `secrets body-token-key`  | Print a new private key for the api process to sign body service tokens with. Keep it to that process. |
| `secrets body-token-public --key-file FILE` | Print the public key of that private key, for `serve body`. |
| `secrets init`            | Create every secret and the mutual TLS certificates of the [Compose deployment](06-split-deployment.md#the-recommended-deployment-deploy) in directories you name (`--host-dir`, `--api-dir`, `--web-dir`, `--worker-dir PROVIDER=DIR` once for each provider, `--body-dir`, `--yow-dir` for the optional YOW gateway, and `--db-dir`, `--dbsetup-dir`, `--valkey-dir` for the database, `db-setup` and Valkey containers). The api and body directories also get their connection string and encryption key. It never replaces a password, key or shared secret that exists, and makes new certificates at every run (`--mtls-days`, default 397). It also keeps a CA of this deployment (`ca_cert` and `ca_key` in `--host-dir`, valid 100 years, made only when missing) and issues the [default certificates](05-reverse-proxy.md#default-certificate) for browsers (`--web-name NAME`, repeatable), for scales (`--yow-name NAME`) and for the Withings Sleep mat (`--wsm02-name NAME`) into the api directory, with a copy for [a reverse proxy](05-reverse-proxy.md#proxy-certificates) in `proxy/web`, `proxy/yow` and `proxy/wsm02` of `--host-dir`. With `--api-dir` it also writes [certificates for devices](05-reverse-proxy.md#device-certificates) to `devices` and `device_ca_keys` of `--host-dir`; `--device-name MODEL=HOST` (repeatable, Compose `DEXAFIX_DEVICE_TLS_NAMES`) gives a model's certificate its own host name in place of `--yow-name`, and adds the name to the YOW certificate. `--chown uid:gid` hands the files to the containers' user. It also makes the password and URL of the optional [Valkey](06-split-deployment.md#valkey) server (`--valkey-host`). This is what the `init` container runs. |
| `secrets mtls`            | Create certificates for [mTLS](06-split-deployment.md#mutual-tls-between-web-and-api). With `--link body`, for the link between the api process and the [body service](08-body-service.md#mutual-tls); with `--link yow`, the client certificate of the YOW gateway (role `yow`) and its CA. |

Create the service secret file and keep it private:

```bash
go run . secrets service-secret > service.secret && chmod 600 service.secret
```

A group- or world-readable file only logs a warning. See
[Service secret](06-split-deployment.md#service-secret) for rotating it.

## tls-check

`dexafix tls-check HOST[:PORT]` connects like a firmware scale (such as a YOW scale): TLS 1.2, only the
P-256 curve, an AES-GCM suite, and no certificate verification (the scale does not verify one either).
It reads the handshake records the server sends and prints the TLS version and suite, the key type, the
chain length, the certificate sizes and the largest handshake record. It exits with a non-zero status
when the key is not ECDSA P-256, the chain is longer than `--max-chain`, or a handshake record is larger
than `--max-record`. The port defaults to 443. Nothing is sent but the handshake.

| Flag | Default | Meaning |
| --- | --- | --- |
| `--max-record` | `4096` | The largest TLS record (payload bytes) the server may send during the handshake. |
| `--max-chain` | `2` | The most certificates the server may send: a leaf plus one intermediate. |
| `--key` | `p256` | The key type required. Only `p256` (ECDSA on P-256) is accepted. |
| `--tls-min`, `--tls-max` | `1.2` | The lowest and highest TLS version to offer: `1.0`, `1.1`, `1.2` or `1.3`. |
| `--timeout` | `10s` | Give up after this long. |

Output against a local `openssl s_server` with a P-256 certificate, and again with a record limit that
the server breaks:

```text
$ dexafix tls-check localhost:18443
address:         localhost:18443
tls version:     TLS 1.2
cipher suite:    TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256
key:             ECDSA P-256
chain length:    1
certificates:    407 bytes
largest record:  417 bytes (limit 4096)
result:          ok

$ dexafix tls-check localhost:18443 --max-record 100
...
largest record:  417 bytes (limit 100)
problem:         a handshake record is 417 bytes, at most 100 allowed
tls-check: 1 problem(s)
$ echo $?
1
```

A server that does not speak TLS, or a port nobody listens on, is an error (also exit status 1).

## Database commands

| Command                  | Description                                                   |
| ------------------------ | ------------------------------------------------------------- |
| `db migrate [up]`        | Apply all pending migrations. This is the default action.     |
| `db migrate down --yes`  | Roll back the latest migration. Drops tables and their data.  |
| `db migrate to N`        | Migrate up or down to version N. `0` empties the schema. Going down needs `--yes`. |
| `db migrate status`      | List every migration and whether it is applied.               |
| `db migrate version`     | Print the current schema version.                             |
| `db copy`                | Copy all data to another database. See below.                 |
| `db provision`           | Make the PostgreSQL roles `dexafix_owner` (owns the database, cannot log in), `dexafix` and `dexafix_body`, the database `dexafix` and the schema `body` that the [Compose deployment](06-split-deployment.md#the-recommended-deployment-deploy) runs on, as the administrator (`--admin-dsn-file`, `--app-password-file`, `--body-password-file`). It can be repeated (two runs at once wait for each other): what exists is kept, the roles lose extra attributes (superuser, create-role and the like) and memberships, a database owned by `dexafix` goes to `dexafix_owner`, the passwords are set again (as SCRAM verifiers, so they are not in a logged statement; 16 characters or more are recommended, a shorter one works with a warning), nothing is dropped. PostgreSQL only. This is what the `db-setup` container runs. |
| `db rekey [--dry-run] [--body]` | Re-encrypt all encrypted values with the current key. With `--body`, the readings and scans of a body service's own database. See [Encryption](../user/05-privacy-and-encryption.md). |

`db migrate` takes `--db-driver` and `--dsn`, with the same environment
variables as `serve`. `db copy` takes `--from-driver`, `--from-dsn`,
`--to-driver` and `--to-dsn`, with the variables `DEXAFIX_FROM_DSN`,
`DEXAFIX_TO_DRIVER` and `DEXAFIX_TO_DSN` (and `*_FILE` variants for the
connection strings). `--from-dsn` falls back to `DEXAFIX_DSN`.

Rolling back drops the tables and columns of the migrations it undoes, together
with their data. `db migrate down` and `db migrate to N` for an N below the
current version therefore refuse to run without `--yes`; without it they print
which migrations would be undone. Make a backup first.
`db rekey` takes the database and encryption key flags of `serve`. When a
[body service](08-body-service.md) has its own database, give the `db`, `user` and
`settings` commands `--without-body` for the main database.

```bash
go run . db migrate status
DEXAFIX_DSN=postgres://user:pass@localhost/dexafix go run . db migrate up --db-driver postgres
go run . db migrate down --yes
```

## Account commands

| Command                   | Description                                                          |
| ------------------------- | -------------------------------------------------------------------- |
| `user reset-2fa <e-mail>` | Remove two-step verification and the recovery codes of that account. |

`user reset-2fa` is for lockouts, when nobody who can sign in can turn it off
from the Admin page. It works on the database directly, so it takes the same
database and encryption key settings as `serve`: `--db-driver`, `--dsn` (or
`DEXAFIX_DSN`, or `--dsn-file`) and the key flags. The server does not have to
be stopped, but the change is not written to the audit log. If an administrator
requires two-step verification, the user sets it up again at the next sign-in.

```bash
DEXAFIX_DSN=postgres://user:pass@localhost/dexafix go run . user reset-2fa you@example.com --db-driver postgres
```

## Settings recovery

| Command                   | Description                                                          |
| ------------------------- | -------------------------------------------------------------------- |
| `settings reset-network`  | Clear the base URL, the trusted proxies and the PROXY protocol setting. |

Use it when a saved value leaves the Admin page unreachable: a base URL for an
address you no longer use, or a PROXY protocol setting that stops your balancer
from connecting. It works on the database directly, so it takes the same
database and encryption key settings as `serve`: `--db-driver`, `--dsn` (or
`DEXAFIX_DSN`, or `--dsn-file`) and the key flags. The change is not written to
the audit log. Restart the server afterwards, because a running server reads
these settings at start and when they are saved on the Admin page.

```bash
DEXAFIX_DSN=postgres://user:pass@localhost/dexafix go run . settings reset-network --db-driver postgres
```
