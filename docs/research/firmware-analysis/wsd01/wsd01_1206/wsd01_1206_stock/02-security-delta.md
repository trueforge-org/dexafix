# 02 — Security delta vs 1008 (courk reconciliation + new hardening)

Everything here is a **delta** against `../wsd01_1008_stock/` (`05-networking.md`,
`06-update.md`). Shared facts are referenced, not repeated. courk.cc =
*"Reverse engineering & exploitation of a connected clock"*
(<https://courk.cc/reverse-engineering-exploitation-connected-clock>); its
claims are third-party, confirmed against the bytes below.

## courk's two vulnerabilities: still fixed in 1206 (observed)

Both fixes that first appeared in 1008 persist in 1206.

1. **Bluetooth `cmd_perso` (0x205) / `wpp_unpack_perso` stack overflow — absent.**
   `strings -a usr/bin/nm | grep -ci perso` → **0**. Across the whole rootfs the
   only `perso` hits are libffi's `ffitarget.h`/`ffi.h` headers and the phrase
   `"Please inform the person helping you."` in `usr/sbin/alsa-info.sh` — no
   `cmd_perso`/`wpp_unpack_perso`/`*perso*` handler in any binary. `nm` still
   carries the WPP vocabulary (38 `wpp_(init|unpack|pack)_*` strings) but not
   the personalisation command. (observed)

2. **`seqmand` cleartext-HTTP CSV path traversal — delivery still over HTTPS.**
   `usr/bin/seqmand` fetches
   `https://static.withings.com/content/aura/sequences-v3/aura_seq_list.csv`
   and the base `https://static.withings.com/content/aura/sequences-v3`
   (observed strings) — HTTPS, as in 1008, removing the trivial MITM delivery
   channel courk used on 905. As in 1008, a definitive per-entry traversal
   sanitiser for a *malicious-but-authentic* manifest was not traced; this is
   the same open question as 1008, not a regression. (observed + inferred)

## Signed-update chain intact (observed)

`usr/lib/libfpkg.so` still exports `fpkg_read_verify_f` and calls
`PEM_read_RSA_PUBKEY` + `RSA_verify` (strings `[FPKG] Signature matches !` /
`[FPKG] Signature does not match` / `[FPKG] Failed to open pubkey file <%s>`).
The signing key `etc/pubkey.pem` is **byte-identical** to 1008 (SHA-256
`b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5`), so the
on-device integrity gate and its root of trust are unchanged. `usb_hd_hotplug`
still gates script execution/flash on `etc/usb_hd_hotplug.pub.pem`
(also byte-identical; 7 matches of the signed-script / `flash_from_usb` /
`set_ssh_enable` logic). See `../wsd01_1008_stock/06-update.md`.

## New hardening vs 1008

### TLS/crypto re-platformed to LibreSSL 2.5.5 (observed)

The OpenSSL 1.0.x stack (`libcrypto.so.35`, `libssl.so.35`) is **replaced** by
**LibreSSL 2.5.5**: `libcrypto.so.41` and `libssl.so.43` both carry the version
string `LibreSSL 2.5.5` and build paths
`/home/mcassard/workspace/linux-release//system//libs//libressl//…`, and a new
`libtls.so.15` (LibreSSL's `libtls` API) and `usr/bin/ocspcheck` (LibreSSL's
OCSP tool) are added. No OpenSSL-1.0 `*.so.35` remains. This is a wholesale
migration of the device's TLS and crypto primitives (the same primitives behind
`libws.so`'s cloud HTTPS and `libfpkg.so`'s RSA/SHA-1 verify). (observed)

`libcurl` bumped 7.42.1 → **7.56.0** (`libcurl.so.5` → `libcurl.so.4`); Dropbear
**2015.68 → 2017.75** (`SSH-2.0-dropbear_2017.75`); BlueZ 5.27 → **5.43**; Avahi
0.6.31 → **0.7**; sqlite 3.8.11.1 → **3.20.1**; libevent `.so.5` → `.so.6`;
BusyBox 1.22.1 → **1.25.1**. All observed from version strings / SONAMEs.

### SSH `authorized_keys` test-key injection removed (observed)

In 1008 the `sshd` runit service installed a root `authorized_keys` from the
config key `board/test_key`, logging `/!\ SSH KEYS ARE AUTHORIZED /!\`. In 1206
that is **gone**: `etc/init.d/services/sshd/run` is reduced to
`exec dropbear -F &> /dev/null`, and a grep over `etc/` finds no
`SSH KEYS ARE AUTHORIZED`, no `board/test_key`, and no `authorized_keys`. SSH is
still gated by `confutil -g static/settings/ssh` (`etc/init.d/sshd`,
`etc/runlevels.conf` priority 11), i.e. off unless an operator enables it via
`usb_hd_hotplug set_ssh_enable`. (observed)

### Telnet and other network services removed (observed)

`telnet`/`telnetd` binaries and the `telnetd` service dir are removed, and
`telnetd` is commented out in `etc/runlevels.conf` (`#telnetd …`). Also removed:
`ftpd`, `tftp`/`tftpd`, `udhcpd`/`dumpleases`, `dhcprelay`, `tcpdump`, and the
account-management applets (`passwd`, `mkpasswd`, `chpasswd`, `adduser`,
`addgroup`, `deluser`, `delgroup`). This shrinks the remotely/locally reachable
surface (`01-delta.md`). (observed)

### OTP fuse lock/write tooling added (observed, role inferred)

`usr/sbin/flash_otp_lock` and `usr/sbin/flash_otp_write` are new. Strings:
`About to lock OTP user data on %s from 0x%x to 0x%x`,
`CAUTION! ONCE LOCKED, OTP REGIONS CAN'T BE UNLOCKED!`, `OTPSELECT`,
`offset and size must match on OTP region boundaries`. These write and
permanently lock the i.MX28 OCOTP user fuses — **inferred** to support
secure provisioning / anti-rollback or key storage (the i.MX28 OCOTP node is in
both device trees; `../wsd01_1008_stock/03-kernel.md`). No on-device script was
found invoking them in normal boot; they are provisioning tools. (observed
strings, inferred purpose)

### Wi-Fi association moved to `wpa_supplicant` (observed)

1008 had **no** `wpa_supplicant` binary — WPA PSK derivation was done inside
`nm` (`wpa_pass2key`) over the proprietary DHD driver (`eth1`). 1206 adds
`wpa_supplicant` 2.6 as a supervised runit service
(`exec wpa_supplicant -c /etc/wpa_supplicant.conf -i wlan0 -s -dd`) over the
mainline `brcmfmac`/`cfg80211`/nl80211 stack. `etc/wpa_supplicant.conf` holds
only `ctrl_interface=` + `update_config=1` (no embedded PSK/key — checked).
`nm` still carries the legacy `wpa_pass2key` import in both versions, so the
old code path is retained, not deleted. Moving supplication to the maintained
`wpa_supplicant` is a defensive improvement. (observed)

## Not fixed / unchanged weaknesses

- **Dropbear 768-bit RSA host-key fallback persists.** `etc/init.d/sshd` still
  runs `dropbearkey -t rsa -s 768` as a fallback when key generation/validation
  fails — same weak fallback as 1008 (observed). The primary generation uses
  the default key size.
- **`libws.so` plaintext-HTTP capability** (`http%s://%s/%s`, `forcing http`)
  was not re-audited here; treat as same-as-1008 unless shown otherwise
  (unknown).

## Keys / credentials (kind + path + SHA-256 only — never the value)

| Path | Kind | SHA-256 | vs 1008 |
| --- | --- | --- | --- |
| `etc/pubkey.pem` | 1024-bit RSA public (fpkg signing key) | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` | identical |
| `etc/usb_hd_hotplug.pub.pem` | 4096-bit RSA public (USB signed-script / log-key wrap) | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` | identical |
| `etc/shadow` | Unix password hashes — not opened/printed | n/a | present |
| `etc/dropbear/` | host keys generated at first boot | n/a | present |
