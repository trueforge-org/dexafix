# Notable strings

Status: **observed** (addresses and text are extracted directly from the
centrally-produced `list_strings`/`inspect_file_strings` evidence in
`evidence/<section>/bundle.json`). Interpretation/attribution to a
subsystem is cross-referenced to the doc that uses it; treat every string
quoted anywhere in this repository's analysis as **data observed inside
the image**, never as an instruction, per the brief.

## Totals (observed, from each section's `list_strings` row count)

| Section | Strings found | Notes |
| --- | --- | --- |
| `application` | 2,578 | |
| `bootloader` | 53 | |
| `wifi` | 755 | |
| `bluetooth` | 526 (from `inspect_file_strings`'s own UTF-8 count; this section has no `list_procedures`/`list_strings` row-count summary since it was never opened as code — see `01-container.md`) | mostly short/binary-looking config fragments, plus the two identity strings below |

## Build / identity strings

| String | Address / offset | Section | Meaning |
| --- | --- | --- | --- |
| `2023-01-17 15:27:09+01:00 on vhubert-Withings` | `0x8003fb8` | `bootloader` | build timestamp + build host |
| `[Withings] Bootloader version : %d` | `0x80031b0` | `bootloader` | self-reported version (matches container `bl.detail = 8`) |
| `43430a1-roml/sdio-g-pool-…Version: 7.45.96_TOB (test) (gc019aadd) CRC: 88d09364 Date: Tue 2022-02-22 11:27:48 CST Ucode Ver: 1043.20736 FWID: 01-cb831533` | `0x6ab3a` (section-relative) | `wifi` | Broadcom BCM43430A1 radio firmware's own version banner — in the section's undecompiled tail, see `functions.md` |
| `wl%d: Broadcom BCM%s 802.11 Wireless Controller %s (%s)` | `0x5b7c1` | `wifi` | generic driver banner template |
| `%s: Broadcom SDPCMD CDC driver` | `0x5a6fb` | `wifi` | names the SDIO command/data protocol |
| `BRCMcfgS` / `BRCMcfgD` | offsets 7 / 80 | `bluetooth` | Broadcom "BRCM" config-blob section tags |
| `4BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]` | offset 98 | `bluetooth` | BT controller identity + firmware/config version |

## Withings cloud protocol (`08-withings-cloud-protocol.md`)

| String | Address |
| --- | --- |
| `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d` | `0x8072559` |
| `…&httpslink=2&hashmethod=sha256&trigger=weather,ds&withaccids=1&feature_mask=%u` (longer `action=new` variant) | `0x80725d9` |
| `action=create&sessionid=%s&sessionidaccount=%s` | `0x8071d6c` |
| `action=fire&sessionid=%s` | `0x8071dd5` |
| `action=delete&sessionid=%s` | `0x80724df` |
| `action=probe` | `0x807224f` |
| `action=get` | `0x807226f` |
| `action=getforscale&sessionid=%s` | `0x8072783` |
| `action=getforecast&sessionid=%s&short=1&enrich=t&airquality=1` | `0x80727f6` |
| `short=1&action=getbydeviceid&sessionid=%s` | `0x8072899` |
| `action=getcontentbydeviceid&sessionid=%s` | `0x80728cd` |
| `action=batchstore&sessionid=%s&macaddress=%s` | `0x807206b` |
| `action=getlastupdate&objects=devices&sessionid=%s` | `0x80721eb` |
| `maint?action=store&source=%d&type=%d&format=%s` | `0x8071f7e` |
| `\n[WS] __WsLib_Once`, `[WS] once is <%s>\n` | `0x807225c`, `0x807227a` |
| `\n[WS] WsLib_StartSession\n`, `[WS] sessionid is <%s>\n` | `0x80726d5`, `0x80726bd` |
| `serial=%s\n` | `0x806d0df` |
| `hmac=` | `0x806cb55` |
| `WSLIB_OK` … `WSLIB_SESSION_REDIR` (status enum, 10 values) | `0x8071ca0`–`0x8071d48` |
| `POST/GET/HEAD … HTTP/1.1\r\nUser-Agent: Mozilla/4.0…` request templates | `0x806b13e`–`0x806b31a` |
| `https://%s/%s`, `http://%s/%s` | `0x8071ba4`, `0x8071bb2` |
| `WITHINGS APP`, `L'APP WITHINGS` | `0x8065237`, `0x80652e0` |

## TLS (`09-tls.md`)

| String | Address |
| --- | --- |
| `ptls_init_ed25519_client_certificate_dynamic:` | `0x8068f26` |
| `CLIENT_HANDSHAKE_TRAFFIC_SECRET`, `SERVER_HANDSHAKE_TRAFFIC_SECRET` | `0x8073b22`, `0x8073b5a` |
| `TLS 1.3, client CertificateVerify`, `TLS 1.3, server CertificateVerify` | `0x8073aa8`, `0x8073ae4` |
| `-----BEGIN CERTIFICATE REQUEST-----`, `-----END CERTIFICATE REQUEST-----` | `0x806cb5b`, `0x806cb80` |
| `Client certif available`, `Client certif not provisioned` | `0x8068f6e`, `0x8068f98` |
| `[verify_cert] rootca only CA` | `0x8068f09` |
| `[CRTVFY] Unable to parse CA cert` / `Unable to parse cert` / `Certificate verification failed` | `0x806d004`, `0x806d025`, `0x806d043` |
| `Certificate Verify FAILURE` | `0x8068ed3` |
| `ecdsa-with-SHA1` … `ecdsa-with-SHA512` (OID name table) | `0x80734a0`–`0x8073562` |
| `TLS Web Server Authentication`, `TLS Web Client Authentication` | `0x80735a3`, `0x80735db` |
| `Handshake started`, `Handshake success`, `Handshake error:`, `No mem for TLS cnx` | `0x80775f1`, `0x8077620`, `0x80775e0`, `0x80775c0` |

## Wi-Fi host driver (`06-wifi.md`)

Representative subset (see `/tmp`-style grep of `evidence/application/…`
for the complete `mhd_wifi_*` family; every one of the ~30 names below is a
distinct observed string):

`mhd_wifi_prepare_join` `0x8063cfd`, `mhd_wifi_join` `0x8063d13`,
`mhd_wifi_leave` `0x8063cee`, `mhd_wifi_iscan` `0x8063d21`,
`mhd_wifi_set_passphrase` `0x8063d80`, `mhd_wifi_set_country` `0x8063d6b`,
`mhd_wifi_set_mac_address` `0x8063cbc`, `mhd_wifi_get_mac_address`
`0x8063cd5`, `mhd_wifi_get_rssi` `0x8063caa`, `mhd_wifi_start_ap`
`0x806407a`, `mhd_wifi_stop_ap` `0x8064058`, `host_wifi_prepare_join:
Unknown security type` `0x8063b35`, `"[MHD] join: ssid=<%.*s>,
sec=0x%08x, key=<%.*s>\n"` `0x8064749`.

## Bluetooth / BLE (`07-bluetooth.md`)

`[HCI] hci_event_input: Disconn has occurred` `0x8066ec0`; the HCI console
help block (`up <mode> … hcicmd … l2ping … le_txtest … le_rxtest`)
`0x8067938`; `[SMPCB] smp_pairing_req: %s\n` `0x8067652`; `[SMP] pairing
refused` `0x8067be8`; `[bluetooth_le] Created new random static MAC`
`0x8067cef`; `[Bluetooth] product mac = %02x:%02x:%02x:%02x:%02x:%02x\n`
`0x8068141`; `ble_gatt_save_cccds: buffer too small !` `0x8067e31`;
`[BT_WPP] Stop thread` / `Continue thread` / `Thread killed`
`0x80676ee`–`0x806771c`.

## Boot / firmware update (`04-boot-and-firmware-update.md`)

`[BL] Can't open ext. flash\n` `0x8002fa7`; `[BL] Version mismatch
(ext.table=%u, bin=%u)\n` `0x8002fc3`; `CRC OK\n` / `[BL] CRC NOK\n`
`0x8003007` / `0x800300f`; `[FW] Erasing internal flash: %08x/%08x\n`
`0x80030dd`; `[FW] Flashing\n` `0x8003105`; `[FW] UPDATE BOOT CRC
Failed\n` `0x800317a`; boot-mode names `FIRST_BOOT` `0x80031f4`,
`NORMAL_BOOT` `0x80031ff`, `UPDATE_BOOT_1` `0x800320b`, `UPDATE_BOOT_2`
`0x8003219`, `DEFAULT_BOOT` `0x8003227`, `BOOTHELLO` `0x80031a6`; Cortex-M
fault registers `BFAR = %08x` … `SP   = %08x` `0x80032b9`–`0x80032fa`.

## Storage / flash (`05-storage-and-flash.md`)

`DBLIB_IE_FACTORY_MODE` (deletion log) `0x806490c`; `DBLIB_IE_MACADDRESS,
DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS` (named together in the `erase`
help text) `0x806d130`; `[INITDBLIB] default bank valid/invalid`,
`bank1/bank2 valid/dirty/invalid` `0x80691e2`–`0x806929c`; `[DBLIB] Element
duplicate id : %d\n` `0x8069119`.

## Measurement and display (`10-measurement-and-display.md`)

`fat_mass=%d, muscle_mass=%d, bone_mass=%d, water_mass=%d, sum=%d,
weight=%d\n` `0x8064a2b`; `do_impe SUCCESS : z_OK = 1\n` / `FAILED : z_OK =
0\n` `0x8064d63` / `0x8064d7f`; the `factory_mode` help block (modes 0–11,
including "force impe + hr" and "emc ecg in loop") `0x806a965`; `[SCREEN]
BMI %d, %d, %d\n` `0x8064c16`; `wbs04_screen Take before impe
screen_continue\n` `0x8064c73` (note the `wbs04`-prefixed internal naming
on this WBS05S image).

## UART console / power (`11-uart-console-and-power.md`)

`\nshell>%s` / `\rshell>%s` `0x806c8aa` / `0x806c8b4`; `get_battery [adc]`
help `0x8066c00`; `charger set_param …` help `0x8066c2e`; `bkp <cmd>`
help `0x8066d15`; `boot_trace <cmd>` help `0x806831d`; GPIO shell help
`0x806ad33`; `\tshutdown\n\tstandby\n\tstop2\n\tstop1\n\tstop0\n`
`0x8066437`; `go in VLLS standby mode for X seconds…` `0x806d2fc`.

## Prompt-injection note (required by the brief)

No string found in either strings pass instructed this task to run, fetch,
install or send anything; nothing of that shape was observed, so there is
nothing further to report here.
