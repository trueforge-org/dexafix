# Wi-Fi — `wbs05_1651_stock`

Scope: the `application` section's WICED/WWD-driven Wi-Fi stack and the companion `wifi.bin`
radio-side section. See `03-architecture.md` for the RTOS/middleware attribution.

## The `wifi.bin` section is radio-processor firmware, not MCU code the application calls directly

`wifi.bin` (section 2, `0x7adac`–`0xd3ac9` in the container, size `363805`) is decompiled
(`1412` functions, entry `0x2084`, base `0x0` — see `evidence/sections.json` and
`decompiled/wifi/`), and it **is** ARM/Thumb code, unlike `bluetooth.bin`. **Inferred**: this is
firmware for the BCM43438 combo chip's own Wi-Fi-side processor core (loaded onto the radio chip
over its control bus, not mapped into the application MCU's own address space at `0x4000`/`0x0`
alongside `application.bin`), consistent with how WICED platforms for this chip family work. This
was **not independently confirmed** by tracing a load/transfer routine in `application.bin`; it
rests on (a) `wifi.bin` and `bluetooth.bin` being the same two "radio" container records
(`kind 0x100002`/`0x100003`) sitting between `application` and `bootloader`, (b) `bluetooth.bin`'s
contents being unambiguous Broadcom BT config/firmware data, and (c) this image being byte-
identical, for both radio sections, to the same two sections already catalogued for `wbs04` —
i.e. these are a shared radio-firmware payload reused across Withings scale models, not
model-specific application logic.

`wifi.bin`'s own strings (`strings -n 6`) include Broadcom-authored build banners:

```
Broadcom-0.0
RTE (%s-%s%s%s) %s on BCM%s r%d @ %d.%d/%d.%d/%d.%dMHz
%s: Broadcom SDPCMD CDC driver
wl%d: Broadcom BCM%s 802.11 Wireless Controller %s
```

`SDPCMD CDC driver` names Broadcom's SDPCM-over-CDC control protocol, the standard
host-to-chip control channel for this chip family (bus is most likely SDIO, the common choice
for BCM4343x combo parts; not independently confirmed here). No AT-command console strings were
found in `wifi.bin` (checked and empty) — control is via the SDPCM binary protocol, not a text
command line, on this chip.

## Application-side Wi-Fi driver glue (`application.bin`)

Observed strings (`strings -n 6 application.bin`), grouped by role:

- **WWD (WICED Wi-Fi Driver) thread lifecycle**: `Could not initialize WWD thread`,
  `Could not initialize WWD thread semaphore`, `Could not start WWD thread`,
  `[WWD] join: wiced_res=%d, wifim_res=%d`, `[DHD_RTOS] ERROR BT FW KO` (the last string's
  `DHD_RTOS` prefix — "Dongle Host Driver" — is Broadcom's own name for this host-side driver
  layer, reused verbatim).
- **STA/AP connection control**: `connect [ssid] [key] [<ip> <mask> <gw> <dns>]` console-style
  command (likely a developer shell command registered with the UART console — see
  `11-uart-console.md`), `Error: Soft AP or Wi-Fi Direct group owner already up`,
  security-mode table strings `wpa1 aes` / `wpa1 tkip aes` / `wpa2 aes` / `wpa2 tkip aes`,
  `Error: WPA security key length must be between 8 and 64`.
- **DHCP server** (for the scale's own setup access-point mode): `DHCP Server started`,
  `dns server out of array`, `[DHCPD] create thread error %d`, `[DHCPD] thread exit`.
- **lwIP glue**: `lwip_bind: invalid address`, `lwip_connect: invalid address`,
  `lwip_netconn_do_writemore: invalid length!`, `lwip_recvfrom_udp_raw: invalid arguments`,
  `lwip_sendto: invalid address`, `tcpip_thread`, `failed to create tcpip_thread mbox`,
  `TCPIP thread already launched`, `tcpip_thread: invalid message`.
- **HTTP client/server over this Wi-Fi link**: see `07-cloud-protocol.md` and `08-tls.md` — the
  scale both serves local HTTP (`[HTTPD]`, almost certainly for in-app/local setup, e.g. serving
  the captive-portal/setup flow while in AP mode) and makes outbound HTTPS calls to Withings'
  cloud (`[HTTPS_CLIENT]`).

## Open questions

- Which physical bus connects the application MCU to the BCM43438 chip (SDIO vs. SPI) was not
  confirmed from strings alone; `SDPCMD CDC driver` names the protocol layer, not the bus.
- No function in `decompiled/application/` or `decompiled/wifi/` was individually traced to
  confirm the radio-firmware download/flash path (how `wifi.bin`'s bytes actually reach the
  BCM43438 chip at boot) — this remains **unknown**/inferred from naming conventions only.
- Whether this exact Wi-Fi radio firmware build differs at all from `wbs04`'s copy beyond being
  byte-identical was not investigated further (it is identical, so there is nothing to diff).
