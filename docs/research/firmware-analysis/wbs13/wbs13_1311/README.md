# WBS13 Body Smart — stock firmware 1311 (static analysis)

**Authorized static reverse-engineering** for the DexaFix interoperability /
defensive-security project. No code from the image was executed; no `.bin` was
modified; all embedded text is treated as data.

## Identity

| | |
|---|---|
| Model | WBS13 (Withings **Body Smart**) |
| Firmware version | 1311 (build `2025-07-08 14:25:11+02:00 on psiclet-P15v`) |
| File | `firmware-files/wbs13_1311_stock.bin`, 1,213,984 bytes |
| Whole-image SHA-256 | `e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217` |
| DexaFix classification | `known_stock` (via `tools/yowfirmware inspect --model WBS13`) |
| CPU | ARM Cortex-M, Thumb-2; analysed as ARMv8-M main (assumption). Peripheral map points at the STM32WB/WBA wireless-MCU family. |

Container: an 88-byte TLV header (magic `01 00 50 00`) + four contiguous
sections, every byte accounted for, all CRC-32 verified:

| Section | Kind | Size | Version | Base | Role |
|---|---|---|---|---|---|
| application | 1 | 665,680 | 1311 | `0x08008000` | product firmware (this analysis' focus) |
| bootloader | 4 | 32,768 | 2 | `0x08000000` | CRC-gated multi-image flasher |
| wireless | 12 | 78,052 | `0x010E0E01` | — | opaque STM32 BLE radio stack (FUS-updated) |
| wifi | 13 | 437,396 | 0 | `0x0` | Broadcom/Cypress WLAN chip firmware (shared across models) |

## One-paragraph summary

The WBS13 is a dual-radio (STM32WB/WBA-class) smart scale. The STM32 application
runs an RTOS with a Wi-Fi host driver (WICED/Broadcom), a BLE/WPAN stack and the
WPP application protocol, a flash key/value store (DBLIB) with dual-bank
firmware, a MAX30009 bio-impedance front end plus load-cell weighing, and a
**picotls TLS 1.3** client that speaks the Withings owner/cloud protocol to
`ws.withings.net`. It measures weight and complex bio-impedance at 6.25 kHz and
50 kHz and computes body composition on-device (the "suizei" BIA algorithm),
then uploads weight, impedance and composition to the cloud as Withings measure
groups over an HTTP(S) session opened with a `/once` nonce and a SHA-256
`/session action=new` login.

## Headline findings

1. **Cloud login fully mapped.** `/once` (`FUN_0804746C`) fetches the nonce;
   `/session action=new` (`FUN_08047C20`) sends `auth` (MAC), a SHA-256 `hash`
   and `hashmethod=sha256` plus device state, then parses `sessionid`. Host is
   chosen by `FUN_080459CC` from DBLIB item `0xD1` (default `ws.withings.net`).
   All the vendor `action=…` endpoints were recovered (`08-cloud-protocol.md`).
2. **TLS verification confirmed against the bytes.** picotls TLS 1.3,
   **Ed25519-only**, verifies the server against **one compiled-in self-signed
   `CN=WBS13` Ed25519 CA** (230 B DER at `0x080A9BF7`, referenced by the
   `{ptr,len}` pair `{0x080A9BF7,230}` at `0x08083598`; SHA-256
   `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab`). The
   verifier `FUN_080285FC` does **no hostname/SAN check** (read in full). This
   reproduces and extends `docs/developer/31-stock-tls-verification.md`; every
   address that doc cites resolves to a real function/data object here
   (`09-tls.md`).
3. **Body-composition path.** MAX30009 BioZ driver + two-frequency complex
   impedance → the `suizei` BIA compute (`FUN_0801361C`) → fat/fat-free/water/
   muscle/bone/visceral/BMR/metabolic-age, plus BCG+IPG heart rate — the source
   of Withings impedance types 177/178/189, phases 201–203, status 207
   (`10-measurement-body-composition.md`).
4. **Container cross-check passes.** DexaFix's own parser accepts this image as
   `known_stock` WBS13 1311; all header/section CRCs recomputed here match
   (`01-container.md`).

## Coverage

| Section | Functions | Decompiled | Failed |
|---|---|---|---|
| application | 2922 | **2922 (100%)** | 0 |
| bootloader | 184 (+7 external SRAM stubs) | **184 (100%)** | 0 |
| wifi | 1531 | 1530 (99.9%) | **1** |
| wireless | — (radio blob, not decompiled) | — | — |

Total: **4,636 functions decompiled, 1 failed.** The one failure is `FUN_000200E0`
in the third-party Broadcom WLAN blob (non-contiguous): Ghidra pcode generation
runs away into an out-of-image address (`r0x008477F0`) even after raising the
payload allowance to 400 MiB (two retries via the REA helper, in a private
process). It is WLAN-chip code, not Withings/DexaFix logic, so it does not affect
any protocol/TLS/measurement finding.

## Open questions

- Exact silicon part number (STM32WB55 vs STM32WBA; ARMv8-M is an analysis
  assumption, not proven).
- Inside the X.509 chain verifier `FUN_0804BC40`: whether notBefore/notAfter and
  a chain-depth limit are enforced (not fully traced; matches the doc's open
  unknown).
- Contents of the two small high-entropy blobs in the application (section
  offsets `0x72400`, 1 KiB; `0x788C0`, 4 KiB) — packed tables or keys, unknown.
- The exact byte string hashed for the login (`"<auth>:<secret>:<once>"` is the
  server contract from the design doc; the firmware confirms method and fields,
  not the separator bytes).
- The `0x010E0E01` wireless version decomposition (type/major/minor/patch) is
  inferred.

## How to reproduce

- Container + parser cross-check: `cd /workspaces/dexa-fix && go run
  ./tools/yowfirmware inspect --model WBS13 firmware-files/wbs13_1311_stock.bin`
  (read-only). CRCs: standard zlib CRC-32 over the byte ranges in
  `01-container.md`.
- Sections, per-function pseudocode and evidence JSON are the pre-existing
  central artefacts under `sections/`, `decompiled/<section>/` and
  `evidence/<section>/`. Function↔string mapping: locate the little-endian
  pointer to a string's VA in the literal pools and map it to the owning function
  (`functions.md`).
- The single failed wifi function was retried with
  `python3 /config/tools/rea-batch/rea_batch.py CALLS.json OUTDIR` opening
  `sections/wifi.bin` as raw-binary arm/armv7-m, base `0x0`, entry `0x2258`, with
  `ghidra.decompile_max_payload_mib = 400`; it still fails as above.

## Document set

`01-container.md`, `02-memory-and-boot.md`, `03-architecture.md`,
`04-boot-and-firmware-update.md`, `05-storage-and-flash.md`, `06-wifi.md`,
`07-bluetooth-wpp.md`, `08-cloud-protocol.md`, `09-tls.md`,
`10-measurement-body-composition.md`, `11-display-recognition-console-power.md`,
`functions.md`, `strings.md`.
