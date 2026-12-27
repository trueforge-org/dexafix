# Function inventory and coverage — `sct01_1401_stock`

Derived from each section's `decompiled/<section>/decompile-index.json` and
`decompile-journal.jsonl`. **There is no symbol table in any section**: every
function is named `FUN_<address>` (the sole exceptions are Ghidra's synthetic
`entry` for the reset handler and one `<EXTERNAL>` thunk). Inferred names below
are therefore **subsystem attributions from strings**, not recovered symbols.

## Coverage (from the journals)

| Section | Total | `written` | `failed` | `external` | Decompiled dir | Addr range (written) |
| --- | --- | --- | --- | --- | --- | --- |
| application | 2143 | 2142 | 0 | 1 | `decompiled/application/` | `0x4558`–`0x522c0` |
| wifi (radio) | 1412 | 1411 | 1 | 0 | `decompiled/wifi/` | `0x1ffc`–`0x4cce6` |
| bootloader | 86 | 86 | 0 | 0 | `decompiled/bootloader/` | `0x410`–`0x2618` |
| bluetooth | — | — | — | — | none (opaque Broadcom patch blob) | — |

- Application: **2142/2143 decompiled (99.95%)**; the one non-decompiled entry is
  an `<EXTERNAL>` thunk to `0x1fff05c8` (a boot-ROM address, body unavailable by
  definition). **No application function failed.**
- Wifi: **1411/1412 (99.93%)**; one failure, `FUN_00019a98`
  (`decompile-journal.jsonl`), a non-contiguous function Ghidra aborted on
  ("Bad instruction count exceeded"). This is vendored Broadcom code
  (`11-radio-coprocessors.md`), not product logic.
- Bootloader: **86/86 (100%)**.
- Counts verified by tallying `status` in each `decompile-journal.jsonl`
  (`written`/`failed`/`external`, excluding the one `header` line).

## Application — subsystem map (inferred from strings)

With no symbols, functions are grouped by the subsystem their referenced strings
belong to, not by exact address ownership. Entry points and anchors:

| Anchor | Address / string | Subsystem | Confidence |
| --- | --- | --- | --- |
| `entry` | `0x172a4` | reset / C runtime → `MAINTASK` | observed (reset vector) |
| `MAINTASK` | string `ENTERING MAINTASK` | top-level app state machine | observed string; function unnamed |
| WPP GATT | `bluetooth_wpp_init_cb`, `ble_service_wpp_on_read_request` | BLE WPP v3 (`07-...`) | observed strings |
| iAP2 | `iAP2_Task` strings | Apple MFi link (`07-...`) | observed strings |
| HTTPD/CGI | `[HTTPD]`, `/cgi-bin/*` | Wi-Fi setup server (`08-...`) | observed strings |
| Cloud CM/WS | `[CM]`, `[WS]`, `action=*&sessionid=` | cloud sync (`05-...`) | observed strings |
| TLS/x509 | OID + `handshake` strings | TLS client (`06-...`) | observed strings |
| TPA/calib | `[TPA]`, `calib *`, `cubic regression` | temperature (`09-...`) | observed strings |
| IQS213 | `iqs213_*` | proximity (`10-...`) | observed strings |
| lwIP | `lwip_*`, `netconn_*` | IP stack | observed strings |
| DHD/WLAN | `[DHD_RTOS]`, `bcm*`, `FEEDBEAD` | WLAN host driver (`08-...`) | observed strings |
| DBLIB | `dblib*`, `DBLIB_PORT` | external-flash store (`04-...`) | observed strings |

Per-function detail (addresses, pseudocode) is in
`decompiled/application/functions/<address>.c`. A per-`FUN_` purpose table is not
attempted: without symbols it would be guesswork, which the brief forbids. The
grouping above plus the string cross-references in `strings.md` is the inferred
layer; the raw per-function truth is the pseudocode.

## wifi / bootloader

- **wifi**: vendored Broadcom BCM43430A1 WLAN firmware
  (`11-radio-coprocessors.md`). 1411 ARM functions decompiled but out of scope
  for behavioural attribution; not individually named.
- **bootloader**: 86 functions implementing the boot/update state machine
  (`02-memory-and-boot.md`, `04-boot-and-update.md`), anchored by the
  `FIRST/UPDATE/GOLD/NORMAL_BOOT` strings. Unnamed; see
  `decompiled/bootloader/functions/`.

## How to reproduce the counts

```bash
cd firmware-files/sct01_1401_stock
for s in application wifi bootloader; do
  grep -c '"status":"written"' decompiled/$s/decompile-journal.jsonl
  grep -c '"status":"failed"'  decompiled/$s/decompile-journal.jsonl
done
```
