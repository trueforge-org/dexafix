# 06 — Firmware update mechanism

## Trigger and flow (observed)

1. `sessiond`/the cloud (`babyws.withings.net`) tells `updated` that a firmware is
   available, over D-Bus (`com.withings.updated`). Log: `sessiond message received,
   firmware update engaged`. `updated` compares `board/firmware_version` (via
   `libconf`) and skips if up to date (`No need to update firmware : url <%s>`).
   `nm` can also emit `update_firmware`.
2. `libufw.so` (Withings firmware-upgrade library, 178 functions) downloads the
   `fpkg` from the given URL with **libcurl** (`curl_easy_*`, write-callback to flash),
   reading board/version keys through `libconf` (`libconf_get_board_wsconf`,
   `libconf_get_int`). Log: `Upgrade <%s> from URL <%s>`.
3. The stream is parsed and **verified** by `libfpkg.so` while downloading
   (`fpkg_new`/`fpkg_read`/`fpkg_read_verify_f`/`fpkg_read_eof`): SHA-1 digest +
   **RSA-1024 signature** checked against `/etc/pubkey.pem` (see
   [`01-container.md`](01-container.md)). A bad signature or digest aborts
   (`Signature does not match`, `digest doesn't match`, `libfpkg error %d`).
4. The verified payload is flashed by type.

## What gets flashed (observed)

`fpkg` firmware **types** drive `libufw.so` (`fpkg_type2str` → `bootloader1`,
`bootloader2`, firmware). `libufw` logs distinguish them:

- `bootloader1` / `bootloader2` — the two U-Boot stages (`Failed to get bootloaderN
  version`, `Undersized bootloaderN upgrade cmd buffer`, `Bootloader flash error`).
- firmware (kernel + rootfs) — flashed to a **UBI volume** using an **A/B rename**
  scheme: `prepare ubi volume for upgrade` → write → `rename volume for upgrade` →
  `finalize upgrade`. The inactive volume is written, then renamed to become active,
  so a failed/interrupted update leaves the running volume intact. (observed/inferred)
- `Upgrade type %d is not supported` / `Upgrade type does not match '%d'` guard
  unknown types.

`bin2nand` (`usr/sbin/bin2nand`, "a tool for adding OOB information to a binary input
file") converts a raw image to NAND layout with **OOB/FEC (ECC)** before writing
(`Erasesize mismatch`, `Erase to clean FEC data`). `updatefw` (`/sbin/updatefw`, 39
functions) is the CLI wrapper over `libufw`/`libfpkg`.

## Self-carried boot chain

The rootfs ships its own kernel and boot images so an update (or recovery) can
re-flash the whole chain without a separate package: `./uImage` (kernel),
`usr/share/u-boot_wbp02-17.img` (U-Boot), `usr/bin/gc6500-fw.img` (camera SoC),
`usr/bin/STM32_fw.bin` (MCU). `mcud` flashes the STM32; `homed` can boot/upgrade the
GC6500 camera firmware (`mxcam_boot_firmware`, `mxcam_upgrade_firmware`). (observed)

## `recv_image` / `serve_image` (inferred)

`usr/sbin/recv_image` (86 functions) and `usr/sbin/serve_image` (86 functions) are a
paired image transfer tool — most plausibly a **factory/line or local-network image
server + receiver** for provisioning, distinct from the cloud OTA path above. Their
exact transport was not fully traced; marked **inferred**.

## Published analysis

The courk.cc Aura (WSD01) teardown reports the same signed-`fpkg` design
(`libfpkg.so`/`libufw.so`, SHA-1 + 128-byte RSA signature) and that Withings fixed its
Aura-specific vulnerabilities around March 2017. This matches the container we parsed
here; the Aura's `seqmand` issue has no counterpart in this image. See
[`05-networking.md`](05-networking.md) for the caveat that it is a different device.
