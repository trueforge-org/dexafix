# wbs04_1751_stock — Withings Body Cardio (WBS04) firmware, v1751

Static reverse-engineering notes for the DexaFix project. **Static analysis only**;
nothing in the image was executed, no `.bin` was modified, and every string quoted
below is treated as data. Every claim is marked **observed** (seen in the bytes /
evidence), **inferred** (reasoned from observed facts) or **unknown**.

## Identity

| Field | Value | Basis |
| --- | --- | --- |
| Image file | `firmware-files/wbs04_1751_stock.bin` | observed |
| File size | 902512 bytes (0xDC570) | observed (hdr @0x00) |
| Image SHA-256 | `da1e9bc5651e458c5d6ba1610e8fbb3fe265c77ee1ee3e0bc3d3c27eb68ea975` | observed |
| Model | WBS04 = Withings **Body Cardio** | observed (string `Body Cardio` @app 0x70dd7; `appname=WBS04` @app 0x7bc11) |
| Application version | **1751** | observed (hdr @0x08 = 0x6D7; record detail @0x40) |
| Bootloader version | **11** | observed (record detail @0x7C = 0x0B; trailer @0xDC568) |
| Build timestamp | **2018-09-25 10:04:18 +02:00** (builder host `laptop-GCO`) | observed (string `@2018-09-25 10:04:18+02:00 on laptop-GCO` @app 0x7f387) |
| CPU / ISA | ARM Cortex-M, ARMv7-M, Thumb-2, little-endian | observed (vector table, MMIO PPB) |

Image SHA-256 (whole file):

```text
sha256(wbs04_1751_stock.bin) = da1e9bc5651e458c5d6ba1610e8fbb3fe265c77ee1ee3e0bc3d3c27eb68ea975
```

Section SHA-256 (from `evidence/sections.json`, observed):

| Section | Kind | File range | Size | Version | SHA-256 |
| --- | --- | --- | --- | --- | --- |
| application | 0x100001 | 0x84–0x7B44C | 504776 | 1751 | `2e6e0f372bd54e1d981191c6cba5f8b0a5bb3a35dc6801b3154c727c264d5f9b` |
| wifi (Broadcom WLAN blob) | 0x100002 | 0x7B44C–0xD4169 | 363805 | 0 | `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af` |
| bluetooth (BCM4343A1 BT blob) | 0x100003 | 0xD416C–0xD8569 | 17405 | 0 | `62eeee983b310807f30cada80192891e0e17b98b2cd5ae2f4e26d47fd2348a64` |
| bootloader | 0x100004 | 0xD856C–0xDC56C | 16384 | 11 | `9b9c8467858e40de6339f5be1d632c75c3ac0617df2bac4f95c82eb3b6b85828` |

## One-paragraph summary

A four-section legacy Withings container (see `01-container.md`) for the WBS04 Body
Cardio scale. The **application** (504 KiB of ARMv7-M Thumb code, loads at 0x4000)
is the host firmware: a FreeRTOS + lwIP stack running a local Wi-Fi-setup HTTP
server, the Withings owner/cloud session protocol over an RSA/ECDSA X.509 TLS
stack, a body-composition / Body-Cardio (PWV, heart-rate) measurement engine, an
external-flash key-value store (DBLIB), an LCD UI and a Bluetooth/iAP "WPP" setup
link. The **wifi** section is a Broadcom BCM 802.11 radio firmware image (RTE
blob), the **bluetooth** section a Broadcom **BCM4343A1** Bluetooth controller
patch image, and the **bootloader** is a 16 KiB ARMv7-M loader at 0x0. The wifi
radio blob is byte-identical to the WBS04 v2231 baseline; the Bluetooth blob and
the bootloader are **older** than v2231 (which is why DexaFix's parser rejects the
image — see the cross-check below).

## Headline findings

1. **Container is a textbook legacy 4-section image** and every one of its 902512
   bytes is accounted for (`01-container.md`). All header fields, the three
   container CRC-32s, and the four per-section CRC-32s verify. Inter-section gaps
   are `0xFF` flash-erase padding (3 bytes before bluetooth, 3 before bootloader).
2. **DexaFix's own parser rejects this image** with `Radio/bootloader differs from
   model baseline` — **expected and informative**: v1751 ships an **older, 17405-byte
   BCM4343A1 Bluetooth blob** (the v2231 WBS04 recipe expects a 35769-byte one) and
   **bootloader v11** (recipe expects v12). The **Wi-Fi radio blob is identical** to
   the v2231 baseline. (`01-container.md` §Cross-check.)
3. **TLS differs from v2231.** This 1751 image uses a classic **RSA/ECDSA X.509**
   TLS stack — observed cipher-suite strings `TLS-RSA-WITH-AES-128/256-CBC-SHA[256]`
   (@app 0x798af…), an X.509 OID/name table (`ecdsa-with-SHA256`, `md5WithRSAEncryption`),
   `[WITHINGS] swap rsa keys` (@0x7bf8f) and `[WSLIB] Cannot get server public key in
   DBLIB`. **No Ed25519 string is present.** DexaFix's `31-stock-tls-verification.md`
   found WBS04 **v2231** uses an **Ed25519-only** compiled-in model CA. So Withings
   switched WBS04 from an RSA server-auth TLS path (v1751) to Ed25519 (v2231).
   *(server-auth path: inferred from strings; exact negotiated suite: unknown.)*
4. **Withings owner/cloud session protocol** is present in full: the `once`
   nonce, `action=new&auth=…&hash=…&mfgid=…&currentfw=…`, `action=create/fire/store/
   batchstore/delete/get/getforscale/getforecast`, hosts `ws.withings.net`,
   `go.withings.com`, endpoint `v2/certificate` (`07-cloud-protocol.md`).
5. **Body-Cardio measurement engine** present: body-composition `calc` (sex,
   impedance, weight, size, age, mode, version → fat/water/muscle/bone mass) and
   the cardiac path — `PWV#%ld`, `Heart_rate`, `measure ipg/bcg transfer function`
   (`10-measurement-body.md`).

## Coverage

| Section | Index entries | Decompiled "written" | Failed | External | Code bytes |
| --- | --- | --- | --- | --- | --- |
| application | 2451 | 2450 | 0 | 1 (thunk) | 310584 |
| wifi (blob) | 1412 | 1411 | 1 (`0x19a98`, Ghidra payload cap) | 0 | 227181 |
| bootloader | 82 | 82 | 0 | 0 | 6536 |
| bluetooth (blob) | — | not decompiled (radio blob) | — | — | — |

Code bytes = sum of decompiled function body ranges (= union of ranges; no overlap)
— see `functions.md`, which verifies these counts against the indices and journals.
The decompile journals report provider **Ghidra 12.2**. Only **one** function
failed: `wifi/0x19a98` (non-contiguous, exceeded Ghidra's native payload cap). The
image is **fully stripped** — every function is `FUN_<addr>`; there are no
symbols. Subsystem attributions below are anchored to observed string **addresses**;
mapping a string to the exact function that uses it is not retained in the
decompiled output (string pointers are loaded from literal pools), so those links
are marked **inferred** where given.

## Document set

| Page | Covers |
| --- | --- |
| `01-container.md` | header, section table, every CRC, full byte map, parser cross-check |
| `02-memory-and-boot.md` | CPU/ISA, load bases, vector tables, RAM/flash map |
| `03-architecture.md` | FreeRTOS + lwIP, tasks, libraries, subsystem index |
| `04-boot-and-firmware-update.md` | boot flow, IFLASH, DBLIB storage, update paths |
| `05-wifi-radio.md` | Broadcom BCM43430A1 WLAN blob (wifi section) |
| `06-bluetooth-wpp.md` | BCM4343A1 BT blob, iAP/WPP stack, WPP command set |
| `07-cloud-protocol.md` | Withings owner/cloud session, roster, local setup HTTP server |
| `08-tls.md` | RSA/ECDSA X.509 TLS stack; v1751→v2231 Ed25519 migration finding |
| `10-measurement-body.md` | weight, bio-impedance, body-composition `calc`, PWV/heart rate |
| `11-display-and-ui.md` | LCD drivers (ST7567A/UC1601), ScreenTask/AnimTask, screen states |
| `12-user-recognition.md` | roster (DBLIB_IE_USERS), measurement storage, attribution logic |
| `13-console-and-peripherals.md` | UART console, ADC/RTC/charger/power, Apple AC20B MFi coprocessor |
| `functions.md` | per-section coverage, size distribution, largest functions |
| `strings.md` | notable strings with offsets and the subsystem that uses them |

**There is no `09-*.md`.** The storage / external-flash (DBLIB) subsystem that a
`09` page might have held is documented inline in `04-boot-and-firmware-update.md`
(§External flash + DBLIB) and in `12-user-recognition.md`, so no separate page is
warranted; the numbering simply skips 09. Pages 05/06 cover the two radio sections;
the **bluetooth** section has no `decompiled/` directory (radio blob, expected).

## Open questions

- The exact SoC / MCU part is **unknown** (peripherals at 0x40000000-base, PPB at
  0xE000E000 confirm Cortex-M only). External flash part (DBLIB `dblib_0/1/2`,
  `fw_0/fw_1` banks) is **unknown**.
- Whether v1751 actually negotiates RSA vs only carries the library tables — the
  verifier path was not traced (**unknown**); only the string evidence is observed.
- No embedded X.509 certificate or key bytes were found in the application
  (`08-tls.md`): the server public key appears to live in DBLIB/external flash,
  not in this image. Not confirmable from the image alone (**inferred**).

## How to reproduce

```bash
cd /workspaces/dexa-fix
# container cross-check (read-only; expected to reject this older image):
go run ./tools/yowfirmware inspect --model WBS04 firmware-files/wbs04_1751_stock.bin
# section map:
cat firmware-files/wbs04_1751_stock/evidence/sections.json
# strings of a section (data only):
strings -a -t x firmware-files/wbs04_1751_stock/sections/application.bin
```

Evidence lives under `evidence/<section>/` (entropy, strings, arch candidates,
vector table, MMIO, procedure summary, bundle); pseudocode under
`decompiled/<section>/functions/0x<addr>.c`.
