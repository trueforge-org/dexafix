# 03 — Architecture overview (ws50_1521_stock)

Symbol-less image (Ghidra named every function `FUN_<addr>`), so component
identity is established from **strings** (cited as `application.bin` file
offsets; load address = `0x4000 + offset`) and from the container/vector
evidence. Each item is marked observed / inferred / unknown.

## Build identity — observed

- `[Withings] Compile date : Mon Mar  9 16:00:49 CET 2015 on bbrac-Precision-M4600`
  (off `0x65924`) — the application was built **2015-03-09**.
- `Withings WS50` (`0x59e3d`), `WS50SCREEN` (`0x59bd6`),
  `com.withings.wbs02.config` (`0x5ed5c`), `com.withings.wiScaleNG` /
  `wiScaleNG7` (`0x5efd8`/`0x5f009`) — product WS-50 / WBS02; internal project
  name "wiScaleNG".
- Firmware version **1521** (container, `01-container.md`).

## System software stack — observed/inferred

| Layer | Evidence (application.bin offsets) | Confidence |
| --- | --- | --- |
| **RTOS / multitasking** | task/thread strings: `------> ENTERING MAINTASK <-------` (`0x59b2f`), `ScreenTask` (`0x6171a`), `[SCALE] Weight detector task created` (`0x5a457`), `wpp_thread` (`0x5ca8e`), `lwbtThread` (`0x5cf0a`), `event thread` (`0x5a0b0`), `[iAP] Failed to create mutex` (`0x5ede8`) | observed (preemptive RTOS with named tasks, mutexes, event queues); exact RTOS **unknown** |
| **TCP/IP** | **lwIP**: `netconn_gethostbyname: invalid name` (`0x661dc`), `netconn_recv` (`0x5bdfc`), `DNS response for wrong host name` (`0x66282`), `[DHCPD] create thread error` (`0x5c21e`) | observed (lwIP netconn + DHCP server) |
| **HTTP** | server `[HTTPD] …` (many, `0x5baf1`+), `http_parser_execute` (`0x5bbac`), client `%s HTTP/%s` (`0x67a7a`), `http_proxy` (`0x67d2d`) | observed (both an HTTP server for setup and an HTTP client for cloud) |
| **Bluetooth** | **lwbt** (lwIP Bluetooth, Classic): `lwbtThread` (`0x5cf0a`), `l2cap_process_sig` (`0x5cd28`), `[LWBT] l = %d, iap = %d, fsm = %d` | observed (software BT-Classic stack on the MCU) |
| **Apple iAP / MFi** | `Wireless iAP`, `[BT_WPP] Iap link up/down`, `[iAP] Fail to Send2iPhone (%d too large)` | observed (Apple accessory protocol over BT Classic) |
| **Wi-Fi driver** | **Broadcom DHD**: `[DHD_RTOS] current_fw == FW_1/FW_2` (`0x650e2`/`0x64fe8`), `[DHD_RTOS] ERROR BT FW KO` (`0x5cfb0`), `boardrev=0x11` (`0x64b71`), `sromrev=3` (`0x64c9d`) | observed (Broadcom Dongle-Host-Driver controls the BCM4330) |
| **Settings store** | **DbLib** dual-bank in flash: `[INITDBLIB] Copying Bank2 on Bank1` (`0x5e326`), `bank1/bank2 valid` (`0x5e30e`/`0x5e27e`), `Erasing DbLib 1 and DbLib 2` (`0x59c71`) | observed |
| **Crypto** | **MD5** (sine const `0xd76aa478` at app off `0x41324`; init `0x67452301` at `0x24cf0`,`0x40f78`); **SHA-1** (K `0x5a827999` at `0x24300`); **no SHA-256** (const `0x6a09e667` absent) | observed |
| **Debug shell** | UART console: `*****************UART IS CONNECTED***************` (`0x59acf`), `shell>` (`0x5ac53`), `read/write <addr>` (`0x5ae88`/`0x5ae9d`) | observed |
| **Display** | segment/LCD: `[LCD] evt thread failed` (`0x5a074`), `ScreenTask`, `weight_kg[%d]=%d.%.3d` (`0x5b80b`), backlight test (`0x622df`) | observed |
| **Measurement** | load cell + bioimpedance: `[AFFINE] %03.3f kg <-> %.1f adc` (`0x5e96e`), `measures_left_z`/`measures_right_z`/`measures_*_dac` (`0x5b701`+), `weight[0]` (`0x5e883`) | observed |

## Radio co-processor — observed

The `wifi` and `bluetooth` container sections are the **Broadcom BCM4330**
combo-chip images, not MCU code. The wifi image string
`4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104 CRC: d93cb1ab Date:
Mon 2012-08-27 … FWID 01-99870f48` and `Broadcom BCM%04x 802.11 Wireless
Controller` identify a BCM4330 rev b2 WLAN firmware (SDIO). The DHD strings in
the application load these over SDIO at boot. Both sections are byte-identical
to `ws30_921_stock` (`evidence/wifi/copied-from.txt`,
`evidence/bluetooth/copied-from.txt`) and to the WBS02 recipe resources — the
radio images are shared across WS-30/WS-50 and across WS-50 firmware versions.
See `06-radio-and-bootloader.md`.

## Call-graph overview — inferred

No whole-program call graph was exported. From string anchors (literal-pool
references located inside Ghidra function bodies; see `functions.md`), the
major application clusters are:

- **WPP / Bluetooth dispatch** around `0x10c7c .. 0x113e0` (functions
  `FUN_00010c7c`, `FUN_00010ea4`, `FUN_000110b4`).
- **Cloud / owner protocol** around `0x190e8 .. 0x1b4f7` (`FUN_00019d34`
  URL build, `FUN_0001aac0` measuregrps JSON, `FUN_0001b104`/`FUN_0001b344`
  action builders & login).
- **Measurement** around `0x1e6b0` (`FUN_0001e6b0`).
- **Device identity** around `0x18060` (`FUN_00018060`, "Device key").

These are **inferred** anchor points, not verified full call paths.
