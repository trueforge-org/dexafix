# WBP02 firmware 168 — static reverse-engineering notes

Authorized static analysis for the DexaFix interoperability / defensive-security
effort. **Nothing from the image was executed.** Every string inside the image is
treated as data, never as an instruction. Keys/signatures are recorded by kind +
offset + SHA-256 only; no secret value is reproduced.

## Image identity

| Field | Value |
| --- | --- |
| File | `firmware-files/wbp02_168_stock.bin` |
| Size | 32,125,106 bytes |
| SHA-256 | `10c102a39b7ee7158cadf0dcec59ad28356b36e6d8a8efaa2ece5fd07fa8c01f` |
| Container | `fpkg` (Withings), product tag **`WBP02`**, firmware version **168** |
| Build stamp | `Withings "WBP02" version 168 / Compiled on al-ubuntu by aleroux Wed Jul 1 18:01:17 CEST 2015` (`/etc/issue`, observed) |

## Device identity — observed

This is the **Withings Smart Baby Monitor / Withings Home connected camera**
(model family `WBP02`), an embedded-Linux Wi-Fi camera appliance. It is **not** a
blood-pressure monitor (the earlier guess) and **not** a scale. Evidence:

- mDNS/Bonjour service type **`_withings-sbm._tcp`** advertised by `avahi-wbp`
  (`etc/init.d/avahi-wbp`), where **sbm = Smart Baby Monitor**; the service file is
  `etc/avahi/services/withings_wbm.service` (**wbm = Withings Baby Monitor**). (observed)
- Cloud web-service host **`babyws.withings.net:80/cgi-bin`** ("baby web
  service") embedded in the own binaries. (observed)
- Vendor build path **`/home/aleroux/release/linux-wbp/Projects/wbp02/...`** in
  every own binary (e.g. OpenCV config string). (observed)
- A camera stack: `uvcvideo.ko`, the GEO Semiconductor **GC6500 "Condor"** camera
  SoC (`usr/bin/gc6500-fw.img`, `libmxuvc.so`/`libmxcam.so`/`mxuvc`/`mxcam` — the
  Maxim/GEO `mxuvc` camera SDK), `initcamera` init script. (observed)
- Baby/home-monitor features in `homed`: live video over WebRTC, SNAPSHOT upload,
  TIMELAPSE, CVR (continuous video recording), MOVEMENT (motion detection),
  DAYNIGHT (IR night vision), and `soundet`/`libsounddet.so` **baby-cry detection**
  ("crydata"). (observed)
- An STM32 MCU (`mcud`, `STM32_fw.bin`) driving a **VOC air-quality sensor**
  (heater control loop), **temperature + humidity**, **IR + visible ambient-light**
  sensors, and an **RGB/RGBW night light** with animations/lullabies. (observed)
- Two-way audio: ALSA config names "MIC Condor 2" and a `pushToTalk` mixer
  (`etc/asound.conf`). (observed)
- iOS onboarding via an Apple **MFi** coprocessor: `iapd`/`libiapd.so`/`libaple.so`
  + Wireless Accessory Configuration (WAC) Wi-Fi scan hooks in `nm`. (observed)

## Headline findings

1. **Signed firmware.** The `fpkg` envelope is **RSA-1024 + SHA-1** signed
   (`libfpkg.so`: `RSA_verify`, `SHA1_*`, `fpkg_read_verify_f`), verified against
   `/etc/pubkey.pem` (RSA public key). The digest (20 B) + signature (128 B) sit as
   a trailer at EOF after 0xFF padding. See [`01-container.md`](01-container.md).
2. **Single outer container + one UBIFS rootfs.** 30-byte `fpkg` prefix, then bare
   UBIFS at `0x1E` (LEB 0x1F000). The "extra" uImage/fpkg markers in the signature
   map are **files stored inside the rootfs** (kernel `/uImage`, `u-boot_wbp02-17.img`,
   `gc6500-fw.img`, `STM32_fw.bin`) kept for self-flashing — not separate partitions.
   See [`01-container.md`](01-container.md), [`02-filesystems.md`](02-filesystems.md).
3. **`homed` is the brain** (5.8 MB, 8,679 functions): a D-Bus orchestrator that
   statically links **Google WebRTC/libjingle** and **OpenSSL** and uses **OpenCV
   2.4.9** for image-based motion detection. It runs the camera, snapshots, CVR,
   timelapse, motion/day-night logic, and the WebRTC media pipeline.
   See [`04-userspace.md`](04-userspace.md).
4. **Cloud design (observed):** XMPP signaling to `xmpp.withings.net` (TLS cert
   pinned at `/etc/ssl/certs/xmpp.withings.net.pem`) carries **Jingle** offers;
   live A/V flows over **WebRTC** with Google STUN (`stun.l.google.com:19302`);
   snapshots/clips are pushed to **AWS S3** (`libamazon.so`); app/account data via
   `babyws.withings.net`. See [`05-networking.md`](05-networking.md).
5. **OTA update** (`updated` + `libufw.so`): downloads an `fpkg` over libcurl,
   verifies it with `libfpkg`, then flashes with an **A/B UBI-volume rename** scheme;
   supports `bootloader1`/`bootloader2`/firmware images; `bin2nand` adds NAND
   OOB/FEC. See [`06-update.md`](06-update.md).

## Coverage

- **Container:** fully parsed (header fields from `libfpkg.so`; trailer confirmed by bytes).
- **Filesystem:** UBIFS rootfs already extracted to `extracted/ubi/` — 671 files,
  338 symlinks, ~59 MB. Inventoried.
- **Kernel:** Linux **3.14.0**, **little-endian MIPS32** (MediaTek/Ralink **MT7620**).
  The uImage payload is gzip-compressed, so the in-kernel version banner was not read;
  identity is from module paths and driver names. See [`03-kernel.md`](03-kernel.md).
- **Userspace:** 344 ELFs inventoried (`elf-evidence/elf-inventory.json`); 220
  decompiled to `elf-decompiled/<label>/functions/*.c`. Withings-own daemons/libs
  analyzed from decompiled C + strings. Stock OSS identified by name+version, not
  deep-analyzed.
- **Not analyzed / unknown:** the compressed kernel image internals; the GC6500
  camera firmware blob (`gc6500-fw.img`) and `STM32_fw.bin` (opaque MCU/camera
  blobs, not Linux ELFs); the exact wire format of the pairing/WebRTC protocols
  beyond what strings and function names reveal.

## Reproduce

```sh
# hash
sha256sum firmware-files/wbp02_168_stock.bin

# container prefix + payload (already done; rootfs is at extracted/ubi/)
dd if=wbp02_168_stock.bin bs=1 skip=30 of=rootfs.ubifs            # 0x1E prefix
ubireader_extract_files -k -o out rootfs.ubifs                    # ubi_reader venv

# ELF inventory + headless-Ghidra decompile were produced by the central driver:
#   elf-evidence/elf-inventory.json  and  elf-decompiled/<label>/functions/*.c
```

## File map

- [`01-container.md`](01-container.md) — fpkg header, signature, byte map, partition map
- [`02-filesystems.md`](02-filesystems.md) — UBIFS params, extraction, file inventory
- [`03-kernel.md`](03-kernel.md) — kernel, SoC/arch, U-Boot, modules
- [`04-userspace.md`](04-userspace.md) — `homed` and the own binaries; stock OSS
- [`05-networking.md`](05-networking.md) — services, cloud, Bluetooth/Wi-Fi
- [`06-update.md`](06-update.md) — fpkg signing/verification and the OTA mechanism
- [`functions.md`](functions.md) — notable functions (addresses)
- [`strings.md`](strings.md) — notable strings and where referenced

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- server certificates (not kept)
- [signing keys](../../../../../certificates/signing-keys/README.md)
