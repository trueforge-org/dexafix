# Notable strings — `ws50_1721_stock`

All addresses are VAs (section `assumed_base` + file offset within the
section), **observed** from `evidence/<section>` (`inspect_file_strings`
for `application`, `bootloader`, `wifi` via their Ghidra sessions;
`bluetooth`'s strings come straight from `inspect_file_strings` on the raw
blob, with no address since it was never opened in Ghidra). Full raw counts:
`application` 1,856 strings (of which 8,260 printable runs were seen in the
earlier byte-scan view before the ≥4-char-ish string filter — see
`evidence/application/001-inspect_file_strings.json`'s `window`/`coverage`
fields for the exact counting rule), `bootloader` 59, `wifi` 410,
`bluetooth` 591. Only the strings judged notable for RE purposes are listed
below; this is a curated subset, not the full dump (the full dumps are
reproducible from the evidence JSON cited above and are not duplicated here
to keep this file readable).

## `application`

### Identity / build

| Address | String |
| --- | --- |
| `0x69000` | `Withings WS50` |
| `0x69ba7` | `Withings00` |
| `0x6b1b6` | `[Withings] Compile date : Thu Sep  7 15:13:25 CEST 2017 on gfa-laptop` |
| `0x715a2` | `Withings` |
| `0x715ab` | `com.withings.wbs02.config` |
| `0x71856` | `com.withings.wiScaleNG7` |
| `0x6f159` | `com.withings.wiScaleNG` |

### Cloud protocol (see `06-cloud-protocol.md` for full detail)

| Address | String |
| --- | --- |
| `0x79297` | `wbs02-ws.withings.net/cgi-bin` |
| `0x6f5ac` | `v2/certificate` |
| `0x6f5cb` | `sessionid` |
| `0x6f52e` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s&blindcode=%6.6d` |
| `0x6f648` | `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` |
| `0x6f6ed` | `action=deviceassociationrequest&sessionid=%s&macaddress=%s&ip=%d.%d.%d.%d` |
| `0x6f737` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` |
| `0x6f7f0` | `action=getforecast&sessionid=%s&short=1&enrich=t` |
| `0x6f891` | `https://%s/%s` |
| `0x6f8a9` | `action=create&sessionid=%s&sessionidaccount=%s` |
| `0x6fb10` | `action=delete&sessionid=%s` |
| `0x6fb97` | `action=store&sessionid=%s&source=%d&type=%d&data=` |
| `0x6fbe2` | `action=getforscale&sessionid=%s` |
| `0x6fc02` | `http://%s/%s` |
| `0x6fc93` | `action=probe` |
| `0x6fca9` | `action=storehf&sessionid=%s&measuregrps=` |
| `0x6fd26` | `action=batchstore&sessionid=%s&macaddress=%s` |
| `0x6fe29` | `  assoc_v2 <token>\n  session [fwupdate=0]\n  send_raw_data\n` |
| `0x6fe64` | `Start Session Failed` |
| `0x6f9f7` | `FW UPDATE URL %s\n` |
| `0x6f5f1` | `FW UPDATE URL INVALID` |
| `0x6c5cb` | `Get new rsa keys ....\n` |
| `0x6f6d4` | `[WITHINGS] swap rsa keys` |
| `0x6f7aa` | `[WSLIB] Load key failed` |
| `0x6fd74` | `Delete received keys. Wrong signature` |
| `0x6fc73` | `Withings UserAgent` |

### HTTP client/server, TLS (see `03-architecture.md`, `06-cloud-protocol.md`)

| Address | String |
| --- | --- |
| `0x6daba` | `[HTTPD] No document found for url <%s>, send 404\n` |
| `0x6db88` | `[HTTPD] http_parser_execute rc=%d\n` |
| `0x6dc95` | `HTTP/1.0 404 Not Found\r\n` |
| `0x6de28` | `HTTP/1.0 200 OK\r\n` |
| `0x77cb7` | `Host: %s%s%s:%hu\r\n` |
| `0x77d00` | `User-Agent:` |
| `0x77d4f` | `%s HTTP/%s\r\n%s%s%s%s%s%s%s%s%s%s%s` |
| `0x78078` | `http_proxy` |
| `0x6f585` | `[WS] Curl err <%d>\n` |
| `0x6f599` | `[WS] Curling <%s>\n` |
| `0x7862f` | `TLS-RSA-WITH-AES-128-CBC-SHA` |
| `0x7864c` | `TLS-RSA-WITH-AES-128-CBC-SHA256` |
| `0x7866c` | `TLS-RSA-WITH-AES-256-CBC-SHA256` |
| `0x7868c` | `TLS-RSA-WITH-AES-256-CBC-SHA` |
| `0x786a9` | `server finished` |
| `0x786b9` | `master secret` |
| `0x786c7` | `client finished` |
| `0x786d7` | `key expansion` |
| `0x78591` | `id-sha1` |
| `0x784e3` | `id-sha256` |

### Local setup HTTPD (device-side, not cloud)

| Address | String |
| --- | --- |
| `0x769b9` | `/cgi-bin/probe` |
| `0x76a58` | `/cgi-bin/wifi_scan` |
| `0x76b60` | `/cgi-bin/wifi_connect` |
| `0x76862` | `[WLAP] Run httpd\n` |
| `0x76acf` | `[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>\n` |

### Radio / DHD driver (see `05-radios.md`)

| Address | String |
| --- | --- |
| `0x6ee48` | `[DHD_RTOS] ERROR BT FW KO` |
| `0x7772f` | `[DHD_RTOS] current_fw == FW_2 %d\n` |
| `0x77751` | `[DHD_RTOS] FWBLK_IE_WIFI not found (take other_bank)` |
| `0x77786` | `[DHD_RTOS] Sched dpc full\n` |
| `0x6bea7` | `sdio_cmd53` |
| `0x6bf60` | `sdio_cmd52` |
| `0x6bfde` | `sdio_cmd53_dma` |

### RTOS / tasks

| Address | String |
| --- | --- |
| `0x68c57` | `\n ------> ENTERING MAINTASK <-------` |
| `0x6b18c` | `Stack overflow detection in %s\n` |
| `0x72222` | `AnimTask` |
| `0x728d5` | `ScreenTask` |
| `0x71614` | `[iAP] Fail to create TaskRx\n` |
| `0x71705` | `[iAP] Fail to create TaskTx\n` |
| `0x6cf61` | `[SCALE] Weight detector task created\n` |

### Display

| Address | String |
| --- | --- |
| `0x68d79` | `WS50SCREEN` |
| `0x7212b` | `[SCREEN] Init\n` |
| `0x721e2` | `[SCREEN] Start anim %p\n` |
| `0x721fa` | `ScaleSetupScreen: display screen id=%d\n` |
| `0x71c6a` | `[LCD SCROLL] SCROLLING TOO FAST, decreasing speed to 1 pxl scroll by ms` |
| `0x7462d` | `[LCD] be carefull, lcd_clear_block x + width args don't fit lcd size!!!` |

### Measurement / sensors

| Address | String |
| --- | --- |
| `0x74986` | `[MS5607] Failed to get ADC\n` |
| `0x749c2` | `[MS5607] Failed to get PROM_0\n` |
| `0x75b70` | `[CO2] GET MEASURE COUNT` |
| `0x6c56f` | `[CM] Fail to alloc user\n` |
| `0x6cead` | `nb_user %d\n` |
| `0x6d480` | `Erase all user settings...` |

### lwIP (third-party TCP/IP stack)

| Address | String |
| --- | --- |
| `0x69cf1` | `tcp_enqueue_flags: need either TCP_SYN or TCP_FIN in flags (programmer violates API)` |
| `0x6a374` | `pbuf_copy: target not big enough to hold source` |
| `0x6971c` | `lwip_sendto: invalid address` |

## `bootloader`

All 59 strings reproduced in `04-boot-and-update.md`'s tables (boot-mode
names, CRC-check phases, flash-error messages). Identity strings:

| Address | String |
| --- | --- |
| `0x28fb` | `[Withings] Bootloader version ` |
| `0x291a` | `[Withings] Compile date : Wed Aug 13 18:09:21 CEST 2014 on bbrac-Precision-M4600\n` |
| `0x2858`–`0x2892` | Calibration-slot names: `v_co2`, `v_50k`, `v_3_5`, `v_imp`, `osc_wifi`, `osc_32k`, `bat_measure`, `analog` |

## `wifi` (Broadcom BCM4330 WLAN blob, shared with `ws30_921_stock`)

| Address | String |
| --- | --- |
| `0x16ff6` | `wl%d: %s %s version %s FWID 01-%x\n` |
| `0x24fb4` | `wl%d: Broadcom BCM%04x 802.11 Wireless Controller %s\n` |
| `0x24fea` | `%s: Broadcom SDPCMD CDC driver\n` |
| `0x31126` | `4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC: d93cb1ab Date: Mon 2012-08-27 22:14:...` (truncated by the string-length limit) |

## `bluetooth` (Broadcom BCM4330 BT blob, shared with `ws30_921_stock`)

No per-string address (never opened in Ghidra — see `functions.md`). The one
clearly meaningful string among 591 (the rest are short/non-printable
pattern data, consistent with a compiled RF table):

| String |
| --- |
| `BCM4330B1 37.4 MHz Class 1.5 Mitsumi Module` |
