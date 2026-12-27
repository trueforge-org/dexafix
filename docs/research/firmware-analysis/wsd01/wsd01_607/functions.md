# functions.md — own-binary inventory for 607 (delta vs 1008)

Addresses **observed** from `elf-decompiled/<label>/functions/*.c`. Only
binaries that **differ** from 1008's `functions.md` are detailed; shared
daemons with no notable change (`mmid`, `sessiond`, `wppBridged`, `updated`,
`updatefw`, `confutil`, `mfgid`, `recv_image`, `serve_image`) carry the roles
documented there.

## `usr/bin/nm` — network/BT/Wi-Fi/WPP hub (the key delta)

Unlike 1008 (fully `.symtab`-stripped → all `FUN_<addr>`), 607's `nm` retains
**WPP symbol names** in the decompile, including the vulnerable perso family:

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x0000d6bc | `wpp_init_perso` | init perso WPP arg struct (thunk → body at 0x58xxx) | observed |
| 0x0000cfcc | `wpp_unpack_perso` | unpack attacker args into perso struct | observed |
| 0x0000c96c | `wpp_pack_perso` | pack perso reply | observed |
| 0x0000ca20 | `wpp_packsize_perso` | perso packed-size calc | observed |
| 0x0003badc | `FUN_0003badc` | per-command handler: 264-byte stack buf `auStack_110`, `wpp_init_perso(buf)` then `wpp_unpack_arg(buf, …)` | observed (flow) |

Associated `pairing_cmd_perso` string family (observed in `nm`): `do_cmd_perso`
(SET/GET/DEL/RESET), `exec_pipe` (fork/dup2/pipe → `execute <%s>`),
`uboot_set_var`, `uboot_get_envvar`, `ubl_set_mfgid`, `ubl_get_mfgid`. This is
the courk `cmd_perso` (0x205) handler — **present** here, absent in 1008
(`02-security-delta.md`). The rest of `nm`'s WPP vocabulary (Wi-Fi/IP/alarm/
lamp/WSD/iAP groups) matches 1008's roster.

## `usr/bin/seqmand` — audio-sequence downloader

Same role as 1008 (`download_sequence_list`, `check_and_download_all`,
`move_sequence_from_tmp_to_flash`, `dbus_ask_mmid_permission_to_replace_sequence`
— all observed), but the manifest/base URLs are **cleartext HTTP** to the older
`sequences-v2` CDN path instead of 1008's HTTPS `sequences-v3` (`strings.md`).

## `usr/lib/libfpkg.so` — container verify (unchanged behaviour)

Same exports and verify path as 1008 `functions.md`: `fpkg_new`, `fpkg_read`,
`fpkg_read_eof`, `fpkg_read_verify_f`, `fpkg_free`, `fpkg_create`,
`fpkg_type2str`, `fpkg_str2type`; imports `PEM_read_RSA_PUBKEY` + `RSA_verify`.
On-device RSA+SHA-1 gate intact (addresses not re-cited; the 1008 map applies —
confirm against `elf-decompiled/libfpkg.so/functions/` if exact offsets are
needed).

## `usr/bin/usb_hd_hotplug` — USB operator script (shell, not ELF)

Reduced vs 1008: `flash_from_usb` (→ `updatefw -t firmware -f`), `copy_logs`
(**cleartext** `cp`), `set_retail_demo_mode`. **No** `check_signed_script`, no
`set_ssh_enable`, no log encryption (`02-security-delta.md`).

## Binaries new in 607 (not in 1008)

| Binary | Evidence / role (inferred unless noted) |
| --- | --- |
| `withings-bluez-agent` | runit service + ELF; the 607 BlueZ supervision/agent role later replaced by `bluezd` |
| `iphone_usb_detect` | detects a docked iPhone over USB (name; feeds `iapd`/`iap_charge`) |
| `iap_charge` | iAP charging control (name) |
| `wsm_detect` / `wsm_add` / `wsm_rm` | WSM (scale-module) management CLIs (name) |
| `rfcomm-client` / `test_rfcomm` / `test_sdp` | Bluetooth RFCOMM/SDP bring-up tools (name) |
| `test_led_driver` / `test_slider` | lamp-LED and capacitive-slider bring-up tools (name) |
| `nm-dhcp-script` | DHCP event hook for `nm` (name) |

Libraries present as their own `.so` in 607's decompile set: `libevhtp.so`,
`libiapd.so`, `libdaemon.so.0`, `libcares.so.2` (c-ares).

## Binaries removed by 1008 (absent in 607)

`bluezd`, `screend`, `spotify` (+ `libspotify_embedded_shared.so`), `xmppd`
(+ `libiksemel.so.3`), `integrity_check`, `wlogin`, `runsv_exec_ratelimited`,
`runsv_finish`, `libroute_cli`, `strace-log-merge`, `hidraw_add`/`_detect`/`_rm`.

Full pseudocode for every decompiled 607 binary is under
`elf-decompiled/<label>/functions/`.
</content>
