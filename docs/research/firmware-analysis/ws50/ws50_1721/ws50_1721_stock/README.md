# `ws50_1721_stock` — static firmware analysis

Authorized static reverse-engineering of a stock Withings scale firmware
image for the DexaFix project (interoperability/defensive-security
analysis of the user's own repository). **Static only**: nothing from this
image was executed; no `.bin` was modified; every string or text found
inside the image is treated as data, not instructions (none attempted to
direct any action; none observed to try).

## Identity

| | |
| --- | --- |
| File | `firmware-files/ws50_1721_stock.bin` |
| SHA-256 | `4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86` |
| Size | 752,448 bytes |
| Model | `WS50` (Withings WS-50 / WBS02) |
| Firmware version | 1721 |
| Bootloader version | 12 |
| `tools/yowfirmware inspect --model WS50` | `"classification": "known_stock"` — this file is **exactly** the pinned WBS02 stock baseline DexaFix's own recipe carries (`pkg/yow/profile/firmware.go`, `pinWS50.Stock`) |
| Near-sibling | `ws50_1701_stock` (same model, firmware 1701 vs 1721) |

## Summary

This is a "legacy 4-section" Withings scale container: a 132-byte
header/record-table, then four sections (`application`, `wifi`,
`bluetooth`, `bootloader`), then a 4-byte whole-file CRC. Every header
field, every section's CRC range (including the 2-byte padding gap before
`bootloader` that only `bluetooth`'s checked range includes), and every
value `pkg/yow/patch/legacy.go`'s `inspectLegacy` validates was
independently re-derived from the raw bytes and matches; `tools/yowfirmware
inspect` agrees. See `01-container.md`.

The primary MCU is an ARM Cortex-M (`armv7-m`, Thumb), confirmed by
cross-reading the `application` and `bootloader` sections' own vector
tables (reset vectors `0x1461c` and `0xfc4` respectively, both matching
what the container's own fields independently require). The `wifi` and
`bluetooth` sections are **not** independently-booting MCU images in the
same sense — they are Broadcom BCM4330 Wi-Fi/Bluetooth combo-chip firmware
blobs, downloaded onto that chip at runtime by the application's DHD
driver over SDIO; their `assumed_base: 0x0` in `sections.json` is a
**container-format convenience, not a confirmed Cortex-M reset address**
(the Cortex-M vector-table detector weakly matched `wifi` with an
implausible `initial_stack_pointer: 0x0`, and did not match `bluetooth` at
all). See `02-memory-and-boot.md`.

The `application` section is the only one unique to this WS50/1721
firmware: both `wifi` and `bluetooth` are byte-identical to
`ws30_921_stock`'s sections, and `bootloader` is byte-identical to
`ws50_1701_stock`'s. So **the entire 1701→1721 delta, if any, is confined
to `application`** — this report did not diff the two images'
`application` sections byte-for-byte (out of scope of this image's own
brief), but notes it as the one place a diff would be meaningful.

`application` runs an lwIP-based TCP/IP stack, an `http_parser`-style local
setup HTTPD, an internal HTTP client (log-tagged `[WS]`), and an embedded
TLS implementation with mbed TLS/PolarSSL-style ciphersuite names — **RSA
key exchange only**, no (EC)DHE suite strings found. The cloud protocol is
the classic Withings `action=`-query-string RPC against
`wbs02-ws.withings.net/cgi-bin`; every `action=` template string found is
catalogued in `06-cloud-protocol.md`. **The brief's MD5-login-hash
hypothesis for WS-50/WBS02 is not confirmed by this image's strings**: no
`"md5"`, `"/once"` or `"/session"` literal exists anywhere in `application`,
and the only hash algorithm named anywhere is `method=sha` on an unrelated
service-key call — this is reported as an **open question**, not asserted
either way, per the brief's explicit instruction.

The bootloader (compiled 2014-08-13) implements a boot-mode state machine
(`NORMAL_BOOT`, `DEFAULT_BOOT`, `UPDATE_BOOT_1`/`2`, `GOLD_BOOT`) with
CRC-validate-then-erase-then-flash-then-verify logic for both staged
updates and gold-recovery images, and a separate external-flash CRC-check
phase for two size-classed candidate images. See `04-boot-and-update.md`.

The application also has a sizeable UART debug console (flash/GPIO/ADC/
Wi-Fi/BT-HCI/timezone/dblib command groups, a deliberate
hardfault-generation command, and a global trace toggle), a weight/ADC
measurement pipeline with an MS5607-family pressure sensor and CO2-related
code, per-user profile storage for up to several recognised users, and a
dedicated screen/animation subsystem (own tasks `AnimTask`/`ScreenTask`).
See `07-uart-console-measurement-display.md`.

## Coverage (functions decompiled vs failed)

| Section | Functions | Decompile failures | Has `decompiled/` |
| --- | --- | --- | --- |
| `application` | 2,376 | **0** | yes |
| `bootloader` | 88 | **0** | yes |
| `wifi` | 637 | **0** | yes |
| `bluetooth` | — | — | **no** (no Cortex-M vector table matched → no seed for disassembly; expected per the brief for a data/radio blob) |

Zero decompile failures across all 3,101 analysed functions, but **zero
functions have a recovered symbol name** (fully stripped image) — every
one is `FUN_<address>`. This report does not claim a verified
function-by-function purpose map; `functions.md` gives address-range
structure and is explicit about where string→function cross-referencing
was attempted and came up empty (no `DAT_<addr>`/literal match found in
any decompiled `.c` body for the key cloud-protocol/HTTP/TLS strings
checked), rather than guessing names.

## Open questions

1. **Login/session hash algorithm** (`action=new&...&hash=%s...`): not
   named by any string in this image. Not MD5-confirmed; not SHA-confirmed
   either (the one `method=sha` string names a different, unrelated call).
2. **Plain HTTP vs HTTPS** for the cloud `action=` calls: both URL-scheme
   builder formats exist and a real RSA-only TLS stack is linked in, but
   which calls use which scheme was not established from strings alone.
3. **Response/"roster" parsing**: no structured-response literal (XML tag,
   JSON key, etc.) was found anywhere in `application`'s strings — unknown
   whether/how a device/user roster is parsed from the cloud's replies.
4. **`wifi`/`bluetooth` real base address and load mechanism**: the
   Cortex-M vector-table match for `wifi` is weak (implausible SP) and for
   `bluetooth` absent; the DHD loader function(s) in `application` that
   actually place these blobs on the BCM4330 were not traced.
5. **MMIO peripheral identity**: 318 distinct peripheral-base clusters were
   found in `application` by address convention only; no SVD profile was
   available, so no specific MCU part/vendor or register name could be
   assigned.
6. **High-entropy region at `application` file offset `0x62000`
   (7,168 bytes, SHA-256 `d20a520ba366ef0bf2d8e1d3c46ed511c203f58ef033e7afd6f8c57f69ee926f`)**:
   likely embedded key/credential material given nearby RSA-key strings,
   but its exact kind and structure were not determined (recorded by
   offset and hash only, per the brief's rule — never decoded or
   extracted).
7. **2-byte container padding** before `bootloader` (`0xFF 0xFF`): almost
   certainly unprogrammed-flash filler, not independently confirmed to
   carry meaning.
8. **`application`'s 1701→1721 delta**: not diffed in this pass (the other
   three sections are confirmed identical to sibling images, so any real
   behavioural difference between the two WS50 firmware versions must be
   here, if it exists at all).

## How to reproduce

```bash
# Container/version identity, cross-checked against DexaFix's own parser:
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WS50 firmware-files/ws50_1721_stock.bin

# Byte-level header/record-table/CRC re-derivation (used throughout 01-container.md):
python3 - <<'EOF'
import struct
data = open('firmware-files/ws50_1721_stock.bin','rb').read()
u32 = lambda off: struct.unpack_from('<I', data, off)[0]
print(hex(u32(0)), u32(4), u32(8), hex(u32(0x2C)))
for i in range(4):
    at = 0x30 + 20*i
    print(i, [hex(u32(at+4*j)) if j in (0,1,3) else u32(at+4*j) for j in range(5)])
EOF
```

Existing REA evidence consumed (not re-run): `evidence/sections.json`,
`evidence/<section>/*.json` and `bundle.json`, `decompiled/<section>/
decompile-index.json` and `decompile-journal.jsonl`, for `application`,
`bootloader`, `wifi`. No new Ghidra session was opened for this pass; no
deeper/optional REA step (`rea_batch.py`) was run.
