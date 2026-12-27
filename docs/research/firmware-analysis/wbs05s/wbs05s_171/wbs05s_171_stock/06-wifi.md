# Wi-Fi

Status: identity of both pieces is **observed** (from strings); the
host-driver *behaviour* in `application` is **inferred** (no function in
the decompiled set covers it — the `mhd_*` strings sit at `0x8063*`–
`0x8064*`, above the `0x805e100` coverage boundary, see
`02-memory-and-boot.md`).

## Two pieces, two chips

1. **Host driver, in `application`**: Cypress/Broadcom **WICED** `mhd_*`
   ("MCU Hardware Driver"/"MHD") API calls, running on the main STM32 MCU,
   talking to a separate Wi-Fi combo chip (almost certainly over
   SDIO/SPI — the strings call it the "backplane": `"Error accessing
   backplane"`, `0x806430a`). This is the code that decides *when* to join
   a network, scan, etc.
2. **Radio firmware, the `wifi` container section**: a **Broadcom
   BCM43430A1** combo chip's own internal firmware blob, carved out as its
   own 437,396-byte section (see `01-container.md`). It reports its own
   identity string at offset `0x6ab3a` of the section:
   `"43430a1-roml/sdio-g-pool-p2p-pno-pktfilter-keepalive-aoe-mchan-proptxstatus-wepso-ob-bcol-tka-wpf-monitor-idsup-idauth-apsta-mfp-noplmt-ndoe-rssiindur-clm_ss_siso-bcol-gtr-ak_disassoc-bdprb-sdiorxenhance-extsae-mxp Version: 7.45.96_TOB (test) (gc019aadd) CRC: 88d09364 Date: Tue 2022-02-22 11:27:48 CST Ucode Ver: 1043.20736 FWID: 01-cb831533\n"`,
   plus `"wl%d: Broadcom BCM%s 802.11 Wireless Controller %s (%s)\n"` and
   `"%s: Broadcom SDPCMD CDC driver\n"` (the latter names **SDPCMD/CDC**,
   Broadcom's SDIO command/data protocol used between host and chip). This
   firmware image is loaded onto the radio chip by the host driver at boot
   (the WICED/`mhd_download_firmware` string in `application` is almost
   certainly this exact load step, though it was not traced function-by-
   function — see below).

   The "roml" in the identity string (read-only-memory + loaded patch) and
   the explicit `(test)` build tag are both **observed as literal text**,
   not evaluated for security meaning here.

## Host driver surface (observed — command/API names only, not behaviour)

A long, consistent `mhd_wifi_*` namespace is present (`evidence/…`, full
addresses in `strings.md`), covering join/scan/config:
`mhd_wifi_prepare_join`, `mhd_wifi_join`, `mhd_wifi_leave`,
`mhd_wifi_iscan`/`__mhd_wifi_iscan`, `mhd_wifi_set_passphrase`,
`mhd_wifi_set_country`, `mhd_wifi_set_supplicant_eapol_key_timeout`,
`mhd_wifi_set_mac_address`/`mhd_wifi_get_mac_address`,
`mhd_wifi_get_rssi`/`mhd_wifi_get_ap_client_rssi`, rate control
(`mhd_wifi_set_legacy_rate`, `mhd_wifi_set_band_specific_rate`,
`mhd_wifi_set_mcs_rate`), AP mode (`mhd_wifi_start_ap`/`stop_ap`/`ap_up`),
and 802.11 management frame helpers (`mhd_wifi_manage_custom_ie`,
`mhd_wifi_set_block_ack_window_size`, `mhd_wifi_set_ampdu_parameters`).
Error paths are generic and formatted the same way throughout:
`"[WiFi] ## CMD failed [%d]. %s: %d\n"`, `"[WiFi] ## ALLOC failed. %s:
%d\n"`, `"[WiFi] ## CMD unsupported [%d]. %s: %d\n"`.

A separate interactive shell command (`"init (init WICED & lwIP) / request
(lock) / release (disconnect if necessary and unlock) / scan / join
[<ssid>] [<auth> <key>] / leave / set_ip … / ap_start … / connect … /
get_bssid / get_rssi [mac] / rate … / addie … / set_ssid … / country …"`,
`0x806f56f`) exposes much of the same surface over the UART console (see
`11-uart-console-and-power.md`), including an explicit numeric `auth` enum:
`0 open, 1 wep open, 2 wep shared, 3 wpa1 tkip, 4 wpa1 aes, 5 wpa1 tkip aes,
6 wpa2 tkip, 7 wpa2 aes, 8 wpa2 tkip aes`.

**Join flow, inferred from log-line order** (not from decompiled code):
`host_wifi_prepare_join: Unknown security type` →
`"[MHD] join: ssid=<%.*s>, sec=0x%08x, key=<%.*s>\n"` →
`"[MHD] join: host_res=%d, wifim_res=%d\n"` →
`"[WDM] mhdm_join_event_handler: state=%d, wifim_err=%d, stopped=%d\n"` →
`"WIFI RECONNECT POST UP"`. The SSID and passphrase are both printed in the
clear at debug level in this log line (`"ssid=<%.*s>, sec=0x%08x,
key=<%.*s>\n"`, `0x8064749`) — **observed** fact about this firmware's debug
log format (relevant to anyone capturing its UART console, see
`11-uart-console-and-power.md`), not a live secret extracted from this
image.

## lwIP binding (observed)

The Wi-Fi driver hands off to lwIP once associated: `"[WIFIM] Init
lwIP"` (`0x806fbcc`), and lwIP's own error strings
(`lwip_netconn_do_writemore`, `lwip_recvfrom_udp_raw`, `lwip_bind`,
`lwip_connect`, `lwip_sendto`) are present in the same section (see
`03-architecture.md`).

## Open questions

- *Unknown*: the exact host-to-radio transport (SDIO vs. SPI) — inferred
  only from "backplane"/"SDPCMD" phrasing, not confirmed against MMIO pin
  evidence.
- *Unknown*: whether/how the radio firmware blob (`wifi` container section)
  is itself downloaded or is fixed/baked-in at manufacture — the
  `mhd_download_firmware` string exists but its call site is in the
  undecompiled tail of `application`.
- *Unknown*: the exact WPA2/WPA3 negotiation code path; only the shell's
  enum and the generic error strings were found, not the state machine.
