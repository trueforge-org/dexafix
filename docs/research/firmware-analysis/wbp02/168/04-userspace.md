# 04 — Userspace

The system is a set of single-purpose daemons talking over the **D-Bus system bus**
(`com.withings.*` names), supervised runit-style (`exec sv $1 <name>`). `homed` is
the application brain; the rest are device/IO services it drives.

Classification note: the inventory marks 220 ELFs `own`/`withings-marker`, but the
"withings-marker" tag is just the vendor build path (`/home/aleroux/release/linux-wbp/…`)
baked into every binary. Below, genuinely Withings-authored code is separated from
stock OSS that merely carries that path.

## Withings-own daemons and libraries (analyzed)

Function counts are files in `elf-decompiled/<label>/functions/`.

### `homed` — camera/media brain (5.8 MB, 8,679 functions) — observed

The central daemon (`com.withings.homed`). It **statically links Google
WebRTC/libjingle and OpenSSL**, and uses **OpenCV 2.4.9** for image analysis, which
accounts for its size. Subsystems, from its log tags (count = occurrences):

| Tag | Role |
| --- | --- |
| `[CAMERA_MANAGER]` (94) | opens the GC6500/UVC camera, registers video + audio (ALSA) channels |
| `[WEBRTC_MANAGER]`/`[WEBRTC_CLIENT]`/`[WEBRTC]` (180) | live A/V to the app; asks `xmppd` for its peer list, builds Jingle/ICE sessions |
| `[SNAPSHOT]` (152) | JPEG snapshots; uploads to AWS S3 via `libamazon.so` ("amazon send", "amazon bucket") |
| `[TIMELAPSE]` (80) | periodic timelapse capture |
| `[CVR]` (92) | continuous video recording; own video/audio callbacks |
| `[MOVEMENT]` (78) + `[IMGPROC]` (364) | motion detection from encoder motion-vectors + OpenCV image processing; `[THRESHOLDS]` |
| `[DAYNIGHT]` (78) | day/night switching (IR-cut / night vision) |
| `[SND_METRICS]` (18) | sound-level metrics from the mic |
| `[HOMED_WS]` (18) | cloud web-service calls (`babyws.withings.net`) |

Notable functions (addresses in the decompiled dump):
`InitializeWebrtc@0x46f8e8`, `ResetWebrtc@0x468c6c`,
`GetSupportedVideoCryptoSuites@0x721d30`, `GetSupportedAudioCryptoSuites@0x721b58`
(libjingle/WebRTC, SRTP suites); `CameraWatchdog@0x47cba0`, `SetCameraDelay@0x63b84c`
(camera control); `AlsaSoundSystem@0x5ac930`, `CreateSoundclip@0x58b4e0`,
`PlatformSoundSystemFactory@0x5a6ba0` (audio). It also calls the camera firmware
loader (`mxcam_boot_firmware`, `mxcam_upgrade_firmware`).

### `nm` — network manager (457 KB, 1,305 functions) — observed

`com.withings.nm`. Brings up Wi-Fi (`layer_wifi`), a Wi-Fi AP mode (`layer_wifiap`,
for setup), Ethernet, and DHCP; stores Wi-Fi credentials in board config
(`cfg_set_wifi_slot`, `cfg_get_wifi`). Integrates `iapd` for Apple WAC Wi-Fi scanning
(`iapd_scan_start`, `layer_wifi` `iapd_timer_cb`). Drives first-boot **pairing**
through `libpairing.so` (`main: failed to init pairing`, `pairing_cmd` `cmd_wifi_connect`,
`cmd_eth_connect`, `connect_ws`). Signals `update_firmware` to `updated`.

### `libpairing.so` (294 KB, 1,184 functions) — observed

The device-onboarding/pairing protocol. Implements a **fragmentation finite-state
machine** (`FRAGFsmInit/Open/SendPacket/ReportRxFrame/ReportLinkDown`) over the
pairing transport (Bluetooth RFCOMM / BLE); `pairing_cmd` handlers set Wi-Fi country,
join a network, and open the first cloud session. (Same `libpairing.so` role that the
published Aura/WSD01 analysis describes — see [`05-networking.md`](05-networking.md).)

### `xmppd` — XMPP client (64 KB, 317 functions) — observed

`com.withings.xmppd`. Connects to `xmpp.withings.net` (TLS cert pinned at
`/etc/ssl/certs/xmpp.withings.net.pem`) using `libiksemel`; maintains the connection
(ping timeout, retry backoff), exposes a peer list to `homed` for WebRTC signaling,
and relays to `homed`/`sessiond` over D-Bus.

### `sessiond` (25 KB, 124 functions) + `libws.so` (130 KB, 551 functions) — observed

`com.withings.sessiond` owns the cloud **session** and web-service client (`libws.so`,
`ds_sessionv2.c`, `http://%s/%s` against `babyws.withings.net`). It dispatches cloud
commands (e.g. tells `updated` a firmware URL is available). `libws.so` also carries
sleep-session structures (`get_wsd_last_measure_stored`, `wsdid`,
`wakeupduration/lightsleepduration/deepsleepduration/remsleepduration`) — a **shared
Withings cloud library** reused across devices, not evidence of sleep sensing on this
camera. (inferred)

### `mcud` + `mcu_cli` + `libwithings.so` — STM32 MCU / sensors — observed

`com.withings.mcu`. Talks to the STM32 over a serial/GPIO link and exposes:
**VOC air-quality** (Rs reading, heater control loop, `voc_kp`/`voc_rh_cal`
calibration, persisted via `libconf`), **temperature + humidity**, **IR + visible
ambient light** (`[MCU_LIGHT]`, median-filtered, calibrated), and the **RGB/RGBW LED**
night light (`convert_color_type RGB/RGBW`, `set led`, animations). Also flashes the
MCU (`Failed updating MCU firmware`). `libwithings.so` is the shared runtime
(event loop, D-Bus helpers, node/thread utilities — `node.c`, `thread.c`).

### `soundet` + `libsounddet.so` — baby-cry detection — observed

Opens the ALSA capture device, filters the audio, and runs a cry detector
(`crydata`, `get_trigger`/`set_trigger`, sound-level). This is the Smart Baby
Monitor cry-alert feature. (observed)

### Other own binaries — observed / inferred

- `cloud` (launcher), `mmid` (`com.withings.mmi`, man-machine/multimedia interface),
  `statd`/`statd_cli` (`com.withings.statd`, metrics/telemetry), `logevent`
  (`com.withings.logevent`, event logging), `watchdog` (`application_watchdog`),
  `syslogd_withings`, `mfgid` (manufacturing id), `pddcustomize`,
  `withings-bluez-agent` (BlueZ pairing agent).
- `iapd`/`libiapd.so`/`iap_charge`/`libaple.so` — Apple **MFi/iAP** + WAC; resets the
  MFi coprocessor over GPIO33 (`/etc/init.d/iapd`) and assists Wi-Fi onboarding.
- Update: `updated`, `updatefw`, `libufw.so`, `libfpkg.so`, `recv_image`,
  `serve_image`, `bin2nand` — see [`06-update.md`](06-update.md).
- `libimg.so` (131 KB, JPEG/image helpers over libjpeg), `libencode.so`,
  `libconf.so`/`confutil` (board/runtime config access), `libws.so`, `libamazon.so`
  (AWS S3 upload), `libroute.so`, `libmxuvc.so`/`libmxcam.so` (GC6500 camera SDK).

## Stock open-source components (identified, not deep-analyzed)

Identified by name + version; the "withings-marker" tag on several is only the build
path. Versions observed from strings:

| Component | Version | Files |
| --- | --- | --- |
| BusyBox | **1.22.1** (built 2015-07-01) | `bin/busybox` (91 applets) |
| OpenCV | **2.4.9** | `libopencv_core/imgproc/objdetect.so.2.4` (used by `homed`, not Withings code) |
| Libav (ffmpeg fork) | lib series 55/53/4/1 | `libavcodec/avformat/avutil/avfilter/avresample`, `avprobe` |
| libcurl | **7.42.1** | `libcurl.so.5` |
| SQLite | **3.7.5** | `libsqlite3.so.0`, `sqlite3` |
| GEO/Maxim mxuvc camera SDK | — | `libmxuvc.so`, `libmxcam.so`, `mxuvc`, `mxcam`, `gc6500-fw.img` |
| Avahi (mDNS) | 0.x | `libavahi-*`, `avahi-*` tools, `avahi-daemon` |
| BlueZ | 5.x | `libbluetooth.so.3`, `hciattach`, `ciptool`, `l2test`, `rctest`, `bccmd`, `bluemoon`, `mcaptest`, `mpris-proxy` |
| iksemel (XMPP) | so.3 | `libiksemel.so.3`, `ikslint`/`iksperf`/`iksroster` |
| libevent (+openssl/pthreads) | 2.1 | `libevent-2.1.so.5`, `libevent_openssl`, `libevent_pthreads`, `libevhtp.so` |
| libjpeg | 9 | `libjpeg.so.9`, `cjpeg`/`djpeg`/`jpegtran`/`rdjpgcom`/`wrjpgcom` |
| GNU gettext / GLib tools | — | `gettext`/`ngettext`/`envsubst`, `gapplication`/`gresource` |
| libnl | 3.x | `libnl` + `nl-*` CLIs |
| wpa_supplicant | — | `wpa_passphrase`, `libwpacrypto.so` |
| others | — | `libcares.so.2` (c-ares), `libjson-c.so.2`, `libcurve25519.so`, `libdaemon.so.0`, `libpcap.so.1`, `libstdc++.so.6`, `strace`, `iperf`, `xmlwf` (expat), ALSA (`aserver`, `aplay`/`arecord`, `smixer`), dropbear (SSH) |

Toolchain: cross-compiled with **crosstool-NG 1.19.0 / GCC 4.6.4** (observed in
`libavcodec` strings).
