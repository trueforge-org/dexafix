# 02 — Filesystem (UBIFS) and rootfs inventory

## The filesystem is UBIFS (not JFFS2)

**Observed.** After the 28-byte fpkg prefix (`01-container.md`), the payload is
a **bare UBIFS** image — no UBI volume layer. The UBIFS node magic
`31 18 10 06` (`0x06101831`) appears at offset `0x1C` and recurs at
`0x1C + k*0x1F000`, confirming an erase-block / LEB size of `0x1F000` = 126,976
bytes (verified at k = 0, 1, 2, 3; k = 4, 5 land in `0xFF` padding). UBIFS
parameters reported by the extractor: min-io 2048, LZO compression, format
version 4. The earlier draft's "JFFS2" classification and the "which JFFS2
reader?" uncertainty are both wrong and are withdrawn.

## Extraction recipe (already run)

```sh
dd if=wsd01_1008_stock.bin bs=1 skip=28 iflag=skip_bytes of=rootfs.ubifs
ubireader_extract_files -k -o extracted/rootfs rootfs.ubifs
```

`ubi_reader` lives in `/config/tools/unblob-venv/bin`. The DEV-node
"Operation not permitted" warnings during extraction are harmless (the
extractor cannot recreate device nodes as a non-root user). No filesystem
layer in this image failed to open: there is exactly one UBIFS, fully
extracted.

## Inventory (observed, `extracted/rootfs/`)

```text
616 regular files + 338 symlinks = 954 entries   (matches evidence/inventory.json)
```

Top-level tree (observed):

```text
bin/        BusyBox applets (symlinks) + a few real binaries (dbus, su, login)
sbin/       BusyBox + boot/system tools (init, insmod, mdev, watchdog,
            syslogd_withings, updatefw)
lib/        pre-/usr shared libs (ld-uClibc.so.0, libc.so.0, ...) and
            lib/modules/3.14.0/ (kernel modules) and lib/brcm/ (Wi-Fi/BT blobs)
etc/        inittab, init.d/ (SysV-style scripts + init.d/services/ runit dirs),
            dbus config, dropbear/ (empty), pubkey.pem, usb_hd_hotplug.pub.pem,
            passwd/shadow/group, config/{board,runtime,user} (tmpfs mountpoints)
usr/bin/    the bulk of userland incl. the Withings daemons/CLIs (04-userspace.md)
usr/sbin/   flash/NAND tools, network daemons, bluetoothd, avahi-daemon,
            recv_image/serve_image
usr/lib/    OpenSSL, curl, dbus, glib, json-c, sqlite3, avahi, BlueZ, ALSA,
            FFmpeg/libav, Spotify SDK, and the Withings libs (libwithings,
            libconf, libroute, libtime, libws, libufw, libfpkg, libpairing, ...)
usr/share/  avahi/alsa/dbus data, mmid-ng light/sound assets, sequences/,
            wsmd/wsm_firmware.bin
var/        runtime (services copied here at boot — see 05-networking.md)
uImage                     the Linux 3.14.0 kernel (a FILE in the rootfs)
withings-wsd01a.dtb        board-rev-a device tree (a FILE in the rootfs)
withings-wsd01b.dtb        board-rev-b device tree (a FILE in the rootfs)
```

The kernel and both device trees are **regular files at the rootfs top level**
— they are not separate container partitions. A bootloader (U-Boot, not part
of this image) loads `uImage` + the matching DTB at the address in
`03-kernel.md`.

## Keys / credentials on disk (kind + path + SHA-256 only)

| Item | Path | Kind | SHA-256 |
| --- | --- | --- | --- |
| RSA public key | `etc/pubkey.pem` | 1024-bit RSA public key (fpkg firmware-signing key, used by `fpkg_read_verify_f`) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` |
| RSA public key | `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public key (verifies USB signed script; RSA-wraps exported log keys) | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` |
| Password file | `etc/shadow` | Unix password hashes — **not opened/printed** (credential material) | not hashed here |
| Dropbear host keys | `etc/dropbear/` | empty on this stock image — generated at first boot (`etc/init.d/sshd`) | n/a |

Both PEM files are **public** keys (`openssl rsa -pubin … -text` parses them as
public), so recording them here exposes no secret. Their use is confirmed in
decompiled/scripted code: `pubkey.pem` by `fpkg_read_verify_f`
(`01-container.md`), `usb_hd_hotplug.pub.pem` by the `usb_hd_hotplug` ash
script's `check_signed_script`/`copy_logs` functions (`06-update.md`).

## Opaque vendor blobs (not Linux filesystems)

`usr/share/wsmd/wsm_firmware.bin` and `lib/brcm/firmware.bin` + `nvram.txt`
(Broadcom Wi-Fi SoC firmware/NVRAM, loaded by `dhd.ko`) and
`lib/brcm/firmware.hcd` (Bluetooth controller patch, loaded by
`brcm_patchram_plus`) are vendor binary blobs, not filesystems — recorded, not
unpacked.
