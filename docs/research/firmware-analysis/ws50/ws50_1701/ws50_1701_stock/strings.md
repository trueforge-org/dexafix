# WS-50 (WBS02) firmware 1701 — notable strings

Source: `strings -a -n4/5/6 sections/application.bin` and
`sections/bluetooth.bin` (this pass), cross-checked against the central
run's `evidence/application/001-inspect_file_strings.json` (8,266 strings
total over the whole `application` section; that evidence file's own stored
sample is truncated to 64 entries even though its `string_count` metadata
says 8,266 — a storage-size limit of the evidence capture, not a finding
about the image) and `evidence/application/007-list_strings.json`
(summary-only, 0 items in its own stored sample). All strings below were
re-extracted directly from `sections/application.bin` in this pass for
completeness beyond the 64-item sample.

**Address convention**: this page gives **file offsets within
`sections/application.bin`**; to get the load address, add the confirmed
base `0x4000` (`02-memory-and-boot.md`). A handful of anchor strings have
both given explicitly.

Full list is not reproduced (~2,000+ printable strings ≥4 chars in
`application` alone by direct count); this page lists the strings that
ground a claim made in `01-container.md` through `07-display-measurement-
console.md`, grouped the same way.

## Model / version identity

- `"WS50SCREEN"` — direct model confirmation (`07-display-measurement-
  console.md`).
- version word `1701` — not a string, but the container header's `u32` at
  file offset `0x08` and the application section's `detail` field
  (`01-container.md`).

## Cloud host and protocol

- `"wbs02-ws.withings.net/cgi-bin"` — offset `0x75353`, load `0x79353`.
- `"/cgi-bin/probe"`, `"/cgi-bin/wifi_connect"`, `"/cgi-bin/wifi_scan"`.
- `"http://%s/%s"`, `"https://%s/%s"`, `"%s://%s%s%s:%hu%s%s%s"`,
  `"ftp:///%s/%s/%s"`-shaped format, `"Host: %s%s%s"`,
  `"Host: %s%s%s:%hu"`.
- Full HTTP header-name set: `Accept:`, `Accept-Encoding:`,
  `Content-Length:`, `Content-Range:`, `Content-Type:`, `Expect:`,
  `Proxy-Connection:`, `Range:`, `Referer:`, `Transfer-Encoding:`,
  `If-Modified-Since:`, `If-Unmodified-Since:`, `Last-Modified:`, plus
  `"100 Continue"`, `"chunked"`.
- `action=…` templates (full text and interpretation in
  `04-network-and-login.md`): `get&mac_address=%s&service=%s&challenge=%s
  &method=sha&keyonly=1`; `new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&
  batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t`;
  `create&sessionid=%s&sessionidaccount=%s`; `delete&sessionid=%s`;
  `deviceassociationenquiry&sessionid=%s&macaddress=%s[&blindcode=%6.6d]`;
  `deviceassociationrequest&sessionid=%s&macaddress=%s[&ip=%d.%d.%d.%d]`;
  `getforscale&sessionid=%s`; `getforecast&sessionid=%s&short=1[&enrich=t]`;
  `storehf&sessionid=%s&measuregrps=`; `store&sessionid=%s&source=%d&
  type=%d&data=`; `batchstore&sessionid=%s&macaddress=%s`; `probe`.
- `"agt"` then `"once"` — offset `0x6b83a`, load `0x6f83a` (two adjacent
  null-terminated strings; `04-network-and-login.md`'s nonce discussion).
- `"sessionid"` — offset `0x6b5fd`, load `0x6f5fd`.
- `"id-md5"` and the surrounding OID table (`id-md2`, `id-md4`, `id-sha1`,
  `id-sha224`, `SHA-384`, `id-sha512`, `MD2`) — offset `0x74611`, load
  `0x78611`; a crypto-library OID name table, **not** a login-hash label
  (`03-architecture.md`, `04-network-and-login.md`).

## Wi-Fi

- `"4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC:
  d93cb1ab Date: Mon 2012-08-27 22:14:27 PDT FWID 01-99870f48"` — in
  `sections/wifi.bin` (Broadcom BCM4330 firmware build banner).
  `"%s: Broadcom SDPCMD CDC driver"`, `"wl%d: Broadcom BCM%04x 802.11
  Wireless Controller %s"`, `"wl%d: %s %s version %s FWID 01-%x"`.
- `application`-side Wi-Fi strings: `"[DHD] Joining a specific SSID"`,
  `"[DHD] Searching a specific SSID"`, `"[DHD] AP BSSID: …"`,
  `"[DHD] failed to get AP BSSID"`, `"[DHD] failed to init wifi, rc=%d"`,
  `"[DHD_RTOS] ERROR WIFI FW KO"`, `"[CNLIB] Connect wifi OK"`,
  `"[CNLIB] Try to connect via wifi (%d)"`, `"[CNLIB] New SSID !"`,
  `"[CNLIB] Firmware uptodate"`, `"Default SSID not set in DBLib. Use
  set_ssid command to save a SSID."`, `"Bad SSID len"`,
  `"Ssid no set, do not connect to AP"`, `"Join SSID %s with
  authentication %d"`, `'%swifi_address=0x%08X'`, `'%swifi_size=0x%08X'`,
  wpa auth-type strings (`wpa1 tkip`, `wpa1 aes`, `wpa1 tkip aes`,
  `wpa2 tkip`, `wpa2 aes`, `wpa2 tkip aes`), `sup_wpa`, `sup_wpa2_eapver`,
  `'%s{"ssid":"%s","rssi":%d,"auth_flags":%u}'`,
  `'{"status":0,"body":{"wifi_ap_scan":['`,
  `"[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>"`,
  `"[WIFICON] missing ssid/assoc_token"`.
- Wi-Fi firmware-update strings: `"update_state: check external flash
  firmware block status"`, `"Erase firmware section"`,
  `"[DHD_RTOS] Firmware block %x : CORRUPTED"`,
  `"[DHD_RTOS] Firmware block %x : OK"`, `"[DHD_RTOS] wifi_crc_1: %d"`,
  `"[DHD_RTOS] wifi_crc_2: %d"`, `"[DHD_RTOS] Wifi Offset %x, length %x"`,
  `"[DHD_RTOS] FWBLK_IE_WIFI not found (take current_bank)"`,
  `"(take other_bank)"`.

## Bluetooth / HCI console

- `hcicmd`, `"hcicmd <ogf> <ocf> [<byte1> …] Ex: hcicmd 0x03 0x03 (hci
  reset)"`, `hcicmd2`, `"hcicmd2 <opcode> [<byte1> …]"`,
  `"Send HCI cmd ogf=%x ocf=%x (%d bytes of data)"`,
  `"Send HCI cmd opcode=%x (%d bytes of data)"`,
  `"monitor cmd complete: %02x %04x"`, `CmdResp4bError`, `CmdResp6Error`.
- `BT_UP_SCREEN_EVT`, `SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_DONE_EVT`, `SCALESETUP_WIFI_SETUP_EVT`.
- `sections/bluetooth.bin` itself: **no strings ≥4 printable characters
  found** (checked directly in this pass) — opaque radio blob.

## Bootloader / update

- `"BOOTHELLO"`, `"DEFAULT_BOOT"`, `"Blank/corrupted area"`,
  `"Cannot open flash"`.
- `"[CRC INTERNAL FW CHECKING]"`, `"[CRC EXTERNAL FW1 CHECKING]"`,
  `"[CRC EXTERNAL FW2 CHECKING]"`, `"[CRC EXTERNAL FW CHECKING]
  unsupported"`, `"CRC 1 mismatch (smallest fw)"`, `"CRC 1 Ok (smallest
  fw)"`, `"CRC 2 mismatch (biggset fw)"` (sic), `"CRC 2 OK (biggest
  firmware)"`, `"CRC Mismatch !"`, `"CRC Ok"`, `"CRC not calculated, no
  external CRC !"`.

## Measurement / display / console

- `"[AFFINE] %03.3f kg <-> %.1f adc"`, `"fat (%)"`, `detect_weight`,
  `bridge_weight`, `"raw_weight <time> (s)"`,
  `get_adc_hr_weight_raw_value`, `hr_weight=%d`, `min_hr_res_weight=%d`,
  `max_hr_res_weight=%d`, `mean_hr_res_weight=%d`, `first_weight_adc=%d`,
  `"adc max = %d - measures_left_z = %d.%.3d - measures_right_z = %d.%.3d
  - weight[0] = %d"`, `"[SCALE] Fail to create weight detector task"`,
  `"[SCALE] Weight detector task created"`, `"[SCALE] Weight detector task
  exit"`, `"parallel <samples> <raw_val> (0:dac 1:no_dac) [<algo_flag>
  <nb_bridge> <cal_enable> (ex:50000 for 50kg)]"`.
- `"	init : initialize the lcd system"`, `"lcd: Display test pictures in
  the LCD Display"`, `"[LCD] evt thread failed"`, two `[LCD]` size
  warnings, `"	img <w> <h> <raw.....>: display raw image"`, `ScreenTask`,
  `AnimTask`, `"[SCREEN] Init"`, `"[SCREEN] Start anim %p"`,
  `"[SCREEN] Stop anim"`, `"[ANIM JAUGE] off = %d, %d, %d, %d"`,
  `"weight             : display weight screen"`, `"setup <id> [<msg>]:
  display wifi setup screen <id>"`, `"ScaleSetupScreen: display screen
  id=%d"`, `"test board screen"`, `"start endsetup screen timer (%u ms)"`,
  `"[LCD SCROLL] SCROLLING TOO FAST, decreasing speed to 1 pxl scroll by
  ms"`.
- `"nb_user %d"`, `"[CM] Fail to alloc user"`.
- `buttonCO2`, `buttonP`, `buttonW`, `"CO2 BUTTON"`, `"P BUTTON"`,
  `"NO BUTTON PRESSED"`.
- Shell/console: `"[Ashell>%s"`, `"back to shell"`, `"exit shell"`,
  `SHELL`, `rs232_init_dma`, `"Enable/disable debug traces"`,
  `"dump <offset> <size>: display flash content
  (DBLIB_START_DEFAULT_INTERNAL_1 = 0x7E000 and DBLIB_BANK_SIZE_INTERNAL_1
  = 0x1000)"`, `get_battery`, `"get_battery: get battery level"`,
  `"Battery level not found"`, `"ioctl <cmd> <set/get> [buf]"`,
  `sd_dma`, `sdio_cmd52`, `sdio_cmd53`, `sdio_cmd53_dma`,
  `"[SDIO] SDIO_DMA_ERROR_INT"`, `"device_setup listen"`, `"session
  [fwupdate=0]"`.
- HTTP-stack internal logs (not cloud-protocol specific):
  `"[HTTPD] handle_message_complete_callback: Keep alive"`,
  `"… Kill connection"`, `"invalid socket state for {err,recv,sent}
  callback"`.
- `"<reason>: user_request=0x01, device_request=0x02, firmware_update=0x03"`
  — an enum/doc-comment-looking string naming the three reasons a
  reboot/action can be triggered.

## Entropy anomaly (no string content)

- `evidence/application/000-inspect_byte_entropy.json` flags one
  high-entropy 7,168-byte run at file offset `0x62000` (load `0x66000`)
  inside `application` — no strings were found inside that run; consistent
  with compressed data, a key/cert blob, or a compiled binary table rather
  than text (`01-container.md`). **Unknown** content.
