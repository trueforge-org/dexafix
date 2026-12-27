# functions.md — own-binary inventory for 1206 (diffs vs 1008)

Addresses are **observed** from `elf-decompiled/<label>/functions/*.c`. The
binaries are stripped of `.symtab`; named entries are preserved dynamic symbols
(or Ghidra names). This file lists only what **differs** from
`../wsd01_1008_stock/functions.md`; binaries whose role/layout is unchanged are
referenced there. Inventory: 265 ELFs, 146 `own` (decompiled), 35,647 functions.

## `usr/lib/libfpkg.so` — unchanged verify path (observed)

Same exports at the **same load addresses** as 1008, confirming the integrity
gate is carried forward unchanged:

| Address | Name | vs 1008 |
| --- | --- | --- |
| 0x10ca8 | `fpkg_create` | same addr |
| 0x1131c | `fpkg_read` | same addr |
| 0x11bac | `fpkg_read_eof` | same addr |
| 0x11dd4 | `fpkg_read_verify_f` | same addr — `PEM_read_RSA_PUBKEY` + `RSA_verify` |

Imports `RSA_verify` / `PEM_read_RSA_PUBKEY` present (now resolved against
LibreSSL `libcrypto.so.41` rather than OpenSSL `libcrypto.so.35`, but the call
sites are unchanged). (observed)

## `usr/bin/wppd` — new WPP command daemon (observed; role inferred)

New in 1206 (43,088 B). Exports a large WPP command-helper vocabulary; notable:

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x09ff8 | `wpp_get_cmd_name` | map a WPP command id → name | observed (name) |
| 0x0a0b8 | `wpp_init_account_key` | build an account-key WPP arg | observed (name) |
| 0x09ed8 | `wpp_init_adv_key` | build an advertising-key WPP arg | observed (name) |
| 0x0a148 | `wpp_init_alarm_id` | build an alarm-id WPP arg | observed (name) |
| 0x0a4b4 | `wpp_init_clock_display_setting` | clock display WPP arg | observed (name) |

Built on `libwpproute.so` (below). **Inferred role:** a dedicated WPP
command-dispatch daemon (runit service, priority 99), splitting WPP routing out
of `nm`. `account_key`/`adv_key` are WPP arguments not present in either
version's `nm` string table — a new command surface. (observed names,
inferred role)

## `usr/lib/libwpproute.so` — new WPP routing library (observed)

New in 1206 (23,652 B). Exported router API:

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x1326c | `wpproute_init` | initialise the router | observed (name) |
| 0x13000 | `wpproute_get_cmds_by_path` | look up handlers for a path | observed (name) |
| 0x13df8 | `wpproute_reply_new` | build a reply | observed (name) |
| 0x13a0c | `wpproute_reply_ex` | build an extended reply | observed (name) |
| 0x13ef4 | `wpproute_reply_add` | append to a reply | observed (name) |
| 0x13cec | `wpproute_reply_error` | build an error reply | observed (name) |
| 0x13254 | `wpproute_add_restart_callback` | register a restart hook | observed (name) |

`usr/bin/wpproute_cli` (7,848 B) is a thin CLI over it (`wpproute_init`
@0x88ac, `wpproute_set` @0x88a0). (observed)

## `usr/bin/wsmd` — WSM (Withings Scale Module) manager binary (observed)

Present as a binary in 1206 (96,428 B); 1008 shipped the `wsmd` service dir and
`usr/share/wsmd/wsm_firmware.bin` assets but no `usr/bin/wsmd`. Logic (from
strings, internal routines are stripped `FUN_*`): keeps a `usb_ctx_list` of WSM
device contexts keyed by device/MAC (`[WSMD][GET_CTX_BY_DEVICE]`,
`[WSMD][GET_CTX_BY_MAC]`, `[WSMD][GET_MAC_BY_DEVICE]`) and packs the WSM WPP
command set: `wpp_pack_wsm_user`, `wpp_pack_wsm_led_control`,
`wpp_pack_wsm_private_mode`, `wpp_packsize_wsm_vasistas_get`,
`wpp_init_wsd_set_wsm_user_result`. **Inferred:** the daemon that talks to a
paired Withings scale module over the USB/HID link and assigns readings to
users — plausibly absorbing the USB-context role that `connection_manager` held
in 1008 (which is removed here). Relevant to DexaFix's WPP/`vasistas` work.
(observed strings, inferred role)

## `usr/bin/nm` — unchanged role, re-confirmed clean (observed)

233,060 B (vs 229 KB in 1008). Still the WPP/Wi-Fi/BT/alarm hub; still carries
the WPP vocabulary (38 `wpp_(init|unpack|pack)_*` strings) and the legacy
`wpa_pass2key` import. **No `*perso*` symbol or string** (courk `cmd_perso`
0x205 handler absent — `02-security-delta.md`). WPA association now additionally
handled by the new `wpa_supplicant` service.

## Removed since 1008

- `usr/bin/connection_manager` — the USB-HID WPP bridge
  (`open_device`/`hid_read`/`hid_write`/`do_autoscan`, `../wsd01_1008_stock/
  functions.md`) is gone; no `libusb` consumer remains.
- `usr/bin/wl` (Broadcom proprietary Wi-Fi tool) and `dhd.ko` — replaced by the
  mainline `brcmfmac` stack (`01-delta.md`).

## Unchanged own binaries (see 1008)

`mmid`, `seqmand`, `sessiond` (now `ws_https_*` over LibreSSL), `wppBridged`,
`iapd`, `rfcommd`, `libpairing.so`, `updated`, `sbin/updatefw`, `confutil`,
`mfgid`, `recv_image`, `serve_image`, and the Withings-own shared libs are
carried forward with the same roles documented in
`../wsd01_1008_stock/04-userspace.md` / `functions.md`. Full pseudocode for
every decompiled 1206 binary is under `elf-decompiled/<label>/functions/`.
