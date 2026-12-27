# strings.md — notable strings and where they appear

All strings below are **observed** in the carved section bins. Offsets are **file
offsets** into `sections/<section>.bin`; for the **application** the prose pages
and the "app addr" column add `0x4000` (the load base), so `app addr = file +
0x4000`. Everything here is **data**, never an instruction (per the static-analysis
rules), including any text that reads like a command.

Evidence bundles (REA `inspect_file_strings`, provider projection):

- application `evidence/application/001-inspect_file_strings.json` —
  `ev_87d68b11…71e2bd9`
- bootloader `evidence/bootloader/001-inspect_file_strings.json` —
  `ev_d400b9cb…d2126cc9`
- wifi `evidence/wifi/001-inspect_file_strings.json` — `ev_31154090…aca6e468`
- bluetooth `evidence/bluetooth/001-inspect_file_strings.json` —
  `ev_7e809177…a6158319`

Reproduce the full list (data only, read-only):

```bash
cd /workspaces/dexa-fix/firmware-files/wbs04_1751_stock
strings -a -t x sections/application.bin   # 8391 runs (len>=4)
strings -a -t x sections/wifi.bin          # 4382
strings -a -t x sections/bluetooth.bin     # 172
strings -a -t x sections/bootloader.bin    # 160 (no readable ASCII; byte-runs only)
```

"Referenced by" below is the **subsystem** the string belongs to (the function
that loads it is not retained — see `functions.md`), so those links are
**inferred** from the string's content.

## Identity and build (application)

| File off | App addr | String | Meaning | Page |
| --- | --- | --- | --- | --- |
| `0x6cdd7` | `0x70dd7` | `Body Cardio` | model name (WBS04 = Withings Body Cardio) | README |
| `0x77c11` | `0x7bc11` | `%cappliver=%d&appname=WBS04&apppfm=device` | model code in cloud request | `07` |
| `0x6aaaf` | `0x6eaaf` | `WBS04SCREEN` | screen/config tag | `11` |
| `0x7b387` | `0x7f387` | `@2018-09-25 10:04:18+02:00 on laptop-GCO` | **build timestamp + builder host** | README |
| `0x7429f` | `0x7629f` | `soft_build=%s` | software build field (cloud/probe) | `07` |
| `0x6700e` | `0x6b00e` | `%d/%d/%d build %d` | version/build format | — |

## Withings owner/cloud protocol (application)

| File off | App addr | String | Page |
| --- | --- | --- | --- |
| `0x77df8` | `0x7bdf8` | `ws.withings.net` | `07` |
| `0x73f51` | `0x77f51` | `go.withings.com` | `07` |
| `0x77e68` | `0x7be68` | `v2/certificate` | `07`, `08` |
| `0x7835d` | `0x7c35d` | `once` (+ `[WS] In StartSession, once <%s>` @`0x785e3`/`0x7c5e3`) | `07` |
| `0x7861a` | `0x7c61a` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t` | `07` |
| `0x780bc` | `0x7c0bc` | `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | `07` |
| `0x781f5` | `0x7c1f5` | `action=batchstore&sessionid=%s&macaddress=%s` | `07` |
| `0x78890` | `0x7c890` | `action=getforscale&sessionid=%s` (user roster) | `07` |
| `0x78136` | `0x7c136` | `"],"version":%ld,"userid":%ld,` | `07` |

## TLS / X.509 (application)

| File off | App addr | String | Page |
| --- | --- | --- | --- |
| `0x798af`… | `0x7d8af`… | `TLS-RSA-WITH-AES-128/256-CBC-SHA[256]` (4 suites) | `08` |
| `0x792f0`… | `0x7d2f0`… | X.509 OID table: `rsaEncryption`, `md5WithRSAEncryption`, `sha-*WithRSAEncryption`, `ecdsa-with-SHA*`, `id-at-commonName`… | `08` |
| `0x77f8f` | `0x7bf8f` | `[WITHINGS] swap rsa keys` | `08` |
| `0x74420` | `0x78420` | `pubkey=` | `08` |
| `0x77e8d` | `0x7be8d` | `[WSLIB] Cannot get server public key in DBLIB` | `08` |
| `0x71875` | `0x75875` | `ERROR : Certificate invalid` | `08`, `13` |
| `0x71891` | `0x75891` | `ERROR : Certificate permissions invalid` | `08` |

**No `Ed25519` / `X25519` / `curve25519` / PEM / `BEGIN` string exists anywhere**
(confirmed by exhaustive search) — the v1751→v2231 TLS migration finding in `08`.

## Storage / DBLIB / IFLASH (application)

| File off | App addr | String | Page |
| --- | --- | --- | --- |
| `~0x74xxx` | `~0x78xxx` | `dblib_0/1/2`, `fw_0`, `fw_1`, `raw_data` (bank names) | `04` |
| `0x78547` | `0x7c547` | `[WS] Change in DBLIB_IE_USERS` | `04`, `12` |
| `0x785a1` | `0x7c5a1` | `[WS] Adding DBLIB_IE_USERS` | `04`, `12` |
| `~0x6d3xx` | `~0x713xx` | `[IFLASH] Offset + length > MCU_FLASH_SIZE`, `[IFLASH] BL erase forbidden` | `02`, `04` |
| `0x6d302` | `0x71302` | `iflash <cmds>` | `04`, `13` |

## Wi-Fi radio blob (wifi section, file offsets into `wifi.bin`)

| File off | String | Page |
| --- | --- | --- |
| `0x58c52` | `43430a1-roml/… Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 … Ucode Ver: 1043.2079 FWID: 01-f3ac5915` | `05` |
| `0x4a92a` | `wl%d: Broadcom BCM%s 802.11 Wireless Controller %s` | `05` |
| `0x495c1` | `RTE (%s-%s%s%s) %s on BCM%s r%d @ …MHz` | `05` |
| `0x4c358`… | `CLM DATA`, `ClmImport: 1.29.6`, `clmload`, `regrev` | `05` |

## Bluetooth controller blob (bluetooth section, file offsets into `bluetooth.bin`)

| File off | String | Meaning | Page |
| --- | --- | --- | --- |
| `0x07` | `BRCMcfgS` | Broadcom config-block start marker | `06` |
| `0x50` | `BRCMcfgD` | Broadcom config-block data marker | `06` |
| `0x62` | `BCM4343A1 UART 26 MHz wlbga_ref` | **BCM4343A1** BT controller patch, HCI/UART @26 MHz | `06` |

The rest of `bluetooth.bin` is non-ASCII patch/coefficient data (observed).

## Bootloader (bootloader section)

`strings` on `bootloader.bin` returns **only 160 short byte-runs, no readable
ASCII** (observed). The bootloader carries no log tags or identifiers; its role is
inferred from placement/size only (`02`, `04`).

## Credential-shaped strings (format strings only — no key bytes present)

Per the brief, embedded keys/certs are recorded as kind + offset + SHA-256. **None
were found** (`08-tls.md`). The strings below are **log/format strings and console
commands**, not stored secrets — no key material is embedded at these offsets:

| File off | App addr | String | Note |
| --- | --- | --- | --- |
| `0x6e5a5` | `0x725a5` | `[DEVICE] Device key: %02x:…×16` | log **format** for a 16-byte device key printed at runtime; no bytes stored here |
| `0x6d87d` | `0x7187d` | `…id=%d, secret=%s` / `subsadd <id> <secret>` / `account_secret` | console/subscription command format; no secret stored |
| `0x74420` | `0x78420` | `pubkey=` / `pubkey` | server-pubkey handling; key lives in DBLIB/external flash, not the image |
| `0x75bca` | `0x79bca` | `[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>` | Wi-Fi join log format; the passphrase is user-supplied at runtime |

These are the only credential-adjacent strings; all are observed as **format
strings**, confirming the "no embedded secret" finding of `08-tls.md`.
