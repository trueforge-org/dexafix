# Wi-Fi

The image contains Wi-Fi host code in the application and a separate
`wifi` section. Host diagnostics suggest a radio download path.
**The WBS08 3201 Wi-Fi
section is byte-identical to both the WBS13 1311 and WBS05S 171 Wi-Fi
sections.** WBS04 and WBS06 use a different blob (`a85fe6d9…`). The
host strings identify WICED and lwIP; the section is a vendored
Broadcom WLAN image, not the host driver.

## Host code in the application

Observed strings below use application section offsets:

- **Driver/chip interface:** `[MKD ASSERT]` (`0xA17A7`),
  `mhd_download_firmware` (`0xA21E4`), `Firmware downloaded`
  (`0xAA549`), `bsscfg:ssid` (`0xA1E25`), `bsscfg:sup_wpa`
  (`0xA1954`), and `Get ioctl_sleep semaphore timeout` (`0xA1F9A`).
  The name `bcm43438_request` (`0xA8A5E`) is on the host side; it
  does not establish the radio's part number.
- **Console help and driver errors:** `init (init WICED & lwIP)`
  (`0xB6E60`), the `WPA/WPA2/WPA3` key-length diagnostic (`0xA1D91`),
  `Error: SoftAP set block ack window` (`0xA1DCD`) and the SoftAP or
  Wi-Fi Direct group-owner diagnostic (`0xA1DF0`). These identify
  driver paths; neither a setup SoftAP nor a WPA3 connection was
  observed running.
- **Connection manager:** `CM_ERROR_BATTERY` (`0xABFEB`),
  `CM_ERROR_WIFI_JOIN_BAD_KEY` (`0xAC02B`), `CM_ERROR_WIFI_JOIN_NOSSID`
  (`0xAC046`), `CM_ERROR_WS_START_SESSION` (`0xAC08F`) and
  `CM_ERROR_WS_STOP_SESSION` (`0xAC11C`).
- **Sleep hooks:** `Error setting wlan sleep` (`0xA2016`) and
  `mhd_allow_wlan_bus_to_sleep` (`0xA2113`).
- **Firmware block:** `[WIFIMFW]` names `BANK_1` and `BANK_2`
  (`0xB7B1D`, `0xB7B3B`), logs a Wi-Fi CRC (`0xB7B7F`) and reports
  the offset and length (`0xB7C03`). Together with the download
  strings, this indicates that the host loads the WLAN image from a
  firmware bank. The full handoff routine was not traced here.

## The `wifi` section

- Kind 13, container offset `0xCD378`, 437,396 bytes, section
  CRC-32 `0x2ABEEC19`, record version 0.
- SHA-256 `7287a09540c78713879d91f976b7b5f69b7202ce0eeac9432ecdd862eb56eca3`.
  A direct byte comparison matched [WBS13 1311](../../wbs13/1311/06-wifi.md)
  and [WBS05S 171](../../wbs05s/171/06-wifi.md). The older
  [WBS04](../../wbs04/1751/05-wifi-radio.md) and
  [WBS06](../../wbs06/1181/02-memory-and-boot.md) sections match each
  other, not this image.
- In section-relative offsets, the WLAN build token is `7.45.96_TOB`
  at `0x42598`, and the `wl%d: %s %s version %s (%s) FWID 01-%x`
  format is at `0x44119`. The blob also contains `proxy_arp_advertise`
  (`0x4484C`), `wlc_module_register` (`0x44AFB`, within a diagnostic)
  and `wlc_wpa_sup_eapol` (`0x4528A`, within a diagnostic). These
  identify a Broadcom `wlc`-style WLAN image.
- This is not the Bluetooth patch: the `BCM43436S … BT5.2` banner
  belongs to the separate [kind-14 section](07-bluetooth-wpp.md).

## Decompilation coverage

The WBS08 entry treats this section as an opaque vendor payload. There
is no separate WLAN decompile here. The byte-identical WBS13 page
records the shared image's Thumb analysis and the one function with a
branch outside the blob. That is analysis of the common WLAN image,
not of WBS08's host-side driver.
