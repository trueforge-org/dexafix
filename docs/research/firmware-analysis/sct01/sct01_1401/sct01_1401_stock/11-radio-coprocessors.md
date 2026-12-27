# Radio co-processor firmware — `wifi` and `bluetooth` sections

These two sections are **third-party Broadcom radio-chip firmware**, not
main-MCU code. They run on the CPUs inside the combo radio silicon and are
downloaded to the chip at boot by the host MCU's DHD driver
(`08-wifi-setup.md`). Observed from the sections' own embedded banners.

## `wifi` section (0x656f4, 363805 bytes) — Broadcom BCM43430A1 WLAN firmware

Embedded version banner (observed, `strings sections/wifi.bin`):

```text
43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-lpc-swdiv-srfast-fuart
Version: 7.45.45.17 CRC: 7fde6310 Date: Sun 2016-06-19 22:42:14 PDT
Ucode Ver: 1043.2079 FWID: 01-f3ac5915
```

- Chip: **BCM43430A1** (`43430a1-roml`), SDIO interface, 802.11b/g features
  (`sdio-g-...p2p-idsup-idauth-pno-pktfilter-keepalive-aoe-...`).
- Also present: `RTE (%s-%s%s%s) %s on BCM%s r%d @ ...MHz` (Broadcom RTE banner),
  `wl%d: Broadcom BCM%s 802.11 Wireless Controller`, `%s: Broadcom SDPCMD CDC
  driver`, `Broadcom-0.0`.
- REA decompiled this section as ARMv7-M (1411 functions, 1 failed) because the
  WLAN chip runs an **ARM core internally**; the code is **vendored Broadcom
  ucode/RTE**, not DexaFix- or Withings-authored, and is out of scope for
  behavioural analysis. Its role (WLAN co-processor image) is **confirmed** by the
  banner, which resolves why a second "ARM" image exists in the container.
- `assumed_base 0x0` for this section is REA's raw-binary default and is **not
  independently confirmed**; the real chip load address is internal to the radio.

## `bluetooth` section (0xbe414, 17405 bytes) — Broadcom BCM4343A1 BT patch

Embedded banner (observed, `strings sections/bluetooth.bin`):

```text
BCM4343A1 UART 26 MHz wlbga_ref
BRCMcfgS ... BRCMcfgD ...
```

- Chip: **BCM4343A1** Bluetooth controller, UART HCI transport at 26 MHz,
  `wlbga_ref` reference design.
- `BRCMcfgS` / `BRCMcfgD` are Broadcom patchram **config blocks** (static/dynamic
  config) — this is an opaque **HCD/patchram download image**, not an analyzable
  function graph.
- As expected for a data/radio blob, there is **no `decompiled/bluetooth/`
  directory** (`sections.json` lists it among the carved sections; it was not
  decompiled). The remaining bytes are high-entropy patch payload.

## Note on chip naming

The main application's host driver uses legacy `bcm4330_*` symbol names
(`08-wifi-setup.md`), but the actual silicon per the radio banners is
**BCM43430A1 (WLAN)** + **BCM4343A1 (BT)**. The banner strings are authoritative
for the hardware; the `bcm4330` driver names are historical. **Observed**.

## Keys / certificates

No key or certificate blob was identified in either radio section. These are
vendor firmware images; their internal checksums (`CRC: 7fde6310` for wifi) are
the vendor's own, separate from the container CRCs in `01-container.md`.
