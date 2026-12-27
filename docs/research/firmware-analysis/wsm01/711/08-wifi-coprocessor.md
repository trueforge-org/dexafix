# 08 — Wi-Fi coprocessor (wsm01_711_stock)

Static analysis. (observed / inferred)

## The `wifi` section is an opaque blob

| Property | Value |
| --- | --- |
| Section | `wifi`, kind `0x100003` |
| File range | `0x3B94C`–`0x3FE0A` (17598 B) + 2 pad bytes |
| SHA-256 | `8f7e63e24459339916a5cdcf7ec4f82fcdf705399c84dc1c48f0abc91190af71` |
| CRC-32 | `0xC0F6E901` (matches with 2 trailing pad bytes) |
| Base VA | `0x0` (as recorded; not independently confirmed) |
| Decompiled | **no** — treated as a data blob (no `decompiled/wifi/`) |

This blob is **byte-identical** to the `wifi` section in wsm01_1231 (same SHA-256
and CRC). It is loaded onto a separate Wi-Fi module, not run on the main MCU.
`strings` on `sections/wifi.bin` yields only short code-like fragments and no
recognisable ISA markers; REA's architecture candidates for it are inconclusive.
Its ISA/vendor is **unknown** from this image. (observed)

## How it is loaded (observed)

The application locates the image in external SPI flash via the `fwblk` table and
the keys `wifi_address=0x%08X` / `wifi_size=0x%08X` (`application.bin` offset
`0x33866`). The `[FLASHBL]`/`[LWBT]` machinery manages it alongside the bluetooth
image (see `05-storage-vasistas-flash.md`, `07-firmware-update-and-bootloader.md`).

## Where the cloud/Wi-Fi/TLS stack lives (inferred)

The application contains **no** on-device cloud protocol: `strings` finds no
`http(s)://`, no `/once` or `/session` login path, no `Host:`, no `wbsapi` and no
TLS/cert/crypto library markers (mbedTLS / wolfSSL / OpenSSL) anywhere in the
application section. Wi-Fi setup is driven from the host side over iAP
(`RequestWifiConnectionInfo`) and the application only orchestrates a setup state
machine (`SCALESETUP_WIFI_SETUP_EVT`, `SCALESETUP_WIFIAP_WIFI_CONNECT_EVT`,
`SCALESETUP_HTTPD_REQ_RCVD_EVT`, offsets `0x2D516`+).

Therefore the **Wi-Fi association, IP stack, the Withings cloud/owner HTTP
protocol and its TLS all run on the separate Wi-Fi coprocessor**, whose firmware
is this opaque blob and is **not decompilable** from this image. Any analysis of
the cloud protocol or TLS verification for WSM01 would need that module's own
firmware. (observed absence in the app; inferred location)
