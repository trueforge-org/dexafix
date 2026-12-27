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

## Build on a Mac

You need Xcode 16 or later with an iOS simulator.

```bash
ios/scripts/test-kit.sh      # the Swift package (also works on Linux with Swift 6)
ios/scripts/build.sh         # build the app for the simulator, unsigned
ios/scripts/build.sh test    # and run its tests
ios/scripts/test.sh          # both test runs
```

`DEXAFIX_SIMULATOR="iPhone 16" ios/scripts/build.sh` picks the simulator.

## Build from the devcontainer

Xcode runs on macOS only, so it cannot be part of the devcontainer. There are two ways to check the
app from the devcontainer, or from any other Linux machine:

| Script | Checks | Needs |
| --- | --- | --- |
| `scripts/test-kit-docker.sh` | `DexaFixKit`, the part without Apple frameworks | Docker |
| `scripts/remote-mac.sh build.sh test` | the app, in an iPhone simulator | a Mac with Xcode, over SSH |

On a Mac itself, run `scripts/test.sh`.

### Set up the Mac

Do this once, on the Mac, from an administrator account. It can be the Mac that runs Docker Desktop.

1. Install Xcode from the App Store. Then, in a terminal:

   ```sh
   sudo xcode-select -s /Applications/Xcode.app
   sudo xcodebuild -license accept
   sudo xcodebuild -runFirstLaunch
   xcodebuild -downloadPlatform iOS
   ```

2. Make a user for the builds. It must be a **standard** user, not an administrator, and not your own
   account: whatever runs in the devcontainer can run commands as this user.

   ```sh
   sudo sysadminctl -addUser ios-build -fullName "iOS builds" -password -
   ```

3. In System Settings, General, Sharing, turn on **Remote Login**. Click the (i) next to it, choose
   **Only these users** and add only `ios-build`. Leave "Allow full disk access for remote users" off.

4. Let the key of the devcontainer in. It is in the `.ssh` folder of your own account:

   ```sh
   sudo -u ios-build mkdir -p -m 700 /Users/ios-build/.ssh
   sudo -u ios-build tee -a /Users/ios-build/.ssh/authorized_keys < ~/.ssh/trueforge_devcontainer.pub
   ```

5. Tell the devcontainer where the Mac is, with a line in `.devcontainer/devcontainer.env`, which git
   ignores. It is read when the container is made, so rebuild the container, or `export` the same
   line in a shell to use it at once.

   ```sh
   DEXAFIX_MAC=ios-build@host.docker.internal
   ```

   `host.docker.internal` is the Mac that runs Docker Desktop. For another Mac, use its name or address,
   with `:port` after it when SSH is not on port 22.

6. In the devcontainer, see whether everything is there:

   ```sh
   ios/scripts/remote-mac.sh check
   ```

The first connection stores the Mac's host key in `ios/.mac_known_hosts`. Delete that file if the Mac
was installed again.

To take the access away, turn Remote Login off, or remove the user `ios-build`.

### What goes to the Mac

`remote-mac.sh` copies the whole checkout, with your uncommitted changes and without what git ignores,
to the folder `dexafix-ios` of that user. Build output stays there for the next run. To build two
checkouts at the same time, give each a folder with `DEXAFIX_MAC_DIR`.

It runs any script of `ios/scripts`. The exit code is that of the script.

Signing, running on your own iPhone and uploading to TestFlight are done in Xcode under your own
account. Do not put a signing key in the account `ios-build`.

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
