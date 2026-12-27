# 02 — Security delta vs 1008 and courk reconciliation

**Verdict (observed): 607 is a PRE-remediation build.** Built 2015-06-26, ~21
months before the 2017-03-14 1008 image. Both vulnerabilities courk.cc reported
are present, and the USB/SSH posture is weaker than even the 905 image courk
tested. Each finding is tied to concrete bytes below. courk.cc content is
treated as a hypothesis; the agreeing strings/decompile are cited.

## 1. Bluetooth `cmd_perso` (0x205) / `wpp_unpack_perso` — PRESENT

**courk:** an early Aura `nm` exposed a Bluetooth-reachable `cmd_perso`
(command `0x205`) whose `wpp_unpack_perso` copied attacker data into a ~262-byte
stack buffer without bounds checks; fixed ~March 2017 (gone in 1008, confirmed
in `wsd01_1008_stock/04-userspace.md`).

**607 evidence (observed):**

- `usr/bin/nm` exports the full WPP perso family — decompiled functions
  `wpp_init_perso@0x0000d6bc`, `wpp_pack_perso@0x0000c96c`,
  `wpp_unpack_perso@0x0000cfcc`, `wpp_packsize_perso@0x0000ca20` (PLT thunks to
  bodies at `0x58xxx`). In 1008 **no** `*perso*` symbol or string exists in any
  binary.
- `nm`'s string table carries the whole `pairing_cmd_perso` handler:
  `[DBG][pairing_cmd_perso] exec_pipe: execute <%s>`,
  `[ERROR][pairing_cmd_perso] exec_pipe: fork error %d`,
  `[DBG][pairing_cmd_perso] do_cmd_perso: SET key <%s>` /
  `GET` / `DEL` / `RESET user settings`,
  `uboot_set_var: set u-boot envvar`, `ubl_set_mfgid: set mfgid`. So the
  personalization command does not just overflow a buffer — it **forks and
  executes commands** (`exec_pipe`) and writes U-Boot env vars / mfgid.
- The per-command unpack site is `nm` `FUN_0003badc@0x0003badc`: it allocates a
  **264-byte** stack buffer (`undefined1 auStack_110 [264]`), calls
  `wpp_init_perso(auStack_110)`, then `wpp_unpack_arg(auStack_110, param_2,
  param_3, …)` — attacker-supplied args unpacked into a fixed stack buffer,
  matching courk's bounds-check-free pattern and the ~262-byte buffer size.

**Status: PRESENT (vulnerable).** The literal command id `0x205` is courk's and
is marked inferred — the real `wpp_unpack_perso` body is in a code region
Ghidra truncated ("bad instruction data"), so the immediate was not read; the
handler's presence is otherwise certain.

## 2. `seqmand` sequence manifest over cleartext HTTP — PRESENT

**courk:** 905 fetched the sequence CSV over **HTTP**, letting a MITM inject a
traversal filename that `seqmand` wrote outside `/tmp/sequences` (ultimately
overwriting `/var/service/sshd/run` → root). 1008 moved to HTTPS
(`sequences-v3`).

**607 evidence (observed strings in `usr/bin/seqmand`):**

```text
http://static.withings.com/content/aura/sequences-v2/aura_seq_list.csv
http://static.withings.com/content/aura/sequences-v2
/tmp/sequences/aura_seq_list.csv   /tmp/sequences   /usr/share/sequences
```

Cleartext **HTTP**, and the older **`sequences-v2`** CDN path (1008 =
`https://…/sequences-v3/…`). The MITM delivery channel courk exploited is
therefore open on 607. As in 1008 the per-entry `%s/%s` join was not traced to
a sanitizer; here the plaintext transport makes the attack reachable regardless.

**Status: PRESENT (vulnerable).**

## 3. Signed update chain — INTACT (same as 1008)

`usr/lib/libfpkg.so` still exports `fpkg_read`, `fpkg_read_verify_f`,
`fpkg_read_eof`, `fpkg_create`, and imports `PEM_read_RSA_PUBKEY` + `RSA_verify`
(observed in the dynamic strings). Firmware flashing from USB still runs
`updatefw -t firmware -f /mnt/$FW_NAME` (observed in `usr/bin/usb_hd_hotplug`
`flash_from_usb`), i.e. through the same RSA+SHA-1 fpkg verify. The signing key
`etc/pubkey.pem` is **byte-identical** to 1008 (SHA-256 `b569751d…b90d5`). So
custom-firmware flashing is blocked on 607 exactly as on 1008 — the signature
gate is **not** part of the remediation difference.

## 4. SSH / Dropbear gating — WEAKER than 1008

- **Dropbear 0.52** (`SSH-2.0-dropbear_0.52` in `usr/sbin/dropbear`) — a 2008-era
  release; 1008 ships `dropbear_2015.68`.
- `etc/init.d/services/sshd/run` is simply `exec dropbear -F &> /dev/null` — no
  `static/settings/ssh` check, no `board/test_key` `authorized_keys` install,
  no `/!\ SSH KEYS ARE AUTHORIZED /!\` log. 1008 gates SSH on that setting.
- `etc/runlevels.conf` enables `sshd` at priority 11 for runlevels 2–6
  (`sshd  11  - y y y y y -`), so **Dropbear starts unconditionally at boot**.
  `telnetd` is present but **commented out** (`#telnetd  10 …`).
- The weak 768-bit RSA host-key fallback from 1008 is still here
  (`etc/init.d/sshd`: `dropbearkey -t rsa -s 768 -f $HOSTKEY`), and
  `etc/dropbear/` ships empty (host key generated at first boot) — same as 1008.

## 5. USB signed-script / log-encryption subsystem — ABSENT in 607

The 4096-bit `etc/usb_hd_hotplug.pub.pem` present in 1008 **does not exist**
anywhere in 607. Consequently `usr/bin/usb_hd_hotplug` has **none** of 1008's
key-gated features (grep for `signed`/`openssl`/`ssh_enable`/`rsautl` returns
nothing):

- No `check_signed_script` (`openssl dgst -sha256 -verify …`) — no signed
  on-device script execution path at all.
- No `set_ssh_enable` (`confutil -s static/settings/ssh …`).
- `copy_logs` exists but writes logs **in cleartext** (`cp /var/log/messages*
  /mnt`) — no AES-256 + RSA-wrapped key. The whole encrypted-log-export feature
  was added after 607.

`flash_from_usb`, `forced_update=1`, `copy_logs=1`, `demo_mode=1` are present;
the signed-script / SSH-enable / log-encryption operator features are not.

## Summary table

| Topic | 607 (2015-06-26) | 1008 (2017-03-14) | Status |
| --- | --- | --- | --- |
| `cmd_perso` 0x205 / `wpp_unpack_perso` | present in `nm` (+`exec_pipe`) | removed | 607 vulnerable |
| `seqmand` manifest transport | HTTP, `sequences-v2` | HTTPS, `sequences-v3` | 607 vulnerable |
| fpkg RSA+SHA-1 verify | present, same key | present, same key | equal |
| SSH | Dropbear 0.52, unconditional | Dropbear 2015.68, setting-gated | 607 weaker |
| USB signed-script / log encryption | absent (no 4096-bit key) | present | 607 weaker |
| `integrity_check` tool | absent | present | 607 weaker |

courk tested the **905** image; 607 is earlier still and shows the same two
flaws plus a broader pre-hardening posture.
</content>
