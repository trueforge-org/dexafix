# Notable strings and where they live

Two different kinds of string evidence were used across this analysis, and
they do not always agree on an address — this page is explicit about which
is which:

- **Ghidra-defined strings** (`list_strings`, in `evidence/<section>/bundle.json`,
  `operation: "list_strings"`): Ghidra recognised a `String` data item at a
  specific **load address**. These rows have a trustworthy address.
  `application.bin` has 2,387 of these, `wifi.bin` 410, `bootloader.bin`
  unknown count (not separately queried in this pass).
- **Raw byte-range string scan** (`inspect_file_strings`, min length 4,
  UTF-8/UTF-16LE, windowed sample embedded directly in
  `evidence/<section>/00N-inspect_file_strings.json`; the fuller set is only
  visible by grepping `evidence/<section>/bundle.json`'s raw text):
  file-offset-based, and **may include text Ghidra never defined as a
  `String` data item** (e.g. a literal the compiler folded into a larger
  struct, or a string only reached through a computed/indirect pointer).
  Several notable strings in this image — including the single literal
  `"once"` — were found **only** this way; they have no Ghidra-assigned
  address in this pass, and are marked "no pinned address" below.

## Protocol / identity (all in `application.bin`, Ghidra-defined addresses)

| Address | String |
| --- | --- |
| `0x76d0b` | `wbs03-ws.withings.net/cgi-bin` |
| `0x698ca` | `http://%s/%s` |
| `0x69e0e` | `https://%s/%s` |
| `0x6978f` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` |
| `0x699fd` | `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` |
| `0x697ff` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s&blindcode=%6.6d` |
| `0x69d6e` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s` |
| `0x6984a` | `action=deviceassociationrequest&sessionid=%s&macaddress=%s&ip=%d.%d.%d.%d` |
| `0x698da` | `action=store&sessionid=%s&source=%d&type=%d&data=` |
| `0x69a96` | `sessionid` (bare identifier, likely a key name rather than a format string) |

Discussed in [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md).

## Protocol strings with **no pinned address** (raw byte-scan only)

| Section | String | Note |
| --- | --- | --- |
| `application.bin` | `"once"` | The nonce-exchange token this family's login hash uses (`H(mac:secret:once)`, per `docs/developer/23-yow-firmware-discovery.md`). Present in the raw byte scan of `application.bin`; not returned by Ghidra's `list_strings` (2,387 defined strings in that section, none equal to `"once"`) — it may be embedded as part of a larger structure, reached only through a computed pointer, or sit in the roughly 86 KiB data region past the last decompiled function (see [`functions.md`](functions.md)) in a form Ghidra did not string-ify. |
| `application.bin` | `"openshared"` | at `0x73d08` — actually **is** Ghidra-defined; corrected row, listed here only because it was first found via the raw scan in this pass's search order. Likely a Wi-Fi auth-mode name (open/shared, WEP) rather than protocol-login-related. |

## Cryptography / TLS (all in `application.bin`, Ghidra-defined addresses not individually re-queried; see raw scan for full OID/cipher list)

`id-md5`, `id-sha1`, `id-sha224`, `id-sha256`, `id-sha384`, `id-sha512`
(ASN.1 OID names), `SHA-1`/`SHA1`/`SHA-224`/`SHA224`/`SHA-256`/`SHA-384`/
`SHA-512`, `TLS-RSA-WITH-AES-128-CBC-SHA`, `TLS-RSA-WITH-AES-128-CBC-SHA256`,
`TLS-RSA-WITH-AES-256-CBC-SHA`, `TLS-RSA-WITH-AES-256-CBC-SHA256`. Discussed
in [`09-tls.md`](09-tls.md). No MD5 round constant
(`0x67452301`/`0xefcdab89`/`0x10325476`) and no literal `md5`/`MD5` token
were found anywhere in the decompiled pseudocode of any section (searched
directly against the `.c` files).

## Identity / build stamps

| Section | Address | String |
| --- | --- | --- |
| `application.bin` | `0x656c8` | `[Withings] Compile date : Thu Sep  7 15:44:02 CEST 2017 on gfa-laptop` |
| `bootloader.bin` | `0x289a` | `[Withings] Compile date : Wed Aug 13 18:10:43 CEST 2014 on bbrac-Precision-M4600` |

Both are internal build-machine hostnames leaked into a release binary
(`gfa-laptop`, `bbrac-Precision-M4600`) — data, recorded as-is, not acted
on.

## Per-subsystem string clusters (summarised; full lists in each page)

| Prefix / cluster | Section | Count (approx, from raw scan grep) | Documented in |
| --- | --- | --- | --- |
| `[BT_WPP]` | `application.bin` | 19 | [`07-bluetooth.md`](07-bluetooth.md) |
| `[iAP]` / `[IAP]` | `application.bin` | 25+ | [`07-bluetooth.md`](07-bluetooth.md) |
| `[WPP]` | `wifi.bin`, `application.bin` | 7 | [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) |
| `[SCREEN]` | `application.bin` | 15 | [`11-display.md`](11-display.md) |
| `[LCD]` | `application.bin` | 4 | [`11-display.md`](11-display.md) |
| `[DBLIB]` / `[DBLIB_PORT]` / `[INITDBLIB]` | `application.bin` | 15+ | [`05-storage-and-flash.md`](05-storage-and-flash.md) |
| `[FWBLK]` | `application.bin` | 10 | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |
| `[DHD_RTOS]` | `application.bin` | 6 | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |
| `[WL]` / `[BCMSDH]` / `[PAIRING]` | `application.bin` | 7 | [`06-wifi.md`](06-wifi.md) |
| `[PDB]` | `application.bin` | 3 | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `[AFFINE]` | `application.bin` | 1 | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| `[BOOT_TRACE]` | `application.bin` | 2 | [`14-power.md`](14-power.md) |
| `[CM]` | `application.bin` | 1 | [`12-user-recognition.md`](12-user-recognition.md) |
| `[CNLIB]` | `application.bin` | 3 | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |
| `GOLD_BOOT` / `UPDATE_BOOT_1`/`_2` / `NORMAL_BOOT` / `DEFAULT_BOOT` | `bootloader.bin` | 10+ | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |
| `FIRMWARE 1:` / `FIRMWARE 2:` / `CRC 1`/`CRC 2` | `bootloader.bin` | 8 | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |

## Wi-Fi radio NVRAM/board text (`wifi.bin`, raw byte scan, not individually address-pinned)

One long embedded text block with Broadcom NVRAM calibration keys
(`manfid`, `prodid`, `vendid=0x14e4`, `devid=0x4361`, `boardtype`,
`boardrev`, `boardflags`, `xtalfreq`, `boardnum`, `macaddr`, `ag0`, `aa2g`,
`ccode`, `pa0b0/1/2`, `rssismf2g`, `rssismc2g`, `rssisav2g`, `maxp2ga0`,
`ofdm2gpo`, `mcs2gpo0/1`, `sromrev`, `il0macaddr`, `wl0id`, `cckPwrOffset`,
`swctrlmap_2g`, `rfreg033`, `rfreg033_cck`, `dacrate2g`, `txalpfbyp2g`,
`bphyscale`, `cckPwrIdxCorr`, `pacalidx2g`, `noise_cal_enable_2g`,
`cckdigfilttype`, `ofdmanalogfiltbw2g`) — see
[`06-wifi.md`](06-wifi.md). The `macaddr`/`il0macaddr` value present is a
generic template value baked into this firmware version, not a value read
from a live device (no device was accessed in this pass; this is static
analysis only).

## Bluetooth (`sections/bluetooth.bin`)

No readable strings of note — the raw byte scan over this section returns
only short, garbled runs that are Thumb-opcode bytes incidentally matching
the printable-ASCII range (e.g. `"#;`+H3`"`, `"`#|C"`), not real text. This
is consistent with [`07-bluetooth.md`](07-bluetooth.md)'s finding that this
section has no confirmed Cortex-M vector table and was not opened as code.
