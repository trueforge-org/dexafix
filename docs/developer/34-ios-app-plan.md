# Plan: a DexaFix app for iPhone

Status: **being built** on the branch `feat/ios-app` (approved on 2026-12-27, made smaller the same day).
Nothing has been tried on an iPhone yet.

## Scope

The first app does one thing: it **writes DexaFix's corrected values to Apple Health**. It reads nothing from
Health, shows only the latest values, and changes nothing on the server. What may follow is on the page
[later additions to the iPhone app](35-ios-app-later.md).

With it comes a **review user**: an administrator can fill an account with made-up health data, because
Apple's review needs a working account.

## Public API and sign-in

The app uses the public API, `/api/v1`. It does not use `/internal/v1`, which needs the service secret and
changes between releases. A reverse proxy already sends `/api/` to the api process, so no deployment needs
another port, and the app holds no server secret or certificate.

The app never handles a password. It opens the server's own pages in the system browser sheet
(`ASWebAuthenticationSession`) and gets a token of its own (authorization code with PKCE, RFC 8252):

1. The app checks `GET /api/v1/info` and opens `/app/authorize` with a challenge, a state and the phone's name.
2. The person signs in as usual and is brought back to that page.
3. "Allow this phone?" needs a recent sign-in, or the password and second factor again.
4. The browser returns to `dexafix://signed-in` with a code that is valid for one minute and works once.
5. The app sends the code and its verifier to `POST /api/v1/app/token` and keeps the token in the Keychain.

| Sign-in | How it works in the app |
| --- | --- |
| Password, second step, enforced enrolment | the existing pages |
| Passkeys | the page is on the server's own origin, so no associated domain is needed |
| OpenID Connect, Sign in with Apple | the provider returns to the existing callback; nothing changes at the provider |
| Password change or reset | revokes all access tokens; the app asks to sign in again |
| Private CA | works once its root is installed and trusted in iOS; the app has no "trust anyway" |
| A proxy with a login of its own | must let `/api/` through |

**The token is read-only.** Migration `00017` gives access tokens a scope. The scope `app` opens four routes:
`GET /info`, `GET /me`, `GET /users/{id}/estimates` and `DELETE /app/token` (signing itself out). Every other
route refuses it, also for an administrator, and a new route is closed to it until somebody lists it. The token
lasts a year, is shown under Settings, Security with the phone's name and can be revoked there.

## Writing to Apple Health

| DexaFix | Apple Health |
| --- | --- |
| `weight_kg` | body mass |
| `fat_ratio_pct` | body fat percentage, as a fraction |
| `fat_free_mass_kg` | lean body mass |

- Apple's lean body mass is everything but fat. DexaFix's own `lean_mass_kg` leaves out bone, so it is not used.
- Each value has a switch of its own.
- There is one sample for each day and value. It carries HealthKit's sync identifier and a rising version, so
  an estimate that changes after a new scan **replaces** the earlier sample.
- The app touches only its own samples and can remove them all.
- The samples say that they are estimates.
- Sync runs when the app opens, on **Sync now**, and in the background when iOS allows it.

## Parts

```text
ios/
  DexaFix.xcodeproj   the app target; new files need no project edits
  App/                screens, HealthKit, Keychain, the browser sheet
  DexaFixKit/         Swift package without Apple-only frameworks; tested on Linux
  fixtures/           example API answers: a Go test keeps them true, the Swift tests read them
  scripts/            build and test
```

iOS 17 or later, SwiftUI, no third-party packages.

## Building and testing

- **Swift logic:** `swift test` of `DexaFixKit` on Linux, in CI.
- **App:** needs Xcode, so a Mac. The CI job on a macOS runner is optional, because GitHub often has none for
  this repository.
- **By hand on an iPhone:** each sign-in kind, the first sync, no duplicates after a new scan, removing the
  samples, and background sync.
- **Signing:** a developer's own team in `ios/Config/Local.xcconfig`, which git ignores. CI builds unsigned.

## Before a release

Not part of this work, and each still open: a paid developer account, whether the AGPL and the store terms
go together (see the [mobile app plan](18-mobile-app-plan.md#licence)), and a public server with the review
user on it that Apple can reach.
