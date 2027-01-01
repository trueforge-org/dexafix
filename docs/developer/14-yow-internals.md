# YOW internals {#yow-internals}

This page is for people who change the YOW support. It says how the parts fit together. The wire formats are in the [protocol reference](13-yow-protocol.md), the reasons in the [design](12-yow-design.md), and running it in the [admin guide](../admin/12-yow-scales.md).

**Not tried on real hardware.** Everything here is tested with simulators and, in `tools/yowcheck`, with YOW's own scale check and DexaFix's bridge on simulated scales. No scale or Bluetooth device has been used.

The internal routes named here are not an interface. They may change with any commit.

## The pieces {#yow-pieces}

```text
scale ──HTTP/HTTPS──> serve yow (pkg/gateway) ──yow secret (+ mutual TLS)──> api /internal/v1/yow/*
bridge ──WebSocket──> api /api/v1/bridge/* (or serve web --api-upstream)    │
browser ──> serve web ──service secret──> api /internal/v1/...              ├─> database (YOW tables,
                                                                            │   households, relay, jobs)
worker (yow-capture, yow-firmware) ──worker secret──> api /internal/v1/worker └─> body service
      └─> Withings
worker (yow-patch) ──worker secret──> api /internal/v1/worker   (calls nobody else)
```

| Package | Role |
| --- | --- |
| `pkg/gateway` | listeners, limits, framing; knows no protocol |
| `pkg/withings/gateway` | the scale routes on that gateway |
| `pkg/withings/proto` | the pure protocol: forms, hash, replies, `ctp`, roster |
| `pkg/withings/model` | what differs per model, and the measure types |
| `pkg/withings/backend` | the api's side: login, sessions, roster, uploads |
| `pkg/withings/store` | the `yow_*` tables, and Valkey for codes and sessions |
| `pkg/withings/capture`, `capturecheck` | the worker that reads a scale's Withings settings, and the checks of its result |
| `pkg/yow/bridge/{proto,backend,record,firmware}` | the bridge contract, broker, records and the firmware worker |
| `pkg/yow/bridge/api` | the job contracts of `yow-firmware` and `yow-patch` |
| `pkg/yow/bridge/{scale,agent,client,ble}` | DexaFix's [bridge program](#yow-bridge-program-internals): scale protocol, commands, server connection, order of the Bluetooth steps |
| `pkg/shared/bridgeapi` | the DexaFix bridge's routes and invitation type |
| `pkg/yow/profile`, `backup`, `upstream` | model profiles and firmware pins, the YOW backup reader, the files copied from YOW |

Only `cmd`, `pkg/app`, `pkg/backend/main`, `pkg/workers/builtin`, `tools/yowsim`, `tools/yowsync`, `tools/yowfirmware` and `tools/yowbridge` may import `pkg/yow` or `pkg/withings` (and the module `bridge/`, which the test does not see, uses `pkg/yow`). `pkg/yow/boundary_test.go` checks this and the other limits, such as that `pkg/yow` never imports `pkg/withings`.

## The gateway and its secret {#yow-gateway-internals}

`dexafix serve yow` has no database and no keys. It needs `--backend-url`, `--yow-secret-file` and at least one of `--yow-listen` and `--yow-tls-listen`. The mutual TLS client flags and `--health-listen` work as for `serve web`. `dexafix serve` accepts the two listen flags too, and then runs the gateway in the same process with a random secret.

It polls its settings (on or off, host, certificate, trusted proxies, PROXY protocol) every 30 seconds and sends a heartbeat every 30 seconds. It answers 503 until it has settings, and `/readyz` fails when they are older than 2 minutes.

The api's door `/internal/v1/yow/` takes the `yow` secret only (header `X-Dexafix-Yow`), and with mutual TLS only the `yow` certificate role. The service and worker secrets get 401 there, and the yow secret gets 401 elsewhere. `serve api` refuses to start if the secrets are not all different. The door has its own load budget: 64 requests in flight, 128 waiting, 200 a second. `dexafix secrets init` makes the secret, and `dexafix secrets mtls --link yow` the certificates.

Internal routes behind the door:

| Route | Use |
| --- | --- |
| `POST …/scale` | one scale request (path, query, body, client address, host, TLS); the reply is the status and the exact body |
| `GET …/config`, `POST …/heartbeat` | settings and liveness; the gateway is listed with the workers as `yow-gateway:<address>` |

A scale call that the api cannot serve becomes a 503 at the gateway, so the scale keeps its reading.

Inside the api a scale request is outside traffic: it passes a per-address limit (10 a second, burst 60) and then takes a slot of the public API's budget, which is at most half of the database connections.

**Unsupported scale calls.** The gateway can observe requests to scale paths or actions with no handler. The two `yow_unsupported_calls` and `yow_unsupported_unverified` settings (both off) travel in the gateway config. When observation is on, unmatched requests that look like scale traffic pass through the generic `gateway.Options.UnmatchedWanted`/`ObserveUnmatched` hook in `pkg/gateway`; matched requests get an `UnsupportedReason` in the scale call response. Neither changes the reply, including 404. `pkg/withings/gateway/observe.go` puts a bounded raw request in a queue of 32 and one background worker batches up to 16 sanitized observations to `POST /internal/v1/yow/unsupported-calls`; a full queue drops observations, not requests. Admission is limited to 10 requests a second (burst 60) and reporting to 2 batches a second (burst 4), so observation cannot take the YOW API budget or database away from real scale calls. `scaleproto.Observe` and `Encode/DecodeUnsupportedRequest` classify and bound the evidence, keep no raw body or sensitive values in the recorded evidence, and are re-applied by the api. The api checks the session through `scalebackend.Service.VerifySession`, records verified calls or rejects them unless the unverified switch is on, and aggregates them in `yow_unsupported_calls` (at most 400 verified and 100 unverified patterns; details at most 4 KiB). Maintenance purges patterns last seen more than 90 days ago. The admin page calls the guarded `/internal/v1/admin/yow/unsupported-calls` routes to list, change the two switches, or clear the table.

## DexaFix's bridge program {#yow-bridge-program-internals}

```text
dexafix-bridge (bridge/) ──HTTPS, WebSocket──> /api/v1/bridge/* (api, or web --api-upstream)
  ui ─> app ─> client ─> agent ─> scale ─> Transport <─ ble <─ radio (BlueZ, WinRT, CoreBluetooth)
```

`bridge/` is a Go module of its own (`replace => ../`), so that Gio and the Bluetooth libraries stay out of the server. `internal/ui` only draws, `internal/app` is the program without its window, `internal/radio` holds each system's calls. `scale` has no I/O of its own, behind `Backend` and `Transport`. The state folder holds `pairing.json` (mode 0600) and the journal. The agent checks every image with `patch.Inspect` before flashing and never patches.

The api mounts the door in front of its request budget (`pkg/backend/main/yow_bridge_mount.go`); `serve web` passes its socket upgrade around its limits too. The broker (`transfer.go`) answers `firmware.generate` itself and never forwards it: the bridge makes no image. The [protocol page](13-yow-protocol.md#yow-bridge-api) has the routes and error codes.

`go run ./tools/yowbridge --scale 127.0.0.1:9000 --state-dir /tmp/bridge < invitation.json` runs the client and agent without a window or Bluetooth, on the simulated scale of `yowsim wpp`.

## Login and sessions {#yow-login-internals}

`scalebackend.Service` in `pkg/withings/backend` answers. One-time codes and sessions are in `yow_login_codes` and `yow_sessions`, or in Valkey under `yow:` when `serve api` has `--valkey-url`. Failed logins use the server's failed-attempt counters, under keyed hashes. Session ids are stored hashed. The roster of a scale is cached for 60 seconds per process and dropped when slots, members or readings change.

The device a scale is (label, time zone, enabled, battery, last seen) is a generic `shared_devices` row. The YOW tables link to it by id, in code, without a foreign key.

## Households, owners and profiles {#yow-household-internals}

A household holds up to 8 members and 8 devices. A scale belongs to at most one household and never moves to another. An unbound scale can be put in one by an administrator.

- Membership is `pending`, `active` or `declined`. An invitation says what the owners will see. An owner can invite by name or address, and the answer never says whether the account exists.
- Every active member gets a slot on every scale of the household, while there is room (8 slots, counting captured people who are on no slot). Leaving removes them.
- The limits: 10 invitations a day per person, 20 waiting per household over 30 days, and a user who is not an administrator owns at most 3 households.
- **Guest and child profiles** are `users` rows with `profile_household_id`. They cannot sign in and cannot have a role or an address. They can be on a scale, have readings assigned, and be an import target.
- Every rule is checked in the api (`internal_households.go`, `internal_devices.go`, `internal_profiles.go`).

## Unassigned weigh-ins and moving readings {#yow-unassigned-internals}

A weigh-in without one clear owner is stored by the body service under the device reference `device:<id>`, sealed with the body key. The main store keeps a pointer (`unattributed_refs`) with the sealed list of candidates. The body service keeps the newest 500 per scale. Maintenance deletes both after the setting **unassigned weigh-ins, days** (30 by default, 0 keeps them).

The api asks the body service with tokens bound to a device, not to a person:

| Action | Tokens |
| --- | --- |
| store, list, delete | one for the device |
| claim or assign | one for the device, one for the target user |
| move a reading to another member | source and target user |
| send back ("not me") | the user whose reading it is |

`MoveScaleReading` and `ClaimUnattributed` each run in one transaction, do not go through `plan()` (so a day that already has a reading does not stop them), and seal the row again for the new user. A move is recorded in `device_moves` and audited, and both sides get a notice. Its source and target must be active members at that moment.

## Readings and the importer {#yow-import-internals}

An upload is reconciled like any other import, with source `yow`. `models.WithingsFamily` is true for `yow` and `withings`, so YOW readings feed the Withings model fit and follow the same calibration. `yow` is a reserved source in the JSON API.

The importer reads a `YOW-backup-v1` export (`pkg/yow/backup`). Its limits are 10 MiB, 25000 rows, 100 people and 100 scales. Device secrets and password hashes have no field, so they are never kept. Two imports run at a time. Only an owner imports, only into active members, with the password and a recent code. Each group is mapped as an upload is, with device number 0 in the external id, so importing twice adds nothing. An upload has the number of the scale there, so the body service also takes a stored yow weigh-in of the same time (and, for a measurement, with one of the same values) for the same one. The import is insert-only (`ReconcileRequest.InsertOnly`): a stored reading or measurement is never changed. A person's body type goes onto their slots that have none. Scales are not imported.

## Capture from Withings {#yow-capture-internals}

The worker `yow-capture` (job `yow.capture`) logs in at `https://scalews.withings.net` as the scale, reads the session settings and people, `/v2/screen` and `/v2/summary`, and ends the session. It talks to that origin only, over verified HTTPS, and follows no redirect. The secret is in the job lease only.

The api checks the result (`capturecheck.Check`) and seals it into `yow_scales.captured`. The first captured list is kept; settings and display replies are taken only while the scale has none; the WS-30 and WS-50 take the people only. The job is queued for a WBS06 and a WBS04 at enrolment, and on request for every model without its own list. A user who is not an administrator is limited to one per scale in 10 minutes, 3 per household and 20 in all per day.

## Firmware store and worker {#yow-firmware-internals}

The server always keeps stock and patched images in `yow_firmware`, at most 64 images and 120 MiB, 40 MiB each, for 90 days by default (0 keeps them). A bridge takes at most 2 MiB.

The worker `yow-firmware` (job `yow.firmware`) downloads only from `cdnfw.withings.net` and, to
look up an offer, `scalews.withings.net` (for a WBS08, its factory host `wbs08-ws.withings.net`,
trusting the `CN=WBS08` model CA). There are four modes:

| Mode | Checked against |
| --- | --- |
| `pinned` | size and SHA-256 of the pin from YOW's recipe (`pkg/yow/profile/firmware.go`); the pin is the default recipe of a model, the one whose patched output the pin names |
| `lookup` | the SHA-1 that Withings names with its offer |
| `url` (administrator) | nothing |
| `known` (administrator) | size and SHA-256 of `devicemodel.KnownFirmware` (`pkg/withings/model/firmware.go`), when it has them |

A `known` job holds the device and version only. The api fills in the address, size and hash at the lease, so the worker needs no list and no address comes from the browser. `known-all` queues one job for every image that is not stored. The api computes size and hash again before storing.

`firmware.generate` from a panel is handled by the broker (`transfer.go`) and never forwarded: the bridge makes no image. The server waits (at most 5 minutes) for the workers, then sends the stored patched image to the bridge with `artifact.begin`, `chunk` and `finish` and answers the panel itself. The server's own commands have ids that start with `srv-`, which no panel may use. A missing stock image is queued for download, at most once an hour and four times a day per model, and a missing patched image with its stock image present is queued for patching with the same limit.

### Client certificate of a lookup {#yow-lookup-client-certificate}

A model with `yowprofile.Profile.RequiresClientCert` (the WBS13 and the WBS08) is asked for a TLS
client certificate by Withings' scale server. The repository ships none for a model; the WBS08 model
CA, which verifies that server, is embedded in the worker.

- An administrator gives per model a certificate and key, the MAC address and secret of a real scale of that model, or both. `bridgeapi.ValidClientIdentity` refuses a pair that does not match and a certificate authority. Everything is kept in the setting `yow_firmware_client_certs`, encrypted like every setting when the server has an encryption key; what is not given on a save keeps what is stored.
- Without a certificate, the api refuses to queue a lookup of a model that needs one. A lookup that names only the model uses the stored MAC address and secret.
- The lease of a `lookup` job carries `client_cert_pem` and `client_key_pem`, as it carries the scale's secret. They are not in the job's stored payload.
- The worker clones its transport for that job, adds the certificate and keeps no connection open. A TLS certificate alert then means "not accepted"; without a certificate it means "asks for one".
- The admin page uploads the certificate and key as files (PEM or DER, and the raw 32-byte Ed25519 seed) and converts them to PEM in the frontend; pasting PEM still works.

The identity comes from the scale's DBLIB items `0x12B` and `0x12C`; [extracting the WBS13 client identity](../research/firmware-analysis/wbs13/1311/12-client-identity-extraction.md) has the item format and the conversion. It has been run against test servers only, not against Withings.

### Patching and checking {#yow-patch-internals}

```text
admin button, a stored stock image, or a set-up
  └─> job yow.patch (names and hashes only)
        └─> lease: the image bytes ──> worker yow-patch (pkg/yow/patchworker, pkg/yow/patch)
              └─> result: the built image, or a report ──> api
                    └─> size and SHA-256 equal to the recipe's? ──> yow_firmware
```

The api never parses an image: it imports `pkg/yow/recipe` for the expected size and hash, and a test
forbids `pkg/yow/patch` in it. The worker gets no HTTP client. One job of a kind runs at a time, with 3
attempts and 2 minutes each; an error of the patcher or checker is permanent. A queued job waits 10
minutes for a single patch or check, and an hour for **Patch all** and automatic builds. The rules are in
[design section 24.7](12-yow-design.md#247-firmware-store).

## The relay across replicas {#yow-relay}

A bridge socket and a browser's panel socket may be on different api processes.

```text
panel ──> api A                                   api B <── bridge
            │  command ──> relay_messages (down) ──┤
            ├── events <── relay_messages (up)  <──┤
```

- Each bridge has one channel, `yow-bridge:<helper id>`, with directions `down` (to the bridge) and `up` (to panels). Payloads are sealed.
- A process polls only while it has a socket of the line: every 250 ms for 30 seconds after a message, every second up to 2 minutes, then every 5 seconds.
- A command is deleted before it is acted on, so it is delivered at most once. One nobody takes within 30 seconds is removed.
- Sockets on the same process talk through memory.
- A channel keeps 256 rows per direction; maintenance deletes rows older than 1 hour.
- One run per bridge: `yow_bridges.run_id` with a lease of 45 seconds, renewed by the pings. A second run gets 409.
- There is no Valkey notification.

## Pairing, rights and audit {#yow-bridge-rights}

A pairing belongs to a user and a household. `yowBridgeAllowed` (an administrator, or an active owner, and YOW on) is asked when the bridge connects, on every ping, every 30 seconds for each panel, and again before an enrolment. Losing the right revokes the pairing. A household's deletion ends its pairings. The other owners are told of a pairing, a `firmware.install`, a `device.set_server` and an enrolment. Every command except `artifact.chunk` and `artifact.read` is in the audit log, without passwords or secrets.

## Stores and migrations {#yow-stores}

The YOW tables are a migration domain of their own, `yow`, with the goose table `goose_yow_version`, for SQLite and PostgreSQL in `pkg/withings/store/migrations/`. `dexafix db migrate` and `serve api` run it, and `db copy` and `db rekey` know its tables.

| Table | Holds |
| --- | --- |
| `yow_scales` | MAC, model, secret, versions, captured settings, capture state |
| `yow_slots` | slot number, user, short name, screens, body type, the `fm` sent and when, recognition weight |
| `yow_bridges`, `yow_bridge_invitations` | pairings and invitations |
| `yow_login_codes`, `yow_sessions` | short-lived login state (unused with Valkey) |
| `yow_firmware` | images and their hashes |

The household, device, pointer, relay, notice and move tables are in the main schema (migration `00014_shared_devices.sql`), and the unassigned groups are in the body database. Migrations are only ever added: see the store rules.

| What | Stored as |
| --- | --- |
| scale secret, captured settings, recognition weight | sealed with the main key, bound to the row |
| candidates of a waiting weigh-in, relay payloads | sealed with the main key |
| readings and waiting groups | sealed with the body key |
| YOW certificate key | sealed, like every setting |
| bridge credential, invitation token, session id | hashed |
| MAC address, model, short name, screens, body type | plain |
| one-time codes | plain for their 120 seconds |
| firmware images | plain (public vendor code); the hash is checked on every read |

## Simulators {#yow-simulators}

- `pkg/withings/scalesim` is a scale that logs in and uploads. `pkg/yow/yowtest/bridgesim` is a bridge that pairs on the `/api/v1/bridge/*` door and answers commands. Tests use both.
- `tools/yowsim` runs them against a running server:

```bash
go run ./tools/yowsim scale --url http://127.0.0.1:8090 --model WBS13 --secret-file scale.secret
go run ./tools/yowsim bridge --invitation-file invitation.json --model WBS13 --secret-file scale.secret
```

The URL is that of the YOW listener. The scale and its secret must be enrolled first, and YOW turned on. The secret comes from a file or `YOWSIM_SECRET`, never from the command line.

## Checking against YOW {#yow-check}

`tools/yowcheck/run.sh` (the CI job `yow`) checks out YOW at the pinned commit and builds DexaFix. It runs YOW's `tools/check_worker_scale_api.py` against the gateway, then compares YOW's firmware patcher with ours (`compare_firmware.py`). It walks the set-up wizard with [DexaFix's bridge](26-dexafix-bridge-plan.md) (`tools/yowbridge`) on a simulated scale of every Bluetooth LE and Bluetooth Classic model (`yowsim wpp`), once without a fault and once for every fault of the simulator, and checks what the scale received, what the panel got and what the server holds. The Classic walks prove the protocol only; no platform radio runs in the check. A walk after a fault that only shows after the firmware update starts with an updated scale. YOW's code runs only in a throwaway container without mounts or network. It needs Docker, git, curl, Go and Python 3. The driver plays the capture and the firmware download worker itself. With `YOWCHECK_OUT=DIR` the run copies its logs and observations to `DIR`.

Three differences from YOW's check are deliberate and listed in `check_scale_api.py`: the dummy secret, the captured list sent at every login, and `/v2/weather` answering 200.

`dexafix tls-check <host[:port]>` checks a YOW address for what a scale accepts. The reverse-proxy recipes are in the [admin guide](../admin/12-yow-scales.md).

## Updating from YOW {#yow-update}

`pkg/yow/upstream` holds the pinned commit, the files copied unchanged (licence, time vectors, bridge command contract, firmware recipes) and the map of Go symbols that translate YOW code, marked `// yow:mirror`. [What DexaFix uses of YourOwnWeigh](25-yow-reuse.md) lists everything that is copied, translated, read, run or not used.

```bash
go run ./tools/yowsync -commit <40 hex digits> -dry-run
go run ./tools/yowsync -commit <40 hex digits>
```

Run it at the repository root. It downloads both archives from GitHub and runs nothing from them. It reports changed mirrored files and symbols, new or removed files, and firmware recipes that differ from the pins; replaces the copied files, the firmware recipes among them; and moves the commit in `upstream.go`, `UPSTREAM.md` and the CI workflow. By hand: revisit the reported symbols, update the profiles, pins and model traits, update `THIRD_PARTY_NOTICES` if the licence changed, and run the tests and `tools/yowcheck`.
