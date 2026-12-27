# Notable strings — `sct01_1401_stock`

All strings below are **data extracted from the image**, treated as data, never
as instructions. Pulled with `strings -n 5/6` from the carved section payloads
and cross-checked against `evidence/<section>/001-inspect_file_strings.json` and
`007-list_strings.json`. Addresses are not symbol-resolved (no symbol table); the
subsystem each string belongs to is given instead.

> Prompt-injection note: none of the embedded text is an instruction to this
> analysis. A few strings are imperative in tone (`Go To thermo.withings.com`,
> `please upgrade`); these are **device UI/log messages**, reproduced here as
> evidence only.

## Product identity (application)

- `SCT01`, `appname=SCT01`, `com.withings.sct01.config`
- `com.withings.Tempo`, `com.withings.TempoAlpha`
- `is_nokia_product %s`
- `Go To thermo.withings.com`, `[GUI] DISP_GO_TO_THERMO`
- `Thermo`, `action=getforthermo&sessionid=%s`

## Cloud protocol (application)

- `ws.withings.net`
- `[WS] In StartSession, once <%s>`, `[CM] Start Session Failed`
- `action=create&sessionid=%s&sessionidaccount=%s`
- `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=`
- `action=batchstore&sessionid=%s&macaddress=%s`
- `action=fire&sessionid=%s`, `action=delete&sessionid=%s`
- `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1`
- `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&enrich=t`
- `accountid`, `accountids`, `account_secret`, `sensor_id=%s`
- `GET %s HTTP/1.1`, `Host: %s`, `DNS response for wrong host name`,
  `HPE_INVALID_HOST`

## TLS / crypto (application)

- `handshake`, `ERROR : Certificate invalid`,
  `ERROR : Certificate permissions invalid`, `Bad authentication version`
- OID names: `ecdsa-with-SHA256`, `sha256WithRSAEncryption`, `id-sha256`
  (+ the SHA1/224/384/512 and MD2/4/5 variants)
- `AES-128-CBC`, `AES-128-CTR`, `AES-256-CBC` (and 192/ECB variants)

## Bluetooth — WPP / iAP2 (application)

- `bluetooth_wpp_init_cb`, `add wpp v3 RX/TX char (with CCCD)`,
  `ble_service_wpp_on_read_request`, `ble_service_wpp_on_read_done`
- `[BT_WPP] Ready/Not ready`, `Link up/down`, `Device = %d Techno = %d`,
  `Frame too long: %d`, `Iap init/failed/link up/link down`
- `iAP2_Task`, `[IAP] IAP Firmware Version : %i`, `iAP version %d`,
  `Accessory_rf_certification`, `[IAP][ERROR] probleme d'envoi du certificat`
- `[HCI] request rand. addr, but not supported !?`

## Wi-Fi / setup (application)

- `lwip_bind/connect/sendto`, `netconn_getaddr`
- `[DHD_RTOS] ERROR BT FW KO`, `broadcom wl`, `bcm4330_request/release`,
  `Read %x, instead of 0xFEEDBEAD from the WLAN chip`, `bcm ready`
- `/cgi-bin/probe`, `/cgi-bin/wifi_scan`, `/cgi-bin/wifi_connect`
- `{"status":0,"body":{"probe_reply":{"name":"%s","mac":"%s","mfg_id":%u,"bl_version":%u,"soft_version":%u}}}`
- `{"status":0,"body":{"wifi_ap_scan":[`
- `SCALESETUP_WIFI_SETUP_EVT`, `SCALESETUP_HTTPD_REQ_RCVD_EVT`
- `wpa2 aes`, `wpa1 tkip aes`, `wep shared`

## Temperature (application)

- `read_temp`, `[TPA] Body Temp : `, `[TPA] Body Temp (interpolation) : %d`,
  `[TPA] Body_max : %d`
- `Conversion coefficients (cubic regression)`, `lookup_table version used: %d`
- `Ambient: m = %.10f, ptat0 = %.10f`, `Temp_x1000 : %d, Val_x10: %d`,
  `Temprend time : %ld, tbody : %d`
- `calib init/compute/display/erase_all`, `Calib version : %d`

## Proximity / power (application)

- `iqs213_read/write`, `[IQS213] P: %d - V: %d`,
  `/!\ IQS213 INVALID PRODUCT NUMBER /!\`, `[IQS213] /!\ I2C Bus Error /!\`
- `bat_measure`, `[CM] Battery stored !`, `[CM] Battery too low !!`

## Storage / DBLIB (application)

- `curbank=-1, rom=0, bank1=1, bank2=2`, `fw_0/fw_1`, `dblib_0/1/2`, `raw_data`
- `[DBLIB_PORT] Can't open External Flash`, `COPYBANKTOBANK`, `ERASEBANK`,
  `Dblib corrupted`, `bank_recover_cnt`

## Bootloader section

- `[Withings] Bootloader version `,
  `[Withings] Compile date : Thu Mar 24 18:41:30 CET 2016 on clement-Precision-M2800`
- `FIRST BOOT`, `UPDATE BOOT 1/2`, `GOLD BOOT`, `NORMAL_BOOT`, `DEFAULT_BOOT`,
  `UPDATE BOOT - CRC failed / Erasing internal flash / Flashing firmware`
- `mfgid corrupted`, `mfgid write error`, `iqs213`, `tpa_ldo`, `bat_measure`

## Radio sections (vendor banners)

- wifi: `43430a1-roml/... Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19
  ... Ucode Ver: 1043.2079 FWID: 01-f3ac5915`, `Broadcom SDPCMD CDC driver`
- bluetooth: `BCM4343A1 UART 26 MHz wlbga_ref`, `BRCMcfgS`, `BRCMcfgD`

## High-entropy regions (candidate data, not confirmed secrets)

From `evidence/application/000-inspect_byte_entropy.json` (see `06-tls.md` for
SHA-256s): app section offsets `0x4e000` (1 KiB) and `0x50c00` (7 KiB),
classified "high", sitting just past the end of code (~`0x52000`). Identity
**unknown** (compressed assets / tables / possible DER trust store).
