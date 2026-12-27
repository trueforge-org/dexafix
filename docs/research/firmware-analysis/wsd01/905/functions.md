# functions.md — notable functions in 905, with diffs vs 1008

Addresses are **observed** from `elf-decompiled/<label>/functions/*.c` (headless
Ghidra, ARMv5TE soft-float; binaries stripped of `.symtab`, so internal
routines are `FUN_<addr>`). Only functions that **differ from 1008** or carry
the security findings are detailed; for the shared daemon roster and the stock
OSS list, see `../wsd01_1008_stock/functions.md` and `…/04-userspace.md`.
Confidence is **inferred** unless the name is itself the evidence.

## `usr/bin/nm` — the perso overflow is present (PRE-remediation)

In 1008 "no `*perso*` symbol or string exists in `nm`". In **905 they are
present** — the vulnerable `cmd_perso` path is intact.

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x3ce4c | `FUN_0003ce4c` | WPP 0x205 `cmd_perso` handler: `auStack_110[264]` on the stack, `wpp_init_perso` + `wpp_unpack_arg` (the overflow sink), then `FUN_0003e840` dispatch. Exactly courk's `fcn.0x3ce4c`. | observed (code), inferred (0x205 binding) |
| 0x3e840 | `FUN_0003e840` | `pairing_cmd_perso` dispatch: `switch(*perso)` over sub-commands, copies fields into `auStack_138/f7/b6` + `acStack_74`, calls the exec helper for some. | inferred |
| 0x3d9a4 | `FUN_0003d9a4` | `exec_pipe`: `pipe()`/`fork()`/`dup2()`/`execv(argv0, argv)` — runs an external program (logs `[DBG][pairing_cmd_perso] exec_pipe: execute <%s>`). | observed (syscalls) |
| 0xd694 / 0xe558 | `wpp_packsize_perso` / `wpp_init_perso` (thunks) | PLT thunks into `libpairing.so`. | observed |
| 0xdd30 | `wpp_unpack_perso` (thunk) | PLT thunk → `libpairing.so` `0x3b184`. | observed |

Other `nm` structure (WPP vocabulary, `ltime_*`, `ares_*`, `FRAGFsm*`, D-Bus,
`sessionv2_*`) is as in 1008 and not re-listed.

## `usr/lib/libpairing.so` — the overflow primitive

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x3b184 | `wpp_unpack_perso` | unpacks 1 int8 + 4 variable fields (offsets 0x01/0x42/0x83/0xc4, 65 B apart) + trailing int8 at 0x105; size check (`__assert`) runs after the copies. | observed |
| 0x21394 | `FUN_00021394` | per-field unpacker: reads a 1-byte length **from the wire** and `memcpy(dst+1, src, len)` with **no bounds check** — the overflow (`02-security-delta.md`). | observed |
| 0x221a8 | `wpp_init_perso` | `memset(struct, 0, size)`. | observed |
| 0x32120 | `wpp_packsize_perso` | `len[+1]+len[+0x42]+len[+0x83]+len[+0xc4]+10`. | observed |
| 0x350a8 / 0x201a0 | `wpp_pack_perso` / `wpp_packsize_perso` (alt) | pack-side helpers. | observed (name) |

In 1008 `libpairing.so` retains the generic iAP WCI helpers but the `perso`
family is gone.

## `usr/bin/seqmand` — cleartext HTTP + manifest-controlled path join

| Address | Name | Purpose | Confidence |
| --- | --- | --- | --- |
| 0x9d7c | `FUN_00009d7c` | libcurl downloader (`curl_global_init`/`curl_easy_init`/`curl_easy_setopt`); URL supplied by caller (the `http://…` manifest/base, `strings.md`). | observed (imports) |
| 0xae98 | `FUN_0000ae98` | `download_sequence`: `mkdir` the per-sequence dir, then `snprintf(buf,0x100,"%s/%s",dir,<manifest-entry name>)` and `fopen(buf,"w")`/`fwrite` — the manifest-controlled join (no `../` filter traced). | observed |
| 0xc5a0 | `FUN_0000c5a0` | base-dir builder: `snprintf(…,0x100,"%s/%s_%d/","/tmp/sequences",…)`. | observed |
| 0xc7a4 | `FUN_0000c7a4` | writes a file at the joined path (`fopen`+`fwrite`). | observed |
| 0xc894 | `FUN_0000c894` | reads a 0x20-byte checksum sidecar via `sprintf("%s…")`+`fread`. | observed |
| 0xc644 | `FUN_0000c644` | MD5 of a downloaded file (`MD5_Init/Update/Final`, hex via `sprintf`). | observed |

Build path string: `/home/fdusanter/git_wsd_release/system/seqmand/sm_seq_manager.c`.
The `download_sequence_list` / `check_and_download_all` /
`move_sequence_from_tmp_to_flash` / `dbus_ask_mmid_permission_to_replace_sequence`
flow matches 1008's (only the transport is HTTP, not HTTPS).

## `usr/lib/libfpkg.so` — signed-update gate (unchanged behaviour, relocated)

| Address (905) | 1008 | Name | Purpose |
| --- | --- | --- | --- |
| 0x12bec | 0x11dd4 | `fpkg_read_verify_f` | `PEM_read_RSA_PUBKEY` + `RSA_verify(NID_sha1, digest, 20, sig, sig_len, rsa)` against `/etc/pubkey.pem`. |
| 0x1178c | 0x1131c | `fpkg_read` | resumable header/payload parser (magic, product, type/version/size, checksum/sig descriptors; `SHA1_Update`). |
| 0x10cfc | 0x10ca8 | `fpkg_create` | build-side packer (`RSA_sign`, not on the device verify path). |

Same crypto primitives (`SHA1_*`, `RSA_verify`, `PEM_read_RSA_PUBKEY`); the
addresses differ only because the 905 build is a different compile.

## Own-binary set present only in 905 (vs 1008)

`libiapd.so`, `withings-bluez-agent`, `test_led_driver`, `test_rfcomm`,
`test_sdp`, `test_slider` — decompiled under `elf-decompiled/<label>/functions/`
(`01-delta.md` for the full present/absent list). These are iAP/Bluetooth
bring-up and factory test tooling; none carries a security finding. Full
pseudocode for every decompiled binary is under `elf-decompiled/`.
