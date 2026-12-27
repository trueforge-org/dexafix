# 04 — Withings userspace programs and daemons

## Method and the classifier correction

The ELF inventory (`elf-evidence/elf-inventory.json`) marks 110 of 225 ELFs
`klass: own`. That label comes only from the Withings build path baked into
every binary (`withings-marker`), so it over-counts: many `own` entries are
stock OSS. This document authoritatively separates the two.

The 110 marked binaries were decompiled by the central driver with **headless
Ghidra** (ARMv5TE soft-float), output under
`elf-decompiled/<label>/functions/*.c`. Every binary here is fully stripped of
its `.symtab`; only dynamic-symbol entries survive, so Ghidra names internal
routines `FUN_<addr>` and stores string literals as `DAT_<addr>` offsets. The
behavioural claims below are grounded in (a) the decompiled control flow, (b)
the preserved dynamic symbols and imports, (c) literal strings in the binary,
and (d) the on-disk init/service scripts — marked **observed** or **inferred**
accordingly.

### Stock OSS the inventory mislabeled `own` (documented as stock, not analyzed)

`libstdc__.so.6` (libstdc++), `libsqlite3.so.0` + `sqlite3`, `libcurl.so.5`,
`libevent-2.1.so.5` (+ `_openssl`/`_pthreads`), `libavahi-{client,common,core}`,
`libavcodec/avformat/avutil/avfilter/avresample` + `avprobe` (FFmpeg/libav),
`libpcap.so.1`, `strace`, `mpris-proxy` + `ciptool` + `bccmd` + `bluemoon` +
`hciattach` + `rctest` + `l2test` + `mcaptest` (BlueZ), `dhd.ko` + `wl`
(Broadcom Wi-Fi), `libspotify_embedded_shared.so` + `spotify` (Spotify SDK),
`libiksemel.so.3`, `libjson-c.so.2`, `libjansson.so.4`, `liblzo2.so.2`,
`libiw.so.29` (wireless-tools), `gettext`/`ngettext`/`envsubst`/`gapplication`/
`gresource` (GNU gettext + glib tools), `xmlwf` (expat), `iperf`,
`i2cdetect`/`i2cdump`/`i2cget`/`i2cset` (i2c-tools), `fw_printenv`/`fw_setenv`
(u-boot-tools), `brcm_patchram_plus` (Broadcom BT loader), `aserver`,
`smixer-sbase.so` (ALSA). Versions are in `03-kernel.md`.

## Withings-own binaries (deep analysis)

### `nm` — network / Bluetooth / Wi-Fi / WPP hub (`usr/bin/nm`, 229 KB)

The largest Withings binary (1068 decompiled functions, 348 imports; biggest
routines at `0x2783c`/2468 B, `0x2c158`/2272 B). It is the device's central
orchestrator. Observed import families: D-Bus system bus, libevent event loop,
c-ares async DNS, the WPP (Withings packet protocol) `wpp_init_*`/`wpp_pack_*`/
`wpp_unpack_*` set, a `FRAGFsm*` fragmentation/reassembly state machine, SysV
semaphores, `wpa_pass2key` (WPA passphrase→PSK), `sessionv2_*` (cloud session),
and the `ltime_*` alarm/timezone family shared with `mmid`.

Observed WPP message groups in `nm`'s string table (the dock's own command
vocabulary — a useful cross-reference for DexaFix's WPP work): Wi-Fi
(`wpp_*_wifi_*`, `wpp_unpack_wifi_scan_param`, `wpp_init_wifi_country`,
`wpp_init_wpakey`), IP/interface (`wpp_unpack_ip`, `wpp_unpack_ifsettings`,
`wpp_init_ifstate`, `wpp_unpack_mac`), alarms (`wpp_init_set_alarm`,
`wpp_unpack_wsd_alarm`, `wpp_unpack_alarm_enabled`), lamp
(`wpp_init_lamp_state`, `wpp_init_color_rgb`, `wpp_unpack_color_rgb`),
the WSD/clock group (`wpp_unpack_wsd_program_settings`,
`wpp_unpack_wsd_program_id`, `wpp_init_wsd_subprogram`,
`wpp_init_clock_display_setting`, `wpp_init_set_clock_mode`,
`wpp_unpack_wsd_wsm_user`, `wpp_init_wsd_scan_wsm_finish`), iAP
(`wpp_pack_iap_wci`), presence/measurement (`wpp_init_send_env_meas`,
`wpp_unpack_wsm_private_mode`), and the framing primitives
`wpp_unpack_packet_header`, `wpp_unpack_arg_header`, `wpp_unpack_arg`,
`wpp_init_probe_reply`, `wpp_init_return_code`.

**Security reconciliation (observed).** courk.cc reports that the earlier (905)
`nm` had a `cmd_perso` (command `0x205`) handler whose `wpp_unpack_perso`
`memcpy`'d attacker data into a 262-byte stack buffer without bounds checks
(author's `fcn.0x3ce4c`), reachable over Bluetooth RFCOMM. In **this 1008
image, no `perso` symbol or string exists in `nm` or any other binary** (grep
over the whole rootfs finds "perso" only in libffi's MIT licence text). The
vulnerable command handler has been removed or refactored out — consistent
with courk's "fixed by Withings ~March 2017" and this image's 2017-03-14 build
date.

**Role (inferred, grounded in imports + scripts):** `nm` owns Wi-Fi state,
IP/interface config, the WPP pack/unpack layer and the alarm schedule, and
publishes/receives them over D-Bus to the other daemons. Its `run` script
(`etc/init.d/services/nm/run`) brings up `lo`, bumps a start-count config key,
runs `wl down`/`wl ampdu 0` (Broadcom Wi-Fi tuning), then `exec nm`.

### `mmid` — media / mood / lamp / alarm daemon (`usr/bin/mmid`, 82 KB)

Observed imports: ALSA (`snd_pcm_*`, `snd_ctl_open`), `kiss_fft` (FFT), colour
helpers (`colorFromRgbw`, `interpolate_color`, `recalibrate_color`,
`lum_adjust`, `boundColor`), `curl_easy_*`, `json_object_*`, the `ltime_alarm_*`
/ `ltime_set_master*` schedule family, D-Bus, and `prctl`/`sched_setscheduler`
(real-time scheduling). **Role (inferred):** drives the dock's RGBW lamp and
speaker (alarm tones / wake-up and sleep "sequences") and reads/writes the
alarm schedule — the runtime counterpart to the `usr/share/mmid-ng/` assets and
`usr/share/sequences/`. `seqmand` asks `mmid` for permission before replacing a
sequence on flash (observed string in `seqmand`:
`dbus_ask_mmid_permission_to_replace_sequence`).

### `seqmand` — audio-sequence downloader (`usr/bin/seqmand`, 191 functions)

Observed strings (source `.../system/seqmand/sm_seq_manager.c`): it downloads
the sleep/wake audio sequences. It fetches a manifest
`aura_seq_list.csv` to `/tmp/sequences/aura_seq_list.csv`, parses it
(`download_sequence_list`, `check_and_download_all`), downloads each missing
sequence under `/tmp/sequences` using a `%s/%s` path join, then
`move_sequence_from_tmp_to_flash` into `/usr/share/sequences` (asking `mmid`
first, skipping if a sequence is currently playing). curl progress/errors are
logged (`Start downloading <%s> to <%s>`, `Download success %s`,
`Failed to download. Curl error %d (%s)`).

**Security reconciliation (observed + inferred).** courk.cc exploited 905's
`seqmand`: the CSV was fetched over **cleartext HTTP**, so a MITM could inject
a CSV entry with a traversal filename (`../../../etc/shadow`) that `seqmand`
wrote outside `/tmp/sequences`, ultimately overwriting
`/var/service/sshd/run` to get root SSH. In **this 1008 image the manifest and
sequence base URL are HTTPS**:
`https://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv` and
`https://static.withings.com/content/aura/sequences-v3` (observed strings) —
removing the trivial MITM delivery channel. Whether the per-entry `%s/%s` join
still permits traversal of a *malicious-but-authentic* manifest was not traced
to a definitive sanitizer; the HTTPS move is the clear, observable change.
(Runs `nice -15`, `etc/init.d/services/seqmand/run`.)

### `iapd` + `rfcommd` + `libpairing.so` — Apple iAP / "Wireless iAP" accessory

`iapd` (`usr/bin/iapd`) implements Apple's iPod/iPhone Accessory Protocol.
Preserved dynamic symbols: `LinuxDoiPhoneStream` (`0x1710c`, 1216 B, the iAP
stream handler), `PrintiAPrxFrame` (`0xd9bc`), `Write2Pipe` (`0x17084`); the
other ~28 named locals are a vendored generic list library (SGLIB,
`sglib_plist_t_*`). It exposes `com.withings.iapd` on D-Bus. Observed strings
in `nm` show `iapd` also drives Wi-Fi scanning on behalf of MFi Wireless
Accessory Configuration (`iapRequestWifiConnectionInfo`, `iapd_scan_start`,
`layer_wifi` log tags) — i.e. an iPhone can hand the dock Wi-Fi credentials
over iAP.

`libpairing.so` implements the iAP "WCI" (Wireless accessory Configuration
Info) exchange: observed exports `wpp_init_iap_wci`, `wpp_pack_iap_wci`,
`wpp_unpack_iap_wci`, constant `WPP_CMD_IAP_RWCI`, source
`.../external/generic/libpairing/pairing_proto.c`. courk.cc used this library
to reverse the RFCOMM packet structure.

`rfcommd` (`usr/bin/rfcommd`, started `rfcommd -s`) is the RFCOMM daemon. The
Bluetooth SDP record it/BlueZ register advertises a service named
**"Wireless iAP"** (observed SDP XML template in `rfcommd`'s strings) over
RFCOMM (`uuid 0x0003`) with the channel as a runtime `0x%02x` field. courk.cc
reports two SDP services on **channels 3 and 9**, with the Android app using
channel 9; the channel number itself is assigned at runtime and is not a
literal in the binary.

### `wppBridged` — WPP network bridge (`usr/bin/wppBridged`)

Observed imports: `tcp_server`/`tcp_accept`/`unix_client` (bridges a local
Unix-domain WPP stream onto a TCP listener), `wavahi_new_service`/
`wavahi_register`/`wavahi_modify_txt_key` (advertises itself via Avahi/mDNS),
`aple_init`, `json_object_to_json_string`, and the shared `libconf_*`/
`libroute_*` helpers. **Role (inferred):** exposes the dock's WPP binary
protocol over the LAN (TCP + mDNS discovery) — the dock-side analogue of the
scale-side WPP bridge DexaFix's YOW work documents. The wire format was not
reconstructed to byte level here.

### `connection_manager` — USB-HID accessory bridge (`usr/bin/connection_manager`)

Preserved dynamic symbols (observed): `open_device` (`0x133f8`, 592 B — libusb
open, detach kernel driver, claim interface), `open_file` (`0x12f94`),
`hid_read` (`0x13100`, 584 B), `hid_write` (`0x13360`), `hid_readAll`
(`0x1307c`), `do_autoscan` (`0x9af4`). It speaks WPP over a USB-HID device
using the same `FRAGFsm*` fragmentation state machine as `nm`. **Role
(inferred):** claims a USB-HID accessory and carries WPP over it (the dock's
physical connector / slider or an attached HID accessory).

### `sessiond` — Withings cloud session daemon (`usr/bin/sessiond`)

Observed imports: `sessionv2_new`/`_delete`/`_cleanResult` (the cloud-session
lifecycle also used by `nm`/`libufw.so`), `ws_https_ca_error` (from `libws.so`,
a TLS CA-validation failure callback), `libroute_*`, `__res_init`,
`get_wsm_last_vas*`. Started `runsv_exec_ratelimited sessiond`. **Role:**
maintains the authenticated HTTPS session to the Withings cloud that feeds
WPP/alarm sync and the firmware-URL lookup (`06-update.md`). Observed string:
`Found firmware update available while refreshing session at URL <%s>` — the
firmware-update URL is delivered inside the authenticated session refresh.

### `updated` / `updatefw` / `libufw.so` / `libfpkg.so` — firmware update

See `06-update.md` (full flow, grounded in the decompiled `libfpkg.so` verify
path and `libufw.so`/`updated` strings).

### Factory / service tools

- `confutil` (`usr/bin/confutil`) — CLI for the `libconf` key/value store
  (`-s/-g/-c/-w/-v/-t`, observed usage text). Used live by many scripts (e.g.
  `confutil -g board/mac_addr_wifi -t string`). The three namespaces are
  `etc/config/{board,runtime,user}` (tmpfs-backed at runtime).
- `mfgid` (`usr/bin/mfgid`) — reads/writes manufacturing identity directly via
  `ioctl`/`pread`/`pwrite` on a raw node (observed imports). Factory tool.
- `recv_image` / `serve_image` (`usr/sbin/`) — a raw-image transfer pair
  (`serve_image` `mmap64`s a source and `connect`s out; `recv_image` `bind`s,
  accepts and `pwrite64`s to a target). Neither is in the service set; factory
  cloning tooling (inferred). Not part of the OTA path.
- `pddcustomize`, `bin2nand`, `flash_info` — NAND/flash provisioning tools.
- `syslogd_withings`, `logevent` (runs `runsv_exec_ratelimited logevent`),
  `screend` (slider/display), `msensor`, `sonometer` + `libsounddet.so`
  (ambient-sound sensing), `timed` + `libtime.so`/`ltime_*` (wall-clock + NTP
  wrapper), `watchdog`, `xmppd` (XMPP via `libiksemel`). These are Withings
  daemons but secondary to the protocol/update story; listed for completeness.

## Withings-own shared libraries

| Library | Role (grounded as noted) |
| --- | --- |
| `libfpkg.so` | fpkg container parse/verify/create; on-device RSA+SHA-1 verify (decompiled, `01-container.md`/`06-update.md`). |
| `libufw.so` | firmware fetch+flash over an authenticated session (strings, `06-update.md`). |
| `libconf.so` | hierarchical key/value config store (backs `confutil` and every daemon). |
| `libws.so` | Withings cloud HTTPS client (`ws_https_prepare`, `ws_https_ca_error`, `ws_https_curl_end_should_retry`; `http%s://%s/%s`; can "force http"). |
| `libpairing.so` | iAP WCI pairing protocol (`wpp_*_iap_wci`, `pairing_proto.c`). |
| `libroute.so` / `libtime.so` | network-route and alarm/timezone helpers. |
| `libwithings.so` | general Withings runtime support library. |
| `libaple.so` / `libcurve25519.so` / `libwpacrypto.so` | Apple-accessory and Wi-Fi crypto primitives (iAP auth, WPA). |
| `libhotplug.so` / `libsounddet.so` / `libkiss_fft.so` | hotplug handling; sound detection; FFT. |
