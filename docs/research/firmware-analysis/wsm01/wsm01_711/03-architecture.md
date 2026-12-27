# 03 — Software architecture (wsm01_711_stock)

Static analysis. The application section is **stripped**: of 869 functions only
the entry (`0x1F03C`) and 18 `thunk_*` veneers are named; everything else is
`FUN_<addr>` (from `decompiled/application/decompile-index.json`). Roles below are
**inferred** from strings, the call graph and MMIO use, so most individual leaf
functions remain **unknown** by name.

## Build provenance (observed)

Source paths embedded in the application (assert strings):

- `/home/ryang/trunk/embedded-firmware/generic/libpairing/pairing_proto.c`
  (application.bin offset `0x2E11F`, VA `0x3211F`)
- `/home/ryang/trunk/embedded-firmware/generic/libpairing/include/libpairing/arg_definition.h`

This is Withings' shared **`embedded-firmware`** codebase (the `libpairing`
"WPP" pairing-protocol library). wsm01_1231 was built from a different tree
(`/home/dvielpeau/embedded-firmware-wsm02/…`); 711 is an **earlier `ryang/trunk`
build**. Product id string `com.withings.wsm01` at offset `0x35104` (VA `0x39104`).
(observed)

## RTOS (observed)

**FreeRTOS.** Evidence: `xQueueSendToBack failed` (`[WPP]`), task lifecycle
strings (`rrhr_mvt_task deleted`, `[mainTask] InitDbLib failed`,
`wake up pairing task`), event posting (`[EVT] post <%s> (id=%d)`). Tasks seen:

- `mainTask` — init, user detection, mode control.
- `hrrr_task` / `rrhr_mvt_task` — "Compute hrrr_task", `MESSAGE_COMPUTE_RR_HR_MVT`
  (heart-rate / respiration-rate / movement computation from pressure samples).
- a **pairing / WPP task** — BLE command processing (`[WPP] wake up pairing task`).
- a Bluetooth host / iAP task (`[BT_WPP]`, `[iAP]`, `[EHCILL]`).

## Library / component inventory (observed strings)

| Component | Evidence tag | Role |
| --- | --- | --- |
| `libpairing` / WPP | `[WPP]`, `pairing_proto.c`, `wpp_unpack_*`, `wpp_packsize_*` | Withings Pairing Protocol framing + command codec |
| FRAG FSM | `FRAGFsmSendPacket`, `FRAGFsmOpen`, `Fragfsm init` | packet fragmentation/reassembly over the BLE link |
| DBLIB | `[DBLIB]`, `[INITDBLIB]`, `InitDbLib` | dual-bank persistent settings/data store |
| iAP / MFi | `[iAP]`, `Wireless iAP`, `IdentifyDeviceLingoes`, `RetDevAuthenticationSignature` | Apple accessory protocol (BLE transport) |
| BT controller link | `[EHCILL]` (eHCILL low-power UART), `[ATT]` | Bluetooth host stack / ATT server |
| LWBT / fwblk | `[LWBT]`, `[FLASHBL]`, `[FWBLK]` | loadable-BT image + bootloader-in-flash table |
| VASISTAS | `[VASISTAS]`, `Computing Vasistas`, `wam_vasistas_*` | Withings time-series sensor record log |
| board_wsm01 | `board_wsm01.c` / `.h` references | WSM01 pneumatic-sensor gains/calibration |

No standalone TLS/crypto library string (mbedTLS / wolfSSL / OpenSSL) appears in
the application — see `08-wifi-coprocessor.md`. (observed)

## Call-graph overview (observed layout)

Function addresses span VA `0x4778`–`0x2EE60` (file `0x4708`–`0x2EDF0`). Bucketed
per 16 KiB from `decompile-index.json`:

| VA bucket | functions | dominant content (inferred from nearby strings) |
| --- | --- | --- |
| `0x4000`–`0x14000` | 190 | RTOS/startup, drivers, BLE host/ATT, FRAG FSM |
| `0x14000`–`0x20000` | 193 | iAP, pairing, DBLIB, flash drivers |
| `0x20000`–`0x2C000` | 292 | WPP command handlers, sensor/VASISTAS compute, shell |
| `0x2C000`–`0x2EE60` | 194 | WPP codec (`wpp_unpack_*`), sensor command handlers |

String/constant tables begin at file `~0x2B700` (VA `~0x2F700`) and run to the end
of the section; that trailing data is why ~103 KiB of the 238 KiB application body
is decompilable code and the rest is constants/strings. Decompiled body bytes ≈
**103.3 KiB** (sum of function body ranges). (observed)

Entry `0x1F03C` is the reset handler; it is the only top-level named node. Because
symbols are stripped, a precise caller/callee tree is not reconstructed here; the
per-function callers/callees are available via the pseudocode in
`decompiled/application/functions/*.c`. (observed / unknown)
