# functions.md — notable functions in the Withings-own binaries

Addresses are **observed** from the decompiled output
(`elf-decompiled/<label>/functions/*.c` and each `_functions.tsv`). The
binaries are stripped of `.symtab`, so internal routines appear as
`FUN_<addr>`; named entries below are preserved **dynamic** symbols (exports /
imports with a definition) or Ghidra-recovered names. "Purpose" confidence is
**inferred** unless the name itself is the evidence.

## `usr/lib/libfpkg.so` — container parse / verify / create

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x11090 | `fpkg_new` | allocate 0xB4-byte parse ctx; `SHA1_Init` on ctx+0x44 | observed |
| 0x1131c | `fpkg_read` | resumable parser: validate magic, read product/type/version/size + checksum/signature descriptors, stream payload through `SHA1_Update` | observed |
| 0x11bac | `fpkg_read_eof` | finalize read | observed (name) |
| 0x11dd4 | `fpkg_read_verify_f` | `PEM_read_RSA_PUBKEY` + `RSA_verify(NID_sha1, digest, 20, sig, sig_len, rsa)`; returns -6 on bad sig | observed |
| 0x11f2c | `fpkg_free` | free parse ctx | observed (name) |
| 0x10ca8 | `fpkg_create` | build a new container (server/build side) | observed (name) |
| 0x11fa0 | `fpkg_type2str` | enum → string for the upgrade type | observed (name) |
| 0x12010 | `fpkg_str2type` | string → enum (used by `updatefw -t`) | observed (name) |

Imports exercised: `SHA1_Init`/`_Update`/`_Final`, `RSA_verify`,
`PEM_read_RSA_PUBKEY`, `RSA_size`, `RSA_free` (and, build-side, `RSA_sign`,
`PEM_read_RSAPrivateKey`). This is the on-device integrity gate
(`01-container.md`, `06-update.md`).

## `usr/bin/connection_manager` — USB-HID WPP bridge

| Address | Size | Name | Purpose | Confidence |
| --- | --- | --- | --- | --- |
| 0x133f8 | 592 | `open_device` | libusb open + detach kernel driver + claim interface | observed (name), inferred (detail) |
| 0x12f94 | 228 | `open_file` | open a file/device node for HID I/O | inferred |
| 0x13100 | 584 | `hid_read` | read one framed HID report | inferred |
| 0x13360 | 152 | `hid_write` | write one HID report | inferred |
| 0x1307c | 120 | `hid_readAll` | drain pending HID reports | inferred |
| 0x9af4 | — | `do_autoscan` | trigger a USB bus rescan | inferred |

Speaks WPP over HID via the same `FRAGFsm*` fragmentation machine as `nm`.

## `usr/bin/iapd` — Apple iAP accessory daemon

| Address | Size | Name | Purpose | Confidence |
| --- | --- | --- | --- | --- |
| 0x1710c | 1216 | `LinuxDoiPhoneStream` | the iAP stream handler for a docked iPhone/iPod | observed (name), inferred (detail) |
| 0xd9bc | 308 | `PrintiAPrxFrame` | log/dump a received iAP frame | inferred |
| 0x17084 | 136 | `Write2Pipe` | write a buffer to a pipe (relay to a sibling/D-Bus) | inferred |
| 0x182cc–0x18964 | various | `sglib_plist_t_*`, `list_*` | vendored generic SGLIB list library (not Withings logic) | observed |

## `usr/lib/libpairing.so` — iAP "Wireless iAP" WCI pairing protocol

Exported WPP WCI helpers (observed names; source
`.../libpairing/pairing_proto.c`): `wpp_init_iap_wci`, `wpp_pack_iap_wci`,
`wpp_unpack_iap_wci`, `wpp_copy_iap_wci`, `wpp_dump_iap_wci`,
`wpp_fdump_iap_wci`, `wpp_packsize_iap_wci`, `wpp_destroy_iap_wci`; constant
`WPP_CMD_IAP_RWCI`. courk.cc used this library to reverse the RFCOMM packet
structure.

## `usr/bin/nm` — network/BT/Wi-Fi/WPP hub

1068 decompiled functions; largest routines at `0x2783c` (2468 B), `0x2c158`
(2272 B), `0x22880`, `0x29d00`, `0x17f34`. All application logic is in stripped
`FUN_<addr>` routines; its behaviour is read from the WPP/`ltime_*`/`dbus_*`/
`ares_*`/`FRAGFsm*`/`libconf_*` import families and the WPP message-name
strings listed in `04-userspace.md`. **No `*perso*` symbol or string exists**
in 1008 (the courk `cmd_perso`/`wpp_unpack_perso` overflow handler is gone).

## Other Withings binaries (all internal logic stripped to `FUN_<addr>`)

| Binary | Notable size / entry | Logic recovered from |
| --- | --- | --- |
| `usr/bin/seqmand` | 191 fns; largest `0x9958` (1228 B) | strings: `download_sequence_list`, `check_and_download_all`, the HTTPS CDN URLs, `/tmp/sequences`, `dbus_ask_mmid_permission_to_replace_sequence` (`04-userspace.md`) |
| `usr/bin/mmid` | 162 imports | ALSA/curl/json/kiss_fft/colour/`ltime_*` imports |
| `usr/bin/sessiond` | 68 imports | `sessionv2_*`, `ws_https_ca_error`, `get_wsm_last_vas*` |
| `usr/bin/wppBridged` | 45 imports | `tcp_server`/`unix_client`, `wavahi_*`, `aple_init` |
| `usr/bin/updated` | 51 imports | D-Bus loop, `ufw_flash_from_url`, `reboot`, `sync` |
| `sbin/updatefw` | 14 imports | `fpkg_str2type`, `ufw_flash_from_file/_url`, `libconf_*` |
| `usr/bin/confutil` | 38 imports | `libconf_*`, `lf_get_*`/`lf_watch_*` |
| `usr/bin/mfgid` | 20 imports | `ioctl`, `pread`, `pwrite` (raw manufacturing node) |
| `usr/sbin/recv_image` | 29 imports | `bind`/`socket`/`pwrite64` (receive raw image) |
| `usr/sbin/serve_image` | 27 imports | `connect`/`mmap64` (send raw image) |

Full pseudocode for every decompiled binary is under
`elf-decompiled/<label>/functions/`.
