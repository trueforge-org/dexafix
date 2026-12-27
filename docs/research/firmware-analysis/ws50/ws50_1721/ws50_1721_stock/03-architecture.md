# Architecture — `ws50_1721_stock`

Marked **observed** / **inferred** / **unknown** throughout. This image is
fully stripped (`list_procedures` on `application` returns 2,376 functions,
every one with `name: null` i.e. `FUN_<addr>` — no symbol table survived), so
subsystem boundaries below are drawn from **string evidence and address
proximity**, not from a resolved call graph; no exhaustive xref trace of
every function was performed (2,376 functions is outside what a static
string-and-pseudocode read can responsibly cover function-by-function in
this pass — see `functions.md` for the coverage this report does give).

## RTOS / task model

**unknown**: the specific RTOS (no `FreeRTOS`, `ThreadX`, `uC/OS` or similar
brand string was found in `application`'s 1,856 strings). **observed**: a
preemptive, multi-task model with named tasks and the vocabulary of a small
RTOS kernel — `mem_mutex`, task-creation failure messages, and a stack-guard
feature (`"Stack overflow detection in %s\n"`). Named tasks found in
strings: `MAINTASK` (`"\n ------> ENTERING MAINTASK <-------"`), `AnimTask`,
`ScreenTask`, a weight-detector task (`"[SCALE] Weight detector task
created\n"`), and an Apple iAP (iPod Accessory Protocol) pair `TaskRx`/`TaskTx`
(`"[iAP] Fail to create TaskRx\n"`, `"...TaskTx\n"`). The Wi-Fi/Bluetooth DHD
driver layer runs its own deferred-procedure-call scheduler (`"[DHD_RTOS]
Sched dpc full\n"`), separate from the application task set. **inferred**:
one scheduler, several cooperating tasks; exact task count and priorities
not enumerable from strings alone.

## Libraries identified (by string fingerprint)

| Library (identification confidence) | Evidence |
| --- | --- |
| **lwIP** TCP/IP stack — **observed** | Verbatim lwIP assertion/debug strings: `"tcp_enqueue_flags: need either TCP_SYN or TCP_FIN in flags (programmer violates API)"`, `"pbuf_copy: target not big enough to hold source"`, `"lwip_sendto: invalid address"`, etc. (`application`, ~0x69cxx–0x6bcxx). |
| **http_parser**-style HTTP/1.x parser — **inferred** | `"[HTTPD] http_parser_execute rc=%d\n"` names the function `http_parser_execute`, which is the public entry point of Joyent/Node's `http_parser` library; not independently confirmed by any other library-specific string. |
| **PolarSSL/mbed TLS**-family TLS implementation — **observed** | Ciphersuite name strings in mbed TLS's exact hyphenated naming convention: `TLS-RSA-WITH-AES-128-CBC-SHA`, `-128-CBC-SHA256`, `-256-CBC-SHA256`, `-256-CBC-SHA` (only RSA key-exchange suites found — no `ECDHE`/`DHE` string seen), plus TLS 1.x PRF/label strings `"master secret"`, `"client finished"`, `"server finished"`, `"key expansion"`, and X.509 OID-name strings `id-sha1`, `id-sha224`, `id-sha256`, `id-sha384`, `id-sha512`. See `06-cloud-protocol.md` for what this implies for the TLS story. |
| An HTTP **client** wrapper, internally logged under the tag `[WS]` — **observed** (the log tag), **unknown** (whether it wraps a named third-party library such as libcurl, or is Withings' own client) | `"[WS] Curling <%s>\n"`, `"[WS] Curl err <%d>\n"`, `http_proxy` (environment-variable-style name, used as a config key here, not a real Unix env var on this firmware). The `[WS]` tag most likely stands for "Withings", not confirmation of libcurl; no `libcurl`/`curl_easy_*`-named string was found. |
| Broadcom **DHD** (Dongle Host Driver) for the BCM4330 Wi-Fi/BT combo chip — **observed** | `"[DHD_RTOS] ERROR BT FW KO"`, `"[DHD_RTOS] current_fw == FW_2 %d\n"`, `"[DHD_RTOS] FWBLK_IE_WIFI not found (take other_bank)"`, SDIO command strings `sdio_cmd52`/`sdio_cmd53`/`sdio_cmd53_dma`. |
| Apple **iAP** (iPod Accessory Protocol / MFi) client — **observed** | `"[iAP] Failed to create mutex for req.\n"`, `TaskRx`/`TaskTx` task names under the `[iAP]` tag — the scale can apparently talk to an iOS device as an MFi accessory, separate from its Wi-Fi cloud path. Not investigated further (out of scope of the brief's named subsystems; noted for completeness). |
| A measurement/sensor driver for an **MS5607**-family pressure sensor — **observed** | `"[MS5607] Failed to get ADC\n"`, `"[MS5607] Failed to get PROM_0\n"` — likely used for the CO2/altitude or pressure-assisted scale features referenced elsewhere (`"[CO2] GET MEASURE COUNT"`, `v_co2` constant name in the bootloader's calibration-area strings). |

## Call-graph overview

**unknown** in the strict sense (no automated call-graph extraction over all
2,376 functions was run as part of this pass; REA's `get_call_graph`/
`procedure_callers`/`procedure_callees` tools can build one against the
already-open Ghidra analysis in a follow-up, deeper-RE pass per the brief's
"optional, in your own process" step — not run here).

What is established without a call graph: address clustering of related
strings puts the HTTPD/HTTP-client/cloud-protocol code in one broad band of
the application image, roughly `0x68c00`–`0x7a000` (VA), where essentially
all of the lwIP, httpd, `[WS]` client, `[WITHINGS]`/cloud `action=` strings,
and the mbed-TLS-family strings live together; the UART/console
command-table strings (`weight`, `gpio`, `adc`, `rtc`, `settz`, `sdio_cmd53`,
…) and the screen/LCD strings (`[SCREEN]`, `[LCD]`, `ScreenTask`) are
interleaved in the same broad band rather than cleanly separated, which is
consistent with a single large monolithic application binary built from many
small modules, each registering a console command and a few debug strings,
linked together without a strict per-module address partition. **inferred**
from string address clustering only — not a substitute for an actual
call-graph trace, and not strong enough to assert hard module boundaries.

## What this image is not

No evidence of an embedded filesystem image, no ELF, no U-Boot uImage, no
compressed firmware blob (the only two "high entropy" byte-entropy runs in
`application` were checked by hand: one, at VA `0x78000`–`0x783ff`, is dense
ASCII (libcurl/`http_parser`-style short protocol-name strings packed
tightly — not a secret); the other, at VA `0x66000`–`0x67bff` (7,168 bytes),
is genuinely high-entropy binary (37% printable, consistent with random/key
material) and is recorded as a possible embedded key/credential region in
`06-cloud-protocol.md`'s "Keys and credentials" section, by offset and
SHA-256 only, per the brief's rule.
