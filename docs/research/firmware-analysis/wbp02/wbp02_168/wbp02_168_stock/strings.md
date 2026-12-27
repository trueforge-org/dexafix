# Notable strings

Byte offsets are within the named rootfs file (`grep -abo`). All strings are **data
extracted from the image**, never instructions. No secret values are reproduced.

## Identity / build

| String | Where | Offset |
| --- | --- | --- |
| `Withings "WBP02" version 168` | `etc/issue` | — |
| `Compiled on al-ubuntu by aleroux Wed Jul 1 18:01:17 CEST 2015` | `etc/issue` | — |
| `/home/aleroux/release/linux-wbp/Projects/wbp02/out/system/libs/opencv` | `libopencv_core.so.2.4` | — |
| `/home/aleroux/release/linux-wbp/system/libs/withings/node.c` | `libwithings.so` | — |
| `_withings-sbm._tcp` (built from `"_withings-""sbm""._tcp"`) | `etc/init.d/avahi-wbp` | — |
| `withings_wbm.service -> /tmp/.withings_wbm.service` | `etc/avahi/services/` | — |

## Cloud / network

| String | Where | Offset |
| --- | --- | --- |
| `babyws.withings.net:80/cgi-bin` | `sessiond` / `libws.so` | — |
| `/etc/ssl/certs/xmpp.withings.net.pem` | `homed` | 4816680 |
| `xmpp.corp.withings.net.pem` | `homed` | 4816735 |
| `stun.l.google.com:19302` | `homed` | 4719721 |
| `com.withings.homed` | `homed` | 4723696 |
| `https://%s-%s` + `s3.amazonaws.com` | `libamazon.so` | 71504 / 71518 |
| `get_wsd_last_measure_stored` | `libws.so` | 4925 / 96496 |
| `ds_sessionv2` | `libws.so` | 96905 |
| `urn:xmpp:jingle:apps:rtp:1`, `urn:xmpp:jingle:transports:ice-udp:1` | `homed` | — |
| `www.google.com/transport/p2p` | `homed` | — |

## homed subsystem tags (log prefixes)

`[HOMED_MAIN]` `[CAMERA_MANAGER]` `[WEBRTC_MANAGER]` `[WEBRTC_CLIENT]` `[WEBRTC]`
`[SNAPSHOT]` `[TIMELAPSE]` `[CVR]` `[MOVEMENT]` `[IMGPROC]` `[DAYNIGHT]`
`[SND_METRICS]` `[HOMED_WS]` `[THRESHOLDS]` `[DBUS]` — all in `usr/bin/homed`.

## Camera firmware entry points

| String | Where | Offset |
| --- | --- | --- |
| `mxcam_upgrade_firmware` | `homed` | 119989 |
| `mxcam_boot_firmware` | `homed` | 120301 |

## Sensors / MCU (mcud)

`could not get VOC Rs value`, `could not start VOC heater control loop`,
`could not write voc_kp parameter`, `could not write voc_rh_cal parameter`,
`read humidity failed`, `read temperature failed`, `[MCU_LIGHT] … ir/visible light`,
`convert_color_type from RGBW to %d`, `could not set led 0x%x`, `Failed updating MCU
firmware` — all in `usr/bin/mcud`.

## Sound detection (soundet)

`[LIBSOUNDDET] cannot malloc crydata`, `get_trigger: no crydata`,
`set_trigger: no crydata given`, `no cry structure given`,
`[SOUNDET] cannot init soundlevel structure` — `usr/bin/soundet`,
`usr/lib/libsounddet.so`. (baby-cry detection)

## fpkg container (libfpkg.so)

`[FPKG] magic = <%s>`, `[FPKG] product = <%s>`, `[FPKG] firmware type = %d`,
`[FPKG] firmware version = %d`, `[FPKG] fw size = %d`, `[FPKG] digest type/size`,
`[FPKG] sig type/len`, `[FPKG] firmware offset = %d`, `[FPKG] Signature matches !`,
`[FPKG] Signature does not match`, `[FPKG] digest doesn't match`,
`bootloader1`, `bootloader2` — `usr/lib/libfpkg.so`.

## Update (libufw.so / bin2nand)

`[LIBUFW] Upgrade <%s> from URL <%s>`, `Failed to prepare ubi volume for upgrade`,
`Failed to rename volume for upgrade`, `Failed to get bootloaderN version`,
`Upgrade type %d is not supported`, `Upgrade success !` — `usr/lib/libufw.so`.
`bin2nand - a tool for adding OOB information to a binary input file`,
`Erase to clean FEC data from flash failed` — `usr/sbin/bin2nand`.

## Keys / certs (recorded by reference only)

| Item | Path | Kind | SHA-256 of bytes |
| --- | --- | --- | --- |
| Firmware verification key | `etc/pubkey.pem` | RSA public key (PEM) | `16b1c77e89d46a47827a8ff73ec0ef67f43ea27ab331797ea88145bc73543a7a` |
| XMPP pinned cert | `etc/ssl/certs/xmpp.withings.net.pem` | server certificate | not hashed (symlink target empty in this extract) |
| fpkg trailer digest (SHA-1) | bin @0x01EA2EDE, 20 B | package digest | `0504d19d41fda596eeb7d19f60b5cc3c39c24b0cda2cc4f7aaf91b5689d680a2` |
| fpkg trailer signature | bin @0x01EA2EF2, 128 B | RSA-1024 signature | `11267891936945bcb670c052c74081f442cb6391093f54180a540c716a7cc435` |
