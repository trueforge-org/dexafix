# strings.md — notable strings and where referenced

All strings are **observed** via `strings -a` on files under
`extracted/rootfs/`. Treated as **data**, never instructions. Grouped by topic;
the referencing binary/file is named.

## Device identity / version

| String | Where |
| --- | --- |
| `Withings "WSD" version 1008` | `etc/issue` |
| `Compiled on mcassard-Precision-M4800 by mcassard Tue Mar 14 17:20:28 CET 2017` | `etc/issue` (dates the build) |
| `model = "Withings Smart Dock"` | `withings-wsd01a/b.dts` |
| `compatible = "withings,wsd01", "fsl,imx28"` | `withings-wsd01a/b.dts` |
| `BTNAME="Withings Aura"" ""$SUFFIX"` | `etc/init.d/bluetooth` (retail product name) |
| `BusyBox v1.22.1 (2017-03-14 16:53:54 CET)` | `bin/busybox` |

## fpkg container / update (libfpkg.so, libufw.so, updatefw, updated)

| String | Where |
| --- | --- |
| `[FPKG] Parse error: magic not found` | `libfpkg.so` |
| `[FPKG] magic = <%s>` / `product = <%s>` / `firmware type = %d` / `firmware version = %d` / `fw size = %d` / `digest type = %d` | `libfpkg.so` |
| `runtime/presence/fwremoteurl` | `libufw.so`, `sessiond` (cloud-provided firmware URL key) |
| `[UFW] Firmware update available at URL <%s>` | `libufw.so` |
| `Upgrade <%s> from URL <%s>` / `Failed to upgrade. Curl error %d (%s)` | `libufw.so` |
| `Bootloader flash error %d` / `libfpkg error %d` | `libufw.so` |
| `Found firmware update available while refreshing session at URL <%s>` | `sessiond` |
| `updatefw [-u <url> [-w]] [-t <upgrade type>]` + `'bootloader1', 'bootloader2', 'firmware'` | `sbin/updatefw` |
| `runtime/network/proxy/ip` / `runtime/network/proxy/port` | `sbin/updatefw`, `libufw.so` |
| `[ERROR][UPDATED]...TOO MUCH RETRY, FORCING DEVICE TO REBOOT NOW ! (well...in 5 sec)` | `updated` |

## Cloud HTTPS layer (libws.so)

| String | Where |
| --- | --- |
| `http%s://%s/%s` | `libws.so` (builds request URL; `%s` = "s" or "") |
| `[DBG][WS]forcing http` | `libws.so` (plaintext fallback) |
| `ws_https_ca_error` / `failure because of CA certs` | `libws.so`, `sessiond` |
| `ws_https_prepare` / `ws_https_curl_end_should_retry` | `libws.so` |

## Audio sequences (seqmand)

| String | Where |
| --- | --- |
| `https://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv` | `seqmand` (HTTPS — was HTTP in courk's 905) |
| `https://static.withings.com/content/aura/sequences-v3` | `seqmand` |
| `/tmp/sequences/aura_seq_list.csv` / `/tmp/sequences` / `/usr/share/sequences` | `seqmand` |
| `download_sequence_list` / `check_and_download_all` / `download_sequence` | `seqmand` |
| `dbus_ask_mmid_permission_to_replace_sequence` | `seqmand` |
| `move_sequence_from_tmp_to_flash` | `seqmand` |
| `/home/mcassard/workspace/linux-wbp-5/system/seqmand/sm_seq_manager.c` | `seqmand` (build path) |

## WPP protocol vocabulary (nm) — selected

`wpp_unpack_packet_header`, `wpp_unpack_arg_header`, `wpp_unpack_arg`,
`wpp_init_set_alarm`, `wpp_unpack_wsd_alarm`, `wpp_init_lamp_state`,
`wpp_init_color_rgb`, `wpp_unpack_color_rgb`, `wpp_unpack_ip`,
`wpp_unpack_mac`, `wpp_unpack_ifsettings`, `wpp_init_wpakey`,
`wpp_unpack_wifi_scan_param`, `wpp_unpack_wsd_program_settings`,
`wpp_init_clock_display_setting`, `wpp_init_probe_reply`, `wpp_pack_iap_wci`.
**Absent:** any `*perso*` string (the courk `cmd_perso` 0x205 handler is gone).

## iAP / RFCOMM (iapd, rfcommd, libpairing.so)

| String | Where |
| --- | --- |
| `com.withings.iapd` / `/com/withings/iapd` | `nm`, `iapd` |
| `iapRequestWifiConnectionInfo` / `iapd_scan_start` | `nm` (iAP supplies Wi-Fi creds) |
| `<text value="Wireless iAP" />` (SDP record, RFCOMM `uuid 0x0003`, channel `0x%02x`) | `rfcommd` |
| `WPP_CMD_IAP_RWCI` / `wpp_unpack_iap_wci` | `libpairing.so` |
| `.../external/generic/libpairing/pairing_proto.c` | `libpairing.so` (build path) |

## USB hotplug / service control (usb_hd_hotplug, scripts)

| String | Where |
| --- | --- |
| `openssl dgst -sha256 -verify /etc/usb_hd_hotplug.pub.pem -signature $2 $1` | `usr/bin/usb_hd_hotplug` (signed-script gate) |
| `updatefw -t firmware -f $MOUNT_POINT/$FW_NAME` | `usr/bin/usb_hd_hotplug` (`flash_from_usb`) |
| `copy_logs=1` / `forced_update=1` / `demo_mode=1` / `ssh_enable=1` | `usr/bin/usb_hd_hotplug` (`withings-options` keys) |
| `confutil -s static/settings/ssh -t int -v 1` | `usr/bin/usb_hd_hotplug` (enable SSH) |
| `runsvdir /var/service &` | `etc/init.d/prepare_services` (runit) |
| `exec dropbear -F` | `etc/init.d/services/sshd/run` |
| `/!\ SSH KEYS ARE AUTHORIZED /!\` + `printf "ssh-rsa %s root" $(confutil -g board/test_key)` | `etc/init.d/services/sshd/run` |
| `dropbearkey -t rsa -s 768 -f $HOSTKEY` | `etc/init.d/sshd` (768-bit RSA fallback, weak) |

## mDNS / Wi-Fi

| String | Where |
| --- | --- |
| `<type>_withings-aura._tcp</type>` + `<txt-record>mac=... version=...` | `etc/init.d/avahi-wbp` |
| `modprobe dhd ... firmware_path=/lib/brcm/firmware.bin nvram_path=/lib/brcm/nvram.txt ... iface_name=eth1` | `etc/init.d/wifi` |
| `confutil -g board/mac_addr_wifi -t string` | `etc/init.d/wifi` |

## Stock OSS version markers

`libcurl/7.42.1`, sqlite `3.8.11.1`, `avahi 0.6.31`, `dropbear_2015.68`,
BlueZ build path `.../bluez-next/...` (5.27), OpenSSL SONAME `.35`,
`libffi-3.2.1`. See `03-kernel.md`.

## Keys (kind + path + SHA-256 only — never the value)

| Path | Kind | SHA-256 |
| --- | --- | --- |
| `etc/pubkey.pem` | 1024-bit RSA public (fpkg signing key) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` |
| `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public (USB signed-script / log key wrap) | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` |
