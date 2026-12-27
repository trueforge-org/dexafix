# Architecture — `sct01_1401_stock`

What the main application is built from, grounded in strings and the decompiled
inventory. All function names are `FUN_<addr>` — **there is no symbol table**
(every decompiled `.c` carries a `FUN_`/`entry` name only), so subsystem
attribution below comes from **strings**, not symbols. Marked **observed /
inferred / unknown**.

## Product identity (observed)

**SCT01 = the Withings / Nokia "Thermo" smart temporal thermometer**, internal
codename **"Tempo"**. Evidence (application strings, `strings.md`):

- `appname=SCT01`, `com.withings.sct01.config`, bare `SCT01`.
- `com.withings.Tempo`, `com.withings.TempoAlpha` (BLE/accessory identifiers).
- `Go To thermo.withings.com`, `[GUI] DISP_GO_TO_THERMO`,
  `action=getforthermo&sessionid=%s`.
- `is_nokia_product %s` (the Nokia-era branding toggle).
- A thermopile temperature pipeline: `read_temp`, `[TPA] Body Temp`,
  `Temprend time`, `calib pixel/ambient`, `Conversion coefficients (cubic
  regression)`.

This is **not a weighing scale**; it shares the Withings cloud container and
cloud protocol with the scales but measures **body temperature** via an
infrared thermopile array swept across the temporal artery. The firmware
version is **1401**.

## Task / RTOS structure (observed tasks, RTOS inferred)

Named execution contexts (observed strings):

- `MAINTASK` ( `------> ENTERING MAINTASK <-------` ) — top-level app loop.
- `AnimTask` — display animation.
- `iAP2_Task` — Apple MFi accessory protocol worker (`[iAP]`/`iAP2_Task`).
- A measurement task (`[GUI] Previous measure task not killed`, `[MAIN] Measure
  task success/failed`, `[GUI] Do Measure`).
- `WiFi Update thread` / `[MAIN] WIFI RECONNECT`.
- A BLE/WPP thread (`[BT_WPP] Continue thread` / `Stop thread` / `Thread killed`).

The RTOS itself is **unknown**: no `FreeRTOS`/`vTask`/`tskIDLE` marker string was
found. The task + queue + `malloc` vocabulary (`can't malloc %dB`, "queue set",
dedicated tasks) is consistent with a small preemptive RTOS but the specific
kernel is not identified (**inferred: task-based RTOS; identity unknown**).

## Libraries and components (observed)

| Component | Evidence (string) | Role |
| --- | --- | --- |
| **lwIP** TCP/IP stack | `lwip_bind`, `lwip_connect`, `lwip_sendto`, `netconn_getaddr` | IP networking over Wi-Fi |
| **Broadcom DHD** (Dongle Host Driver) | `[DHD_RTOS]`, `broadcom wl`, `Read %x, instead of 0xFEEDBEAD from the WLAN chip`, `bcm4330_request/release` | host-side driver for the WLAN chip |
| **Apple iAP2 / MFi** | `iAP2_Task`, `[IAP] IAP Firmware/Hardware Version`, `Accessory_rf_certification` | accessory link to iOS |
| **Withings WPP** | `[BT_WPP]`, `bluetooth_wpp_init_cb`, `add wpp v3 RX/TX char (with CCCD)` | Withings BLE wire protocol |
| **A TLS/x509 crypto library** | `handshake`, `ERROR : Certificate invalid`, OID strings (`ecdsa-with-SHA256`, `md5/sha1/...WithRSAEncryption`, `id-sha256`), AES mode names | HTTPS to the cloud (see `06-tls.md`) |
| **DBLIB** (Withings DB) | `dblib commands`, `DbLib_init`, `[DBLIB_PORT] ... External Flash` | record/measure store in external flash |
| **IQS213 driver** (Azoteq) | `iqs213_read/write`, `IQS213 INVALID PRODUCT NUMBER` | capacitive proximity/touch |
| **Thermopile (TPA) driver** | `[TPA]`, `calib pixel/ambient`, `tpa_ldo` | IR temperature sensor |
| **An HTTP server + client** | `[HTTPD]`, `/cgi-bin/...`, `GET %s HTTP/1.1`, `HTTP/1.0 %d` | Wi-Fi setup server + cloud client |

The TLS library is **not positively identified**; the OID/cipher string set is
generic (compatible with many stacks). No `mbedtls`/`wolfssl`/`openssl` banner
string was found. **Unknown**.

## Call-graph overview (inferred)

With no symbols, exact call structure is left to the per-function pseudocode
(`decompiled/application/functions/`). The high-level shape inferred from strings:

- `entry` (`0x172a4`) → C runtime → `MAINTASK`.
- `MAINTASK` drives a state machine across: device setup (`device_setup listen`,
  `SCALESETUP_*` events), measurement (`GUI DISP_MEASURE_*` → TPA read → cubic
  conversion → store in DBLIB), connectivity (`[CNLIB]` chooses Wi-Fi or BT),
  cloud sync (`[CM]`/`[WS]` session create/store/fire), and firmware update
  (`[CNLIB] Firmware uptodate` / `Could not download firmware`).
- Connectivity fans out to two radios: Wi-Fi (lwIP over the Broadcom DHD/WLAN
  chip) and BLE/iAP2/WPP (over the Broadcom BT controller).

## Coverage

See `functions.md` and `README.md`. Application: 2142 functions decompiled, 1
external thunk, 0 failed. Wifi (radio co-processor): 1411 decompiled, 1 failed.
Bootloader: 86 decompiled. Bluetooth: opaque blob, not decompiled (expected).
