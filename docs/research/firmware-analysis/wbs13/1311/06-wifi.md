# Wi-Fi

Wi-Fi is split between host code in the application and the separate
`wifi` section downloaded to the WLAN chip. The strings are consistent
with a Broadcom/Cypress WICED-lineage driver and lwIP; the exact chip
part is not proven from a part-number string.

## Host code in the application

Observed strings include:

- **Driver/chip interface:** `[MHD]`/`[MKD ASSERT]`,
  `mhd_download_firmware`, `Firmware downloaded`, `wl_bss_info_t has
  wrong version`, `bcm43438_request`, `[MHD] join: ssid=<%.*s>,
  sec=0x%08x, key=<%.*s>`, `bsscfg:ssid`, `bsscfg:sup_wpa`,
  `bsscfg:sup_wpa2_eapver`, `bsscfg:wpa_auth`, `bsscfg:sup_wpa_tmo`,
  `IOVAR`, `IOCTL`, `Get ioctl_sleep semaphore timeout`, `Could not get
  mhd sleep semaphore` and `Get wifi_join semaphore failed`.
- **Console help and driver errors:** the `wifi` command help contains
  `init (init WICED & lwIP)`, `scan`, `join [<ssid>] [<auth> <key>]`,
  `leave` and related commands. Its auth list is `0 : open`, `1 : wep
  open`, `2 : wep shared`, `3 : wpa1 tkip`, `4 : wpa1 aes`, `5 : wpa1
  tkip aes`, `6 : wpa2 tkip`, `7 : wpa2 aes`, `8 : wpa2 tkip aes`.
  Driver errors include `Error: WPA/WPA2/WPA3 security Key length must
  be 8~64 bytes`, `Error: SoftAP set block ack window` and `Error:
  SoftAP or Wi-Fi Direct group owner already up`. The SoftAP strings
  show driver support; running a setup SoftAP was not observed.
- **Connection manager:** `CM_ERROR_WIFI_JOIN_NOSSID`,
  `CM_ERROR_BATTERY`, `CM_ERROR_WS_START_SESSION`,
  `CM_ERROR_WS_STOP_SESSION`, `[CM] Get RSSI failed` and `[CM] Do
  connection get extras`.
- **Sleep hooks:** `wlan sleep` and `mhd_allow_wlan_bus_to_sleep`.

## The `wifi` section

- 437,396 bytes, section CRC-32 `0x2ABEEC19`, record version 0.
- SHA-256 `7287a09540c78713879d91f976b7b5f69b7202ce0eeac9432ecdd862eb56eca3`,
  identical to the WBS05S 171 wifi section. The local evidence directory
  reused the WBS05S decompile (`evidence/wifi/copied-from.txt`).
- REA used base `0` and reset `0x2258`; the instruction census is Thumb
  (`arm-thumb-le` 2,861 hits vs 207 for the runner-up). The vector-table
  view records reset `0x2258`, while the architecture-candidate scanner
  did not count an aligned Cortex-M table; the `armv7-m` label and
  base-zero mapping are assumptions.
- Strings include the banner `wl%d: %s %s version %s (%s) FWID 01-%x`,
  the build token `7.45.96_TOB` (section offset `0x42598`) and many
  `wlc_*` names (`wlc_module_register`, `wlc_wpa_sup_eapol`,
  `wlc_wowlpf_clear`, `wlc_bcol_process_gtk_rekey`, `wlc_add_ip_hdr`,
  `wlc_add_tcp_hdr`, `proxy_arp_advertise`, `wl_tcpkeep_parse`). These
  identify a Broadcom `wlc`-style WLAN image; `bcm43438_request` comes
  from the host code, not from this section.

## The one failed decompilation

The wifi journal lists 1,531 functions: 1,530 written and one failed,
`FUN_000200E0`. Its body ranges are `0x200E0–0x20341` and
`0x20348–0x2039F` (non-contiguous). The journal failure says:

```text
Bad instruction count exceeded: ... No pcode could be generated at
address: r0x008477f0. The effective native decompiler payload
allowance is 50 MiB.
```

The 50 MiB sentence is generic decompiler advice. A local Thumb
disassembly of the two local ranges decodes the function bytes and
reaches `20388: b.w 0x8477F0`, a branch destination outside the
437,396-byte image. Decoding the local bytes therefore works; following
that destination is what the decompiler cannot do. The external code is
not recovered, and the function's role in this third-party blob is not
needed for the protocol or TLS findings.
