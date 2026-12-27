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
  scripts/            test-kit.sh, build.sh, test.sh
```

## Build on a Mac

You need Xcode 16 or later with an iOS simulator.

```bash
ios/scripts/test-kit.sh      # the Swift package (also works on Linux with Swift 6)
ios/scripts/build.sh         # build the app for the simulator, unsigned
ios/scripts/build.sh test    # and run its tests
ios/scripts/test.sh          # both test runs
```

`DEXAFIX_SIMULATOR="iPhone 16" ios/scripts/build.sh` picks the simulator.

## Run on your iPhone

1. Create `ios/Config/Local.xcconfig` (git ignores it) with your Apple team and a bundle id of your own:

   ```text
   DEVELOPMENT_TEAM = ABCDE12345
   DEXAFIX_BUNDLE_ID = com.example.dexafix
   ```

2. Open `ios/DexaFix.xcodeproj`, choose your iPhone and run. The app uses the HealthKit capability; if
   Xcode cannot sign it with your team, that team does not allow the capability.
3. Enter your server's address. It must use https. With your own certificate authority, install its root
   on the iPhone and switch on full trust for it under Settings, General, About, Certificate Trust Settings.
   A proxy with its own login in front of the server must let `/api/` through.

There is no app icon yet: the asset catalog has an empty `AppIcon` set, which builds with a warning.

## Test by hand

1. Connect with each sign-in method you use (password, second step, passkey, OpenID Connect, Apple), and
   cancel once.
2. Switch on weight: Health asks for permission to write only. Check one sample a day in Health.
3. Switch on the other two after the first sync; they appear without new data on the server.
4. Add a scan on the website, sync, and check that values changed without duplicates.
5. Refuse a kind in Health and check that the app says so.
6. Sync with the phone locked (background), then open the app.
7. Remove the data from Health, then sign out, both with and without removing.
8. Revoke the phone's token on the website: the next sync signs the app out.
9. Try VoiceOver and the largest text size.

## Never tried

The app has not been built by the authors of this change on a Mac, run in a simulator or on an iPhone.
Sign-in with the real browser sheet, Apple Health writing and deleting, the Keychain, background refresh
and a private certificate authority are untried. Only the Swift package was built and tested, on Linux.
