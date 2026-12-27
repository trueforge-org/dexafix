# 03 — Architecture overview

Static analysis. The image is **stripped**: every function below the entry/thunks
is `FUN_<addr>`, so component boundaries are inferred from string clusters, the
MMIO map and the call graph, not from symbols. Marked accordingly.

## Processes / images

Three images share one container but play different roles:

1. **application** (`0x100001`, VA `0x4000`, 220 KiB, 794 functions) — the full
   product firmware: RTOS tasks, the pneumatic sensor + sleep algorithm, the BLE
   host stack with Apple iAP, the VASISTAS time-series store, and the
   external-flash firmware-update manager.
2. **bluetooth** (`0x100004`, VA `0x0`, 12 KiB, 79 functions) — a small resident
   **bootloader / bank selector** (despite the container's "bluetooth" label).
3. **wifi** (`0x100003`, 17 KiB) — an **opaque coprocessor blob** (separate
   Wi-Fi chip; unrecognised ISA, not decompiled).

## RTOS / task structure (observed strings; inferred structure)

A pre-emptive RTOS is present. Evidence:

- `[DHD_RTOS] ERROR BT FW KO` — a task named for the Broadcom/Cypress "DHD" host
  driver pattern; an RTOS wrapper.
- Task/event-loop log lines: `[HANDLE_RR_HR] Leaving RR HR task event`,
  `[VASISTAS] …`, `[MAIN] Setting Snore Bridge Gain to <%d>`, `[BT CB] …`
  (Bluetooth callback), `[iAP] …`.
- `(h != NULL) && (t != NULL) (programmer violates API)` — a classic assert from
  a queue/table library (head/tail), i.e. a kernel data-structure API.
- Dynamic allocation (`can't malloc ext.table`, `can't malloc fwblk_t`,
  `malloc failed`) ⇒ a heap and tasks allocating buffers at runtime.

The exact RTOS (FreeRTOS, ThreadX, a Withings in-house kernel, …) is **unknown**;
no kernel banner string was found. (unknown)

## Libraries identified (observed)

| Library / component | Evidence | Notes |
| --- | --- | --- |
| `libpairing` (Withings) | `/home/dvielpeau/embedded-firmware-wsm02/generic/libpairing/pairing_proto.c`, `.../arg_definition.h` | shared pairing protocol, built from the WSM02 tree |
| Apple iAP (MFi accessory) | `[iAP] …`, `OpenDataSessionForProtocol`, `IDPS`, `Identify` | Apple accessory protocol over BLE |
| AC20B / AC2.0 auth coprocessor | `[ACTEST] AC20B …`, challenge/readback registers | Apple MFi authentication IC (external) |
| Bluetooth host stack | `[ATT] Received confirmation from client`, `[EHCILL] …`, `[LWBT] …` | ATT/GATT + EHCILL (HCI low-power) + a "LWBT" lightweight BT layer |
| `dblib` (Withings key/value store) | `dblib_0/1/2`, `DBLIB_IE_WSM_PRIVATE_MODE`, `[DBLIB_PORT] Can't open External Flash` | an "information-element" (IE) database in external flash |
| VASISTAS | `[VASISTAS] …` time-series records | Withings' internal sleep/activity sample log |
| `board_wsm01.c` | gain arrays referenced from console help | board support package |

No standard OSS library version banners (lwIP, mbedTLS, zlib, OpenSSL) were found
in the application — consistent with networking/TLS living in the Wi-Fi
coprocessor, not here. (observed)

## Call-graph overview (inferred clusters)

Function bodies total ≈ 75.5 KiB (`decompile-index.json`). The largest functions
and their nearest string clusters (name = inferred role, low confidence):

| Addr (VA) | Body B | Inferred role |
| --- | --- | --- |
| `0x15EE0` | 2253 | large state machine — sensor/pump control or protocol dispatch |
| `0x106BC` | 2248 | large handler — likely iAP/BLE command dispatch |
| `0xFADC` | 1638 | handler |
| `0x2B0D0` | 1081 | near the console/VASISTAS string block — console command parser |
| `0x19CF0` | 912 | handler |
| `0x227D8`/`0x25150`/`0x26336`/`0x23A44` | 500–630 | update/flash or VASISTAS iterators (near `0x22000–0x26000` code) |

`entry` (`0x771C`) is the reset handler; it initialises `.data`/`.bss`, the heap
and the RTOS, then starts the tasks. The single external call target
`EXT_FUN_1fff856c` (reached via two thunks at `0x2928E` / `0x2C000`) points into a
**ROM region at `0x1FFF856C`** — a mask-ROM / in-application-programming routine
of the MCU (common for flash erase/write helpers). (inferred)

For the per-function inventory see `functions.md`; for the pseudocode see
`decompiled/application/functions/*.c` and `decompiled/bluetooth/functions/*.c`.
