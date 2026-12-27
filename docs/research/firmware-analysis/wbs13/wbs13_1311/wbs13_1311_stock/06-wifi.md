# 06 — Wi-Fi (WBS13 stock 1311)

Wi-Fi is split between the **application** (the host driver on the STM32) and the
**`wifi` section** (the firmware downloaded into the WLAN combo chip). Both are
Broadcom/Cypress WICED-lineage code.

## Host driver (in the application)

Observed strings and behaviour (application VAs, base `0x08008000`):

- **Driver control plane.** `IOVAR`/`IOCTL` wrappers (`Could not get buffer for
  IOVAR` / `IOCTL`, `Get ioctl_sleep semaphore timeout`), bss configuration
  (`bsscfg:ssid`, `bsscfg:sup_wpa`, `bsscfg:sup_wpa2_eapver`, `bsscfg:wpa_auth`,
  `bsscfg:sup_wpa_tmo`). `wl_bss_info_t has wrong version` guards the chip ABI.
- **Chip firmware download.** `mhd_download_firmware`, `Firmware downloaded`,
  the `[MHD]`/`[MKD] ASSERT` WICED host layers; `[MHD] join: ssid=<%.*s>,
  sec=0x%08x, key=<%.*s>`. On boot the STM32 pushes the `wifi` blob to the chip.
- **Association / security.** `Error: WPA/WPA2/WPA3 security Key length must be
  8~64 bytes`, `Error: SoftAP or Wi-Fi Direct group owner already up`, `Get
  wifi_join semaphore failed`, `failed to post AP link semaphore`. The scale can
  run as a **SoftAP** for setup (the `device_setup listen` / `SETUP_HTTPD_…`
  path) and as a station for normal sync. Security modes (console help): `4:
  wpa1 aes`, `5: wpa1 tkip aes`, `7: wpa2 aes`, `8: wpa2 tkip aes`.
- **Connection manager (`[CM]`).** Ties Wi-Fi to the cloud sync:
  `CM_ERROR_WIFI_JOIN_NOSSID`, `[CM] Get RSSI failed`, `[CM] Do connection get
  extras`, start/stop session (`CM_ERROR_WS_START_SESSION` /
  `…STOP_SESSION`), `CM_ERROR_BATTERY`.
- **Offload/power features** (WICED): TCP keep-alive and ARP offload
  (`wl_tcpkeep_*`, `wlc_add_ip_hdr`, `proxy_arp_advertise`), WoWL
  (`wlc_wowlpf_clear: clearing wake mode`), GTK rekey offload
  (`wlc_bcol_process_gtk_rekey`).

## WLAN chip firmware (the `wifi` section)

- **Identity.** 437,396 bytes, section CRC-32 `0x2abeec19`, no version word.
  Analysed as ARM Cortex Thumb (`armv7-m`, base `0x0`, reset `0x2258`) — the
  WLAN chip's internal core. Banner string `wl%d: %s %s version %s (%s) FWID
  01-%x` with build token **`7.45.96_TOB`** ("top of branch" test build) — the
  Broadcom WLAN `wlc` firmware family. Hundreds of `wlc_*` symbols
  (`wlc_module_register`, `wlc_wpa_sup_eapol`, `wlc_bcol_*`,
  `wlc_dump_aggfifo`). It also carries a tiny TCP/UDP/IP offload stack
  (`wlc_add_tcp_hdr`, `send RST to server`, `tcpka pkt from server …`).
- **Shared across models.** This `wifi` section is **byte-identical** to the one
  in the WBS05S image (same SHA-256
  `7287a09540c78713879d91f976b7b5f69b7202ce0eeac9432ecdd862eb56eca3`; the
  central run even reused the WBS05S decompile, see `evidence/wifi/copied-from.txt`).
  The WLAN firmware is a common Withings component, not WBS13-specific.
- **Decompile coverage.** 1,530 of 1,531 functions decompiled. The one failure
  (`FUN_000200E0`, non-contiguous, VA `0x200E0`) cannot be decompiled even at a
  400 MiB payload allowance: Ghidra's pcode generation runs away into an
  out-of-image address (`r0x008477F0`), a pathological control-flow case in this
  third-party blob rather than a size limit (see `README.md`). It is WLAN-chip
  code, not Withings/DexaFix logic, so the gap has no bearing on the protocol or
  TLS analysis.

Everything here is **observed** from strings; the exact chip part number and
driver provenance are **inferred** (Broadcom/Cypress combo) and **not proven**
from a part string.
