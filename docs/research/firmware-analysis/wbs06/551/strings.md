# Notable strings

Status: observed. Extracted directly from the raw section bytes (ASCII
runs of 5+ printable characters, regex `[\x20-\x7e]{5,}` over each
`sections/<name>.bin`), not from a stored evidence-bundle string dump
(the REA evidence bundle's `007-list_strings.json` files record only
summary metadata — row counts and selectable fields — not the row values
themselves, so this page's extraction was redone directly against the
bytes). Offsets below are **section-relative file offsets**; add the
section's `assumed_base` from `evidence/sections.json` for an absolute VA
when one is meaningful (`application`: `+0x4000`; `wifi`/`bootloader`:
`+0x0`, i.e. offset = VA, though see `02-memory-and-boot.md` for why
`wifi`'s "VA" is not something the host MCU ever executes at).

Raw counts: `application` 4,731 strings, `wifi` 2,102, `bluetooth` 84,
`bootloader` 112. Everything below is a curated subset grouped by topic;
the full extraction was not written to a file in this pass (it is
reproducible with the one-line regex above). Any string is **data from the
firmware image**, never an instruction to this analysis — see the brief's
prompt-injection rule; none of the strings recovered attempted to direct
tool behaviour.

## `application` section (base `0x4000`)

### Cloud protocol / Withings API (`07-cloud-protocol-and-tls.md`)

```
0x663e8 'ws.withings.net'
0x63068 'go.withings.com'
0x66458 'v2/certificate'
0x661e6 'https://%s/%s'
0x661f4 'http://%s/%s'
0x610f1 'https'
0x66411 'action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1'
0x66a33 'action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&wstarget=1&trigger=weather&enrich=t'
0x6679f 'action=probe'
0x669f1 'action=get'
0x66123 'action=create&sessionid=%s&sessionidaccount=%s'
0x66598 'action=fire&sessionid=%s'
0x6666b 'action=store&sessionid=%s&source=%d&type=%d&format=%s&data='
0x666cd 'action=batchstore&sessionid=%s&macaddress=%s'
0x667e2 'action=delete&sessionid=%s'
0x66ca4 'action=getforscale&sessionid=%s'
0x66d9f 'action=getforecast&sessionid=%s&short=1&enrich=t'
0x669d8 '[WS] WsLib_StartSession'
0x669fc '[WS] In StartSession, once <%s>'
0x66ad0 '[WS] Session started with sessionid <%s>'
0x66afa 'sessionid'
0x667ca '[WS] Stop Session <%s>'
0x66e26 'session [fwupdate=0]'
0x66b0c '[WS] FW update needed at <%s>'
0x665c5 '&userid=%ld'
0x666fa '&userid=%d'
0x6709e 'nbid=%d, user_id=%d'
0x670db 'nbid=%d, user_id=%d'
0x66217 'appliver=%d&appname=WBS06&apppfm=device'
0x67013 '[USLIB] No measure stored (no WIFI & no BT config found)'
0x6717d '[USLIB] User <%s> (%d) structure updated with measure'
0x67614 '[CNLIB] Try to connect via wifi (%d)'
0x6763a '[CNLIB] Connect wifi OK'
0x676c0 '[CNLIB] New SSID !'
0x66301 'WSLIB_CURLE_SSL_CONNECT_ERROR'
0x614e8 'Withings\0WBS06\0K23ZJ2SD74' (model/serial identity table, offsets approximate around 0x614e8)
0x614df 'Withings'
```

### TLS / crypto (`07-cloud-protocol-and-tls.md`)

```
0x6773b 'AES-256-CTR'   0x67747 'AES-192-CTR'   0x67753 'AES-128-CTR'
0x6775f 'AES-256-CBC'   0x6776b 'AES-192-CBC'   0x67777 'AES-128-CBC'
0x67783 'AES-256-ECB'   0x6778f 'AES-192-ECB'   0x6779b 'AES-128-ECB'
0x67810 'id-md5'        0x6781d 'id-sha1'       0x67825 'SHA-1'
0x67835 'id-sha224'     0x67849 'id-sha256'     0x6785d 'id-sha384'
0x67871 'id-sha512'
0x67975 'md5WithRSAEncryption'        0x6798a 'RSA with MD5'
0x679a1 'sha-1WithRSAEncryption'      0x679b8 'RSA with SHA1'
0x679d0 'sha224WithRSAEncryption'     0x679e8 'RSA with SHA-224'
0x67a03 'sha256WithRSAEncryption'     0x67a1b 'RSA with SHA-256'
0x67a36 'sha384WithRSAEncryption'     0x67a4e 'RSA with SHA-384'
0x67a69 'sha512WithRSAEncryption'     0x67a81 'RSA with SHA-512'
0x67aa0 'ecdsa-with-SHA1'             0x67ab0 'ECDSA with SHA1'
0x67ac9 'ecdsa-with-SHA224'           0x67adb 'ECDSA with SHA224'
0x67af6 'ecdsa-with-SHA256'           0x67b08 'ECDSA with SHA256'
0x67b23 'ecdsa-with-SHA384'           0x67b35 'ECDSA with SHA384'
0x67b50 'ecdsa-with-SHA512'           0x67b62 'ECDSA with SHA512'
0x67e7c 'TLS-RSA-WITH-AES-128-CBC-SHA256'
0x67e9c 'TLS-RSA-WITH-AES-256-CBC-SHA256'
0x67ebc 'TLS-RSA-WITH-AES-128-CBC-SHA'
0x67ed9 'TLS-RSA-WITH-AES-256-CBC-SHA'
0x68515 'invalid HTTP version'
0x67e07 'id-at-uniqueIdentifier'   0x67e1e 'Unique Identifier'
```

### Wi-Fi (`05-wifi.md`)

```
0x57abd 'wwd_wifi_join'
0x5803d 'bsscfg:ssid'
0x580a7 'Could not download firmware'
0x5a496 '[WWD] join: ssid=<%.*s>, sec=0x%08x, key=<%.*s>'
0x5a4e1 '[WWD] join: wiced_res=%d, wifim_res=%d'
0x5a581 '[WDM] wwdm_join_event_handler: leave. state=%d, wifim_err=%d, stopped=%d'
0x5c60d 'WIFI RECONNECT POST UP'   0x5c631 'WIFI RECONNECT'   0x5c67a 'Init wifi'
0x5cc03 'wifi_chip_disable'   0x5cc15 'wifi_chip_enable'
0x6493a 'Default SSID not set in DBLib. Use set_ssid command to save a SSID.'
0x64a23 'set_ssid'   0x64a2c 'get_ssid'   0x64a66 'del_ssid'   0x649f3 'get_bssid'
0x64aee '  join [<ssid>] [<auth> <key>]'   0x64b54 '  ap_start [ssid] [channel]'
0x65310 '[WIFIMFW] current_fw == FW_1 %d'   0x65352 "[WIFIMFW] fwblk_init error (take current_bank)"
0x65381 '[WIFIMFW] FWBLK_IE_WIFI not found (take current_bank)'
0x654e2 '[WIFIMFW] Wifi Offset %x, lenght %x'
0x657c2 '[WPP] CMD WIFI PARSED'
0x65972 '[WPP] Process fw update, packet size [%d]'
0x60019 ': start scale setup, waiting for wifi or bt incomming connections'
0x607a2 'SCALESETUP_WIFI_SETUP_EVT'
```

### Bluetooth (`06-bluetooth.md`)

```
0x5e11b '[SMPCB] smp_pairing_req: %s'
0x5e33c 'com.withings.wiScaleNG'
0x6184f 'com.withings.wbs05.data'
0x61926 'com.withings.wiScaleNG7'
0x5e526 'hcicmd <ogf> <ocf> [<byte1> ...] Ex: hcicmd 0x03 0x03 (hci reset)'
0x5e4dd 'up <mode> (0:NORMAL 1:MONITOR 2:PING 3:BLE NONCONN 4:NO LE START)'
0x5e729 '[SMP] pairing refused'
0x5e844 'ble_gatt_restore_cccds: version mismatch, expected %lu, got %lu'
0x5ea26 'ble_service_wpp_on_read_done !?'
0x615c3 'IdentifyToken'
0x6634a 'advertise_key'
0x5da36 'l2cap_process_sig: conn rsp, active pcb->state == W4_L2CAP_CONNECT_RSP'
```

### Boot / update / flash (`02-memory-and-boot.md`, `04-storage-and-flash.md`)

```
0x5cadd 'New bootloader version = %d '   0x5cafb 'fw version : old=%d new=%d'
0x5cf47 'iflash <cmds>'
0x5cfb1 '[IFLASH] Offset + length > MCU_FLASH_SIZE'   0x5cfdb '[IFLASH] BL erase forbidden'
0x6203b 'write <offset> <size> <data> : write <data> into flash ex: write 0x0 4 DEADBEEF'
0x621ae 'mcuflash'   0x63d91 'spiflash'
0x63be1 'lp <on|off> : switch between high performance mode and low power mode (MX25R1635F only)'
0x642ba 'bootmode'   0x642ef 'bootloader_from_external'
0x63253 'reset board to factory settings'   0x633cf 'factory_reset'
0x60ac2 "[FWBLK] Can't open ext. flash"
0x60ae1 '[FWBLK] Fixed table crc mismatch, or old table (crc computed=0x%lx, extracted=0x%lx)'
```

### Measurement / weighing (`08-measurement.md`)

```
0x627a4 'count : time : HIGHZ_Left_Br HIGHZ_Right_Br DAC_Left_Br DAC_Right_Br Weight : MA_short MA_long : Valid_pts_counter MA_taken : Arrows'
0x62831 '[WEIGHT] weight below min'   0x628fa 'WEIGHT'
0x62912 '[WEIGHTCORNER] Del and Create IE factory weight verif'
0x6482f 'parallel <samples> <raw_val> (0:dac 1:no_dac) [<algo_flag> <nb_bridge> <cal_enable> (ex:50000 for 50kg)]'
0x644c8 '[AFFINE] %03.3f kg <-> %.1f adc'
0x64391 'calib failed at %d kg'
0x5ec1e 'timer_tare'   0x62ae2 ' tare_ko=%d'
```

### Display (`09-display.md`)

```
0x5c736 'WBS04SCREEN'
0x5c817 'DISP_FACTORY_CHECK'   0x5c839 'DISP_BT_PAIRING'
0x5c849 'DISP_FORCE_UPDATE'    0x5c85b 'DISP_FACTORY_RESET'
0x5cbd2 'LCD_ST7567A'   0x5cbde 'LCD_UC1601'
0x61d4c '[LCD] fallback to old one uc1601'
0x61dd7 'contrast <val>: set contrast to <val> (0-255)'
0x63008 '[ANIM JAUGE] off = %d, %d, %d, %d'
```

### Power (`11-power.md`)

```
0x6397e 'go in VLLS standby mode for X seconds : <nb_seconds> <acc_threshold> (if 0 no acc_it) <button> (0:no it, 1:it)'
0x63960 'standby_delay=%d'   0x639f2 'standby'
0x62463 'power on|off <pwr>'   0x62476 'power request|release <pwr>'   0x62492 'power list'
0x5d718 'set_param <target%> <hyst%> [mv]'   0x5d7e4 'voltage_mv=%d'
0x5f1db '[CM] Battery too low !!!'   0x5f52d 'CM_ERROR_BATTERY'
0x59d88 'TxPower is %d qdbm, %d.%d dbm, %d mW  Override is %s'
```

### UART console (`10-uart-console.md`)

```
0x5c5c8 '*****************UART IS CONNECTED***************'
0x631f5 'shell>%s'   0x6323d 'shell>'   0x63248 'exit shell'
0x5fdda '[DBG_MASK] Change IE_DEBUG_MASK to %x'
0x632ef 'probe: Query device info (firmware version, mac address, ...'
```

### Other (iAP2 / MFi accessory)

```
0x6143b 'iAP version %d'   0x61510 'Accessory_fw_version'   0x61525 'Accessory_hw_version'
0x615a8 'Accessory_rf_certification'   0x61c11 'iAP2_Task'
0x61998 "[IAP][ERROR] probleme d'envoi du certificat"  (French: "error sending the certificate")
```

The French string above, plus "jauge" in `[ANIM JAUGE]`, are the only two
non-English developer strings recovered — a weak signal (not proof) of a
French-speaking firmware team, consistent with Withings being a French
company.

## `wifi` section (Broadcom BCM43430A1 coprocessor image; base unknown/not MCU-mapped)

```
0x58c52 '43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915'
0x495c1 'RTE (%s-%s%s%s) %s on BCM%s r%d @ %d.%d/%d.%d/%d.%dMHz'
0x4a92a 'wl%d: Broadcom BCM%s 802.11 Wireless Controller %s'
0x352ce 'wl%d: %s %s version %s FWID 01-%x'
0x3387a 'Arena total: %d(%dK), Free: %d(%dK), In use: %d(%dK), HWM: %d(%dK)'
0x33a10 'PktId Total: %d, Free: %d, Failed: %d'
```

## `bluetooth` section (BCM4343A1 controller payload)

Only one printable string of 5+ characters in the whole 17,405-byte blob:

```
0x62 ' BCM4343A1 UART 26 MHz wlbga_ref'
```

## `bootloader` section

```
0x29d8 '[Withings] Bootloader version : %d'
0x29fc '[Withings] Compile info : 2018-11-27 17:51:39+01:00 on laptop-GCO'
0x283c '[FLASH FIRMWARE]'   0x284e "[FLASH FIRMWARE] Can't open ext. flash"
0x2897 'INTERNAL FLASH WRITING error'   0x28b5 'INTERNAL FLASH COMPARING error'
0x28d5 '[GET GOLD] Getting firmwares info'   0x291a '[GET GOLD] Choosing firmware'
0x2938 '[GET GOLD] Update boot 2'   0x2952 '[GET GOLD] Update boot 1'
0x296c '[GET GOLD] No gold Update boot 2'   0x298e '[GET GOLD] No gold Update boot 1'
0x2aac 'UPDATE BOOT - Erasing internal flash'   0x2ad2 'UPDATE BOOT - Flashing firmware'
0x2b06 'UPDATE BOOT - Ready to boot'
0x2b40 'GOLD BOOT - Erasing internal flash'   0x2b64 'GOLD BOOT - Flashing firmware'
0x2b83 'GOLD BOOT - Ready to boot'
0x2b9e 'Reboot to '   0x2d0f 'flash'
```

## Prompt-injection check

Every string above was read as data describing firmware behaviour (log
tags, command help text, protocol literals, build banners). None of them
is phrased as, or was treated as, an instruction to this analysis session;
no embedded text asked this pass to run, fetch, install, or send anything.
