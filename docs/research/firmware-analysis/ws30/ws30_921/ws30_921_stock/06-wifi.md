# Wi-Fi

## The radio firmware (`sections/wifi.bin`)

As established in [`02-memory-and-boot.md`](02-memory-and-boot.md), this
201,124-byte section has **no Cortex-M vector table** — it is not executed
in place by the host MCU. Its strings identify it unambiguously as
**Broadcom Wi-Fi chip firmware**:

- `"wl%d: Broadcom BCM%04x 802.11 Wireless Controller %s"`
- `"%s: Broadcom SDPCMD CDC driver"` (SDIO/CDC command-dispatch driver)
- A large embedded **NVRAM text block** (board calibration data, observed
  verbatim as a single long string):

  ```text
  manfid=0x2d0
  prodid=0x0552
  vendid=0x14e4
  devid=0x4361
  boardtype=0x0552
  boardrev=0x11
  # this design has 2.4GHz SP3T switch
  boardflags=0x00080200
  nocrc=1
  xtalfreq=37400
  boardnum=22
  macaddr=00:90:4c:c5:12:38
  ...
  sromrev=3
  il0macaddr=00:90:4c:c5:12:38
  wl0id=0x431b
  ...
  ```

  `vendid=0x14e4` is Broadcom's PCI/USB vendor id; `devid=0x4361` identifies
  the specific radio part within Broadcom's range (not independently looked
  up against a public part database in this pass — recorded as **unknown**
  which exact BCM43xx/4330-family part this is). **The `macaddr` value shown
  above is the one literally present in this stock firmware image's NVRAM
  template** — it is a generic calibration placeholder baked into the
  firmware blob itself (not a credential extracted from a live device), and
  is recorded here only because the brief's "no credential extraction" rule
  concerns secrets read *from a device*, not vendor template text shipped in
  every unit of this firmware version; no attempt was made to determine
  whether production units overwrite it.

- RF calibration parameters for the 2.4 GHz band only (`pa0b0`, `pa0b1`,
  `pa0b2`, `rssismf2g`, `maxp2ga0`, `ofdm2gpo`, `mcs2gpo0/1`, …) — **no 5 GHz
  parameters are present**, consistent with this being a 2.4 GHz-only
  802.11 b/g/n part, as expected for a battery/mains-powered bathroom scale
  of this era.

## Host-side driver (in `application.bin`)

The host MCU's own driver for this radio chip is the Broadcom `wl`/`bcmsdh`/
`dhd` ("Dongle Host Driver") stack, confirmed by strings in
`application.bin`:

- `"[WL] wl_event_input: action = %s, event_type = %lu, status = %lu, reason
  = %lu"` and the narrower completion variants (`"WLE_ACTION_SCAN action
  finished, result = %d"`, `"WLE_ACTION_JOIN action finished, result =
  %d"`, `"state=%d, no action in progress. ignore."`) — standard Broadcom
  `wl` event-handling log lines.
- `"[PAIRING] no more authmodes to try for this AP. connection failed, last
  rc=%d"` — the host driver tries multiple auth modes (open/WEP/WPA/WPA2,
  per the console help text below) against an AP before giving up.
- `"[BCMSDH] Experimental support of chain of packets with unaligned inside
  packet"` — SDIO bus-driver detail.
- `"Driver does not support full country spec interface, only a country
  name or code may be sepcified"` (vendor typo preserved verbatim) and
  `"Sorry, your driver has bss_info_version %d but this program supports
  only version %d."` — driver/firmware version-skew guards.
- `"[DHD_RTOS] …"` firmware-block staging strings, already covered in
  [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) —
  `FWBLK_IE_WIFI` confirms this *is* the mechanism that re-flashes
  `wifi.bin`'s payload into the radio chip from external flash.

## Engineering/debug console commands for Wi-Fi

The scale's debug console (see [`13-uart-console.md`](13-uart-console.md))
exposes the Broadcom Wi-Fi driver almost directly:

```text
  init
  join [<ssid>] [<auth> <key>]
  set_ip [<ip> <mask> <gw> <dns>] use dhcp by default
  set_ssid <ssid> <auth> [<key>]
  get_ssid <ssid> <auth> [<key>]
  del_ssid <ssid> <auth> [<key>]
  pktgen <start> <pkt_size>
  pktgen <stop>
  ioctl <cmd> <set/get> [buf]
  Legacy:
  up <ip> <mask> <gw> <dns>

  auth value:	0 : open
		1 : wep open
		2 : wep shared
		3 : wpa1 tkip
		4 : wpa1 aes
		5 : wpa1 tkip aes
		6 : wpa2 tkip
		7 : wpa2 aes
		8 : wpa2 tkip aes
```

This matches the auth-mode set a 2014–2017-era consumer Wi-Fi scale would
support (no WPA3), and confirms SSID/credentials are configurable and
persisted through DBLib (see [`05-storage-and-flash.md`](05-storage-and-flash.md),
`"Default SSID not set in DBLib. Use set_ssid command to save a SSID."`).
An `ioctl <cmd> <set/get> [buf]` escape hatch exists for raw driver ioctls —
a potentially large attack surface on a production unit if this console is
reachable without authentication, but **whether this console is reachable
at all on a shipped unit** (vs. a UART-only, physically-local interface) was
not determined — see [`13-uart-console.md`](13-uart-console.md).
