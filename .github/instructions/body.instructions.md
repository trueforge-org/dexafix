---
applyTo: "pkg/backend/body/**"
paths:
  - "pkg/backend/body/**"
description: "Rules for the body service: scale readings, DEXA scans, estimates and the import rules; trusts only a signed token from the main backend; knows nothing about people."
---

# Body service instructions

`pkg/backend/body` (package `bodybackend`) holds a user's scale readings, DEXA scans and the other measurements an import returns (`measurements`: blood pressure, temperature, ...), computes their estimates and decides what an import from a source such as Withings stores. The main backend ([`backend.instructions.md`](backend.instructions.md)) is its only caller. The contract is `pkg/shared/bodyapi` ([`shared.instructions.md`](shared.instructions.md)).

## Hard rules

- **It knows nothing about people.** No sessions, passwords, roles, e-mail, providers, settings or audit. Never import `pkg/backend/main`, `pkg/frontend`, `pkg/workers`, `pkg/app`, `pkg/mailer`, `apiclient`, `workerapi`, `go-oidc`, `go-webauthn` or bcrypt. `boundary_test.go` checks it.
- **A call is allowed only with both the shared secret and a valid token** (`guard`): the token's scope must be enough, and its subject must be the user in the path (or 0 for a call about nobody in particular). Every failure answers the same. The data of a call is the token's subject's: never take a user id, role or ownership from a request body.
- **The token carries the user's settings** the estimates and the import depend on (`EstimateParams`: time zone, ranking, athlete default, height). Use those and nothing else; a call that needs them and has none is refused.
- **Validate again.** The main backend checked the values; check ranges, sizes and batch limits here too (`validate.go`), with the same messages.
- **Keep the slots apart:** estimates (CPU), imports and exports (long), reads (short). A flood of one must not starve the others, and no call may hold a database connection while it waits for a slot.
- **The store is a `store.BodyStore`.** Nothing here reads the users table; a user id is an opaque reference. Deleting a user is an explicit call (`DELETE /users/{id}`), and the main backend sweeps for what it missed. `DELETE /users/{id}/review-data` removes only what a review user was given (source `review`, and scans with `models.ReviewScanFacility`); it takes no parameter, keep it that way.
- **The cache** (`estcache.go`) is keyed by the body version from the store, a hash of the settings and the day. It is the only process memory that is allowed, and it must never be the only place that knows something.
- **The Withings model fit is per user.** `withingsmodel.go` fits each listed user on that user's own Withings readings and never pools users (athlete mode is unknown). It gets the ids, heights, sexes and birth dates it needs in the request and stores none of them. It has nothing to do with DEXA scans or the estimates. See "Body composition: measurements and algorithms" in [`AGENTS.md`](../../AGENTS.md).

## Shared scales

- **Unassigned weigh-ins** (`unattributed.go`) belong to a device, not a user: their calls take a token of scope `device-unattributed` (no subject) bound to that device; moving a reading between two people (`move.go`) takes `device-move` (one user and one device). Never widen either to a user-wide scope. The main database holds pointers only, never body data.
- Readings from a YOW scale have source `yow`; `models.WithingsFamily` covers it and `withings` (algorithm versions, Withings model, fat method). The `athlete_mode` of an imported reading follows its fat method (`ApplyFatMethod`) unless a person set it (`athlete_set`).
- A household profile is a user id like any other here; this service cannot tell and must not need to.

## As a process of its own

`serve body` (`cmd/body.go`) opens `sqlstore.OpenBody`: a database that holds only the body tables (`migrations/body/`, version table `goose_body_version`) and a key of its own, checked by `body_meta`. Inside the api process the same code runs on the main database (`Store.BodyStore`, key derived from the main key). Keep both working: a change to a body table is a new numbered migration in `migrations/body/{sqlite,postgres}/` (v0.0.1 is released: `00001_init.sql` is frozen), is tested in `bodystore_test.go` and in `bodysplit_test.go` (the whole stack over two databases and real TCP), and does not read or write anything outside the body tables. Key checks decide first and write after, for every domain (`verifyKey` returns the write), so a wrong key leaves nothing behind.

## Changing the API

Add the DTO and the client method in `pkg/shared/bodyapi`, the handler in `handlers.go` behind `guard`, and the wrapper in `pkg/backend/main/body.go`. Test the guard (wrong secret, expired token, another user's id, too small a scope) as well as the behaviour: `service_test.go` shows how, over a real HTTP server and the real client.

## Tests

White-box (`package bodybackend`). `newRig` in `service_test.go` starts a service over an in-memory store with a client. Run them with `-race`.
