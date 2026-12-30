# wbs04_2231_stock — static analysis

**Identity**: Withings **WBS04** ("Withings Body Cardio") scale firmware, version **2231**,
stock legacy four-section container.

- File: `firmware-files/wbs04_2231_stock.bin`, 973212 bytes.
- SHA-256: `9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1`.
- Matches byte-for-byte the stock image pinned by DexaFix's own `pkg/yow/profile/firmware.go`
  (`pinWBS04.Stock`), originally served from
  `http://cdnfw.withings.net/wbs04/wbs04_2231_1xHtQN.bin`; confirmed with
  `go run ./tools/yowfirmware inspect --model WBS04 firmware-files/wbs04_2231_stock.bin` →
  `"classification": "known_stock"` (see `01-container.md`).

## Summary

This is authorized static analysis only — nothing from the image was executed. The container
holds four sections: a **main-MCU application** (ARMv7-M, Cortex-M, load base `0x4000`, entry
`0x1a9e4`, confirmed by reproducing the reset vector from the raw bytes), a **Broadcom
BCM43430A1 Wi-Fi co-processor ucode blob** (`wifi`, third-party vendored firmware for a separate
CPU inside the combo radio chip), a **Broadcom BCM4343A1 Bluetooth patch blob** (`bluetooth`,
opaque HCI download image, no function graph recoverable), and a **16 KiB internal-flash
bootloader** (version 12, with an A/B update path and a "gold" factory-recovery fallback). The
application implements: a Withings cloud sync client over HTTPS/TLS 1.3 to `ws.withings.net`
(login/"once" hash, session create/store/fire, firmware-update polling); a custom BLE "WPP"
command/GATT service (`WPP_CMD_*`) plus Bluetooth Classic SDP probing for iAP/Android; a Wi-Fi
client with its own local HTTP setup server (`/cgi-bin/wifi_connect` etc.); on-device
body-composition computation (fat/muscle/bone/water mass) with MCU-temperature-compensated
calibration; a dual-LCD-controller display/screen/backlight subsystem; a battery-charger/update
gate; and a large interactive debug shell over UART that was the single richest source of
subsystem names in this review (`shell>`).

## Headline findings

- **Container**: fully parsed, every byte accounted for (`01-container.md`); four nested CRC-32
  checks plus a whole-file trailer CRC.
- **Load base confirmed, not assumed**: the application's `0x4000` base was independently
  verified by reproducing the exact reset-vector bytes from the raw file at the section's own
  offset (`02-memory-and-boot.md`); the bootloader's `0x0` base remains an unconfirmed, merely
  plausible, REA default.
- **No symbol table anywhere**: all 2800/1412/96 application/wifi/bootloader functions are
  `FUN_<addr>`; subsystem attribution throughout this document set comes from **strings**, not
  symbols (`functions.md`).
- **`wifi` and `bluetooth` are vendored Broadcom radio-chip firmware**, not main-MCU boot images,
  despite one of them superficially matching a Cortex-M vector-table shape
  (`09-wifi-bluetooth-coprocessors.md`) — this resolves what would otherwise look like an
  anomalous `base=0x0, SP=0x0` boot image.
- **TLS 1.3 client with its own certificate verification** (`06-tls.md`) and a **CSR template
  string**, but the TLS library itself is unidentified; two short high-entropy byte runs in the
  application section are flagged as candidate embedded-data locations but not further identified
  (recorded as unknown, not as a confirmed secret, per the brief's rule on keys/certs).
- **No key, certificate or credential value was extracted or hashed** in this pass: none was
  confidently located as a discrete, offset-bounded blob (the two high-entropy runs noted above
  are the only candidates, and are reported as unidentified, not as "the certificate").

## Coverage

| Section | Functions | Written | Failed | External thunks | Decompiled dir |
| --- | --- | --- | --- | --- | --- |
| application | 2801 | 2800 | 0 | 1 | `decompiled/application/` |
| wifi | 1412 | 1411 | 1 | 0 | `decompiled/wifi/` |
| bootloader | 96 | 95 | 0 | 1 | `decompiled/bootloader/` |
| bluetooth | — | — | — | — | none (opaque radio blob, as expected) |

Source: `decompiled/*/decompile-journal.jsonl` status counts (`functions.md`).

## Document index

1. `01-container.md` — container header, section records, CRCs, byte accounting, parser cross-check.
2. `02-memory-and-boot.md` — CPU/ISA, load bases, RAM/flash map, boot & update path.
3. `03-architecture.md` — RTOS/task structure, libraries, call-graph overview.
4. `04-boot-and-update.md` — bootloader state machine, update/gold-recovery flow.
5. `05-network-protocol.md` — Wi-Fi client, Withings cloud ("WS") query protocol.
6. `06-tls.md` — TLS 1.3 setup and certificate verification.
7. `07-bluetooth-wpp.md` — BLE WPP command dispatcher, GATT, Bluetooth Classic SDP.
8. `08-measurement-display-power.md` — body-composition calc, display, power, console shell.
9. `09-wifi-bluetooth-coprocessors.md` — the vendored Broadcom radio firmware blobs.
10. `functions.md` — function inventory and coverage, grouped by address range.
11. `strings.md` — notable strings with offsets.

## Open questions (collected from all pages)

- Exact MCU part/vendor (no SVD or part-number string found; `go in VLLS standby mode` hints at
  NXP Kinetis, unconfirmed).
- Bootloader's true load base (`0x0` is REA's unconfirmed default, not independently verified
  the way the application's `0x4000` was).
- TLS library identity; meaning of "`rootca only CA`"; identity of the two high-entropy byte
  runs in the application section.
- `/once`/`/session` login-hash construction (fields, salt) — named but not traced to a specific
  function.
- The main-MCU function(s) that push the `wifi`/`bluetooth` blobs into the combo chip.
- Per-function attribution within the large address-range buckets in `functions.md` (left for a
  deeper, optional REA pass per the brief).

## How to reproduce

```bash
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WBS04 firmware-files/wbs04_2231_stock.bin
strings -n 6 firmware-files/wbs04_2231_stock/sections/application.bin | grep -i '<pattern>'
```

All evidence JSON referenced above is under
`firmware-files/wbs04_2231_stock/evidence/<section>/`; all pseudocode is under
`firmware-files/wbs04_2231_stock/decompiled/<section>/functions/<address>.c`. No section's
`.bin` was modified; nothing from the image was executed.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
