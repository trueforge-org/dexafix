# WBS06 stock firmware v551 — static analysis

## Identity

| Field | Value |
| --- | --- |
| File | `firmware-files/wbs06_551_stock.bin` |
| Size | 838,532 bytes |
| SHA-256 | `670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27` |
| Model | WBS06 ("Withings Body") |
| Container firmware version | 551 |
| DexaFix classification (`go run ./tools/yowfirmware inspect --model WBS06 ...`) | `known_stock` — one of `pkg/yow/patch/patch.go`'s named `stockProfiles["WBS06"]` entries, flagged as carrying an older BCM4343A1 Bluetooth payload than the pinned v1181 baseline (`pkg/yow/profile/firmware.go`) |

## Summary

WBS06 v551 is a four-section legacy container (application + Wi-Fi +
Bluetooth + bootloader, each CRC-32 checked, plus two header CRCs and a
whole-file trailer CRC — fully parsed and cross-checked byte-for-byte in
`01-container.md`). The application runs on an ARM Cortex-M (Thumb-2),
load base `0x4000`, reset vector `0x16E54`, on top of Broadcom's **WICED**
Wi-Fi SDK (`lwIP` TCP/IP, a small RTOS, a bundled TLS/crypto library) with
an HTTP(S) client to `ws.withings.net`. Wi-Fi is a **Broadcom BCM43430A1**
combo-chip coprocessor image (v7.45.45.17, dated 2016-06-19); Bluetooth is
a **BCM4343A1** controller payload (26 MHz WLBGA reference design). The
bootloader (version 4, built 2018-11-27) supports a dual-bank "UPDATE
BOOT"/"GOLD BOOT" recovery scheme against an external SPI NOR flash
(Macronix **MX25R1635F**). Strong terminology evidence (`VLLS` standby
mode) points to an **NXP/Freescale Kinetis** Cortex-M host MCU, though no
exact part number was confirmed. No impedance/body-composition strings
were found anywhere in the image — this model appears to be weight-only,
consistent with its "Body" (not "Body Cardio"/"Body+") product naming.

## Headline findings

- **Container parser fully cross-checked** against
  `pkg/yow/patch/legacy.go` (`inspectLegacy`): every field, every CRC
  scheme (including the 3-byte-pad quirk for the `wifi` and `bluetooth`
  records, where the record's declared `size` is 3 bytes short of the
  actual CRC'd range to the next record), and every redundancy check
  (duplicated size/CRC/offset fields, version repeated at the end of the
  application section, bootloader version repeated at the end of the
  bootloader section) was recomputed independently from the raw bytes and
  matches the Go code's own account. `go run ./tools/yowfirmware inspect`
  agrees (`known_stock`, version 551).
- **Boot path confirmed** from the vector table evidence: reset vector
  `0x16E54` matches both the computed value from the raw bytes and Ghidra's
  independently-named `entry` symbol; the bootloader (reset vector `0x9D8`)
  hands off to it after an optional staged update.
- **Four cloud-protocol functions located** by a literal-pool
  cross-reference method (not symbol-table-based): the host-string
  builder, the `/once`-style challenge request to `v2/certificate`, the
  `/session` login/auth-answer builder, and the firmware-update-check
  function (`07-cloud-protocol-and-tls.md`, `functions.md`). A full
  vocabulary of 10 `action=` query-string values was recovered.
- **TLS caveat:** DexaFix already has a verified, address-level account of
  stock WBS06 TLS behaviour (`docs/developer/31-stock-tls-verification.md`)
  — single embedded Ed25519 model CA, no hostname check, 800-byte record
  cap — but that account is built from the **v1181** stock image, not this
  v551 image. This pass corroborates the same TLS/crypto library's
  presence via its OID/cipher-suite name table in v551's strings, but
  could **not** locate the embedded certificate bytes in this image and
  did not re-run the address-pinned disassembly; v551's TLS behaviour is
  not independently confirmed.
- **Subsystems documented from string evidence:** Wi-Fi driver/manager,
  Bluetooth GATT/SMP/HCI, storage (dual-bank external-flash firmware
  staging), weighing (per-corner strain-gauge bridges with affine
  calibration), display (two supported LCD controllers with a fallback),
  power (VLLS standby, named power rails, battery calibration), and the
  UART debug console (a full command shell covering every subsystem).

## Coverage

| Section | Functions | Decompiled | Failed |
| --- | --- | --- | --- |
| `application` | 2,295 | 2,295 (100%) | 0 |
| `wifi` | 1,412 (incl. 1 failure + 1 header record) | 1,411 | 1 (`0x19a98`, `execution_failure`, branch target outside the mapped window) |
| `bootloader` | 94 | 94 (100%) | 0 |
| `bluetooth` | n/a (data/radio blob, not disassembled) | — | — |

Of 3,800 functions across the three code sections, all but one decompiled
cleanly; see `functions.md` for the failure detail and the size/coverage
breakdown, and `decompiled/<section>/decompile-journal.jsonl` for the raw
per-function record. Only ~6 functions (plus the reset handler) were tied
to a specific purpose in this pass, via string/literal-pool evidence —
everything else is unidentified `FUN_<address>` code with no symbol or
cross-reference recovered; see `functions.md`'s "Functions identified by
evidence" table for the full, honest list.

## Open questions

- Exact host MCU part number (Kinetis family inferred, not confirmed).
- Embedded TLS certificate location and v551-specific ClientHello/cipher
  behaviour (not re-verified from v1181's known addresses).
- Exact GATT service/characteristic UUIDs for the BLE WPP transport.
- Named power-rail table (`<pwr>` values).
- Call sites for several cloud actions (`probe`, `create`, `fire`,
  `getforscale`, `getforecast`, `go.withings.com`).
- Whether WBS06 truly has no impedance hardware or merely an unused code
  path (absence-of-evidence, not evidence-of-absence).

## How to reproduce

```bash
# Container cross-check
cd /workspaces/dexa-fix
go run ./tools/yowfirmware inspect --model WBS06 firmware-files/wbs06_551_stock.bin

# Byte-level header/CRC recomputation (python3, stdlib only)
python3 - <<'PY'
import struct, zlib
data = open('firmware-files/wbs06_551_stock.bin', 'rb').read()
u32 = lambda off: struct.unpack_from('<I', data, off)[0]
assert u32(0) == len(data)
assert u32(0x28) == zlib.crc32(data[:0x28]) & 0xffffffff
assert u32(0x80) == zlib.crc32(data[0x2c:0x80]) & 0xffffffff
assert u32(len(data)-4) == zlib.crc32(data[:len(data)-4]) & 0xffffffff
print("container header + whole-file CRC check: OK")
PY

# Strings (ASCII runs, 5+ printable chars) per section
python3 -c "
import re
for name in ['application','wifi','bluetooth','bootloader']:
    data = open(f'firmware-files/wbs06_551_stock/sections/{name}.bin','rb').read()
    n = len(list(re.finditer(rb'[\x20-\x7e]{5,}', data)))
    print(name, n, 'strings')
"
```

Pseudocode for any identified function is under
`decompiled/application/functions/<address>.c` (etc. for `wifi`,
`bootloader`); evidence JSON (entropy, architecture candidates, vector
table, MMIO scan) is under `evidence/<section>/`.
