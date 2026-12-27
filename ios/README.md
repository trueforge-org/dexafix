# DexaFix for iPhone

A small app that writes the estimates of your own DexaFix server to Apple Health: weight, body fat
percentage and lean body mass, one value a day, each with its own switch. A corrected estimate replaces
the earlier one. It shows the latest estimates and the result of the last sync.

It does nothing else: it reads no Health data, shows no charts and history, adds no readings or scans and
sets up no scales. The website does those.

- You sign in on your server's own page, in the system's browser sheet, so every sign-in method of the
  server works. The app gets a token that can only read your estimates and name, kept in the Keychain.
- Lean body mass in Apple Health means everything but fat, so it gets DexaFix's fat-free mass.
- "Remove DexaFix data from Health" (in Settings) removes what the app wrote and switches syncing off.
  Other apps' data is never touched.
- A sync runs when the app is opened, on **Sync now**, and in the background when iOS allows it.
- If the server answers with no estimates at all, the app asks before it removes anything.
- A value you delete in the Health app is not written again until its estimate changes.

## Layout

```text
ios/
  DexaFix.xcodeproj   app and test targets; folders are synchronised, so new files need no project edits
  App/                screens, HealthKit, Keychain, sign-in, sync
  AppTests/           tests with fakes, run in a simulator
  DexaFixKit/         Swift package without Apple-only frameworks: API client, models, export plan
  fixtures/           example answers of the server, checked by a Go test and read by the Swift tests
  scripts/            build and test, on a Mac or from the devcontainer
```

## Build and test

See [Building and testing the iPhone app](../docs/developer/36-ios-development.md): the scripts, setting up a
Mac that the devcontainer can use over SSH, running on your own iPhone, the list of manual tests, and what has
not been tried yet.
