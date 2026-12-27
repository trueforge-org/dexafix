# WS-50 (WBS02) firmware 1701 — architecture overview

## Sections and what each one is

| Section | Role (confirmed/inferred) | Decompiled? | Functions | Architecture |
| --- | --- | --- | --- | --- |
| `application` | Main scale MCU firmware: measurement, display, Wi-Fi/BT orchestration, HTTP client talking to the Withings cloud, firmware-update driver | yes | 2,380 (1 decompile failure, see below) | ARMv7-M / Thumb, load base `0x4000` (confirmed, `02-memory-and-boot.md`) |
| `wifi` | Broadcom BCM4330-class SDIO Wi-Fi/combo-chip firmware (identical to `ws30_921_stock`) | yes | 637 (1 failure) | ARMv7-M / Thumb, load base `0x0` (own chip's address space) |
| `bluetooth` | Bluetooth radio firmware/patch blob (identical to `ws30_921_stock`); no header, no vector table, no strings found — opaque | **no** (data/radio `kind`, by design per the brief) | n/a | instruction-byte histogram favours `arm-thumb-le` but no structural header confirms a standalone image |
| `bootloader` | Main scale MCU's second-stage bootloader; dual-image CRC-checked update acceptor | yes | 88 (1 failure) | ARMv7-M / Thumb, load base `0x0` (own flash region, below the application) |

Decompile failure counts are from `decompile-journal.jsonl` per section: each
section has exactly **1** line whose line value is `None`/malformed rather
than a per-function failure record (i.e. a journal artefact, not a specific
function that failed to decompile) — `functions.md` states this per section
and lists it as a coverage caveat rather than a named failing address, since
no such address could be isolated from the journal content.

## RTOS / library fingerprints (inferred, from strings; no symbol table)

- **No symbol table survives** anywhere in `application`, `wifi` or
  `bootloader`: Ghidra's auto-analysis named only `entry` plus a handful of
  PLT-style `thunk_FUN_*` stubs (27 in `application`, 1 in `wifi`, 13 in
  `bootloader`); every other function is `FUN_<address>`. This is a
  symbol-less, stripped stock image, as the brief anticipated — function
  purposes below are inferred from strings and call shape, not from names.
- `application` contains an ASN.1 OID string table
  (`id-md2`, `id-md4`, `id-md5`, `id-sha1`, `id-sha224`, `SHA-384`,
  `id-sha512`, at file offset `0x74611` / load address `0x78611`) — the
  canonical OID-name table shipped by small-footprint X.509/crypto libraries
  (e.g. mbed TLS / PolarSSL's `oid.c`). **Inferred**: the application links a
  compact TLS/X.509 stack, used for HTTPS to the cloud and/or firmware-image
  signature checking; not traced to a specific library version or to actual
  TLS handshake code in this pass (open question).
- `application` contains a full HTTP/1.1 client string set: request/response
  header names (`Host:`, `Accept:`, `Accept-Encoding:`, `Content-Length:`,
  `Content-Type:`, `Content-Range:`, `Range:`, `Referer:`, `User-Agent:`,
  `Transfer-Encoding:`, `Proxy-Connection:`, `Expect: 100-continue`, chunked
  transfer support, `If-Modified-Since:`/`If-Unmodified-Since:`/
  `Last-Modified:`), plus `http://%s/%s` and `https://%s/%s` URL-builder
  formats and an `ftp://` format string — a small embedded HTTP client
  library (**inferred**; name/version not established — no version string
  found alongside it).
- `bootloader` strings (`CRC 1/2`, `[CRC … CHECKING]`, `BOOTHELLO`,
  `DEFAULT_BOOT`) show no RTOS fingerprint; it reads as a small bare-metal
  bootloader, not running a full RTOS (**inferred**, consistent with its
  size: 16,384 bytes with only 88 functions).
- `wifi` strings (`"4330b2-roml/sdio-g-idsup-idauth-pno Version:
  5.90.195.104"`, `"Broadcom SDPCMD CDC driver"`, `"wl%d: Broadcom BCM%04x
  802.11 Wireless Controller %s"`) identify this as **Broadcom's own WLAN
  firmware** for a BCM4330-class part, running the `wl`/`dhd` driver stack
  used across many embedded Broadcom Wi-Fi combo chips (**observed** from
  strings).

## Call-graph overview (coarse, from function inventory and sizes)

No full call graph was built in this pass (that is a much larger effort than
the brief's "overview" asks for and the deeper-REA helper was not invoked —
see `README.md`, "how to reproduce"). What the `decompile-index.json`
inventories support directly:

- `application`'s 15 largest decompiled functions (by covered byte range)
  sit at addresses `0x41d50` (5,291 B), `0x70b8` (5,090 B), `0x40730`
  (4,918 B), `0x3b5c8` (4,771 B), `0x4af80` (3,815 B), `0x33ad8` (3,411 B),
  `0x99e0` (2,975 B), `0x43428` (2,565 B), `0x3e9d8` (2,410 B), `0x3f42c`
  (2,403 B), `0x20aa0` (2,386 B), `0x8760` (2,358 B), `0x11bd0` (2,358 B),
  `0x1257c` (2,196 B), `0x4672c` (2,070 B). These are the best candidates for
  "top-level" state-machine or protocol-handling functions (large, likely
  dispatch-heavy code) but their purposes were **not individually confirmed**
  in this pass beyond what the subsystem pages below infer from nearby
  strings; treat the association as a lead, not a finding.
- `entry` (`0x1461c`, matching the reset vector exactly) is the only
  guaranteed true entry point; everything else is reached only through
  Ghidra's control-flow analysis, which the central run already performed
  (`decompile_all`) but this pass did not re-verify function-by-function.
- 27 `thunk_FUN_*` stubs in `application` (see `functions.md`) are internal
  tail-call/veneer thunks Ghidra recognised structurally (e.g.
  `thunk_FUN_00053ea2` at `0x53ea6`), not a PLT to an external library —
  there is no dynamic linking in this bare-metal image.

See `04-network-and-login.md`, `05-wifi-and-update.md` and `06-bootloader.md`
for the subsystem-level pages grounded in specific addresses and strings.
