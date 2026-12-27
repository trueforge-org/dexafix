---
applyTo: "ios/**"
paths:
  - "ios/**"
description: "Rules for the iPhone app: its scope, the Swift package, what may talk to the server and how it is tested."
---

# iPhone app

The plan is in [`34-ios-app-plan.md`](../../docs/developer/34-ios-app-plan.md), building and testing in [`36-ios-development.md`](../../docs/developer/36-ios-development.md), and what was put off in [`35-ios-app-later.md`](../../docs/developer/35-ios-app-later.md).

- **Scope:** the app writes DexaFix's daily estimates to Apple Health and nothing else. It never asks to read Health, and never changes anything on the server. Do not add a feature of page 35 without being asked.
- **Server access:** only the public API, `/api/v1`, with the app's own read-only token (scope `app`). The routes it opens are `appRoutes` in `pkg/backend/main/app.go`: a route is closed to it until it is listed there, and a listed route must not change anything (except the app signing itself out). Never use `/internal/v1`.
- **Sign-in** is the server's own pages in the system browser sheet. The app never asks for a password, and never offers to trust a certificate anyway.
- **`DexaFixKit`** imports no Apple-only framework (no HealthKit, UIKit, SwiftUI or Security), so that Linux can test it. Logic goes there; `App/` holds screens and the system's services, each behind a protocol with a fake in `AppTests/`.
- **No third-party packages.** Swift 6 language mode.
- **Health samples:** one per day and kind, with the sync identifier and a rising version, so that a corrected estimate replaces the old one. Delete only our own samples. Record a sample as written only after Health took it. Lean body mass is `fat_free_mass_kg`, never `lean_mass_kg`. An empty answer of the server never deletes without asking.
- **Secrets:** the token is in the Keychain, for this device only, and never in a log, an error or a file.
- **`fixtures/`** are example answers of the server with made-up values. A Go test keeps them equal to what the server sends, and the Swift tests read them: change them together with the API.
- **Signing:** no team id, certificate or key in git. They are in `Config/Local.xcconfig`, which git ignores.
- **Testing:** run `ios/scripts/test-kit-docker.sh` for the package. The app itself needs a Mac (`ios/scripts/remote-mac.sh build.sh test`). Say plainly when it was not built or not tried on an iPhone.
