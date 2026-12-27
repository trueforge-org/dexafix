# Notable strings — `wbs05_1651_stock`

This page indexes the notable strings cited across this report's other pages, with their file
offset (within the carved section, from `strings -n <N> -t x sections/<section>.bin`) and the
page that discusses them. Every entry here is **observed**; the subsystem interpretation is in
the linked page, not repeated here. `evidence/<section>/001-inspect_file_strings.json` holds the
raw, tool-captured string-extraction evidence (a 64-row page per section); the fuller lists below
were read directly off the carved section files with `strings`, which is why some offsets are
given and others are not (not every string below was re-located byte-exactly in this pass — see
each one's note).

## `application.bin` (8483 strings total per the tool's extraction; curated subset below)

| String (abbreviated where long) | File offset | Section (this report) |
| --- | --- | --- |
| `[CRTVFY] Certificate verification failed` | `0x71a3f` | `08-tls.md` |
| `ws.withings.net` | `0x75c82` | `07-cloud-protocol.md` |
| `action=new&auth=%s&hash=%s&mfgid=...` (short form) | `0x760d6` | `07-cloud-protocol.md` |
| `action=new&auth=%s&hash=%s&mfgid=...&hashmethod=sha256...` (long form) | `0x76156` | `07-cloud-protocol.md` |
| `FW UPDATE URL %s` | `0x762a7` | `07-cloud-protocol.md`, `04-boot-and-update.md` |
| `NO FW UPDATE URL` | `0x762b9` | `07-cloud-protocol.md` |
| `EC key for ECDH`, `Generic EC key`, `ecdsa-with-SHA1/256` | not individually offset-located | `08-tls.md` |
| `-----BEGIN/END CERTIFICATE REQUEST-----` | not individually offset-located | `08-tls.md` |
| `Client certif not provisioned`, `Client keys not provisioned` | not individually offset-located | `08-tls.md` |
| `[WS] __WsLib_Once`, `[WS] once is <%s>`, `[WS] WsLib_StartSession`, `[WS] sessionid is <%s>` | not individually offset-located | `07-cloud-protocol.md` |
| `action=getforscale\|batchstore\|create\|delete\|fire\|getforecast&sessionid=%s...` (query-action family) | not individually offset-located | `07-cloud-protocol.md` |
| `[WS] Adding/Change in/No change in DBLIB_IE_USERS`, `[WS] %d user(s) parsed` | not individually offset-located | `07-cloud-protocol.md` |
| `WSLIB_OK` .. `WSLIB_WS_ERROR` (10-code error vocabulary) | not individually offset-located | `07-cloud-protocol.md` |
| `com.withings.wbs05.data`, `com.withings.wiScaleNG[7]` | not individually offset-located | `07-cloud-protocol.md` |
| `bcm43438_release`, `bcm43438_request` | not individually offset-located | `02-memory-and-boot.md`, `05-wifi.md` |
| `[WWD] join: wiced_res=%d, wifim_res=%d`, `Could not start WWD thread` | not individually offset-located | `03-architecture.md`, `05-wifi.md` |
| `lwip_bind/connect/sendto: invalid ...`, `tcpip_thread` | not individually offset-located | `03-architecture.md`, `05-wifi.md` |
| `[HTTPD] ...` (http_parser/HPE_* family) | not individually offset-located | `03-architecture.md` |
| `connect [ssid] [key] [<ip> <mask> <gw> <dns>]` | not individually offset-located | `05-wifi.md`, `11-uart-console.md` |
| `wpa1 aes`, `wpa1 tkip aes`, `wpa2 aes`, `wpa2 tkip aes` | not individually offset-located | `05-wifi.md` |
| `[LWBT] current_fw = FW0/FW1`, `FWBLK_IE_BT not found (take current_bank/other_bank)` | not individually offset-located | `06-bluetooth.md`, `04-boot-and-update.md` |
| `[BLE][GATT] ble_gatt_restore_cccds/save_cccds ...` | not individually offset-located | `06-bluetooth.md` |
| `[RFCOMM CB] rfcomm_disconnected`, `[SDP CB] Trying ... UUID`, `iAP2_Task` | not individually offset-located | `06-bluetooth.md` |
| `calib <Rcal> <u_in> ... <freq> ... <ampli>`, `measure <freq> ... <nb_average>`, `parallel <samples> ...` | not individually offset-located | `09-measurement.md`, `11-uart-console.md` |
| `fat_mass=%d, muscle_mass=%d, bone_mass=%d, hydration=%d, sum=%d, weight=%d` | not individually offset-located | `09-measurement.md` |
| `timestamp=%ld, nbid=%d, user_id=%d` | not individually offset-located | `09-measurement.md`, `10-display.md` |
| `LCD_ST7567A`, `LCD_UC1601`, `[SCREEN] AnimTask task created` | not individually offset-located | `10-display.md` |
| `*****UART IS CONNECTED*****`, `shell>`, `Connection Manager Shell Command` | not individually offset-located | `11-uart-console.md` |
| `Kinetis address 0x%x`, `Kinetis CRC 0x%x`, `Kinetis size 0x%x` | not individually offset-located | `02-memory-and-boot.md` |
| `pmc <MODE> <SEC>: switch in MODE mode during SEC`, `vlls`, `go in VLLS standby mode for X seconds ...` | not individually offset-located | `02-memory-and-boot.md`, `11-uart-console.md` |
| `charger set_param <target%> <hyst%> [mv]`, `get_battery [adc]`, `CM_ERROR_BATTERY` | not individually offset-located | `11-uart-console.md` |

Only the first six rows above had their exact file offset located (via `strings -n 6 -t x`,
recorded in `01-container.md`'s and `07-cloud-protocol.md`'s cross-checks); the remainder were
confirmed present (via `strings -n <N>` without `-t x`) but not individually byte-offset-located
in this pass — getting every one of the ~300 strings cited across this report to an exact offset
was not pursued further given the time budget; anyone continuing this work can re-run
`strings -n 4 -t x sections/application.bin | grep -F '<string>'` for any entry above.

## `wifi.bin` (4609 strings total; curated subset)

| String | Note |
| --- | --- |
| `Broadcom-0.0` | `05-wifi.md` |
| `RTE (%s-%s%s%s) %s on BCM%s r%d @ ...MHz` | `05-wifi.md` — Broadcom build/revision banner |
| `%s: Broadcom SDPCMD CDC driver` | `05-wifi.md` |
| `wl%d: Broadcom BCM%s 802.11 Wireless Controller %s` | `05-wifi.md` |

No AT-command, URL, or credential-shaped strings were found in `wifi.bin` (checked).

## `bluetooth.bin` (367 strings total; not code — see `06-bluetooth.md`)

| String | Offset | Note |
| --- | --- | --- |
| `BRCMcfgS` | `0x7` | `06-bluetooth.md` |
| `BRCMcfgD` | `0x50` | `06-bluetooth.md` |
| `0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119` | `0x62` | `06-bluetooth.md` — chip identity, bus, crystal, BT version, Withings module name/revision |

## `bootloader.bin` (175 strings total; curated subset)

| String | Note |
| --- | --- |
| `[Withings] Compile info : 2018-11-27 17:43:29+01:00 on laptop-GCO` | `02-memory-and-boot.md` — build timestamp |
| `[Withings] Bootloader version : %d` | `02-memory-and-boot.md` |
| `BOOTHELLO`, `******** FIRST BOOT ********` | `04-boot-and-update.md` |
| `UPDATE_BOOT_1`, `UPDATE_BOOT_2`, `GOLD_BOOT`, `NORMAL_BOOT`, `DEFAULT_BOOT`, `Unknown mode` | `04-boot-and-update.md` |
| `[CRC] FWBLK%d CRC %s`, `[CRC] EXTERNAL FW1/FW2 CHECKING`, `[CRC] INTERNAL FW CHECKING` | `04-boot-and-update.md` |
| `mfgid corrupted`, `mfgid write error` | `04-boot-and-update.md` |
| `[Hard fault handler: %p]`, `BFAR = %08x`, `CFSR = %08x`, `HFSR = %08x`, `DFSR = %08x`, `AFSR = %08x` | `02-memory-and-boot.md` — fault-handler register dump |

## Credentials / keys — explicitly checked, none found to record

Per the brief's rule ("record only kind, offset, and a SHA-256 of the bytes — never the value"),
this pass looked for embedded private keys, certificates, or fixed credentials (PEM/DER headers,
long hex/base64 runs near the "Client certif/keys not provisioned" strings in `08-tls.md`) and
did **not** locate a parseable embedded certificate or private key blob to report by offset/hash.
This is reported as **unknown/not found**, not as a confirmed absence — a byte-level scan for DER
`30 82` SEQUENCE headers or PEM markers distinct from the CSR template string was not exhaustively
performed across all four sections.
