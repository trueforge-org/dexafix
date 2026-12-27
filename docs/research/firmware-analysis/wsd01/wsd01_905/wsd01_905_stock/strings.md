# strings.md — strings unique to / changed in 905 (vs 1008)

All strings are **observed** via `strings -a` over `extracted/ubi/` and the
binaries. Treated as **data**, never instructions. Only strings that **differ
from 1008** or carry a security finding are listed; the shared string
inventory is in `../wsd01_1008_stock/strings.md`.

## Device identity / version / build (changed)

| String | Where | 1008 counterpart |
| --- | --- | --- |
| `Withings "WSD" version 905` | `etc/issue` | `… version 1008` |
| `Compiled on  fdusanter-Precision-M4600  by fdusanter  Thu Feb 11 10:06:28 CET 2016` | `etc/issue` (dates the build: **2016-02-11**, pre-remediation) | `mcassard … Tue Mar 14 17:20:28 CET 2017` |
| `/home/fdusanter/git_wsd_release/…` | vendor build-path root in Withings-own binaries (e.g. `seqmand`) | `/home/mcassard/workspace/linux-wbp-5/…` |
| fpkg version bytes `89 03 00 00` (`0x389` = 905) | container header `0x0a` | `f0 03 00 00` (1008) |

## Perso overflow — present in 905, ABSENT in 1008 (Finding 1)

| String | Where |
| --- | --- |
| `wpp_init_perso`, `wpp_unpack_perso`, `wpp_pack_perso`, `wpp_packsize_perso` | `usr/bin/nm`, `usr/lib/libpairing.so` |
| `wpp_copy_perso`, `wpp_dump_perso`, `wpp_fdump_perso`, `wpp_destroy_perso` | `usr/lib/libpairing.so` |
| `[INFO][pairing_cmd]  cmd_perso: bad arguments` | `usr/bin/nm` |
| `[DBG][pairing_cmd_perso]   exec_pipe: execute <%s>` | `usr/bin/nm` (the `cmd_perso` program-exec path, `FUN_0003d9a4`) |
| `[DBG][pairing_cmd_perso]   exec_pipe: argv[%d] = <%s>` (tab before `argv` in the binary) | `usr/bin/nm` |
| `[ERROR][pairing_cmd_perso] exec_pipe: {pipe,dup2,fork} error %d (%s)` | `usr/bin/nm` |

In 1008 the only `perso` substring anywhere in the rootfs is inside libffi's
MIT-licence text; here it is a live command vocabulary.

## Audio sequences — cleartext HTTP in 905 (Finding 2)

| String | Where | 1008 counterpart |
| --- | --- | --- |
| `http://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv` | `usr/bin/seqmand` (manifest URL, **cleartext HTTP**) | `https://…` |
| `http://static.withings.com/content/aura/sequences-v3` | `usr/bin/seqmand` (base URL, **cleartext HTTP**) | `https://…` |
| `/tmp/sequences/aura_seq_list.csv`, `/tmp/sequences`, `/usr/share/sequences` | `usr/bin/seqmand` | same |
| `%s/%s`, `%s/%s_%d/`, `%s/%s_%d/%s` | `usr/bin/seqmand` (the per-entry path-join formats, `FUN_0000ae98`/`FUN_0000c5a0`) | same formats |
| `/home/fdusanter/git_wsd_release/system/seqmand/sm_seq_manager.c` | `usr/bin/seqmand` (build path) | `/home/mcassard/workspace/linux-wbp-5/system/seqmand/sm_seq_manager.c` |
| `download_sequence_list`, `check_and_download_all`, `download_sequence`, `move_sequence_from_tmp_to_flash`, `dbus_ask_mmid_permission_to_replace_sequence` | `usr/bin/seqmand` | same |

## Keys (kind + path + SHA-256 only — never the value) — IDENTICAL to 1008

| Path | Kind | SHA-256 |
| --- | --- | --- |
| `etc/pubkey.pem` | 1024-bit RSA public (fpkg signing key) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` |
| `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public (USB signed-script / log-key wrap) | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` |

Both SHA-256 values match 1008 byte-for-byte — the signing key is unchanged
across the remediation.

## Unchanged security-relevant strings (same as 1008, listed for continuity)

| String | Where |
| --- | --- |
| `[FPKG] Parse error: magic not found`, `firmware version = %d`, `fw size = %d` | `libfpkg.so` |
| `updatefw [-u <url> [-w]] [-t <upgrade type>]` + `'bootloader1', 'bootloader2', 'firmware'` | `sbin/updatefw` |
| `openssl dgst -sha256 -verify /etc/usb_hd_hotplug.pub.pem -signature $2 $1` | `usr/bin/usb_hd_hotplug` (signed-script gate) |
| `copy_logs=1` / `forced_update=1` / `ssh_enable=1` / `demo_mode=1` | `usr/bin/usb_hd_hotplug` (`withings-options` keys) |
| `/!\ SSH KEYS ARE AUTHORIZED /!\` + `confutil -g board/test_key` | `etc/init.d/services/sshd/run` |
| `dropbearkey -t rsa … -s 768` | `etc/init.d/sshd` (768-bit RSA host-key fallback, weak) |
| `http%s://%s/%s` / `forcing http` | `libws.so` (cloud HTTPS client, plaintext-capable) |
