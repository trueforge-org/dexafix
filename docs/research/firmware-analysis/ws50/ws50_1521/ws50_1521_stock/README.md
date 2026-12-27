# ws50_1521_stock — Withings WS-50 (WBS02) firmware analysis

Static reverse-engineering for the DexaFix project. **Static only**: nothing in
the image was executed; no `.bin` was modified; embedded text is treated as
data.

## Identity

| | |
| --- | --- |
| File | `firmware-files/ws50_1521_stock.bin` |
| Size | 700 692 bytes |
| SHA-256 | `4870fceaec43e1ed63dd16745d0cb1e94fad576718e9cba7f27a5d25ff0c2559` |
| Model | **WS-50 / Withings Body**, YOW key **WBS02**, Bluetooth **Classic** |
| Firmware version | **1521** (older than the recipe-pinned 1721 stock) |
| MCU | ARMv7-M Thumb-2, **inferred NXP/Freescale Kinetis** (VLLS low-power), 64 KiB SRAM |
| Radio | Broadcom **BCM4330** combo (Wi-Fi + BT Classic), SDIO, via DHD driver |
| App build date | 2015-03-09 (string `[Withings] Compile date : Mon Mar 9 … 2015`) |

## Summary

A legacy 4-section Withings container (application + wifi + bluetooth +
bootloader). The application is the WS-50 product firmware: a multitasking RTOS
with lwIP TCP/IP + HTTP, an lwbt Bluetooth-Classic stack with Apple iAP and the
Withings **WPP** pairing/push protocol, a Broadcom BCM4330 Wi-Fi driver, a
weight + bioimpedance measurement subsystem, a segment-LCD UI, a dual-bank
**DbLib** settings store, and a Withings cloud client that speaks a
**plaintext-HTTP, `action=…`-query owner protocol** with an **MD5** login hash.
The wifi and bluetooth sections are shared Broadcom radio images (byte-identical
to ws30_921 and to the WBS02 recipe baseline); the bootloader is the Withings
first-stage boot (version 12).

## Headline findings

1. **Container fully accounted, byte-for-byte**, and every CRC (3 container +
   4 section + whole-image) independently recomputed and matched
   (`01-container.md`). The bluetooth section CRC includes 2 `0xFF` pad bytes,
   as `sections.json` records.
2. **Cloud transport is cleartext HTTP with an MD5 login hash** — no TLS/SSL
   and no SHA-256 anywhere in the application (MD5 sine constant `0xd76aa478`
   at app off `0x41324`; SHA-1 present for Wi-Fi WPA). Confirms the brief.
   (`04-cloud-protocol.md`)
3. Full **WPP command inventory** and the Wi-Fi-setup CGI endpoints
   (`/cgi-bin/probe|wifi_scan|wifi_connect`) recovered from strings, with the
   dispatcher located at `FUN_000110b4` (`05-bluetooth-wpp-and-wifi.md`).
4. **wifi = Broadcom BCM4330 WLAN FW v5.90.195.104 (2012)**, bluetooth = its BT
   controller image; both shared across models (`07-radio-and-bootloader.md`).
5. **Parser cross-check:** `yowfirmware inspect --model WS50` validates the
   whole container (incl. the radio/bootloader baseline, which matches
   byte-for-byte) and fails only at the stock-pinned runtime-version offset,
   because 1521 predates the recipe's pinned 1721 baseline — expected
   (`01-container.md`).

## Coverage

- Functions: **2854 decompiled, 0 failed** (application 2129, bootloader 88,
  wifi 637; bluetooth not decompiled — radio blob). Journals report every
  function `written`.
- The image is **symbol-less**; subsystem identity comes from strings tied to
  file offsets and from 9 inferred anchor functions (`functions.md`). Most
  function names remain `FUN_<addr>` / unknown, as stated.

## Open questions

- **MD5 login-hash preimage** (which secret + nonce bytes are hashed for
  `action=new&…&hash=%s`) — not reconstructed; `once` is the nonce channel.
- **Live cloud hostname** — built at runtime / stored in DbLib config, not a
  plaintext string here.
- **Bootloader update authentication** (signature vs CRC-only) — the bootloader
  is stripped of strings and its verify routine was not named.
- **Exact Kinetis part** and the "CO2" measure channel's physical meaning.
- WS50 profile lists EnrolledFirmware `[1721, 1023]`; **1521 is not enrolled**,
  so DexaFix would not currently accept this firmware version at enrolment.

## Reproduce

```bash
# parser cross-check (read-only; exits 1 at the runtime-version pin, expected)
cd /workspaces/dexa-fix && go run ./tools/yowfirmware inspect --model WS50 \
  firmware-files/ws50_1521_stock.bin

# CRCs (CRC-32/IEEE) and header fields: see 01-container.md
# strings with offsets:
strings -t x -n 5 firmware-files/ws50_1521_stock/sections/application.bin
```

Evidence lives in `evidence/<section>/` (entropy, strings, arch candidates,
vector table, MMIO, procedure summary, bundle) and `evidence/sections.json`;
pseudocode in `decompiled/<section>/functions/<address>.c`.

## Files

`01-container.md`, `02-memory-and-boot.md`, `03-architecture.md`,
`04-cloud-protocol.md`, `05-bluetooth-wpp-and-wifi.md`,
`06-measurement-display-storage.md`, `07-radio-and-bootloader.md`,
`functions.md`, `strings.md`.
