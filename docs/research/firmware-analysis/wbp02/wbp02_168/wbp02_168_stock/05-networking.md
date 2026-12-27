# 05 — Networking and cloud

All statements observed from strings/decompiled code unless marked. Hostnames are
device-contacted endpoints, not secrets.

## Link layer and onboarding

- **Wi-Fi:** MT7620 SoC Wi-Fi via `rt2800soc`; associated by `wpa_supplicant`
  (`/etc/wpa_supplicant.conf`, control socket `/var/run/wpa_supplicant`). `nm` owns
  the interface (`layer_wifi`) and can run an **AP/setup mode** (`layer_wifiap`).
- **Ethernet:** `nm` `cmd_eth_connect` path (RJ45 present on the hardware). (observed)
- **DHCP:** `nm`'s own DHCP client (`dhcp_new`, `nm-dhcp-script`); `/etc/resolv.conf`
  is a symlink to `/tmp/resolv.conf` (written at runtime).
- **Bluetooth:** BlueZ 5 (`libbluetooth`, `hciattach`, `withings-bluez-agent`) plus an
  Apple **MFi** coprocessor driven by `iapd`/`libiapd.so` (reset over GPIO33). Used for
  first-boot pairing and Apple **WAC** (Wireless Accessory Configuration) Wi-Fi
  handoff; `nm` triggers `iapd_scan_start` during onboarding.
- **Pairing:** `libpairing.so` runs a fragmentation FSM over the BT transport, then
  `pairing_cmd` joins Wi-Fi/Ethernet and opens the first cloud session (`connect_ws`,
  reading `board/wsconfig`). (observed)

## Service discovery

`avahi-daemon` (mDNS) advertises the device as **`_withings-sbm._tcp`** — the
service file `/tmp/.withings_wbm.service` is generated at boot by
`/etc/init.d/avahi-wbp` with TXT records `mac=<board/mac_addr>` and
`version=<board/firmware_version>` (via `confutil`). `sbm` = Smart Baby Monitor.
(observed)

## Cloud endpoints (observed)

| Endpoint | Purpose | Seen in |
| --- | --- | --- |
| `xmpp.withings.net` (TLS, pinned cert `/etc/ssl/certs/xmpp.withings.net.pem`) | XMPP signaling / presence; carries Jingle session setup | `xmppd`; cert path in `homed` @0x497E68 |
| `babyws.withings.net:80/cgi-bin` | account/app web service (HTTP) | `sessiond`/`libws.so` (`ds_sessionv2.c`) |
| `https://<prefix>-<region>.s3.amazonaws.com/<…>/<…>` | snapshot / video-clip upload | `libamazon.so` @0x11750 (`https://%s-%s`) |
| `stun:stun.l.google.com:19302` | WebRTC STUN (NAT traversal) | `homed` @0x47FD69 |

Live audio/video to the phone app uses **WebRTC** (Google libjingle statically linked
in `homed`): XMPP **Jingle** (`urn:xmpp:jingle:apps:rtp:1`,
`urn:xmpp:jingle:transports:ice-udp:1`) for negotiation, ICE/STUN for connectivity,
SRTP for media (`GetSupportedVideoCryptoSuites`/`…AudioCryptoSuites`). `homed`
"asks xmppd for its peer list" to find the connecting client. (observed)

`/etc/ssl/certs/` contains the single pinned cert `xmpp.withings.net.pem`
(a second path, `xmpp.corp.withings.net.pem`, is referenced for internal/dev use).
Record only: the pinned cert is a server certificate, not reproduced here.

## Local services

- **SSH:** `dropbear` (`/etc/init.d/sshd`), host keys generated at runtime into the
  (empty here) `/etc/dropbear/`.
- **telnetd** is wired in `runlevels.conf` and `/etc/init.d/telnetd` (debug; enabled
  per runlevel). (observed — note for the security model)
- **D-Bus** system bus is the IPC backbone (`com.withings.*`).

## Published analysis (external, different device)

The courk.cc teardown *"Reverse Engineering and Exploitation of a Connected Clock"*
analyzes the Withings **Aura WSD01** (an ARM sleep dock), **not** this camera. It is
cited only for the **shared Withings framework** that recurs here: the `fpkg`
signed-container format with `libfpkg.so`/`libufw.so`, the `nm` network manager, the
`libpairing.so` Bluetooth pairing protocol, and runit service supervision. Those match
our bytes (same library names and roles). Its device-specific findings — `seqmand`
audio-sequence traversal, the `cmd_perso 0x205` overflow in `wpp_unpack_perso`, RFCOMM
channels 3/9 — are Aura-specific and **not confirmed on WBP02**: this image has no
`seqmand`, and its own daemon is the camera `homed`. Treat the reference as a
third-party claim about a sibling product, not proof about this one.
