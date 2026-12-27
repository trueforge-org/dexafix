# 02 — Security delta vs 1008 (courk.cc reconciliation)

This image is the **pre-remediation Aura build**. courk.cc,
*"Reverse engineering & exploitation of a connected clock"*
(<https://courk.cc/reverse-engineering-exploitation-connected-clock>),
documented two flaws in a version-905 Aura and reported both were fixed by
Withings ~March 2017; the 1008 build (2017-03-14) shows both fixes. Below each
is **confirmed against this 905 image's decompiled code with addresses**. The
third-party claims are treated as hypotheses; the agreeing bytes/functions are
cited. This is a defensive/historical record — no exploit, ROP chain or working
PoC is given.

All code citations are **observed** from
`elf-decompiled/<label>/functions/*.c`. Behavioural roles are **inferred** from
imports, call graph and literal strings unless the name is itself the evidence.

## Finding 1 — Bluetooth `cmd_perso` (WPP 0x205) / `wpp_unpack_perso` stack overflow — CONFIRMED PRESENT

**courk's claim.** 905's `nm` had a `cmd_perso` (command `0x205`) handler whose
`wpp_unpack_perso` `memcpy`'d attacker data into a ~262-byte stack buffer with
no bounds check, reachable over Bluetooth RFCOMM; author's `fcn.0x3ce4c`.

**Confirmed in this image.** `perso` symbols/strings are present throughout
`nm` and `libpairing.so` (in 1008 they are entirely absent). The handler is at
the exact address courk named.

### The handler — `nm` `FUN_0003ce4c` @ `0x3ce4c` (observed)

```c
undefined4 FUN_0003ce4c(undefined4 param_1, undefined4 param_2, undefined2 param_3)
{
  undefined1 auStack_110 [264];                 /* the perso struct, on the stack */
  wpp_init_perso(auStack_110);                  /* memset the struct             */
  iVar1 = wpp_unpack_arg(auStack_110, param_2, param_3, ...);  /* fill from wire */
  if (iVar1 == 0) {
    FUN_0003e840(auStack_110);                  /* pairing_cmd_perso dispatch    */
    uVar2 = FUN_000396a0(param_1, auStack_110, ...);
  } ...
}
```

`auStack_110` is a **264-byte stack buffer** (the 262-byte perso struct padded)
— matching courk's "262-byte stack buffer". `wpp_unpack_arg` drives the field
copy below.

### The perso struct layout — `libpairing.so` `wpp_unpack_perso` @ `0x3b184` and `wpp_packsize_perso` @ `0x32120` (observed)

```c
undefined4 wpp_unpack_perso(undefined4 param_1, int param_2, int param_3) {
  unpack_int8(param_3, param_1);        /* +0x00  1-byte selector            */
  FUN_00021394(param_1, param_3 + 1);   /* +0x01  var field (len byte + data) */
  FUN_00021394(param_1, param_3 + 0x42);/* +0x42  var field                  */
  FUN_00021394(param_1, param_3 + 0x83);/* +0x83  var field                  */
  FUN_00021394(param_1, param_3 + 0xc4);/* +0xc4  var field                  */
  unpack_int8(param_3 + 0x105, param_1);/* +0x105 trailing 1-byte            */
  ...
}
int wpp_packsize_perso(int p) {        /* 1 + len[+1] + len[+0x42] + len[+0x83] + len[+0xc4] + 10 */
  return *(byte*)(p+1) + *(byte*)(p+0x42) + *(byte*)(p+0x83) + *(byte*)(p+0xc4) + 10;
}
```

Four variable-length fields sit at struct offsets `0x01`, `0x42`, `0x83`,
`0xc4` — i.e. **0x41 = 65 bytes apart**. The last field ends at `0xc4+1+…` and
the trailing int8 lands at `0x105` (261), so the intended struct is 262 bytes.

### The unbounded copy — `libpairing.so` `FUN_00021394` @ `0x21394` (observed)

```c
void FUN_00021394(int *param_1, byte *param_2) {
  *param_2 = *(byte *)*param_1;                        /* 1-byte length READ FROM THE WIRE   */
  *param_1 = *param_1 + 1;
  memcpy(param_2 + 1, (void *)*param_1, (uint)*param_2);/* copy `len` bytes — NO BOUNDS CHECK */
  *param_1 = *param_1 + (uint)*param_2;
}
```

The copy length is a **single attacker-supplied byte** (0–255). Each field slot
is only **65 bytes** wide, so any field whose wire length byte exceeds ~64
overruns into the next field and, cumulatively, past the end of the 264-byte
`auStack_110` stack buffer in `FUN_0003ce4c` — a classic stack buffer overflow.
There is no length validation before or inside the `memcpy`; the size
consistency check (`wpp_packsize_perso`) runs **after** all four copies and
only `__assert`s on a total-length mismatch, which does not prevent the writes.

### Why the handler is interesting — `pairing_cmd_perso` runs programs (observed)

The dispatch `FUN_0003e840` @ `0x3e840` parses the unpacked fields and, on some
sub-commands, invokes the exec helper `FUN_0003d9a4` @ `0x3d9a4`, which does
`pipe()` → `fork()` → `dup2()` → **`execv(param_1, param_2)`** (observed call
sequence). The matching log strings are in `nm`:
`[INFO][pairing_cmd] cmd_perso: bad arguments`,
`[DBG][pairing_cmd_perso] exec_pipe: execute <%s>`,
`[ERROR][pairing_cmd_perso] exec_pipe: fork error %d (%s)`. So `cmd_perso` is a
"personalisation"/provisioning command that already runs external programs —
the reason courk targeted this path.

**Reachability (inferred, corroborated by courk).** `wpp_unpack_perso` lives in
`libpairing.so`, the "Wireless iAP" RFCOMM pairing library; `nm` is the WPP
hub. The 0x205 command therefore arrives over the Bluetooth RFCOMM channel
courk identified. The `0x205` → `FUN_0003ce4c` binding is a computed/table
dispatch in the stripped binary and is **not** a recovered `case 0x205`
(unknown); the function identity rests on the address match and the `perso`
call graph.

**1008 status:** all `perso` symbols/strings and `FUN_0003ce4c` are **absent**
from 1008 (`../wsd01_1008_stock/04-userspace.md`, `functions.md`, `strings.md`)
— the handler was removed/refactored out. **905 = pre-remediation.**

## Finding 2 — `seqmand` cleartext-HTTP manifest + path traversal — CONFIRMED PRESENT

**courk's claim.** 905's `seqmand` fetched its sequence-list CSV over **cleartext
HTTP**, so a MITM could inject a CSV row with a traversal filename that
`seqmand` wrote outside `/tmp/sequences`, ultimately overwriting a service
`run` script for root code execution.

**Confirmed in this image.**

### Cleartext HTTP manifest URL (observed strings, `usr/bin/seqmand`)

```text
http://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv
http://static.withings.com/content/aura/sequences-v3
/tmp/sequences/aura_seq_list.csv
```

Both the manifest and the sequence base URL are **`http://`** (plaintext). In
1008 these are `https://…` (`../wsd01_1008_stock/strings.md`) — the single
clearest remediation. The fetch runs through the libcurl downloader
`FUN_00009d7c` @ `0x9d7c` (`curl_global_init`, `curl_easy_init`,
`curl_easy_setopt`), with the URL passed in by the caller.

### Per-entry path join (observed, `usr/bin/seqmand`)

The download driver `FUN_0000ae98` @ `0xae98` builds the on-disk target from
the manifest row and writes it:

```c
FUN_0000c5a0(acStack_12c, *param_1, param_1[1], 1);  /* dir = "/tmp/sequences" + "<id>_<n>/" */
mkdir(acStack_12c, 0x1c0);
...
snprintf(acStack_22c, 0x100, DAT_0000b424,           /* fmt "%s/%s" : dir + per-entry NAME  */
         acStack_12c, (char *)(param_1 + local_18*0x96 + 4));
...
FUN_0000c7a4(acStack_22c, (int)param_1 + local_18*600 + 0x233); /* fopen(path,"w")+fwrite   */
```

- The base directory is built by `FUN_0000c5a0` @ `0xc5a0` with `snprintf(…,
  0x100, "%s/%s_%d/", "/tmp/sequences", <name>, <n>)` (format literals `%s/%s`,
  `%s/%s_%d/`, `%s/%s_%d/%s` are all present in `seqmand`).
- The **second `%s` is the per-entry name taken straight from the manifest row**
  (`param_1 + local_18*0x96 + 4`), which over cleartext HTTP is
  attacker-controllable. The write happens in `FUN_0000c7a4` @ `0xc7a4`
  (`fopen(path, "w")` + `fwrite`).
- The join uses `snprintf(…, 0x100, …)`, so it is **length-bounded** (not a
  buffer overflow); the exposure is **directory traversal** — no `../` or
  leading-`/` rejection on the per-entry name was traced in the decompiled
  path (**unknown** whether any caller sanitises it; none found).

So on this image the traversal primitive (unsanitised manifest-controlled path
join + plaintext delivery) is present exactly as courk described. **1008**
removes the trivial MITM channel by moving the manifest to HTTPS; whether the
join itself was additionally hardened was left open in the 1008 write-up.

## Signed-update and SSH posture vs 1008

These were **not** part of the remediation — they are the same in 905 and 1008.

- **fpkg verify is genuine RSA (unchanged).** `libfpkg.so`
  `fpkg_read_verify_f` @ `0x12bec` (905) does
  `PEM_read_RSA_PUBKEY(…)` then
  `RSA_verify(0x40 /*NID_sha1*/, digest@ctx+0xa4, 0x14, sig@ctx+0x2c, sig_len,
  rsa)` — the same on-device integrity gate as 1008 (there at `0x11dd4`), just
  relocated by the rebuild. `fpkg_read` @ `0x1178c`, `fpkg_create` @ `0x10cfc`.
- **Signing key is byte-identical to 1008:** `etc/pubkey.pem` (1024-bit RSA)
  SHA-256 `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5`;
  `etc/usb_hd_hotplug.pub.pem` (4096-bit RSA) SHA-256
  `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72`. So the
  signature that (per courk) prevented flashing custom firmware was **already
  in place in 905**; it is not a 905→1008 change.
- **USB path unchanged.** `usr/bin/usb_hd_hotplug` has the same
  `check_signed_script` (`openssl dgst -sha256 -verify
  /etc/usb_hd_hotplug.pub.pem …`), `flash_from_usb` (→ `updatefw -t firmware
  -f …`, with `forced_update=1`), `copy_logs`, `ssh_enable`/`demo_mode` gates
  as 1008.
- **SSH gated, weak fallback key (unchanged class).** `etc/init.d/services/sshd/run`
  installs a root `authorized_keys` from `board/test_key` (logging
  `/!\ SSH KEYS ARE AUTHORIZED /!\`) and runs `exec dropbear -F`;
  `etc/init.d/sshd` falls back to a **768-bit** RSA host key
  (`dropbearkey -t rsa -s 768`). Same posture as 1008 (minor script-form
  difference: 905 writes `~/.ssh/authorized_keys` under a `remount,rw`; 1008
  inlines the `printf`). Not a remediation item.

### Which fixes 1008 later introduced (summary)

1. Removed the `cmd_perso` 0x205 / `wpp_unpack_perso` handler and all `perso`
   symbols/strings from `nm` and `libpairing.so` (Finding 1).
2. Moved the `seqmand` sequence manifest and base URL from `http://` to
   `https://` (Finding 2), removing the trivial MITM delivery channel.

The signed-fpkg gate, the signing keys, the USB update path and the SSH gating
were the **same** before and after; they are not part of the March-2017 fix.
