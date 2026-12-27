# Plan: a DexaFix app for iPhone

Status: **approved on 2026-12-27, being built** on the branch `feat/ios-app`. Nothing here works until its
phase is ticked in the pull request, and nothing has been tried on an iPhone or a real scale.

## Context

DexaFix has no phone app. This one will, in order of importance, **sync with Apple Health**, **show the user's data** and, if possible, **flash scales over Bluetooth**. The [mobile app plan](18-mobile-app-plan.md) is only a proposal (Android first, own repository, no flashing on iOS). This plan replaces it for iOS: iOS first, in this repository, in `ios/`.

Decided: a native SwiftUI core + Health + Bluetooth scale setup; sign-in through the browser; Health sync out, plus opt-in import; build by CI and on a developer's Mac.

## Answers to the two questions

**Should it use the public API? Yes: `/api/v1`, extended a little.** Not `/internal/v1`: that needs the service secret (and mutual TLS), trusts its caller's headers and changes between releases. The public API already serves estimates, readings, scans, measurements and settings, and accepts batch upserts by `external_id`. Reverse proxies already route `/api/` to the api process, so split, single-process and mutual TLS deployments work without new ports, and **the app holds no certificate and no server secret**.

**Does it work with all our sign-in methods? Yes, because the app never signs in itself.** It opens our own sign-in page in the system browser sheet (`ASWebAuthenticationSession`) and gets a token of its own afterwards.

| Sign-in | How it works in the app |
| --- | --- |
| Password, second step, forced enrolment | our existing pages, unchanged |
| Passkeys | the page runs on the server's own origin, so no associated domain is needed |
| OpenID Connect, Sign in with Apple | the provider returns to our existing callback; no new redirect address at the provider |
| Password change or reset | already revokes all access tokens; the app gets 401 and asks to sign in again |
| Private CA | works once the user installs and trusts the root in iOS; the app never offers "trust anyway" |
| A proxy with its own login in front (Authelia and the like) | `/api/` must bypass it; documented |
| Apple code signing | the user's own team in an uncommitted `Local.xcconfig`; CI builds unsigned; no key in git |

## 1. Server: sign-in and the public API

**Flow** (authorization code with PKCE, RFC 8252)

1. App checks `GET /api/v1/info`, then opens `/app/authorize?challenge=…&state=…&device=…` in the browser sheet.
2. Not signed in: the backend keeps the request in a sealed cookie of 10 minutes, and `completeSignIn` (`pkg/backend/main/auth.go`) returns there. Today there is **no** return path after sign-in, so this is new. The page is also reached from the landing page when the cookie is present, which covers forced enrolment and Apple's cross-site POST.
3. The page "Allow this phone?" lists what the app may do. It needs a session of at most 10 minutes (`reauthWindow`); an older one needs the password (`checkReauth`) and a code if the account has two-step.
4. The code is a sealed value (`sealValue`) of 60 seconds holding user, challenge and device name, spent once with `UseNonce`, so it works across replicas and with Valkey; no new table.
5. The answer is a same-origin page that goes to `dexafix://signed-in?code=…&state=…` by a link and a `Refresh` header, not by redirecting the form: browsers may apply our `form-action 'self'` to such a redirect.
6. App sends code and verifier to `POST /api/v1/app/token` and keeps the token in the Keychain (this device only).

| New public route | Purpose |
| --- | --- |
| `GET /api/v1/info` | no sign-in: product, API features; no version number |
| `POST /api/v1/app/token` | no sign-in: code + verifier for a token; mounted and rate-limited like `/api/v1/bridge/exchange`, failures counted per address |
| `DELETE /api/v1/app/token` | the app signs itself out |
| `GET /api/v1/me` | id, name, time zone, units |
| `DELETE /api/v1/users/{id}/scale-readings/{rid}` | only readings with source `applehealth`, for samples removed from Health |

**App tokens are limited.** Migration `00017_token_scope.sql` (both databases) adds `scope` to `access_tokens`: empty is today's full token, `app` opens only an allow-list of routes (own data) and is refused everywhere else, including all administrator routes, even for an administrator. `UserByTokenHash` returns the scope and the check sits in one place in the auth chain. App tokens last one year, are listed in Settings, Security with the phone's name, can be revoked there, and are audited. `db copy` carries the column.

## 2. The app

iOS 17 or later, SwiftUI, Swift Charts, no third-party Swift packages.

```text
ios/
  DexaFix.xcodeproj   app target; folder-synchronised, so files need no project edits
  App/                screens, HealthKit, Keychain, browser sheet, Core Bluetooth
  DexaFixKit/         Swift package without Apple-only frameworks: API client, models,
                      PKCE, sync planning, units. Tested on Linux
  core/               Go module: a small gomobile facade over pkg/yow/bridge
  scripts/            build-core.sh, build.sh, test.sh for the Mac
  README.md           build, sign and run on your own iPhone
```

**Showing data** (from existing endpoints): Today (corrected weight, body fat, lean mass with uncertainty), Trends (charts with scans marked), History (readings, scans, measurements such as blood pressure), add a reading or scan, and settings. Values are shown in the user's units. The last answers are cached for offline use in a protected file left out of backups. Households, integrations, admin, ECG and heart series open in the browser.

**Apple Health, out:** weight, body fat % and lean body mass, each with its own switch.

- One sample per day, with HealthKit's sync identifier (server, user, day, type) and a rising sync version, so a corrected estimate **replaces** the old one. It never touches other apps' samples, and "Remove from Health" deletes ours.
- Apple's lean body mass is everything but fat, so it gets `fat_free_mass_kg`, not our `lean_mass_kg` (which leaves out bone). Metadata says the values are estimates.

**Apple Health, in:** off by default; the user picks source apps.

- Sent to `POST …/scale-readings` with source `applehealth` and the sample's UUID as `external_id`, so a repeat makes no duplicate.
- Our own samples are never read back. Days that already have a reading from another source are skipped, and the screen warns that a second scale, or the Withings app next to the Withings import, affects the estimates.
- Deleted samples are withdrawn from the server.

Sync runs when the app opens, on **Sync now**, and in the background when iOS allows it; failed uploads stay queued. This reverses "Apple Health sync: no" in the [YOW design](12-yow-design.md).

## 3. Flashing scales: possible for Bluetooth LE models

**Design: the app is a DexaFix bridge.** It reuses the Go core of the desktop bridge (`pkg/yow/bridge/{agent,client,ble,scale}`), which compiles for `ios/arm64` without changes, through gomobile. Swift supplies only the radio (`bridgeble.Radio`) with Core Bluetooth. The scale protocol and flash safety rules are not written twice.

- The existing set-up wizard opens **inside the app** (`SFSafariViewController`), so the app stays in front with its bridge running. Step-up, roles, audit and `FLASH` confirmation stay as they are. The user signs in once in that view.
- The wizard gets an "Open in the DexaFix app" button, `dexafix://pair?…`; today an invitation can only be copied and pasted. Another app could claim our scheme, so the app opens the wizard with a challenge, the invitation stores it, and the exchange needs the verifier (YOW migration `00004`). Desktop invitations work as before.
- During a flash the screen stays on, leaving is warned against, and the transfer runs on the phone to its end even if the server connection drops. The chunk size comes from the write-**without**-response limit, because iOS reports 512 for writes with response whatever the link carries.
- Pairing the phone replaces that person's desktop bridge for the same household (existing rule); the app says so.

| Scale | iPhone |
| --- | --- |
| Body Smart (WBS13), Body+ (WBS05, WBS05S), Body Cardio (WBS04), Body (WBS06) | yes, over Bluetooth LE |
| Body on stock 551, WS-30, WS-50 | **no**: Bluetooth Classic, which iOS does not give to apps; the app points to the desktop bridge |

**Risk:** no DexaFix bridge has ever flashed a real scale, on any system, and an interrupted flash may break one. Flashing is marked experimental, and the first try should be probe-only, on a scale one can afford to lose.

## 4. Phases

| # | Contents | Checked by |
| --- | --- | --- |
| 1 | server: scope, authorize flow, new routes, docs | Go tests, all modes |
| 2 | `DexaFixKit`; example API answers in `ios/` that a Go test keeps true and the Swift tests read | Linux |
| 3 | app: connect, sign in, show data, add | Mac |
| 4 | Health out, then in | Mac, iPhone |
| 5 | Go facade, Core Bluetooth, wizard hand-over | Linux (simulated scale), Mac, iPhone and scale |
| 6 | user, admin and developer docs; `ios.instructions.md` with its symlink; `AGENTS.md`, Copilot summary; Renovate; final review | |

Phase 5 also adds `ios/core` to the allowed importers in `pkg/yow/boundary_test.go`.

**Critical existing files:** `pkg/backend/main/{auth,api,sealed,hardening,security,yow_bridge_mount}.go`, `pkg/store/sqlstore/{auth,copy}.go`, `pkg/shared/apiclient`, `pkg/shared/bridgeapi`, `pkg/frontend/{auth,server}.go`, `pkg/frontend/static/device-setup.js`, `.github/workflows/ci.yaml`.

## 5. Verification

- **Go:** `gofmt`, build, vet; tests in the plain, split and PostgreSQL modes, 100 % merged coverage. New cases: a replayed, expired or altered code; wrong verifier; every sign-in kind returning to the page; an `app` token against **every** public route; upgrade of existing tokens.
- **Swift logic:** `swift test` for `DexaFixKit` in a new Linux CI job, on every change in `ios/`.
- **Bridge core:** Go tests of the facade with the simulated scale (`wppsim`, `tcpscale`), including a dropped server connection during a flash.
- **App build:** a macOS CI job builds unsigned and runs simulator tests. It must be optional: in the CI runs of 2026-12-25 to 27, `macos-latest` never finished and `macos-15-intel` succeeded 3 times, otherwise the jobs were cancelled. **So a developer's Mac is the build that counts:** `ios/scripts/test.sh` does the same there.
- **By hand on an iPhone** (list in `ios/README.md`): each sign-in kind, Health without duplicates after a new scan, background sync, probing a scale, then flashing.

## Limits

The development container has no Xcode, so the app is compiled in CI or on a Mac only. HealthKit background
delivery, Core Bluetooth and flashing need a real iPhone, and flashing a real scale. The pull request says what was not tried.

**Not included:** App Store or TestFlight release (needs a paid account, a decision on AGPL and the store terms, a demo server), Android, push notifications.
