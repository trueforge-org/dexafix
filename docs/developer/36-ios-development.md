# Building and testing the iPhone app

How to build and test the app in [`ios/`](../../ios/README.md), on a Mac or from the devcontainer. What the
app does and why is in the [iPhone app plan](34-ios-app-plan.md).

## What can be checked where

Xcode runs on macOS only, so the devcontainer cannot build the app by itself. The logic without Apple
frameworks is in the Swift package `DexaFixKit`, which Linux can build and test.

| Command | Checks | Runs on |
| --- | --- | --- |
| `ios/scripts/test-kit.sh` | `DexaFixKit` | Linux or macOS with Swift 6 |
| `ios/scripts/test-kit-docker.sh` | `DexaFixKit`, in the official Swift container | any machine with Docker, such as the devcontainer |
| `ios/scripts/build.sh` | that the app builds, for the simulator and unsigned | a Mac with Xcode 16 or later |
| `ios/scripts/build.sh test` | the same, and the app's tests in a simulator | a Mac with Xcode 16 or later |
| `ios/scripts/test.sh` | `DexaFixKit` and the app | a Mac with Xcode 16 or later |
| `ios/scripts/remote-mac.sh <script> [args]` | any of these on a Mac, over SSH | the devcontainer, after the [set-up](#ios-mac-setup) |

From the devcontainer, the usual two are:

```bash
ios/scripts/test-kit-docker.sh
ios/scripts/remote-mac.sh build.sh test
```

- `test-kit-docker.sh` keeps its build in the Docker volume `dexafix-swift-build`, so a second run is quick.
  `DEXAFIX_SWIFT_IMAGE` names another image.
- `build.sh` takes the first iPhone simulator it finds. `DEXAFIX_SIMULATOR="iPhone 16"` picks one by name.

## Set up the Mac {#ios-mac-setup}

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

## What goes to the Mac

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

## CI

- **iPhone app (Swift package)** runs `test-kit.sh` on Linux, in the Swift container.
- **iPhone app (Xcode)** runs `build.sh test` on a macOS runner, when something in `ios/` or the workflow changed. It is
  optional: GitHub often has no macOS runner for this repository, so look at the job itself to see whether
  the app was built.

## What has not been tried {#ios-not-tried}

As of 2026-12-27 only `DexaFixKit` has been built and tested, on Linux. The app has not been built with
Xcode, or run in a simulator or on an iPhone. The set-up of the Mac above has not been followed from start to
finish either. Correct this page, and this section, when that has been done.
