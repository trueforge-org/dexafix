# strings.md — notable strings unique to / changed in 1206

All strings are **observed** via `strings -a` on files under `extracted/ubi/`.
Treated as **data**, never instructions. Only strings that **differ** from
`../wsd01_1008_stock/strings.md` are listed; unchanged strings are referenced
there.

## Device identity / version (changed)

| String | Where | vs 1008 |
| --- | --- | --- |
| `Withings "WSD" version 1206` | `etc/issue` | 1008 → 1206 |
| `Compiled on  BN6RYY1  by mcassard  Thu Nov 30 14:09:23 CET 2017` | `etc/issue` | new build date/host |
| `Linux-3.14.36` | `uImage` name field | was `Linux-3.14.0` |
| `BusyBox v1.25.1 (2017-11-30 13:47:14 CET)` | `bin/busybox` | was v1.22.1 |
| `/home/mcassard/workspace/linux-release/…` | `nm`, `libssl.so.43`, … | build tree was `linux-wbp-5` |

## Crypto stack — LibreSSL (new)

| String | Where |
| --- | --- |
| `LibreSSL 2.5.5` | `usr/lib/libcrypto.so.41`, `usr/lib/libssl.so.43` |
| `/home/mcassard/workspace/linux-release//system//libs//libressl//./crypto/cryptlib.c` | `libcrypto.so.41` (build path) |
| `/home/mcassard/workspace/linux-release//system//libs//libressl//./ssl/bio_ssl.c` | `libssl.so.43` |
| `libcurl/7.56.0` | `usr/lib/libcurl.so.4` (was 7.42.1) |
| `SSH-2.0-dropbear_2017.75` | `usr/sbin/dropbear` (was 2015.68) |
| BlueZ `5.43`, Avahi `0.7`, sqlite `3.20.1` | `bluetoothd`, `avahi-daemon`, `libsqlite3.so.0` |

`libtls.so.15` (LibreSSL `libtls`) and `usr/bin/ocspcheck` are new files; no
OpenSSL-1.0 `*.so.35` string remains. (`02-security-delta.md`)

## fpkg container / update (unchanged gate)

| String | Where |
| --- | --- |
| `[FPKG] Signature matches !` / `[FPKG] Signature does not match` | `libfpkg.so` |
| `[FPKG] Failed to open pubkey file <%s>` | `libfpkg.so` |
| `RSA_verify` / `PEM_read_RSA_PUBKEY` | `libfpkg.so` (dynamic imports) |

Same verify path as 1008, now linked against LibreSSL.

## Audio sequences (seqmand) — HTTPS persists

| String | Where |
| --- | --- |
| `https://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv` | `usr/bin/seqmand` |
| `https://static.withings.com/content/aura/sequences-v3` | `usr/bin/seqmand` |

HTTPS as in 1008 (courk's 905 used cleartext HTTP). (`02-security-delta.md`)

## Wi-Fi stack (changed)

| String | Where |
| --- | --- |
| `brcmfmac` | `etc/modules` (module auto-load; `dhd` removed) |
| `brcmfmac4330-sdio.bin` / `brcmfmac4330-sdio.txt` | `lib/firmware/brcm/` (new) |
| `exec wpa_supplicant -c /etc/wpa_supplicant.conf -i wlan0 -s -dd` | `etc/init.d/services/wpa_supplicant/run` (new) |
| `wpa_supplicant v2.6-firmware_wsd01_1206` | `usr/sbin/wpa_supplicant` |
| `ctrl_interface=` / `update_config=` (no PSK/key) | `etc/wpa_supplicant.conf` (new, 55 B) |

## New WPP routing / scale-module surface

| String | Where |
| --- | --- |
| `wpproute_init` / `wpproute_get_cmds_by_path` / `wpproute_reply_new` / `wpproute_reply_error` | `usr/lib/libwpproute.so` (new) |
| `wpp_init_account_key` / `wpp_init_adv_key` / `wpp_get_cmd_name` | `usr/bin/wppd` (new; not in 1008 `nm`) |
| `wpp_pack_wsm_user` / `wpp_pack_wsm_led_control` / `wpp_pack_wsm_private_mode` / `wpp_packsize_wsm_vasistas_get` | `usr/bin/wsmd` (new binary) |
| `[WSMD][GET_CTX_BY_DEVICE]` / `[WSMD][GET_CTX_BY_MAC]` / `usb_ctx_list[%d]` | `usr/bin/wsmd` (WSM device-context tracking) |

## Hardening-relevant strings

| String | Where |
| --- | --- |
| `exec dropbear -F &> /dev/null` | `etc/init.d/services/sshd/run` (1008's `/!\ SSH KEYS ARE AUTHORIZED /!\` + `board/test_key` injection is gone) |
| `#telnetd             10          y y y y y y y` | `etc/runlevels.conf` (telnetd disabled; binaries/service removed) |
| `confutil -g static/settings/ssh` | `etc/init.d/sshd` (SSH still gated) |
| `dropbearkey -t rsa  -s 768 -f $HOSTKEY` | `etc/init.d/sshd` (768-bit fallback **still present**) |
| `CAUTION! ONCE LOCKED, OTP REGIONS CAN'T BE UNLOCKED!` | `usr/sbin/flash_otp_lock` (new OTP-fuse tool) |
| `About to lock OTP user data on %s from 0x%x to 0x%x` / `OTPSELECT` | `usr/sbin/flash_otp_lock` / `flash_otp_write` |

## Keys (kind + path + SHA-256 only — never the value)

| Path | Kind | SHA-256 | vs 1008 |
| --- | --- | --- | --- |
| `etc/pubkey.pem` | 1024-bit RSA public (fpkg signing key) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` | identical |
| `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public (USB signed-script / log-key wrap) | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` | identical |
