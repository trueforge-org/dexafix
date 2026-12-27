# 01 — Container / version / kernel deltas vs 1008

All offsets **observed** from `firmware-files/wsd01/wsd01_607_stock.bin`
(34,283,696 bytes). The container *shape* is identical to 1008
(`wsd01_1008_stock/01-container.md`); only the field values and payload size
differ. This page records the diff, not the shared structure.

## fpkg header (offset 0x00, 28 bytes) — observed

Observed prefix bytes:
`66706b67 04 57534400 01 5f020000 00200b02 01 14000000 01 80000000`

| Offset | Len | Bytes | Field | 607 value | 1008 value |
| --- | --- | --- | --- | --- | --- |
| 0x00 | 4 | `66 70 6b 67` | magic | `"fpkg"` | same |
| 0x04 | 1 | `04` | product_name_len | 4 | same |
| 0x05 | 4 | `57 53 44 00` | product_name | `"WSD\0"` | same |
| 0x09 | 1 | `01` | firmware_type | 1 | same |
| 0x0a | 4 | `5f 02 00 00` | firmware_version | `0x25f` = **607** | 1008 |
| 0x0e | 4 | `00 20 0b 02` | firmware_size | `0x020B2000` = **34,283,520** | 21,712,896 |
| 0x12 | 1 | `01` | checksum_type | 1 (SHA-1) | same |
| 0x13 | 4 | `14 00 00 00` | checksum_size | 20 | same |
| 0x17 | 1 | `01` | signature_type | 1 (RSA) | same |
| 0x18 | 4 | `80 00 00 00` | signature_size | 128 | same |
| 0x1c | — | `31 18 10 06` | UBIFS begins | superblock magic | same |

`firmware_size` check: 34,283,696 (file) − 28 (prefix) − 148 (trailer) =
**34,283,520** = `0x020B2000`. Confirmed. The only changed header fields are
`firmware_version` and `firmware_size`; the type/checksum/signature descriptors
are byte-for-byte the 1008 values.

## UBIFS layout — observed, unchanged

Bare UBIFS at `0x1C`, no UBI layer. Node magic `31 18 10 06` recurs at
`0x1C + k*0x1F000` (LEB/erase-block `0x1F000` = 126,976), verified k=0..3
(offsets 28 / 127,004 / 253,980 / 380,956). Identical erase-block geometry to
1008; the payload is just larger (34.3 MB vs 21.7 MB).

## Trailer (last 148 bytes) — observed

20-byte SHA-1 digest followed by a 128-byte RSA-1024 signature, preceded by
`0xFF` UBIFS padding — same trailer format as 1008. Hashes of the trailer bytes
(never the values):

| Item | Length | SHA-256 of the bytes |
| --- | --- | --- |
| SHA-1 digest | 20 | `7501384419d75d404cce65fdb7ac748e323ac9e225d25da2830c55da2da3d3af` |
| RSA signature | 128 | `cb002dc2e3f1e12969476b125397a589b4b40b3e75fb0968411613970f8dffd3` |

These differ from 1008 (different image → different digest/signature), but the
**signing key is identical**: `etc/pubkey.pem` SHA-256
`b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` matches 1008
exactly, so both images are signed under the same 1024-bit RSA fpkg key.

## Kernel / device trees — observed

- **Linux 3.14.0**, same as 1008 (`uImage` name field `Linux-3.14.0`;
  `lib/modules/3.14.0/`). The `uImage` **bytes differ** (SHA-256
  `41571a36…455b` vs 1008 `8c302808…1fc0`) — a different kernel build of the
  same version.
- Both device trees `withings-wsd01a.dtb` (18,820 B) and `withings-wsd01b.dtb`
  (18,880 B) are **byte-identical** to 1008 (SHA-256 `6b611d05…0181` and
  `9eb2b035…1864`). The board-revision hardware description was frozen before
  607 and unchanged through 1008.

## Own-binary set present / absent / new vs 1008 — observed

ELF inventory: **220 ELFs** (1008: 225), 105 marked `own` (1008: 110).

**Present in 607, absent in 1008** (`usr/bin` unless noted):

`withings-bluez-agent` (also a runit service), `iphone_usb_detect`,
`wsm_add`, `wsm_detect`, `wsm_rm`, and bring-up/test tools
`test_led_driver`, `test_rfcomm`, `test_sdp`, `test_slider`,
`iap_charge`, `rfcomm-client`, `nm-dhcp-script`. Libraries unique to the 607
decompile set include `libevhtp.so`, `libiapd.so`, `libdaemon.so.0`,
`libcares.so.2` (c-ares shipped as its own `.so` here).

**Absent in 607, present in 1008:**

`bluezd` (the BlueZ supervisor service — 607 instead has
`withings-bluez-agent`), `screend`, `spotify` + the Spotify SDK, `xmppd` +
`libiksemel`, `integrity_check` (a 1008 hardening tool), `wlogin` (the console
login wrapper from inittab), `runsv_exec_ratelimited` / `runsv_finish` (the
runit rate-limiting wrappers), `libroute_cli`, `strace-log-merge`, and the
`hidraw_add`/`hidraw_detect`/`hidraw_rm` hotplug helpers.

**Renamed / refactored:** the BlueZ supervision role moved from
`withings-bluez-agent` (607) to `bluezd` (1008). The `nm` binary retains its
central role but is markedly less stripped in 607 (WPP symbols survive —
`functions.md`).
</content>
