# 06 — Firmware update mechanism

There are three ways firmware reaches the device: the **OTA** path
(`updated` daemon / `updatefw` CLI → `libufw.so` → `libfpkg.so`), the **USB**
path (`usb_hd_hotplug` → `updatefw`), and the factory `recv_image`/`serve_image`
raw-image tools (not a signed-firmware path). All signed-firmware paths funnel
through `libfpkg.so`'s RSA+SHA-1 verification.

## Integrity: fpkg verify is genuine RSA (decompiled, resolves the old question)

`libfpkg.so`'s `fpkg_read_verify_f` (`0x11dd4`, decompiled) reads a PEM public
key, `PEM_read_RSA_PUBKEY`, then calls:

```c
RSA_verify(0x40 /* NID_sha1 */, digest /* ctx+0xa4, 20 bytes */, 0x14,
           signature /* ctx+0x2c */, sig_len /* ctx+0x24 */, rsa);
```

returning `-6` on a bad signature. So the **device cryptographically verifies
the 128-byte RSA signature over the SHA-1 digest** against `/etc/pubkey.pem`
(1024-bit) — not just the digest. The earlier draft's open question ("is
`RSA_sign` dead code / is the check meaningful?") is resolved: the flash path
uses `RSA_verify`; `fpkg_create`/`RSA_sign` are the server/build-side packing
functions, present in the shared object but not on the device's verify path.
(courk.cc independently reports the fpkg is signed with a 128-byte signature,
which prevented flashing custom firmware — confirmed here by the verify call.)

## OTA: `updatefw` CLI

Recovered usage text (observed strings):

```text
updatefw [-u <url> [-w]] [-t <upgrade type>]
updatefw -f <file>  [-t <upgrade type>]
  -u : download the firmware from the given URL (ex: http://example.com/firmware.bin)
  -w : retry every 10sec until there is a success
  -t : upgrade type : 'bootloader1', 'bootloader2', 'firmware' (default)
  -f : update firmware from the given filename
```

Three independently flashable targets: `bootloader1`, `bootloader2` (a
redundant bootloader pair) and `firmware` (the kernel+rootfs fpkg, i.e. this
image). It imports `fpkg_str2type`, `ufw_flash_from_url`, `ufw_flash_from_file`,
`libconf_*`, `getopt` — a thin wrapper over `libufw.so`. It also reads
`runtime/network/proxy/{ip,port}` so a configured HTTP proxy is honoured.

## OTA: `updated` daemon

Supervised by runit (`etc/init.d/services/updated/run` is absent from the
listing, but `updated` is in `runlevels.conf` at priority 12 and uses
`exec sv ... updated`). It listens on D-Bus and runs a worker thread, calling
the same `ufw_flash_from_url`. Observed retry/log string:
`[ERROR][UPDATED]...TOO MUCH RETRY, FORCING DEVICE TO REBOOT NOW ! (well...in
5 sec)` followed by `sleep` → `sync()` → `reboot()` (both imported) — after
repeated failures it reboots to restart the update cycle.

## `libufw.so` — fetch + flash (observed strings)

```text
getFirmwareUrl failed to open session, rc = %d
getFirmwareUrl failed to fetch firmware url
runtime/presence/fwremoteurl
[UFW] Firmware update available at URL <%s>
Upgrade <%s> from URL <%s>
Failed to upgrade. Curl error %d (%s)
libfpkg error %d
Bootloader flash error %d
```

Flow (strings + the `sessionv2_*`/`libconf_*`/`curl_easy_*` imports shared with
`sessiond`/`nm`):

1. `getFirmwareUrl` opens a `sessionv2` **authenticated** cloud session; the
   URL is delivered during a session refresh (`sessiond` string:
   `Found firmware update available while refreshing session at URL <%s>`).
2. The URL is cached in `libconf` at `runtime/presence/fwremoteurl` (observed
   key).
3. `ufw_flash_from_url` configures libcurl (proxy from
   `runtime/network/proxy/{ip,port}`, progress + low-speed-limit callbacks) and
   downloads the image. courk.cc observed the download itself over cleartext
   HTTP (`GET /wsd01/wsd01_<ver>.bin`); `libws.so`'s `http%s://%s/%s` +
   `forcing http` strings (`05-networking.md`) corroborate that plaintext HTTP
   is used despite the cloud session being HTTPS.
4. Downloaded bytes go to `libfpkg.so` (`fpkg_read` + `fpkg_read_verify_f`:
   SHA-1 + RSA verify, above). `libfpkg error %d` on a verify/parse failure.
5. On success, a bootloader-type upgrade flashes via a separate path
   (`Bootloader flash error %d`) from the main firmware payload; `updated`
   then `sync()` + `reboot()`.

## USB update path: `usb_hd_hotplug` (ash script, observed in full)

`/usr/bin/usb_hd_hotplug` runs on USB-storage insertion (via mdev). It mounts
the stick at `/mnt` and offers several operator functions, keyed off files on
the stick:

- **Signed script execution** — if `/mnt/signed` exists, `check_signed_script`
  runs `openssl dgst -sha256 -verify /etc/usb_hd_hotplug.pub.pem -signature
  /mnt/signature /mnt/signed`, and only on a valid signature copies it to
  `/tmp/usb_hd_hotplug.verified`, `chmod +x`, and **executes it as root**. The
  4096-bit key gates arbitrary on-device script execution.
- **`flash_from_usb`** — needs a `withings-firmware` file naming the image;
  compares `NEW_FW_VERSION` with `board/firmware_version` (skips if equal unless
  `withings-options` has `forced_update=1`), then runs
  `updatefw -t firmware -f /mnt/<FW_NAME>` — i.e. the same signed-fpkg verify
  path as OTA. LEDs go red→green around the flash.
- **`copy_logs`** — if `withings-options` has `copy_logs=1`, encrypts
  `/var/log/message*` with AES-256-CBC under a random key, and RSA-encrypts
  that key with `usb_hd_hotplug.pub.pem` (`openssl rsautl -encrypt -pubin`),
  writing `*.enc` + `*.key.enc` to the stick.
- **`set_ssh_enable`** — `withings-options` `ssh_enable=1` sets
  `static/settings/ssh=1` and starts sshd (`=0` disables). This is how a
  service operator turns on SSH.
- **demo modes** — `demo_mode=1` sets `static/settings/locked_demo_mode`;
  `demo_mode_ifa=3` replaces the sleep/wake sequences from `/mnt/withings-music`.

This matches courk.cc's description (USB insertion runs a mount + signed-script
check, `flash_from_usb` needs a signed FPKG, `copy_logs` via a
`withings-options copy_logs=1` file).

## Published analysis (courk.cc) — update

courk.cc confirms: fpkg is signed (SHA-1 + 128-byte signature), the
`libfpkg.so`/`libufw.so` update functions, firmware served over cleartext HTTP,
and the `usb_hd_hotplug` signed-script/flash/copy-logs behaviour. All agree
with the decompiled verify path and the script above. courk's two exploits
(`seqmand` traversal, Bluetooth `cmd_perso` overflow) were fixed ~March 2017;
this 1008 image is a 2017-03-14 build and shows both fixes
(`04-userspace.md`). Any embedded key is recorded as kind + path + SHA-256 only
(`02-filesystems.md`).
