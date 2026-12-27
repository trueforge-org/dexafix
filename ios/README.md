# Building the iPhone app

The app is being built on the branch `feat/ios-app`. Until it is merged, only the tooling is here:
`build.sh`, `test.sh` and `DexaFixKit` come with the app.

Xcode runs on macOS only, so it cannot be part of the devcontainer. There are two ways to check the
app from the devcontainer, or from any other Linux machine:

| Script | Checks | Needs |
| --- | --- | --- |
| `scripts/test-kit-docker.sh` | `DexaFixKit`, the part without Apple frameworks | Docker |
| `scripts/remote-mac.sh build.sh test` | the app, in an iPhone simulator | a Mac with Xcode, over SSH |

On a Mac itself, run `scripts/test.sh`.

## Set up the Mac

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
