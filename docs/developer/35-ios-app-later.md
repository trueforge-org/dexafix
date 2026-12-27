# Later additions to the iPhone app

The [first iPhone app](34-ios-app-plan.md) only writes to Apple Health. This page keeps what was planned for it
and put off, so that the work is not done twice. **Nothing here is in the app.** Unfinished code is on two
branches, which are not merged and not reviewed.

| Addition | What exists | Branch |
| --- | --- | --- |
| [Import from Health](#import-from-apple-health) | planning logic in Swift, server routes; unfinished | `feat/ios-later` |
| [Showing and adding data](#showing-and-adding-data) | API client and chart logic in Swift; no screens | `feat/ios-later` |
| [Scale set-up over Bluetooth](#scale-set-up-and-flashing-over-bluetooth) | pairing challenge on the server, a first Go core for the phone; the core has no tests | `feat/ios-bridge` |
| [More Health types](#more-health-types), notifications, Android | nothing | |

## Import from Apple Health

Weigh-ins of other apps could become DexaFix readings.

- **Server:** a source name `applehealth`, the sample's id as `external_id` so that a repeat makes no
  duplicate, and a route to withdraw a reading whose sample was deleted, for that source only.
- **Token:** needs a scope of its own that may write readings. The app's present token must stay read-only.
- **Risk:** a reading changes the estimates. A second scale, or the Withings app beside the Withings import,
  distorts the calibration. So it is off by default, the person picks the source apps, days that already have
  a reading are skipped, and DexaFix's own samples are never read back.
- **App:** permission to read Health, and the entitlement for background delivery.

## Showing and adding data

Screens for today, trends with the scans marked, the history of readings and scans, and forms for both.

- The API has the routes: estimates, readings, scans, measurements and settings.
- ECG signals and the heart rate through a day have no public route.
- Adding needs a token that may write; showing more than the estimates needs a wider read scope.
- An offline copy of health data must be in a protected file that is left out of backups.
- Households, integrations and administration should stay in the browser.

## Scale set-up and flashing over Bluetooth

The app would be a [DexaFix bridge](26-dexafix-bridge-plan.md), like the desktop program.

- **Core:** the Go packages `pkg/yow/bridge/agent`, `client`, `ble` and `scale` build for `ios/arm64`. A small
  Go package would bind them with `gomobile`, and Swift would supply only the radio, with Core Bluetooth.
- **Wizard:** the existing set-up page opens inside the app, which keeps the app in front, and hands the
  invitation over by a `dexafix://pair` link. Another app could claim that scheme, so the invitation is bound
  to a challenge of the app.
- **Chunk size:** must come from the limit for writes without response. For writes with response iOS names
  512 bytes whatever the link carries (to be confirmed on a phone).
- **While flashing:** keep the screen on, warn against leaving, and let the transfer finish on the phone when
  the server connection drops.

| Scale | iPhone |
| --- | --- |
| Body Smart (WBS13), Body+ (WBS05, WBS05S), Body Cardio (WBS04), Body (WBS06) | possible over Bluetooth LE |
| Body on stock 551, WS-30, WS-50 | not possible: iOS gives apps no Bluetooth Classic; use the desktop bridge |

**Risk:** no DexaFix bridge has flashed a real scale, on any system, and an interrupted update may break one.
How Apple's review treats flashing another maker's device is unknown. Try the desktop bridge on a real scale
first.

## More Health types

| DexaFix has | Apple Health has | Note |
| --- | --- | --- |
| blood pressure, heart rate, temperature | matching types | measured by the source, so check first that the maker's own app does not write them already |
| body mass index | a matching type | needs the height |
| bone mass, body water | no matching type | |

Each needs a wider read scope than the estimates.

## Notifications and Android

- **Notifications:** Apple delivers push messages only for the app's publisher, so self-hosted servers would
  need a relay. The [mobile app plan](18-mobile-app-plan.md#notifications) advises against one. A local
  notification, such as "sync has failed for a week", needs none.
- **Android:** Health Connect has the same three types, and the server side of the sign-in would serve an
  Android app too. The [mobile app plan](18-mobile-app-plan.md) has the details.
