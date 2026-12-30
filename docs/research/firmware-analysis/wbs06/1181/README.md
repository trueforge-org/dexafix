# wbs06_1181_stock — static analysis

**Identity**: Withings **WBS06** ("Withings Body") scale firmware, version **1181**, stock
legacy four-section container.

- File: `firmware-files/wbs06_1181_stock.bin`, 897172 bytes.
- SHA-256: `3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3`.
- Matches byte-for-byte the stock image pinned by DexaFix's own `pkg/yow/profile/firmware.go`
  (`pinWBS06.Stock`), originally served from
  `http://cdnfw.withings.net/wbs06/wbs06_1181_XFUxfc.bin`; confirmed with
  `go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wbs06_1181_stock.bin` →
  `"classification": "known_stock"` (see `01-container.md`).

## Summary

This is authorized static analysis only — nothing from the image was executed. The container
holds four sections: a **main-MCU application** (ARMv7-M, Cortex-M, load base `0x4000`, entry
`0x175c0`, confirmed by reproducing the reset vector from the raw bytes), a **Broadcom
BCM43430A1 Wi-Fi co-processor ucode blob** (`wifi`), a **Broadcom BCM4343A1 Bluetooth patch
blob** (`bluetooth`), and a **16 KiB internal-flash bootloader** (version 4, A/B update path
with a "gold" factory-recovery fallback). Both radio sections (`wifi`, `bluetooth`) are
**byte-identical** to the ones already analysed in `wbs04_2231_stock` — the same vendored combo-
chip firmware is reused across models; the `bluetooth` blob even still identifies itself as
built for a *different* Withings scale (`Withings WSM02`, the WS-50). The application implements:
a Withings cloud sync client over HTTPS/TLS 1.3 to `ws.withings.net` (login/"once" hash, session
create/store/fire, firmware-update polling), identical in protocol detail to `wbs04_2231_stock`;
a custom BLE "WPP" command/GATT service (`WPP_CMD_*`) plus Bluetooth Classic SDP probing for
iAP/Android; a Wi-Fi client with its own local HTTP setup server (`/cgi-bin/wifi_connect` etc.);
a dual-LCD-controller display/screen/backlight subsystem; a battery-charger/update gate; and a
large interactive debug shell over UART.

The main difference from `wbs04_2231_stock`: **this image carries no on-device body-composition
(fat/muscle/bone/water) formula or output strings** — only the load-cell weight-measurement
pipeline (ADC → affine kg conversion, per-corner calibration, MCU-temperature compensation),
consistent with WBS06 ("Withings Body") being positioned as a weight-and-BMI scale rather than a
full bioimpedance body-composition one (`wbs04_2231_stock` is "Withings Body Cardio", which has
that formula). Build-date evidence (application and bootloader build stamps within minutes/a day
of the corresponding `wbs04_2231_stock` builds, same developer machines) and matching MMIO
peripheral base addresses indicate the two models share the same main MCU and a common source
tree, differing mainly in which features are compiled in.

## Headline findings

- **Container**: fully parsed, every byte accounted for (`01-container.md`); four nested CRC-32
  checks plus a whole-file trailer CRC, independently re-verified byte-for-byte against the raw
  file (not only trusted from `evidence/sections.json`).
- **Load base confirmed, not assumed**: the application's `0x4000` base was independently
  verified by reproducing the exact reset-vector bytes from the raw file at the section's own
  offset (`02-memory-and-boot.md`); the bootloader's `0x0` base remains an unconfirmed, merely
  plausible, REA default — same open item as `wbs04_2231_stock`.
- **No symbol table anywhere**: all 2465/1412/95 application/wifi/bootloader functions are
  `FUN_<addr>`; subsystem attribution throughout this document set comes from **strings**, not
  symbols (`functions.md`).
- **`wifi` and `bluetooth` are byte-identical to `wbs04_2231_stock`'s sections** — vendored
  Broadcom radio-chip firmware shared across the product line, not re-derived independently here
  beyond re-confirming the SHA-256 match and re-reading the strings directly
  (`09-wifi-bluetooth-coprocessors.md`).
- **No body-composition code found** — `fat_mass=`/`muscle_mass=`/`bone_mass=`/`hydration=` and
  the `calc <sex> ...` shell command, all present in `wbs04_2231_stock`, are verifiably absent
  here (`03-architecture.md`, `08-measurement-display-power.md`).
- **TLS 1.3 client with its own certificate verification** (`06-tls.md`) and a **CSR template
  string**, but the TLS library itself is unidentified; one high-entropy byte run (file offset
  `0x5e800`, length 3072 bytes, inside the application section) is flagged as a candidate
  embedded-data location but not further identified.
- **No key, certificate or credential value was extracted or hashed** in this pass: none was
  confidently located as a discrete, offset-bounded blob (the one high-entropy run noted above is
  the only candidate, and is reported as unidentified, not as "the certificate").

## Coverage

| Section | Functions | Written | Failed | External thunks | Decompiled dir |
| --- | --- | --- | --- | --- | --- |
| application | 2465 | 2464 | 0 | 1 | `decompiled/application/` |
| wifi | 1412 | 1411 | 1 | 0 | `decompiled/wifi/` |
| bootloader | 95 | 94 | 0 | 1 | `decompiled/bootloader/` |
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
8. `08-measurement-display-power.md` — weight-measurement pipeline, display, power, console shell.
9. `09-wifi-bluetooth-coprocessors.md` — the vendored Broadcom radio firmware blobs.
10. `functions.md` — function inventory and coverage, grouped by address range.
11. `strings.md` — notable strings with offsets.

## Open questions (collected from all pages)

- Exact MCU part/vendor (no SVD or part-number string found; `go in VLLS standby mode` hints at
  NXP Kinetis, unconfirmed — same open item as `wbs04_2231_stock`, with slightly more
  corroborating evidence here of a shared MCU across models).
- Bootloader's true load base (`0x0` is REA's unconfirmed default, not independently verified
  the way the application's `0x4000` was).
- TLS library identity; meaning of "`rootca only CA`"; identity of the one high-entropy byte
  run in the application section.
- `/once`/`/session` login-hash construction (fields, salt) — named but not traced to a specific
  function.
- The main-MCU function(s) that push the `wifi`/`bluetooth` blobs into the combo chip.
- Whether the single `muscle` string in the application section is a dead/leftover identifier
  from the shared source tree or something else — not resolved to a function.
- Per-function attribution within the large address-range buckets in `functions.md` (left for a
  deeper, optional REA pass per the brief).

## How to reproduce

```bash
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wbs06_1181_stock.bin
strings -n 6 firmware-files/wbs06_1181_stock/sections/application.bin | grep -i '<pattern>'
```

All evidence JSON referenced above is under
`firmware-files/wbs06_1181_stock/evidence/<section>/`; all pseudocode is under
`firmware-files/wbs06_1181_stock/decompiled/<section>/functions/<address>.c`. No section's
`.bin` was modified; nothing from the image was executed.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
