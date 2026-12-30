# `wbs05_1651_stock` — Withings Body+ (WBS05) stock firmware, v1651

Static reverse-engineering report. Authorized interoperability/defensive-security analysis for
the DexaFix project; see `/workspaces/dexa-fix/AGENTS.md` and
`/config/tools/rea-batch/AGENT_BRIEF_scale.md` for scope and rules. No code was executed from
this image; no `.bin` file was modified.

## Identity

| | |
| --- | --- |
| Model | WBS05 ("Withings Body+") |
| Firmware version | `1651` |
| Bootloader version | `6` |
| File | `firmware-files/wbs05_1651_stock.bin` |
| File size | `919180` bytes (`0xe068c`) |
| File SHA-256 | `6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc` |
| DexaFix classification | `known_stock` for model `WBS05` (`go run ./tools/yowfirmware inspect --model WBS05 ...`) |
| Container shape | legacy 4-section (`application`, `wifi`, `bluetooth`, `bootloader`), per `pkg/yow/patch/legacy.go` |

Section hashes (`evidence/sections.json`):

| Section | Size | Version/detail | SHA-256 |
| --- | --- | --- | --- |
| application | 503080 | fw `1651` | `33fac77150980ce8ebe07a07d5e5795debc5eaf7ddee44ef08174c8f27fd70f6` |
| wifi | 363805 | — | `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af` (byte-identical to `wbs04_2231_stock/wifi.bin`) |
| bluetooth | 35769 | — | `6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74` (byte-identical to `wbs04_2231_stock/bluetooth.bin`) |
| bootloader | 16384 | bootloader `6` | `7c98ce517de31c25b2638f979462a4d0c720c551e2dd75fc2561443ca124add3` |

## Summary

This is a four-section Withings Body+ (WBS05) scale firmware image, verified byte-exact against
DexaFix's own container parser (`pkg/yow/patch/legacy.go`, via `tools/yowfirmware inspect`). The
**application** section (Cortex-M, confirmed **NXP/Freescale Kinetis** from embedded `Kinetis`/
`VLLS`/`pmc` strings — not the originally-assumed generic Cortex-M family) runs a WICED-derived
RTOS stack (WWD Wi-Fi driver, lwIP, an `http_parser`-shaped HTTP client/server, an unidentified
embedded TLS stack with EC/ECDSA client-identity provisioning) talking to a **Broadcom BCM4343A1/
BCM43438** Wi-Fi+Bluetooth combo radio over two firmware sections (`wifi.bin` = radio-side ARM
code; `bluetooth.bin` = a Broadcom BT HCI config blob, not code). It implements Withings' cloud
"WsLib" protocol (`/once`+session login, a multi-user roster, SHA-256-hashed login actions for at
least one call), a full bio-impedance body-composition measurement pipeline (6 selectable
excitation frequencies, factory calibration at 50/100/150 kg), dual-LCD-controller display
support (ST7567A/UC1601) with its own animation task, classic BT (SPP + Apple iAP2) and BLE GATT
support, and a full interactive debug shell over UART exposing nearly every subsystem above as
console commands. The **bootloader** section implements a two-stage (`UPDATE_BOOT_1/2`) field
update path plus a separate `GOLD_BOOT` factory-recovery path, both backed by a CRC-checked
external-flash block store (`FWBLK%d`) that the application's Bluetooth stack also reuses for its
own dual-bank radio firmware.

## Headline findings

- **Container**: every byte of the outer container (header, 4 section records, 3 CRC-32 words,
  padding) is accounted for and independently re-derived from the raw bytes; it matches
  `pkg/yow/patch/legacy.go`'s checks exactly (`01-container.md`).
- **MCU family corrected mid-analysis**: initial MMIO-address-range reasoning suggested a
  generic/STM32-like Cortex-M part; literal strings (`Kinetis address 0x%x`, `pmc`, `vlls`)
  later confirmed this is an **NXP/Freescale Kinetis** MCU (`02-memory-and-boot.md`,
  `11-uart-console.md`). This correction is recorded explicitly rather than silently fixed, per
  this report's own evidence trail.
- **Radio firmware is shared across models**: `wifi.bin` and `bluetooth.bin` in this WBS05 image
  are byte-identical to the same two sections already catalogued under `wbs04_2231_stock/`; only
  `application.bin` and `bootloader.bin` differ between the two captures analysed so far.
- **The `/once`/session cloud login flow the brief asked about is directly present**, named
  `WsLib` in the firmware's own log strings (`__WsLib_Once`, `WsLib_StartSession`), with a
  roster parser (`DBLIB_IE_USERS`, "%d user(s) parsed") and an explicit `hashmethod=sha256` login
  variant (`07-cloud-protocol.md`).
- **TLS client-identity provisioning is per-device**, not a shared firmware secret: the image
  carries a CSR template and key-generation error strings rather than a static embedded
  certificate (`08-tls.md`); no embedded private key or CA certificate was located and hashed
  in this pass.
- **Measurement**: a full 6-frequency bio-impedance front-end with on-device fat/muscle/bone/
  hydration computation and an explicit result algorithm-version tag, matching the shape of
  values DexaFix's own server-side estimate pipeline consumes (`09-measurement.md`).

## Coverage

| Section | Functions | `written` | `external` | `failed` |
| --- | --- | --- | --- | --- |
| application | 2633 | 2632 | 1 | 0 |
| wifi | 1412 | 1411 | 0 | 1 |
| bootloader | 95 | 93 + entry | 1 | 0 |
| bluetooth | 0 (data blob, not disassembled) | — | — | — |
| **Total** | **4140** | **4136** | **2** | **1** |

Symbol recovery: **61** of 4140 functions have a non-synthetic name, and every one of those is
only `entry` or a Ghidra-detected `thunk_FUN_<addr>` trampoline — no original symbol or debug
info survived; see `functions.md` for the full breakdown and address-range grouping.

## Open questions

- No embedded CA certificate or private key blob was located and hashed (checked, not found in
  this pass — see `strings.md`'s credentials section and `08-tls.md`).
- The specific TLS library and Kinetis sub-family were not identified by name.
- No pseudocode function across the 4140-function inventory was individually attributed by
  address to a specific string this report cites (all subsystem attribution is string-literal-
  based); a deeper pass with REA's call-graph tools (per the brief's "Deeper REA" section, in a
  private Ghidra session) could close this gap, starting with the 95-function `bootloader` and
  the one `failed` `wifi` function (`FUN_00019a98`, Ghidra decompiler payload exhaustion).
- `wifi.bin`'s one `failed` function was not independently disassembled/analysed by hand in this
  pass.
- The physical bus between the application MCU and the BCM4343A1 combo chip was not confirmed.
- The user-auto-recognition algorithm (if any) referenced by the single `user_id=%d` log line was
  not located.

## How to reproduce

```bash
# Container cross-check
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WBS05 firmware-files/wbs05_1651_stock.bin

# Raw container header parse (this report's exact numbers in 01-container.md)
python3 -c "
import struct
data = open('firmware-files/wbs05_1651_stock.bin','rb').read()
u32 = lambda off: struct.unpack_from('<I', data, off)[0]
print(hex(u32(0)), u32(8), hex(u32(0x2C)))
"

# Section strings (used throughout 02-*.md .. 11-*.md)
cd firmware-files/wbs05_1651_stock/sections
strings -n 6 application.bin | less
strings -n 7 bluetooth.bin | head
strings -n 6 wifi.bin | less
strings -n 4 bootloader.bin | less
```

No Ghidra/REA session was opened by this agent beyond reading the pre-existing
`decompiled/`/`evidence/` artefacts (per the brief: "build on this, do not re-run the bulk
decompile"). All analysis above is static; nothing in this image was executed.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
