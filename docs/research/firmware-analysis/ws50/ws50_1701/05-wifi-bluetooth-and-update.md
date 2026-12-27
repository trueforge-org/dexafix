# WS-50 (WBS02) firmware 1701 — Wi-Fi, Bluetooth and firmware update

## Wi-Fi association (application-side orchestration)

The `application` section drives a Broadcom Wi-Fi combo chip (see
`03-architecture.md`) over what the strings call "DHD"/"DHD_RTOS"
(Broadcom's own "dongle host driver" naming convention) and "CNLIB"
(a connectivity-library wrapper the application code itself logs under):

- State/log strings: `"[DHD] Joining a specific SSID"`, `"[DHD] Searching a
  specific SSID"`, `"[DHD] AP BSSID: %02X:…"`, `"[DHD] failed to get AP
  BSSID"`, `"[DHD] failed to init wifi, rc=%d"`, `"[DHD_RTOS] ERROR WIFI FW
  KO"`.
- `"[CNLIB] Connect wifi OK"`, `"[CNLIB] Try to connect via wifi (%d)"`,
  `"[CNLIB] New SSID !"`, `"[CNLIB] Firmware uptodate"` — a connectivity
  wrapper that also appears to gate a firmware-update check on the Wi-Fi
  connect path (`"Firmware uptodate"` logged from the same prefix as the
  Wi-Fi connect states — **inferred** association, not a traced call).
- Console/CLI commands for Wi-Fi setup: `set_ssid`, `del_ssid`, `get_ssid`,
  `join [<ssid>] [<auth> <key>]`, each with its own usage string
  (`"set_ssid <ssid> <auth> [<key>]"` etc.) — these are shell commands
  exposed over the device's debug console (see `strings.md`), not public
  API; `"Default SSID not set in DBLib. Use set_ssid command to save a
  SSID."` names the storage layer `DBLib`.
- CGI endpoints: `/cgi-bin/wifi_connect`, `/cgi-bin/wifi_scan` (fixed
  literal paths; see `04-network-and-login.md`), and response-shaping
  strings `'%s{"ssid":"%s","rssi":%d,"auth_flags":%u}'` and
  `'{"status":0,"body":{"wifi_ap_scan":[` — i.e. `/cgi-bin/wifi_scan`
  returns a JSON body with a `wifi_ap_scan` array of `{ssid, rssi,
  auth_flags}` objects, used by the setup app over the LAN during
  provisioning (**observed** from strings; no code path traced).
- `"[WIFICON] ssid=<%s>, passwd=<%s>, token=<%s>"`, `"[WIFICON] missing
  ssid/assoc_token"` — a Wi-Fi-setup "association token" flow, i.e. the
  setup app/phone hands the scale an SSID, password and a one-time
  association token over Bluetooth or the AP-mode setup link, matching
  the documented household/setup design referenced in `AGENTS.md`
  (external cross-reference).
- Authentication-type strings for the setup UI/CLI:
  `"wpa1 tkip"`, `"wpa1 aes"`, `"wpa1 tkip aes"`, `"wpa2 tkip"`,
  `"wpa2 aes"`, `"wpa2 tkip aes"`, plus `sup_wpa`, `sup_wpa2_eapver` —
  WPA/WPA2-Personal only by these strings; no WPA3 or Enterprise-EAP
  string beyond the `eapver` name was found (**inferred**: this 2013-era
  BCM4330 image predates WPA3).

## Bluetooth (console/debug surface only — radio firmware itself is opaque)

The `bluetooth` carved section (`sections/bluetooth.bin`) has **no**
recognizable header, vector table, ELF/uImage/ESP structure and **no**
printable strings of length ≥4 (confirmed by direct re-check in this pass;
see `01-container.md`) — it is treated, per the brief, as an opaque radio
data blob and was **not** decompiled centrally. It is byte-identical to
`ws30_921_stock`'s `bluetooth` section.

What *is* visible is the `application` section's HCI-level debug console:

- `hcicmd <ogf> <ocf> [<byte1> …]` and `hcicmd2 <opcode> [<byte1> …]` —
  raw HCI command injection from the shell (`"Send HCI cmd ogf=%x
  ocf=%x (%d bytes of data)"`, `"Send HCI cmd opcode=%x (%d bytes of
  data)"`, `"monitor cmd complete: %02x %04x"`), i.e. the application MCU
  talks to the Bluetooth radio over an HCI transport (UART or SDIO —
  **not determined** which, from strings alone) and exposes it directly to
  the debug shell. `CmdResp4bError`/`CmdResp6Error` name specific HCI
  response-length error paths.
- Screen-visible BT state: `BT_UP_SCREEN_EVT` and the `SCALESETUP_*` event
  names (`SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
  `SCALESETUP_WIFIAP_WIFI_CONNECT_DONE_EVT`, `SCALESETUP_WIFI_SETUP_EVT`)
  tie Bluetooth-assisted setup into the same screen state machine as Wi-Fi
  setup — consistent with the BLE/BT path being used during initial
  provisioning (phone app ↔ scale) rather than for ongoing cloud sync,
  matching the documented design that Wi-Fi (not Bluetooth) carries the
  scale's ongoing Withings-cloud traffic.

## Firmware update (Wi-Fi radio firmware specifically; main-application update is `06-bootloader.md`)

Distinct from the main-container update flow handled by `bootloader`
(`06-bootloader.md`), the `application` section separately manages updating
the **Wi-Fi radio's own firmware**, stored in external flash:

- `"update_state: check external flash firmware block status"`,
  `"Erase firmware section"`, `"[DHD_RTOS] Firmware block %x : CORRUPTED"`,
  `"[DHD_RTOS] Firmware block %x : OK"`, `"[DHD_RTOS] wifi_crc_1: %d"`,
  `"[DHD_RTOS] wifi_crc_2: %d"`, `"[DHD_RTOS] Wifi Offset %x, length %x"`,
  `"[DHD_RTOS] FWBLK_IE_WIFI not found (take current_bank)"` /
  `"(take other_bank)"` — a block-by-block CRC-checked update of the Wi-Fi
  firmware image held in external flash, with a current/other-bank
  fallback exactly like the main bootloader's "smallest"/"biggest" or
  "FW1"/"FW2" dual-image scheme (`06-bootloader.md`) — the same design
  idiom reused for a different firmware target. Two separate CRCs
  (`wifi_crc_1`, `wifi_crc_2`) are logged, suggesting a header CRC and a
  payload CRC, or two redundant copies — **not disambiguated** in this pass
  (open question).
- `"%swifi_address=0x%08X"`, `"%swifi_size=0x%08X"` — settings/variables
  that record where in external flash the current Wi-Fi firmware blob
  lives and how big it is, read back by the update checker above.
- `"[CNLIB] Firmware uptodate"` (see Wi-Fi section above) is the
  likely user-visible/log outcome when this check finds nothing to do.

None of this was traced to specific function addresses in this pass (string
evidence only); a function-level trace of the update state machine is listed
as an open question in `README.md`.
