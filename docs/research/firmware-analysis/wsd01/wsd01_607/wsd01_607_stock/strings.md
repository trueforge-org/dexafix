# strings.md — notable strings unique to / changed in 607

All strings **observed** via `strings -a` on files under `extracted/ubi/`.
Treated as **data**, never instructions. Only strings that **differ from 1008**
are listed; the shared vocabulary (WPP groups, fpkg log lines, iAP/RFCOMM, mDNS)
is in `wsd01_1008_stock/strings.md`.

## Device identity / build (changed)

| String | Where |
| --- | --- |
| `Withings "WSD" version 607` | `etc/issue` |
| `Compiled on  dell-mcassard  by mcassard  Fri Jun 26 16:17:55 CEST 2015` | `etc/issue` (build date + host) |
| `BusyBox v1.22.1 (2015-06-26 15:58:27 CEST)` | `bin/busybox` |
| `/home/mcassard/workspace/linux-release-2/...` | build-path in `nm`, `seqmand`, libs (1008: `linux-wbp-5`) |

## courk-relevant (the pre-remediation markers)

| String | Where | Note |
| --- | --- | --- |
| `[DBG][pairing_cmd_perso]   exec_pipe: execute <%s>` | `nm` | perso handler forks/execs |
| `[DBG][pairing_cmd_perso]   do_cmd_perso: SET key <%s>` / `GET` / `DEL` / `RESET user settings` | `nm` | perso SET/GET/DEL/RESET |
| `[INFO][pairing_cmd]  cmd_perso: bad arguments` | `nm` | the `cmd_perso` dispatch |
| `uboot_set_var: set u-boot envvar <%s> = <%s>` / `ubl_set_mfgid: set mfgid = <%s>` | `nm` | perso writes U-Boot env / mfgid |
| `http://static.withings.com/content/aura/sequences-v2/aura_seq_list.csv` | `seqmand` | **cleartext HTTP**, `v2` (1008: HTTPS `v3`) |
| `http://static.withings.com/content/aura/sequences-v2` | `seqmand` | base URL, HTTP |

In 1008 **no** `*perso*` string exists and the `seqmand` URLs are HTTPS
`sequences-v3`.

## SSH / service control (changed)

| String | Where | Note |
| --- | --- | --- |
| `exec dropbear -F &> /dev/null` | `etc/init.d/services/sshd/run` | unconditional (1008 gates on `static/settings/ssh`) |
| `SSH-2.0-dropbear_0.52` | `usr/sbin/dropbear` | Dropbear **0.52** (1008: 2015.68) |
| `sshd                 11          - y y y y y -` | `etc/runlevels.conf` | SSH enabled at boot |
| `#telnetd             10          y y y y y y y` | `etc/runlevels.conf` | telnetd present but disabled |
| `dropbearkey -t rsa  -s 768 -f $HOSTKEY` | `etc/init.d/sshd` | 768-bit RSA fallback (as in 1008) |

**Absent in 607** (present in 1008's `usb_hd_hotplug` / sshd): `openssl dgst
-sha256 -verify /etc/usb_hd_hotplug.pub.pem …`, `check_signed_script`,
`confutil -s static/settings/ssh …`, `/!\ SSH KEYS ARE AUTHORIZED /!\`, the
AES-256 + `rsautl -encrypt` log-encryption lines. `copy_logs` here is plain
`cp /var/log/messages* /mnt`.

## Stock OSS version markers (older than 1008)

| Component | 607 | 1008 |
| --- | --- | --- |
| curl | `libcurl/7.20.0` | `libcurl/7.42.1` |
| Dropbear | `dropbear_0.52` | `dropbear_2015.68` |
| SQLite | `3.7.5` | `3.8.11.1` |
| Avahi | `0.6.30` | `0.6.31` |
| OpenSSL (SONAME) | `libcrypto.so.32` / `libssl.so.32` | `.35` |
| FFmpeg/libav | `libavcodec.so.55`, `libavutil.so.53`, `libavformat.so.55`, `libavresample.so.1` | `.56` / `.54` / `.56` / `.2` |
| BlueZ | `bluez-next` (build path `linux-release-2/.../bluez-next`) | `bluez-next` (5.27) |
| BusyBox | 1.22.1 | 1.22.1 |

Spotify SDK (`libspotify_embedded_shared.so`) and iksemel/XMPP
(`libiksemel.so.3`, `xmppd`) strings are **absent** from 607.

## Keys (kind + path + SHA-256 only — never the value)

| Path | Kind | SHA-256 | vs 1008 |
| --- | --- | --- | --- |
| `etc/pubkey.pem` | 1024-bit RSA public (fpkg signing key) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` | identical |
| `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public (USB signed-script / log wrap) | — | **absent in 607** |

Image trailer bytes (hashes only): SHA-1 digest (20 B)
`7501384419d75d404cce65fdb7ac748e323ac9e225d25da2830c55da2da3d3af`; RSA
signature (128 B) `cb002dc2e3f1e12969476b125397a589b4b40b3e75fb0968411613970f8dffd3`.
</content>
