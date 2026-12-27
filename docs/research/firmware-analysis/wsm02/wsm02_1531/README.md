# wsm02_1531_stock — static analysis

**Identity (observed).** Withings **WSM02 — Sleep Analyzer** (an under-mattress
**pneumatic sleep-tracking mat**, successor to the WSM01 Aura mat), stock
firmware **version 1531**, legacy four-section container.

- File: `firmware-files/wsm02_1531_stock.bin`, **863 768 bytes**.
- SHA-256: `d58bbd24cd2dbff5362450216f64e3a6827dd880c9ff48e05fd9524a34e68f26`.
- Recognised in `pkg/withings/model/firmware.go:42` as `Sleep Analyzer (WSM02)`
  v1531 (`https://cdnfw.withings.net/wsm02/wsm02_1531_fMvB9s.bin`).
- This is **authorized static analysis only** — nothing from the image was
  executed; every embedded string is treated as DATA.

## One-paragraph summary

The image is a legacy Withings container: a 0x84-byte header + four sections
(application / wifi / bluetooth / bootloader) + a 4-byte whole-file CRC, with all
three container CRCs and all four per-section CRCs verified. The **application**
(ARMv7-M Thumb, load base `0x4000`, reset `0x1981C`, 2242 functions) runs
**FreeRTOS** with lwIP + httpd + mDNS, a Broadcom **DHD** driver, a TLS client,
the Withings **"WS" cloud session protocol** to `ws.withings.net`, **WPP v3**
BLE, a **VASISTAS** banked time-series DB on external flash, and the device's
defining subsystem: a **pneumatic pressure sensor** (inflatable cushion + pump +
valve → mmHg ADC) feeding **sleep-stage / heart-rate / HRV / presence**
analytics. The **wifi** and **bluetooth** sections are **Broadcom BCM43430A1 /
BCM4343A1 combo-radio firmware blobs** (the wifi blob is byte-identical across
WSM02 revisions and shared with `sct01_1401`). A 16 KiB **bootloader** CRC-checks
internal + external firmware before boot.

## Headline findings

1. **Not a scale — confirmed from the bytes.** The application contains a full
   pneumatic-sensing + sleep-analytics pipeline and self-identifies as WSM02
   (`board_wsm02.h`, `appname=WSM02`, `WPP_CMD_WSM_GENERAL_SETTINGS`,
   `_withings-wsm02-bridge`), and contains **no** impedance / body-composition /
   load-cell / display / weigh-in string. (`09-sensor-sleep.md` §4)
2. **Sensing is pneumatic, like WSM01** (pump/valve/mmHg), not radar.
   (`09-sensor-sleep.md`)
3. **Container fully accounted for**, every byte, all 7 CRCs verified; matches
   DexaFix's `legacy.go` parser field-for-field. (`01-container.md`)
4. **Radio blobs are shared third-party vendor firmware** (BCM43430 WLAN
   v7.45.45.17; BCM4343 BT); the WLAN blob is identical to the 6201 sibling and
   to `sct01_1401`. (`10-wifi-bluetooth-coprocessors.md`)
5. **Cloud = Withings WS session API** (`action=new&auth&hash`, `create`,
   `store`/`storewamhf`, `v2/measure`, `v2/certificate`) over HTTPS to
   `ws.withings.net`, with only **RSA-key-exchange TLS cipher suites** (no
   forward secrecy). (`06-network-protocol.md`, `07-tls.md`)

## Coverage

| Section | Functions | `.c` written | no-body / failed | Decompiled? |
| --- | --- | --- | --- | --- |
| application | 2242 | 2241 | 1 external | yes |
| bootloader | 90 | 89 | 1 external | yes |
| wifi (Broadcom WLAN blob) | 1412 | 1411 | 1 failed | yes (vendor code) |
| bluetooth (Broadcom BT blob) | — | — | — | no (data blob) |
| **total** | **3744** | **3741** | **2 external + 1 failed** | — |

3741 of 3744 enumerated functions have pseudocode (matches the brief's ~3741).
All function names are Ghidra placeholders (symbol-less image).

## Pages

- `01-container.md` — header, records, CRC schemes, byte map, parser cross-check
- `02-memory-and-boot.md` — Cortex-M, load bases, reset vectors, memory map
- `03-architecture.md` — FreeRTOS, tasks, libraries
- `04-boot-and-update.md` — bootloader + Wi-Fi/BT firmware update
- `05-storage-vasistas.md` — external flash + VASISTAS banked DB
- `06-network-protocol.md` — setup httpd/mDNS + Withings WS cloud protocol
- `07-tls.md` — TLS client, ciphers, what is verified
- `08-ble-wpp.md` — BLE GATT + WPP v3 command dispatcher
- `09-sensor-sleep.md` — pneumatic sensing + sleep analytics (device core)
- `10-wifi-bluetooth-coprocessors.md` — Broadcom radio blobs
- `functions.md`, `strings.md` — inventories

## Open questions

- Host MCU exact part number (vendor/model) — unknown (no part string).
- TLS server-certificate verification policy (CA pinning? hostname check?) and
  whether a trust anchor is embedded — not resolved from strings
  (`07-tls.md` §3). No extractable key/cert bytes were located.
- Exact VASISTAS record layout; per-string handler-function addresses (needs
  xref analysis not run in this pass).

## Reproduce

```
# byte map + CRC verification (read-only, pure python stdlib)
python3 -I - <<'EOF'
import binascii
d=open('firmware-files/wsm02_1531_stock.bin','rb').read(); n=len(d)
u=lambda o:int.from_bytes(d[o:o+4],'little'); crc=lambda b:binascii.crc32(b)&0xffffffff
assert u(0)==n and u(4)==1 and u(0x2c)==0x500001 and u(8)==1531
assert u(0x28)==crc(d[:0x28]) and u(0x80)==crc(d[0x2c:0x80]) and u(n-4)==crc(d[:n-4])
print('container OK, version', u(8))
EOF

# section hashes
sha256sum firmware-files/wsm02_1531_stock/sections/*.bin

# parser cross-check (errors: WSM02 has no scale recipe — expected)
cd /workspaces/dexa-fix && go run ./tools/yowfirmware inspect --model WSM02 firmware-files/wsm02_1531_stock.bin
```

Artefacts produced centrally (do not re-run the bulk decompile):
`decompiled/<section>/functions/*.c`, `evidence/<section>/*.json`,
`evidence/sections.json`.
