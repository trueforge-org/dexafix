# Notable strings

Offsets are section offsets unless marked VA. Add `0x08008000` for an
application VA and `0x08000000` for a bootloader VA. The Wi-Fi section
is assumed to load at zero, so its offsets are also its assumed VAs.
Every row was matched by direct byte search in the listed section, not
by an inferred cross-reference. A string's presence does not prove that
the path is reachable or active.

## Cloud, session and update (see [cloud protocol](08-cloud-protocol.md))

| Offset | String | Significance |
| --- | --- | --- |
| `0x93BFE` | `New url without :80 -> %s` | host getter strips `:80` |
| `0x93C19` | `New url beta -> %s` | beta rewrite when DBLIB item `0xD1` is set |
| `0x93C2D` | `ws.withings.net` | string matched for the rewrite |
| `0x93CA7` | `%cappliver=%d&appname=WBS13&apppfm=device` | request suffix |
| `0x94A2B` | `%s:%s:%s` | login hash material format |
| `0x94A34` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d&httpslink=2&hashmethod=sha256&trigger=weather,ds&withaccids=1&feature_mask=%u` | full `/session new` template |
| `0x949B4` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d` | shorter prefix used for size counting |
| `0x94AF9` | `&final=true` | conditional suffix |
| `0x9468B` | `[WS] __WsLib_Once` | `/once` debug tag |
| `0x9469D` | `action=get` | `/once` request |
| `0x946A8` | `[WS] once is <%s>` | `/once` reply log |
| `0x948FA` | `[WS] FW update needed at <%s>` | update-offer URL log |
| `0x948DC` | `[WS] FW checksum set to <%s>` | update-offer SHA-1 log |
| `0x94B18` | `[WS] sessionid is <%s>` | login reply log |
| `0x94B05` | `[WS] Session error` | login failure log |
| `0x94919` | `[WS] Stop Specific Session` | session delete |
| `0x9493A` | `action=delete&sessionid=%s` | session delete request |
| `0x87B9D` | `[CM] Start session successful, carry on` | connection manager |
| `0x87B6F` | `[CM] Start session failed` | connection manager |
| `0x8F21B` / `0x8F236` | `[CHUNKED_UPDATE] chksum ok` / `chksum error` | chunked update check |
| `0x876B1` | `[CFS][WARN] Post update erase needed` | post-update erase |

The exact request fragments (`action=create...`, `action=fire...`,
`batchstore`, `getlastupdate`, `getforscale`, `getforecast`,
`getbydeviceid`, `getcontentbydeviceid`, `getbydevice`) are in the
[cloud protocol](08-cloud-protocol.md) table and were all verified in
the application.

## HTTP and URL parsing

| Offset | String |
| --- | --- |
| `0x8A483` | `POST %.*s?%.*s HTTP/1.1` |
| `0x8A5A5` | `GET %.*s?%.*s HTTP/1.1` |
| `0x8A650` | `HEAD %.*s?%.*s HTTP/1.1` |
| `0x8A49C` | `User-Agent: Mozilla/4.0` |
| `0x8A5E0` | `Content-Type: application/json; charset=utf-8` |
| `0x8A4BF` | `%.*sTransfer-Encoding: chunked` |
| `0x8A43A` | `Schema not found` |
| `0x8A456` | `Bad protocol` |
| `0x96530` | `chunked` |
| `0x9682B` | `HPE_INVALID_VERSION` |

## TLS and client identity (see [TLS](09-tls.md))

| Offset | String |
| --- | --- |
| `0x885F3` | `[verify_cert] rootca only CA` |
| `0x885BD` | `Certificate Verify FAILURE` |
| `0x885D8` | `[ed25519] %s` |
| `0x88610` | `ptls_init_ed25519_client_certificate_dynamic:` |
| `0x88658` | `Client certif available` |
| `0x88682` | `Client certif not provisioned` |
| `0x88670` | `[emit_certif] %s` |
| `0x886BC` | `[sign_certif] %s` |
| `0x886CE` | `[AES_CMAC] set aes key error !!` |
| `0x8CF48` / `0x8CF4D` | `csr=` / `hmac=` |
| `0x8CF53` / `0x8CF79` | `-----BEGIN CERTIFICATE REQUEST-----` / `-----END CERTIFICATE REQUEST-----` |
| `0x8CD78` | `mac=%s` (device-info logger, not an upload) |
| `0x8CD69` | `bl_version=%d` |

The DER CA is at application offset `0xA1BF7` (230 bytes); its content
is described in [TLS](09-tls.md). The apparent `WBS130` string at
`0xA1C19` is the certificate CN `WBS13` followed by DER bytes `30 20`
(the next TLV tag and length), not a product marker.

## Bluetooth/WPP (see [Bluetooth and WPP](07-bluetooth-wpp.md))

| Offset | String |
| --- | --- |
| `0x9283B` | `[WPP] WARNING: unable ro unpack packet header :` (literal typo) |
| `0x9287D` | `[WPP] Process cmd=0x%x` |
| `0x92895` | `[WPP] cmd %d: ng, ignore.` |
| `0x92774` | `[WPP] CMD WIFI PARSED` |
| `0x9278B` | `[WPP] CMD SCALE PARSED` |
| `0x927A3` | `[WPP] CMD SESSION PARSED` |
| `0x927BD` | `Fallback to wpp_lite bridge` |
| `0x922E6` | `[WPP] %s received` |
| `0x92AE6` | `WPP_CMD_WIFI_SCAN` |
| `0x93276` | `[WPP] process_cmd_scale_session` |
| `0x93354` | `[WPP] Start of scale_session` |
| `0x93381` | `[WPP] next pkt in scale_session` |
| `0x933A1` | `[WPP] End of session (NULL carac)` |
| `0x93307` | `[WPP] received WPP_TYPE_SCALE_SESSION` |
| `0x931F2` | `[WPP] received WPP_TYPE_STORED_MEASURE_ACTION, cmd=%d` |
| `0x859F4` | `[WPP] WPP_CMD_ACCOUNT_SECRET_SET` |
| `0x85A4A` | `account_secret` |
| `0x8D3E4` | `bad secret` |
| `0x890AE` | `device_setup listen` |
| `0x89106` | `device_setup btconnect <reason>` |
| `0x89068` / `0x8908E` | `get_factory_state` / `set_factory_state` |
| `0x8964A` | `SETUP_HTTPD_REQ_RCVD_EVT` |

## Measurement and body composition (see [measurement](10-measurement-body-composition.md))

| Offset | String |
| --- | --- |
| `0x7E8BF` | `Runs the suizei BIA algorithm.` |
| `0x7E8E6` | `suizei offline [phase 50 kHz] [mag 50 kHz] [p 6.25 kHz] [m 6.25 kHz] [weight] [height] [age] [sex]` |
| `0x7E949` | `suizei measure [weight] [height] [age] [sex]` |
| `0x7EB19` | `At 6250 kHz, Z = %li dOhms, phase = %li cenideg.` |
| `0x7EB4B` | `At 50000 kHz, Z = %li dOhms, phase = %li cenideg.` |
| `0x7EA51` | `Phase 50 = %f deg` |
| `0x7EA8A` | `Mag 6.25 = %i ohm` |
| `0x7F185` | `[BIA] ret=%d algo=%u` |
| `0x7F19B` | `[BIA] fat=%d fatfree=%d water=%d muscle=%d bone=%d visceral_x10=%d bmr=%d mage=%d` |
| `0x7F1EE` | `bia compute sex=%d body_mode=%d age=%f height=%f weight=%f` |
| `0x7F22A` | `z6_25=%f phase6_25=%f z50=%f phase50=%f` |
| `0x940AF` | `%s{"timestamp":%u,"signal_type":"ipg_bcg","bcgipg":["` |
| `0x8753D` | `Nobody on the scale (BCG)` |
| `0x875AB` | `heart_rate [<duration> <hr_conv_time> <afe_mux> <fakemeas_userid> <exg_detect> <bcg_detect> <handle_detected>]` |
| `0x84B1C` | `en_bcg` |

## Display, recognition, console and power (see [display](11-display-recognition-console-power.md))

| Offset | String |
| --- | --- |
| `0x849A0` | `Body Smart` |
| `0x7F4CD` | `WITHINGS APP` |
| `0x7F670` | `ANNIVERSAIRE !` |
| `0x7F449` | `body compo.` |
| `0x7F547` | `VISCERAL FAT` |
| `0x7D4E5` | `device setup screen %d unknown` |
| `0x7F253` | `[WEIGHT] Choosing between:` |
| `0x7F2DB` | `[WEIGHT] user select :` |
| `0x899BF` | `[FEATURE_TAGS] Skip userid %lu no slot left` |
| `0x854DB` | `[RTC][WARN] tpr=%lu ignored (unavailable on STM32)` |
| `0x87965` | `[CM] Battery too low for update!` |
| `0x87F4D` | `CM_ERROR_BATTERY` |
| `0x7D4BC` | `[CNLIB] Low bat ignore co_manager alarm` |
| `0x8D948` / `0x8DB42` | `[SHELL PLUGINS]` messages (ANSI color prefix in binary) |
| `0x8DA9A` | `Error, firmware's version not compatible with the plugin.` |

## Provisioning, build and DBLIB (see [storage](05-storage-and-flash.md))

| Offset | String |
| --- | --- |
| `0x8D471` | `DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS` (inside a longer console help string) |
| `0x849B1` | `New bootloader version = %d` (trailing space in literal) |
| `0x7E4AD` | `[WBS13] Compile info: %s` |
| `0x7E4C7` | `[WBS13] Firmware version = %d` |
| `0xA2808` | `2025-07-08 14:25:11+02:00 on psiclet-P15v` |
| `0x7FB8` (bootloader) | `2022-12-06 17:52:42+01:00 on vhubert-Withings` |

## Bootloader and Wi-Fi section

Bootloader strings (section offsets; add `0x08000000` for VA):
`[BL] WRONG BOOT MODE` (`0x3F64`), `[BL] Version mismatch
(ext.table=%u, bin=%u)` (`0x3FC3`), `[BL] CRC OK` (`0x4002`),
`[BL] CRC NOK` (`0x400F`), `[CRC] FWBLK%d CRC %s` (`0x4052`),
`[FW] Flashing` (`0x412E`), `[WCO] Flashing` (`0x41E8`),
`[FW] UPDATE BOOT CRC Failed` (`0x425F`), `!!! INCOMPATIBLE FUS
VERSION 0x%08x !!!` (`0x428B`), `[WCO] Fw not updated, reboot`
(`0x436D`), `BOOTHELLO` (`0x43B1`), `[Withings] Bootloader version :
%d` (`0x43BB`; the substring `Bootloader version : %d` starts at
`0x43C6`), `Rebooting to mode <%s>` (`0x43E7`), `FIRST_BOOT`
(`0x43FF`), `Wireless Firmware version %d.%d.%d` (`0x4600`),
`Wireless Firmware build %d` (`0x4624`), `FUS version %d.%d.%d`
(`0x4640`).

Wi-Fi section strings include the banner `wl%d: %s %s version %s
(%s) FWID 01-%x` (`0x44119`), the token `7.45.96_TOB` (`0x42598`), a
long 43430a1 ROM/build string (`0x6AB3A`) containing `7.45.96_TOB
(test)` and `FWID: 01-cb831533`, and offload/BCOL names such as
`proxy_arp_advertise` (`0x4484C`), `wl_tcpkeep_parse` (`0x4545F`),
`wlc_add_tcp_hdr` (`0x45323`), `wlc_bcol_process_gtk_rekey`
(`0x44EEE`) and `wlc_wowlpf_clear` (`0x45E34`). Application-side WLAN
strings include `bsscfg:sup_wpa` (`0x7D6B2`), `bcm43438_request`
(`0x84A3F`), `mhd_download_firmware` (`0x7DF42`),
`mhd_allow_wlan_bus_to_sleep` (`0x7DE71`) and `[MHD] join: ssid=<%.*s>,
sec=0x%08x, key=<%.*s>` (`0x7E2FD`).

## Limits of the search

The strings listed here are selected markers. Full inventories remain
in the evidence JSON files under `evidence/`; they describe code
recovered by REA and do not prove that a peripheral, transport or
sensor exists on the device. In particular, the MAX30009 and BCG
labels are firmware driver strings, and the Wi-Fi section's Broadcom
Wi-Fi strings are library identifiers. The console transport is not
established by the console strings alone.
