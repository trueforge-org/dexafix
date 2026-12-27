# 03 — Kernel, hardware, and stock open-source components

## Kernel

- **Linux 3.14.0** (observed: `uImage` name field `"Linux-3.14.0"`;
  `extracted/rootfs/lib/modules/3.14.0/`).
- uImage header (observed, `sections/kernel-uImage.bin`): load address
  `0x40008000`, data size 2,436,784, name `Linux-3.14.0`. (The header's
  reported entry value `0x6c000003` does not match the load address and is
  most likely a stale/garbage entry field; U-Boot jumps to the load address.
  **Unknown**, low importance.)
- Module build-path symlinks (observed, `lib/modules/3.14.0/{build,source}`)
  point at `/home/mcassard/workspace/linux-wbp-5/...` — the Withings internal
  build tree (`linux-wbp-5`), the same tree name in the BlueZ build-path
  strings and in `etc/issue`. These are left-over build artifacts.

## SoC / hardware (device trees, observed)

NXP/Freescale **i.MX28** (`fsl,imx28`), core **ARM926EJ-S** (ARMv5TE). The
soft-float ARMv5TE ABI is why REA's hard-float-only Ghidra lane could not open
these binaries and the central driver used headless Ghidra instead
(`README.md`). On-chip peripherals declared in both device trees: Ethernet,
GPIO banks, SAIF (audio) ×2, UART ×5, SPI/SSP, GPMI-NAND, MMC, DMA
(APBH/APBX), DCP (crypto co-processor), OCOTP (one-time-programmable fuses),
LCDIF (display). The `wsd01a`/`wsd01b` DTBs differ only in pin-mux/pull-up and
phandle numbering (board revisions; `01-container.md`).

## Kernel modules (`lib/modules/3.14.0/`, observed)

- Mainline/stock: `configfs.ko`, `crc7.ko`, `crc-itu-t.ko`,
  `rtc-ds1307.ko` (RTC), `snd-aloop.ko` (ALSA loopback, loaded with
  `pcm_substreams=1`), `spi-bitbang.ko`, `spi-gpio.ko`. (The inventory marks
  these `own` on the "withings-marker" heuristic, but they are stock kernel
  modules — the marker is the baked-in build path, not authorship.)
- Board/vendor: `wsd_slider.ko` (the dock's capacitive touch-slider input),
  `at30ts75a.ko` (Microchip AT30TS75A I²C temperature sensor; cf.
  `usr/bin/test_at30ts75a`), `bh1730.ko` (ROHM BH1730 I²C ambient-light
  sensor; cf. `usr/bin/test_bh1730`), `dhd.ko` (Broadcom "Dongle Host Driver"
  SDIO Wi-Fi, loaded by `etc/init.d/wifi` with
  `firmware_path=/lib/brcm/firmware.bin nvram_path=/lib/brcm/nvram.txt`).

## Stock open-source userspace (identified by name/version; not deep-analyzed)

The ELF inventory marks 110 binaries `klass: own` because the Withings build
path is embedded in every one of them. Many are in fact **stock open-source**,
identified by name and version string. These are documented as stock and are
**not** deep-analyzed:

| Component | Version (observed) | Notes |
| --- | --- | --- |
| BusyBox | 1.22.1, built 2017-03-14 16:53:54 CET | provides most of `/bin`, `/sbin`, `/usr/{bin,sbin}` via symlinks |
| uClibc | `ld-uClibc.so.0` / `libc.so.0` (version string stripped) | C library |
| curl / libcurl | `libcurl/7.42.1` | `usr/bin/curl`, `usr/lib/libcurl.so.5` |
| sqlite3 | 3.8.11.1 | `usr/lib/libsqlite3.so.0`, `usr/bin/sqlite3` |
| Avahi | 0.6.31 | `usr/sbin/avahi-daemon`, `libavahi-core.so.7`/`-client.so.3`/`-common.so.3` |
| BlueZ | 5.27 (build-path string `.../bluez-next/...`) | `bluetoothd`, `libbluetooth.so.3`; CLI tools `ciptool`, `mpris-proxy`, `rctest`, `l2test`, `bccmd`, `hciattach` |
| Dropbear SSH | `dropbear_2015.68` | `usr/sbin/dropbear` (+ `dbclient`/`dropbearkey`) |
| libevent | 2.1 | `libevent-2.1.so.5`, `-openssl-`, `-pthreads-` |
| OpenSSL / libcrypto | SONAME `.35` (point version stripped; 1.0.x-era, inferred) | `libssl.so.35`, `libcrypto.so.35`, `usr/bin/openssl` |
| FFmpeg / libav | `libavcodec.so.56`, `libavformat.so.56`, `libavutil.so.54`, `libavfilter.so.5`, `libavresample.so.2` | used by `avprobe`, Spotify/media path |
| Broadcom Wi-Fi | `dhd.ko` + `usr/bin/wl` (Broadcom's `wl` tool) | proprietary vendor driver/tool |
| Spotify embedded SDK | `libspotify_embedded_shared.so` (proprietary) | used by `usr/bin/spotify` |
| glib / gio / gobject | 2.x (minor stripped) | `libglib-2.0.so.0` etc. |
| json-c | `libjson-c.so.2`; jansson `libjansson.so.4` | JSON parsing |
| libpcap | `libpcap.so.1`; `strace` (debug tool) | diagnostics |
| iksemel | `libiksemel.so.3` | XMPP, used by `xmppd` |
| libffi | 3.2.1 (`usr/lib/libffi-3.2.1/`) | glib dependency |
| ALSA | `libasound.so.2` + `usr/share/alsa/` | audio |
| expat / libusb-1.0 | `libexpat.so.1`, `libusb-1.0.so.0` | XML; USB (used by `connection_manager`) |

These are listed by identity only, per the brief; none was decompiled.
