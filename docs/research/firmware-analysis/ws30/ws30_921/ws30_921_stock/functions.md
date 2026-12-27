# Function inventory

**No symbols survive in this image.** Every one of the 2,965 functions
Ghidra's auto-analysis found is named `FUN_<address>` (or `entry` for the
reset handler); `decompiled/<section>/decompile-index.json` is the
authoritative per-function list (address, size/ranges, decompile status)
this table is derived from. Individually naming 2,965 functions by purpose
is not achievable from strings/format alone at this pass's budget, so this
page groups them by section and address range, cites the evidence that
grounds each group's inferred purpose (from [`03-architecture.md`](03-architecture.md)
through [`14-power.md`](14-power.md)), and is explicit about what is
**still unidentified**.

## Coverage summary

| Section | Functions | Decompiled | Failed | Address range | Non-contiguous bodies |
| --- | --- | --- | --- | --- | --- |
| `application` | 2,240 | 2,240 (100%) | 0 | `0x4510`–`0x5e5b8` | 191 |
| `wifi` | 637 | 637 (100%) | 0 | `0x2b38`–`0x289f4` | 17 |
| `bootloader` | 88 | 88 (100%) | 0 | `0x410`–`0x26e0` | 8 |
| `bluetooth` | — | — (no vector table; not opened as code) | — | — | — |

A "non-contiguous body" is a function whose decompiled range is split into
several disjoint address runs (Ghidra folded in a shared epilogue/tail-call
block) — see the `FUN_00004510` example in
[`03-architecture.md`](03-architecture.md). This is expected for
size-optimised Thumb code and is not itself a finding.

**Notable structural observation**: `application.bin` is 470,964 bytes
(load addresses `0x4000`–`0x79073`), but every decompiled function sits in
`0x4510`–`0x5e5b8` — i.e. **no function was found in roughly the top third
of the section** (`0x5e5b8`–`0x79073`, ~86 KiB). This is consistent with
that region being **data**: string tables (the large printable-string
inventory in [`strings.md`](strings.md) and `evidence/application/bundle.json`
cluster at higher file offsets than the code), the one high-entropy 8 KiB
run noted in [`README.md`](README.md) (file offset `0x5c400`+`0x4000`
≈ `0x60400`, inside this data region), and whatever constant/lookup tables
the firmware needs. This was **not exhaustively mapped** byte-by-byte in
this pass — recorded as a lead for a focused follow-up (e.g.
`inspect_binary_layout` or a Ghidra data-type recovery pass over that
range).

## `application` — function groups by inferred subsystem

Grouping is by **proximity to a subsystem's own debug strings** (observed in
`evidence/application/bundle.json`), not by a traced call graph — see the
caveat in [`03-architecture.md`](03-architecture.md) "Call-graph overview".
No individual function address is claimed for any group; this is a
confidence-weighted map of *where in the 2,240-function population* each
subsystem's code most likely lives, for a future xref-based pass to
confirm.

| Subsystem | Confidence | Evidence (string families) | Doc |
| --- | --- | --- | --- |
| Screen/display/animation | inferred | `[SCREEN]`, `[LCD]`, `[BACKLIGHT]`, `ScaleSetupScreen` | [`11-display.md`](11-display.md) |
| Weighing/ADC/DAC pipeline | inferred | `[AFFINE]`, `[PDB]`, weight/adc/dac/multi_adc console help | [`10-measurement-and-body-composition.md`](10-measurement-and-body-composition.md) |
| User management | inferred | `[CM]`, `nb_user`, `[SCREEN] … user` | [`12-user-recognition.md`](12-user-recognition.md) |
| DBLib settings store | inferred | `[DBLIB]`, `[DBLIB_PORT]`, `[INITDBLIB]` | [`05-storage-and-flash.md`](05-storage-and-flash.md) |
| Firmware-block staging | inferred | `[FWBLK]`, `[DHD_RTOS]`, `[CNLIB]` | [`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) |
| Wi-Fi host driver | inferred | `[WL]`, `[BCMSDH]`, `[PAIRING]` | [`06-wifi.md`](06-wifi.md) |
| Bluetooth WPP/iAP transport | inferred | `[BT_WPP]`, `[iAP]`, `l2cap_process_sig` | [`07-bluetooth.md`](07-bluetooth.md) |
| lwIP TCP/IP | inferred | `tcp_enqueue_flags`, `dhcp_option*`, `netif->hwaddr_len` | [`03-architecture.md`](03-architecture.md) |
| Boot-trace/power | inferred | `[BOOT_TRACE]`, `VLLS`, `rtc_*` | [`14-power.md`](14-power.md) |
| Cloud/CGI protocol (login, session, roster) | **unidentified** — no function pinned | `action=new…`, `"once"`, `[WPP]` session strings | [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) |
| MD5/TLS cryptography | **unidentified** — no function pinned, no round constant found | `id-md5`/`id-sha*` OID strings, TLS cipher-suite strings | [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md), [`09-tls.md`](09-tls.md) |

The remainder of the 2,240 functions (library runtime: memory allocator,
string/format routines, the RTOS primitives themselves if any, generic
Thumb epilogues shared across call sites) were **not** individually
classified — this is the large "unknown purpose" tail expected of a
symbol-less embedded image, and guessing names for it would violate the
brief's rule to mark unknowns rather than guess.

## `wifi` — function groups

As established in [`02-memory-and-boot.md`](02-memory-and-boot.md), this
section has **no confirmed Cortex-M vector table**; its 637 decompiled
"functions" are a best-effort Thumb disassembly of what is actually
Broadcom radio firmware, not validated host-MCU code. Its strings (NVRAM
board-calibration text, `"wl%d: Broadcom BCM%04x …"`, RF calibration
parameters — see [`06-wifi.md`](06-wifi.md)) are consistent with this being
the radio's own 802.11 MAC/PHY firmware, plus (per the shared strings with
`application.bin`: `"once"`, `"sessionid"`, the CGI `action=…` format
strings, the TLS OID/cipher strings) **possibly also embedding the host's
own HTTP client and TLS library in the same linked blob** — this section's
code/data split was not independently determined, and the two
possibilities (pure radio firmware vs. a combined radio+host-library image)
were not distinguished in this pass. Recorded as an **open question**.

## `bootloader` — function groups

88 functions, `0x410`–`0x26e0`, maximum size 559 bytes — a small, dedicated
bootloader with no obvious subsystem split beyond what
[`04-boot-and-firmware-update.md`](04-boot-and-firmware-update.md) already
documents from its strings (`NORMAL_BOOT`/`GOLD_BOOT`/`UPDATE_BOOT_1`/`_2`,
CRC checking, internal-flash erase/write/compare). A handful of functions
are recorded by REA as **thunks** (`thunk_FUN_000014b6`,
`thunk_FUN_000014c0`, `thunk_FUN_000015f8`, `thunk_FUN_00001674`,
`thunk_FUN_0000168c`, `thunk_FUN_00001690`, `thunk_FUN_000016ec`,
`thunk_FUN_00001830`, `thunk_FUN_0000198c`, `thunk_FUN_000023d8`,
`thunk_FUN_000026d0`, `thunk_FUN_000026e0` — observed directly as string
literals in `evidence/bootloader/bundle.json`'s Ghidra-assigned-name list),
i.e. small trampolines to the named target functions; no further
disambiguation was attempted.
