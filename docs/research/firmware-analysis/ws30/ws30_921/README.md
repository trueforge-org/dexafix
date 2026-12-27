# ws30_921_stock — Withings WS-30 (WBS03) stock firmware, static analysis

**Identity**

| | |
| --- | --- |
| File | `firmware-files/ws30_921_stock.bin` |
| Size | 742,812 bytes (observed, `stat`) |
| SHA-256 (whole file) | `4eb3f9a5390faae2c11421ac388e5450bddc31449f3153f59daca1b10b0eaf48` (observed, `go run ./tools/yowfirmware inspect`) |
| DexaFix model code | `WS30` (YOW key `WBS03`, "WS-30 (WBS03)") — observed, `pkg/yow/profile/profile.go:72` |
| Container | legacy four-section container (observed, `go run ./tools/yowfirmware inspect` → `"classification": "known_stock"`; byte layout confirmed in [`01-container.md`](01-container.md)) |
| Firmware version | 921 (observed, `sections.json` and the tool's own `version` field) |
| Bootloader version | 15 (observed) |
| CPU / ISA | ARMv7-M, Thumb, little-endian, on all three executable sections (observed, architecture-candidate scan + vector tables; see [`02-memory-and-boot.md`](02-memory-and-boot.md)) |
| MCU family | NXP/Freescale Kinetis (K-series), **inferred** from the `VLLS` low-power-mode strings in `application.bin`, which is Kinetis-specific vocabulary (Very Low Leakage Stop) — not proven from a part-number string |
| Radio | a Broadcom combo chip: Wi-Fi firmware with literal `"wl%d: Broadcom BCM%04x 802.11 Wireless Controller %s"` and NVRAM text (`sections/wifi.bin`), plus a separate, symbol-less `sections/bluetooth.bin` blob (observed) |

## One-paragraph summary

This image is Withings' stock firmware for the WS-30 / WBS03 scale, the oldest
model DexaFix supports, which still speaks plain HTTP and uses an MD5 (not
SHA-256) session-login hash. It is a legacy four-section container — an
application, two radio-firmware blobs (Wi-Fi, Bluetooth), and a bootloader —
and `go run ./tools/yowfirmware inspect --model WS30` classifies the whole
file as `known_stock`, matching its own recorded baseline byte-for-byte. The
application runs on an ARMv7-M MCU (inferred Kinetis, from its `VLLS`
power-mode strings), talks to Withings' cloud at
`wbs03-ws.withings.net/cgi-bin` over plain HTTP, supports an Apple "Made for
iPod/iPhone" (iAP) accessory link over Bluetooth in addition to the normal
Wi-Fi sync path, and ships a small debug/engineering console (string
constants for `weight`, `gpio`, `adc`, `dac`, `flash`, `bkp`, `rtc`,
`ewdog`, …) that was evidently never stripped from the release build. The
four-stage bootloader (`NORMAL_BOOT` / `GOLD_BOOT` / `UPDATE_BOOT_1` /
`UPDATE_BOOT_2`) keeps two staged firmware update slots in external flash and
a gold (factory recovery) image, and checks each with its own CRC before
flashing internal flash.

## Headline findings

- **Container**: confirmed byte-for-byte against `pkg/yow/patch/legacy.go`'s
  `inspectLegacy` and the independently-maintained recipe
  `pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS03.json`
  (`sourceSize`, `sourceSha256`, and all three non-application resources'
  size/version/SHA-256 match `sections.json` exactly). See
  [`01-container.md`](01-container.md).
- **MD5 login hash, confirmed as a classic-family trait, not located at a
  specific address**: `pkg/withings/model/models.go` records `WS30: Hash:
  MD5` (32 hex digits) versus SHA-256 for the Bluetooth-era models, and
  `docs/developer/23-yow-firmware-discovery.md` documents the shape of the
  hash (`H(mac:secret:once)`) for the family generally. The firmware's own
  strings corroborate the shape of the exchange (`"once"`, `"sessionid"`,
  `wbs03-ws.withings.net/cgi-bin`, `"http://%s/%s"` / `"https://%s/%s"` URL
  builders) but **the specific function that computes the MD5 digest was not
  pinned to an address** in this pass — the image has no symbols, 2,240
  application functions are all `FUN_<addr>`, and nothing in the decompiled
  pseudocode spells `md5` or a recognisable MD5 round constant (searched for
  the literal and for `0x67452301`/`0xefcdab89`/`0x10325476`; no hits). This
  is recorded as an **open question**, not inferred.
- **No compression/encryption of code**: file entropy is well inside the
  "normal code" band for all three executable sections (application 7.17,
  Wi-Fi 6.83, bootloader 5.50, against a declared "high" threshold of 7.2);
  the one "high" run in `application.bin` (offset `0x5c400`, 8 KiB) is **not**
  high enough to be compressed/encrypted data by itself (sampled bytes are
  ~39% printable-ASCII-range, consistent with a certificate/key/lookup-table
  blob, not ciphertext or compressed code) — recorded as **unknown** pending
  a focused read.
- **iAP (Apple accessory protocol) support over Bluetooth**: a `[BT_WPP]` /
  `[iAP]` string cluster in `application.bin` shows the scale running Apple's
  accessory protocol inside the Withings Pairing Protocol (WPP) Bluetooth
  transport — undocumented in DexaFix's own docs for this model family and
  not previously confirmed for WS-30 specifically.
- **Two-slot external-flash firmware update with a gold (factory) image**:
  the bootloader's own strings (`FIRMWARE 1:`, `FIRMWARE 2:`, `CRC 1/2 …
  (smallest/biggest fw)`, `GOLD BOOT`, `UPDATE_BOOT_1`/`_2`) show a
  four-state boot sequence not previously documented for this model.

## Coverage

| Section | Kind | Functions (decompile-index) | Written | Failed (journal) | Notes |
| --- | --- | --- | --- | --- | --- |
| `application` | `0x100001` (app) | 2,240 | 2,240 | 0 | 100% decompiled; all `FUN_<addr>`, no symbols |
| `wifi` | `0x100002` (radio resource) | 637 | 637 | 0 | 100% decompiled as ARMv7-M Thumb, but this is Wi-Fi-chip firmware (Broadcom), not necessarily the host MCU's own ISA — see [`03-architecture.md`](03-architecture.md) |
| `bootloader` | `0x100004` (bootloader) | 88 | 88 | 0 | 100% decompiled |
| `bluetooth` | `0x100003` (radio resource) | — | — | — | No Cortex-M vector table found (architecture-candidate scan: `cortex-m-vector-table: no_match`); no `decompiled/bluetooth/` directory exists, consistent with the brief's note that a data/radio blob has none. Treated as an opaque Bluetooth-chip firmware/patch-RAM blob — **unknown** internal structure |

Total: **2,965 functions decompiled, 0 failed**, across the two sections REA's
Cortex-M vector-table detector recognised as code. Every byte of the 742,812-byte
file is accounted for by the container parse in [`01-container.md`](01-container.md).

## Open questions

1. Exact address of the MD5 login-hash computation and the `/once` →
   `/session` state machine in `application.bin` (strings confirm the
   exchange exists; the specific functions are unidentified `FUN_` entries).
2. The nature of the one high-entropy 8 KiB run in `application.bin` at file
   offset `0x5c400` (section-relative `0x5c400`, load address
   `0x4000+0x5c400 = 0x60400`) — candidate: a certificate/key store, a
   compressed resource, or a binary lookup table. Not confirmed.
3. Internal structure of `sections/bluetooth.bin` — no vector table was
   found, so this pass did not open it as code at all; it may be a Broadcom
   Bluetooth controller "patch RAM" image with its own, non-Cortex-M-vector
   boot convention.
4. Which MCU this actually is. "Kinetis" is inferred only from the `VLLS`
   low-power-mode vocabulary in `application.bin`'s strings; no part number
   string was found, and the real Kinetis flash/peripheral map was not
   confirmed against an SVD profile (none was supplied to the MMIO scan).
5. Whether the Wi-Fi and Bluetooth blobs run on the same physical radio die
   (a combo chip) or two separate ones — inferred as "a Broadcom combo chip"
   from the Wi-Fi strings' Broadcom branding and the shared NVRAM-style
   strings, not confirmed independently for the Bluetooth blob (which has no
   recognisable strings of its own beyond a short list — see
   [`strings.md`](strings.md)).

## How to reproduce

```bash
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WS30 firmware-files/ws30_921_stock.bin
```

This independently parses the container with `pkg/yow/patch` (the same code
DexaFix uses at run time) and reports `model: WS30`, `version: 921`,
`bootloader: 15`, `classification: known_stock` — i.e. this image matches a
recipe DexaFix already has pinned
(`pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS03.json`,
`stockVersion: 921`).

The Ghidra evidence and pseudocode this document set is built from were
produced centrally before this pass started, under
`firmware-files/ws30_921_stock/evidence/` and
`firmware-files/ws30_921_stock/decompiled/`; this pass only read them (plus
ran the one read-only `yowfirmware inspect` command above) and wrote the
Markdown files listed below. No `.bin` was modified; nothing from the image
was executed.

## Files in this analysis

- [`01-container.md`](01-container.md) — byte-level container parse, cross-checked against `pkg/yow/patch`.
- [`02-memory-and-boot.md`](02-memory-and-boot.md) — ISA, load bases, vector tables, boot path.
- [`03-architecture.md`](03-architecture.md) — RTOS/task structure, third-party libraries, call-graph overview.
- [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md)
- [`05-storage-and-flash.md`](05-storage-and-flash.md)
- [`06-wifi.md`](06-wifi.md)
- [`07-bluetooth.md`](07-bluetooth.md)
- [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)
- [`09-tls.md`](09-tls.md)
- [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md)
- [`11-display.md`](11-display.md)
- [`12-user-recognition.md`](12-user-recognition.md)
- [`13-uart-console.md`](13-uart-console.md)
- [`14-power.md`](14-power.md)
- [`functions.md`](functions.md) — function inventory (grouped; mostly unnamed).
- [`strings.md`](strings.md) — notable strings and where they live.
