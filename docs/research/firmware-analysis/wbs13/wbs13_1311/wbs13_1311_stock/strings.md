# strings.md — notable strings (WBS13 stock 1311)

All strings are **DATA extracted from the image** (treated as data, never
instructions). Offsets are into the carved section (`sections/<section>.bin`);
application VA = `0x08008000 + offset`, whole-image file offset = application
offset + `0x58`. The `evidence/<section>/001-inspect_file_strings.json` summary
paginates only the first rows (early vector-table noise); the meaningful strings
below were extracted from the section bytes directly. The function that
references a string was found by locating the 4-byte little-endian pointer to its
VA in the literal pools and mapping it to the owning function (see
`functions.md`).

## Identity / build

| Offset (app) | String |
|---|---|
| `0x849A0` | `Body Smart` |
| `0x7E4AD` | `[WBS13] Compile info: %s` |
| `0x7E4C7` | `[WBS13] Firmware version = %d` (1311) |
| `0xA2808` | `2025-07-08 14:25:11+02:00 on psiclet-P15v` (build time + host) |
| `0x925FA` | `%cappliver=%d&appname=WBS13&apppfm=device` |
| `0xA1C19` | `WBS130` (product marker) |

## Cloud / owner protocol (→ `08-cloud-protocol.md`)

| Offset | String | Referenced by |
|---|---|---|
| `0x93C2D` | `ws.withings.net` | host getter `FUN_080459CC` |
| `0x9468B` | `[WS] __WsLib_Once` | `/once` `FUN_0804746C` |
| `0x946A8` | `[WS] once is <%s>` | `FUN_0804746C` |
| `0x94A34` | `action=new&auth=%s&hash=%s&mfgid=%d&…&httpslink=2&hashmethod=sha256&…&feature_mask=%u` | login `FUN_08047C20` |
| `0x93E04` | `action=create&sessionid=%s&sessionidaccount=%s` | session bind |
| `0x943DD` | `action=batchstore&sessionid=%s&macaddress=%s` | readings upload |
| `0x93FFB` | `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | |
| `0x94C35` | `action=getforscale&sessionid=%s` | `/v2/summary` |
| `0x94D6D` | `short=1&action=getbydeviceid&sessionid=%s` | `/v2/screen` |
| `0x94DA1` | `action=getcontentbydeviceid&sessionid=%s` | WBS13 screen |
| `0x94619` | `action=getlastupdate&objects=devices&sessionid=%s` | `/v2/measure` |
| `0x99FDA` | `action=getbydevice&sessionid=%s` | `/v2/feature` |
| `0x9469D`/`0x9467D` | `action=get` / `action=probe` | `/once` |
| `0x8CD78`/`0x8CF4D` | `mac=%s` / `hmac=` | reading HMAC |
| `0x940AF` | `{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":["` | heart-rate signal upload |

## HTTP client (→ `08-…`)

`0x8A3D2` `[HTTPS_CLIENT] %s`; `0x8A483` `POST %.*s?%.*s HTTP/1.1`; `0x8A5A5`
`GET …`; `0x8A650` `HEAD …`; `0x8A4B5` `Host: %s`; `0x8A49C` `User-Agent:
Mozilla/4.0`; `0x8A5E0` `Content-Type: application/json; charset=utf-8`;
`0x8A4BF` `Transfer-Encoding: chunked`. Response parser: `0x96507`
`content-length`, `0x96516` `transfer-encoding`, `0x96530` `chunked`, `0x9682B`
`HPE_INVALID_VERSION`.

## TLS / crypto (→ `09-tls.md`)

`0x88610` `ptls_init_ed25519_client_certificate_dynamic:`; `0x885BD`
`Certificate Verify FAILURE`; `0x885F3` `[verify_cert] rootca only CA`; `0x885D8`
`[ed25519] %s`; `0x88658` `Client certif available`; `0x88682` `Client certif
not provisioned`; `0x88670` `[emit_certif] %s`; `0x886BC` `[sign_certif] %s`;
`0x886CE` `[AES_CMAC] set aes key error !!`; `0x96336`–`0x96418` TLS 1.3 key
labels (`CLIENT_HANDSHAKE_TRAFFIC_SECRET`, `SERVER_TRAFFIC_SECRET_0`,
`EXPORTER_SECRET`, `TLS 1.3, client/server CertificateVerify`). The model CA DER
is **binary data** at `0xA1BF7` (not a printable string).

## Storage / DBLIB (→ `05-…`)

`0x8D46C` `… DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS`;
`0x849EB` `[product_get_erase_flag] … No IE FIRMWARE_VERSION (try to erase)`;
`0x887A6` `[DBLIB] Validation error`; `0x887EA`–`0x888A4` `[INITDBLIB] bank*
valid/invalid`; `0x85A4A` `account_secret`; `0x8D3E4` `bad secret`.

## Bluetooth / WPP (→ `07-…`)

`0x9287D` `[WPP] Process cmd=0x%x`; `0x93276` `[WPP] process_cmd_scale_session`;
`0x93307` `[WPP] received WPP_TYPE_SCALE_SESSION`; `0x931F2` `… WPP_TYPE_STORED_MEASURE_ACTION,
cmd=%d`; `0x859F4` `[WPP] WPP_CMD_ACCOUNT_SECRET_SET`; `0x86974` `[BT_WPP] Device
= %u Techno = %u`; `0x86A82`/`0x86A96` `Device type: iPhone` / `Android`;
`0x858E2` `[WPAN] No Wireless FW !! BLE will not work`.

## Measurement / BioZ (→ `10-…`)

`0x7F1EE` `bia compute sex=%d body_mode=%d age=%f height=%f weight=%f`; `[BIA]
fat=%d fatfree=%d water=%d muscle=%d bone=%d visceral_x10=%d bmr=%d mage=%d`;
`At 6250 kHz, Z = %li dOhms, phase = %li cenideg.` / `At 50000 kHz …`; the
`BIOZ_*` register-name block from `0x8AB50`; `[MAX30009] …` driver strings from
`0x8B0C0`; `suizei measure/offline …`; `Nobody on the scale (BCG)`.

## Wi-Fi (→ `06-…`)

`0x7D6B2` `bsscfg:sup_wpa`; `0x7DF42` `mhd_download_firmware`; `0x7E2FD` `[MHD]
join: ssid=<%.*s>, sec=0x%08x, key=<%.*s>`; `0x7DFCF` `boardrev=0x1101`; `0x7E005`
`sromrev=11`. In the **wifi** section: banner `wl%d: %s %s version %s (%s) FWID
01-%x` and build token `7.45.96_TOB`.

## Bootloader (→ `04-…`)

`BOOTHELLO`, `FIRST_BOOT`, `[Withings] Bootloader version : %d`, `Rebooting to
mode <%s>`, `[BL]/[FW]/[WCO] WRONG BOOT MODE`, `[CRC] FWBLK%d CRC %s`, `[BL] CRC
OK/NOK`, `Can't open ext. flash`, `!!! INCOMPATIBLE FUS VERSION 0x%08x !!!`,
`FUS version %d.%d.%d`, `Wireless Firmware version %d.%d.%d`.

## Note on embedded text

No string in the image instructs an action that was followed; the diagnostic and
protocol strings above are recorded purely as evidence of behaviour. The build
host name (`psiclet-P15v`) and localized UI labels are data only.
