# A mobile app for DexaFix: a proposal

Status: **proposal**, investigated on 2026-12-22. Nothing here is built. It builds on the
[UI structure plan](15-ui-structure-plan.md), the
[bridge alternatives](16-bridge-alternatives-plan.md) and the
[feature comparison](17-yow-feature-parity.md).

**For iOS this page is replaced by the [iPhone app plan](34-ios-app-plan.md)** (2026-12-27). What it says about
Android, stores and licences still stands.

Marks used below: **code** (read in this repository), **web** (read in a source listed at the end),
**inferred** (our reasoning, not confirmed) and **device** (only a real phone or scale can show it).
No phone, store account or scale was used, and nothing was built or run.

## Summary

1. **Make the web app installable first.** It is cheap, needs no store, and covers "DexaFix on my
   home screen" on both platforms.
2. **Do not rewrite the pages natively and do not wrap them in a store app.** When an app is wanted,
   build a small **companion app** that does what a web page cannot: health-platform sync first,
   Bluetooth scale setup later. The pages stay in the browser or the installed web app.
3. **Write it in Kotlin for Android first, then Swift for iOS.** The code that matters (Health
   Connect, HealthKit, Bluetooth) is platform code in any framework.
4. **Prepare the server before the app:** sign-in through the system browser, narrow device tokens,
   a "who am I" call and account deletion.
5. **Settle two things before iOS:** the licence (AGPL and the App Store) and who publishes (health
   apps are expected to come from a legal entity).

## What a phone app adds

| Need | Browser or installed web app | App |
| --- | --- | --- |
| Read the pages, type a reading or scan | Yes | Nothing new |
| Icon on the home screen, full screen | Yes | Yes |
| Notifications | Yes, with Web Push (iOS only when on the home screen) | Needs a relay, see below |
| Apple Health and Health Connect | No | **Yes, only an app** |
| Set up a scale over Bluetooth LE | Chrome on Android and desktop; not iOS | Yes |
| Classic Bluetooth scales (WS-30, WS-50) | Partly, see [bridge alternatives](16-bridge-alternatives-plan.md) | Android yes; iOS practically no |
| Background work | No | Limited by the system |

The health platforms and Bluetooth on iPhone are the real reasons. Without them, stop at the web app.

## Options

| Option | What we build and keep | For | Against |
| --- | --- | --- | --- |
| A. Installable web app | Manifest, icons, a small service worker | One code base, no store | No health platforms; no Bluetooth on iOS |
| B. Store shell around the pages (Capacitor, own web view) | Shell plus native plugins | Pages reused | Review risk; sign-in breaks; see below |
| C. Cross-platform native UI on the JSON API (Flutter, React Native, Kotlin Multiplatform) | A second UI for every page | One app code base (Kotlin Multiplatform can share logic only) | The API lacks much of what pages show; charts twice; plugins for health and Bluetooth |
| D. Separate Swift and Kotlin apps with a full UI | Two more UIs | Best platform fit | Highest cost |
| E. Go on the phone (`gomobile`, Gio, Fyne) | Go code plus platform glue | Shares Go code | `gomobile` is still marked experimental; health APIs need Swift or Kotlin anyway |
| **F. Small companion app (Kotlin, later Swift)** | Sync and setup screens only | Small; adds only what is missing | Two small code bases; pages open outside the app |

**F is recommended, after A.**

### Why not a shell (B)

- Apple guideline 4.2 asks for features "beyond a repackaged website" (**web**). A shell with health
  sync might pass; that is **inferred**.
- Capacitor says loading a remote address (`server.url`) "is not intended for use in production"
  (**web**). Our pages are rendered by each operator's server, so there is nothing to bundle.
- A page bundled in the app would call the API from another origin, and the API refuses that with
  403 (**code**, `crossOriginGuard`).
- Passkeys in an embedded view need the app to be associated with the domain, which cannot be done
  for unknown self-hosted domains. OAuth for native apps (RFC 8252) rules out embedded views
  (**web**).
- Web Bluetooth is not available in Android's web view (**web**, secondary sources), so Bluetooth
  would be native code anyway.
- An Android Trusted Web Activity also needs a per-domain association fixed at build time
  (**inferred**).

### Why not a native UI (C, D, E)

The API covers scans, readings, measurements, estimates, settings, export, imports and jobs
(**code**). The pages do much more: heart and ECG charts, devices, integrations, two-step set-up,
admin. A native UI means writing API endpoints for all of it and then keeping two UIs in step. Start
with no native pages. A "today" screen from `GET /estimates` can come later if users ask.

### Go

The one place Go helps without an app UI: the scale protocol stays on the server (variant C3 of the
bridge alternatives), and the app only moves bytes between the scale and the server. The app then
needs very little protocol code and no `gomobile`. A firmware transfer is the exception: its loop
must run on the phone, so that a lost connection does not stop it.

## What the server lacks today

All rows are **code**.

| Gap | Today | Needed |
| --- | --- | --- |
| Sign in from an app | No login call. A user creates a token in Settings and copies it | Sign-in through the system browser |
| Password over the API | HTTP Basic, refused for two-step accounts | Not used by the app |
| Own user id | Read from the web address; `GET /users` is admin only | `GET /api/v1/me` |
| Server identity and version | Only `/healthz` returns `ok` | An unauthenticated info call: product, API features |
| Token rights | A token is the whole API, admin routes included | Scopes such as `sync` (own data) |
| Token lifetime | Never, or 1 to 3650 days; revoked on password change | Device tokens with a name, expiry and revoke |
| Upload blood pressure, temperature | Measurements are read-only | A write path, only if import of these is wanted |
| Delete readings and scans | Web pages only | Needed to withdraw a synced sample |
| Heart series, ECG signals | Not listed | Only for a native UI |
| Delete own account | Only an administrator can delete users | Self-service deletion in the web app |
| Browser session | Fixed 30 days | Unchanged; the app uses its token |

Already good for an app: ID tokens from configured providers work as bearer tokens, lists are paged,
`GET /estimates` supports `ETag`, and batch readings with `external_id` are upserted, so a repeated
sync does not duplicate them.

## Connecting the app to a server

1. The user types the server address, or scans a QR code shown on the Settings page.
2. The app requires `https`, calls the info endpoint and shows the server name.
3. It opens `https://server/app/authorize` in the **system** browser session
   (`ASWebAuthenticationSession` on iOS, Auth Tab or Custom Tabs on Android).
4. The user signs in as usual: password with second step, passkey or OpenID Connect. The page asks
   "Allow this phone to sync your data?".
5. The browser returns to the app with a one-time code. The app exchanges it, with PKCE, for a
   scoped device token.

This works for any domain. Passkeys stay on the server's own origin, so no `apple-app-site-association`
or `assetlinks.json` is needed, and providers need no new redirect address (**inferred**). Native
passkeys would need the domain listed when the app is built, which does not work for a shared app
(**web**, **inferred**). A custom URL scheme can be claimed by another app; PKCE makes a stolen code
useless.

The new web routes are a security feature of the backend: it issues and checks the code, shows what
is granted and audits it. The frontend only renders.

## Security

- **Token:** in the Keychain or protected by the Android Keystore, never in backups or logs. Only a
  `sync` scope, so a lost phone cannot change the account or reach admin routes.
- **Biometrics:** an optional app lock with the system prompt. It guards the screen, not the server.
- **Certificates:** require HTTPS. Never add a "trust anyway" button.
- **Private CA:** iOS accepts a root the user installed and switched on. Android apps trust only
  system roots unless the app opts in to user roots (**web**). Opt in, and document it. Plain HTTP is
  blocked by default on both.
- **LAN servers:** iOS asks for local network permission; explain it and retry (**web**).
- **Web app tracking:** an operator may turn on analytics or ads for pages before sign-in (**code**).
  The app does not show those pages itself; keep it that way, or the store privacy answers change.

## Offline

- **Web app:** a service worker caches static files and shows an "offline" page. It must not cache
  pages with health data.
- **App:** queue uploads and send them when the server is reachable. Many servers are only reachable
  at home, so this is the normal case, not an error. Keep no copy of history on the phone.

## Health-platform sync

This reverses a scope decision: the [YOW design](12-yow-design.md) leaves Apple Health sync out.
Decide it first.

| Data | HealthKit | Health Connect |
| --- | --- | --- |
| Weight, body fat, lean mass | Yes | Yes |
| Bone mass, body water mass | No matching type (**inferred**) | Yes |
| Blood pressure, temperature, heart rate | Yes | Yes |
| ECG | Read only (**inferred**) | No type listed |

Health Connect rows are **web**. Reading older than 30 days and reading in the background need extra
permissions there. HealthKit background delivery needs an entitlement and is not prompt (**web**).

**Out first (DexaFix to the phone).** Write weight and the corrected body fat and lean mass.

- Estimates change later: a new scan moves past values. The app must update or replace what it wrote
  before, keyed by day, and never touch other apps' samples (**inferred**; check both APIs).
- Say in the app and in the sample metadata that these are estimates. Apple forbids writing false or
  inaccurate data and storing health data in iCloud (guideline 5.1.3, **web**).

**In later (phone to DexaFix), and carefully.**

- A reading changes the estimates. A second scale, a hand-typed value or a copy of a Withings
  weigh-in would distort calibration. Let the user pick which source apps to read, off by default.
- Never read back what DexaFix wrote.
- Use `source` `applehealth` or `healthconnect` and the platform's sample id as `external_id`.
  Whether such readings need their own calibration group is a question for the estimation code.

**Without an app:** an iOS Shortcut with a token may be able to read `/estimates` and log samples,
or post readings (**inferred**, not tried). YOW uses a Shortcut for weight. It is a cheap way to
learn whether anyone wants this.

## Scale setup over Bluetooth

Only worth doing if the browser work of the bridge alternatives has shown that the server-side
protocol works on real scales.

| | Android app | iOS app |
| --- | --- | --- |
| Bluetooth LE (WBS04, 05, 05S, 06, 13) | Yes | Yes, Core Bluetooth |
| Classic serial (WS-30, WS-50, WBS06 flash) | Yes, RFCOMM sockets | No in practice |

- Android offers Classic sockets to apps (**web**).
- Apple points accessory makers who use Classic Bluetooth or External Accessory to the MFi program
  (**web**). Serial Port Profile is not available to ordinary apps (**web**, forum answers). These
  scales belong to their maker, so we cannot enrol them (**inferred**).
- So on iPhone, BLE scales only; Classic scales keep a computer. WBS06 stock v551 cannot be flashed
  over BLE, so it is not an iPhone job either (**code**, via document 16).
- MTU, pairing with the encrypted WBS13 characteristic and background behaviour are **device**.
- Do not put firmware flashing in the iOS app at first. How review treats it is unknown.

## Notifications

- Apple and Google deliver native push only when the sender holds the app publisher's key. Self-hosted
  servers therefore need a relay run by the publisher, or each operator builds their own app
  (**web**). A relay is a service to run, with privacy duties. **Do not build one.**
- **Web Push** goes from the operator's server to the browser's push service, including an iOS home
  screen web app (**web**). No relay and no store account (**inferred**). The backend makes no outgoing
  connection, so sending is a worker job.
- An app can still show **local** notifications, for example "sync has failed for a week".
- Nothing in DexaFix needs a notification today. Add one only with a concrete use.

## Stores and publishing

### Rules that apply

| Rule | What it means for us | Mark |
| --- | --- | --- |
| Apple fee | 99 USD a year; waiver for nonprofit legal entities with free apps | web |
| Google fee | 25 USD once; new personal accounts need 12 testers for 14 days before production | web |
| Who publishes | Apple 5.1.1(ix): apps that need sensitive data "should be submitted by a legal entity". Google requires an organization account for some health apps (examples: medical, research); whether ours counts is unclear. Organizations need a D-U-N-S number | web |
| Review access | Apple 2.1 wants a demo account and a live server, so someone must run a demo instance | web |
| Sign-in (4.8) | Offering third-party sign-in can require a privacy-preserving alternative. Ours are chosen by each operator; how review reads that is unknown | web, inferred |
| Account deletion | Apple 5.1.1(v) and Google require it in the app when the app supports account creation; Google also wants a web link | web |
| Health data | No use for ads or data mining; privacy policy; Google health declaration per data type | web |
| Medical claims | Apple 1.4.1: disclose how accuracy claims are reached; remind users to ask a doctor | web |
| Outside Google Play | Android developer verification began in September 2026 in four countries, more from 2027; check what it then asks of a released APK | web |

The app should not offer sign-up; accounts are made on the server. Add self-service deletion anyway,
since sign-up may be reachable in the sign-in browser.

### Licence

- `LICENSE` is the **GNU AGPL version 3** (**code**). Copied YOW code is MIT, which keeps its notice.
- Section 10 of the AGPL forbids adding further restrictions for recipients. Apple's standard app
  licence says users "may not transfer, redistribute or sublicense" the app, with an exception for
  open-source components on some other points (**web**).
- The FSF holds that the App Store terms conflict with the GPL and AGPL; VLC was removed from the
  store in 2011 after a complaint by one of its developers (**web**).
- Choices others use: an additional permission for app stores under section 7, or another licence
  for the app's own code. Either needs the agreement of everyone who holds copyright in that code.
  The history shows one human author and bots today (**code**). That changes with contributors.
- No such conflict was checked for Google Play. F-Droid's policy was not read.

This is not legal advice. Decide the app's licence before its first outside contribution.

## Testing and CI

- **Server side** is Go and tested as usual: the authorize flow, scopes, deletion, the split mode.
- **Contract:** commit example API answers; Go tests keep them true and the app tests read them.
- **App unit tests** run without a phone: sync mapping, queue, deduplication, token handling.
- **Emulator and simulator:** can exercise UI and, in part, health stores. Treat Bluetooth and
  HealthKit background delivery as **device** only.
- **Scale:** the simulator in `pkg/yow/yowtest` can test the server side of the byte pipe.
- **Before each release:** a short manual list on one real Android phone and one iPhone.
- iOS builds need macOS with Xcode, so a macOS CI runner and signing keys kept as CI secrets.

## Repository layout

Use a **separate repository**, for example `dexafix-mobile`, with `android/` and `ios/`.

- The app may need another licence or a store permission.
- Releases follow store review, not server releases.
- macOS and Android builds would slow and complicate this repository's CI.
- The boundary is the public API, which should be treated as a promise from then on: add fields, do
  not change or remove them, and let the info call say what the server supports.

The installable web app and the new endpoints stay in this repository.

## Maintenance cost

| Part | What has to be kept up |
| --- | --- |
| Installable web app | Very little; check after iOS releases |
| Server endpoints | Normal code, a stable API, security review of the authorize flow |
| Each native app | Yearly OS and SDK targets, store policy and forms, signing keys, device tests, bug reports from many phones |
| Demo server | An instance with fake data, patched and online for review |
| Push relay | Not recommended |

## Phases

Each phase ships something useful and ends with a decision.

| # | Phase | Ships | Go on when |
| --- | --- | --- | --- |
| 0 | Installable web app: manifest, icons, offline page, a user guide page. Best after the new bottom bar of the UI plan | "DexaFix on the home screen" | Installs on an Android phone and an iPhone; password, passkey and provider sign-in work there (**device**) |
| 1 | Try a Shortcut recipe for Apple Health; ask users what they miss | A documented recipe, if it works | People want health sync or phone set-up |
| 2 | Server groundwork: info call, `/me`, authorize flow, scoped device tokens, account deletion | Safer tokens for scripts too | An app is still wanted and someone will maintain it |
| 3 | Android companion: connect, write estimates to Health Connect. Release as a signed APK | First app, no store needed | Real users sync without duplicates for some weeks |
| 4 | Selected import from Health Connect; publish on Play and perhaps F-Droid | Store app | Account type, licence and health declaration are settled |
| 5 | iOS companion with HealthKit, through TestFlight and then the App Store | iPhone sync | Licence answered, legal entity or accepted risk, Mac, iPhone, demo server, a maintainer |
| 6 | Bluetooth set-up in the apps: LE on both, Classic on Android | Set-up from a phone | Bridge alternatives phases 2 to 4 passed on real scales |
| 7 | Only on demand: Web Push, a "today" screen | Small additions | A concrete need |

Stopping after phase 0 or 1 is a good outcome if nobody asks for more.

## Open questions

| # | Question | Recommended answer |
| --- | --- | --- |
| 1 | Is Apple Health and Health Connect sync now in scope? | Yes, out first, import later and opt-in |
| 2 | Is there a legal entity that can hold store accounts? | Find out before phase 4; publish the APK meanwhile |
| 3 | Which licence for the app? | Own repository; decide before outside contributions, with advice |
| 4 | Must iOS come with Android? | No. Android first; iPhone users get the web app |
| 5 | Who has test devices and will maintain the apps? | Do not start phase 3 without a named person |
| 6 | Run a push relay? | No |
| 7 | May the app flash firmware? | Android later, after browser flashing is proven; iOS no for now |
| 8 | Show the web pages inside the app? | No. Open the browser; revisit if users find it awkward |

## Sources

Read on 2026-12-22. Several pages were seen through search summaries; check them again before acting.
Forum threads and vendor or project pages are weaker than the official ones.

- Apple: [App Review Guidelines](https://developer.apple.com/app-store/review/guidelines/) (dated
  2026-10-16), [standard app licence](https://www.apple.com/legal/internet-services/itunes/dev/stdeula/),
  [fee waivers](https://developer.apple.com/help/account/membership/fee-waivers/),
  [enrolment](https://developer.apple.com/programs/enroll/),
  [Bluetooth](https://developer.apple.com/bluetooth/),
  [forum: Serial Port Profile](https://developer.apple.com/forums/thread/95083),
  [passkeys](https://developer.apple.com/documentation/authenticationservices/supporting-passkeys),
  [local network privacy](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy),
  [test servers and certificates](https://developer.apple.com/library/archive/qa/qa1948/_index.html),
  [HealthKit background delivery](https://developer.apple.com/documentation/healthkit/hkhealthstore/enablebackgrounddelivery(for:frequency:withcompletion:))
- WebKit: [Safari 26](https://webkit.org/blog/17333/webkit-features-in-safari-26-0/),
  [Web Push on iOS](https://webkit.org/blog/13878/web-push-for-web-apps-on-ios-and-ipados/)
- Android: [Bluetooth sockets](https://developer.android.com/develop/connectivity/bluetooth/transfer-data),
  [network security configuration](https://developer.android.com/privacy-and-security/security-config),
  [passkey choices](https://developer.android.com/identity/passkeys/architecture),
  [Health Connect data types](https://developer.android.com/health-and-fitness/health-connect/data-types),
  [developer verification](https://android-developers.googleblog.com/2026/06/android-developer-verification.html)
- Google Play: [account types](https://support.google.com/googleplay/android-developer/answer/13634885),
  [testing for new personal accounts](https://support.google.com/googleplay/android-developer/answer/14151465),
  [account deletion](https://support.google.com/googleplay/android-developer/answer/13327111),
  [health apps](https://support.google.com/googleplay/android-developer/answer/16679511)
- Other: [RFC 8252](https://www.rfc-editor.org/info/rfc8252/),
  [Capacitor configuration](https://capacitorjs.com/docs/config),
  [Web Bluetooth in web views](https://openpwa.net/compatibility/web-bluetooth/),
  [Mattermost mobile FAQ](https://docs.mattermost.com/deployment-guide/mobile/mobile-faq),
  [`gomobile`](https://pkg.go.dev/golang.org/x/mobile/cmd/gomobile),
  [FSF on VLC](https://www.fsf.org/blogs/licensing/vlc-enforcement)
