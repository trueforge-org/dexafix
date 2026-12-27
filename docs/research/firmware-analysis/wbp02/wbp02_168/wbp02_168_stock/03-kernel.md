# 03 — Kernel, SoC and boot

## SoC and architecture (observed)

- **CPU/arch:** little-endian **MIPS32**. Every ELF is `ELFCLASS32 / ELFDATA2LSB /
  EM_MIPS(8)` — e.g. `usr/bin/homed` header `7f 45 4c 46 01 01 01 … 02 00 08 00`.
  The inventory records `arch: mips` for all 344 ELFs.
- **SoC:** MediaTek/Ralink **MT7620** (MIPS 24KEc class). Evidence: audio codec
  modules `snd-soc-mt7620-i2s.ko` and `snd-soc-mt7620-raptor2.ko`, Wi-Fi
  `rt2800soc.ko`/`rt2x00soc.ko` (Ralink SoC Wi-Fi), and the board codename
  **`raptor2`** (`snd-soc-raptor2.ko`). (observed/inferred)

## Kernel (observed)

- **Linux 3.14.0.** Module tree is `/lib/modules/3.14.0/…`; the kernel uImage marker
  reads `Linux-3.14.0`.
- uImage load address **0x80000000**, entry **0x804c2160**, payload size 3,364,637 B
  (from `evidence/signatures.json`). The payload is **gzip-compressed** (gzip magic
  right after the uImage header), so the in-kernel `Linux version …` banner and
  `.config` were **not** read — kernel version is from the module path and names.
  (observed for the header; banner contents **unknown**.)

### Loadable modules of interest

Loaded by `/etc/init.d/modules` from `/etc/modules`, and on demand by the camera init:

| Module(s) | Role |
| --- | --- |
| `cg5205.ko` (`misc/`) | Withings-marked image-sensor/clock-gen driver (loaded first in `/etc/modules`); CLI `cg5205`/`cg5205_cli` |
| `rt2x00lib/rt2800lib/rt2x00mmio/rt2800mmio/rt2x00soc/rt2800soc` + `crc-ccitt` | MT7620 Wi-Fi |
| `uvcvideo.ko` | USB Video Class — the GC6500 camera presents as UVC (`insmod` in `initcamera`) |
| `ehci-platform.ko` | USB EHCI host (camera bus) |
| `snd-soc-raptor2`, `snd-soc-mt7620-i2s`, `snd-soc-mt7620-raptor2` | I2S audio: mic + speaker |
| `max8903_charger`, `bq27x00_battery`, `ds2760/2780/2781`, w1 `*` | power / 1-Wire battery gauge |
| `xfrm*`, `esp6`, `ah6`, `af_key`, `des_generic`, `authenc*` | IPsec/crypto (available, not necessarily used) |
| `hid`, `hidp`, `ff-memless`, `serport`, `matrix-keymap` | input/HID |

The crypto/IPsec, SCSI-transport and many battery/1-Wire modules look like a
superset shipped from the vendor BSP; presence does not imply the feature is wired
up on this product. (inferred)

## Boot chain (observed)

1. **U-Boot 2013.10** (image `u-boot_wbp02-17.img`, uImage load 0x80080080) brings up
   the MT7620 and NAND and loads the kernel.
2. Kernel 3.14.0 mounts the UBIFS rootfs; `/sbin/init` is BusyBox; `/etc/inittab`
   runs `::sysinit:/etc/init.d/rcS`.
3. `rcS` mounts `proc`/`sys`/tmpfs `var`,`tmp`,`dev`, sets up `mdev` hotplug, mounts
   the tmpfs config partitions, then calls `/etc/init.d/choose_runlevel`.
4. Services start per `/etc/runlevels.conf` by priority (runit-style, via `sv`): early
   `userfs`→`ubootenv`→`watchdog`→`mkconf`→`hostname`→`prepare_services`→`syslogd`→
   `modules`→`boot_mcu`→`mcud`→`wifi`→`dbus`→`avahi`→`sshd`/`wpa_supplicant`→`nm`→
   `updated`→`sessiond`→`bluetooth`→`iapd`→`withings-bluez-agent`→`initcamera`→`mmid`→
   **`homed`**→`homed_watchdog`→`initalsa`→`cloud`→`soundet`→`statd`→`xmppd`.
5. `::askfirst:-/usr/bin/wlogin` offers a console login (Withings login shim).

### MCU bring-up (observed)

`boot_mcu` toggles GPIO28/GPIO35 and, if U-Boot env `mcu_preinit=1`, pulses them to
reset the STM32 MCU; `mcud` then talks to it (VOC/temp/humidity/light sensors, RGB
night light). `initcamera` disables USB autosuspend, `insmod`s `uvcvideo` + the
audio codecs, and drives GPIO44/GPIO25 high to power the camera/speaker rail.
