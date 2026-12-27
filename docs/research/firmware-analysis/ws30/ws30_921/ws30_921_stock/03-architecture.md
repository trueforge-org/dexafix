# Architecture overview — `ws30_921_stock`

All findings in this page are **observed from embedded strings** (debug-log
format strings, assertion text, library banners) and linked decompiled
function addresses where noted; none of them name a function directly
(no symbols survive). Confidence is marked per item.

## RTOS / task structure

No RTOS banner string (e.g. an explicit "FreeRTOS", "ThreadX", "uC/OS")
was found. The evidence for a cooperative, task-based RTOS is indirect:

- Named task/thread strings: `"AnimTask"` (`"[SCREEN] AnimTask task
  created"`, `"[SCREEN] Fail to create AnimTask task"`), `"ENTERING
  MAINTASK"`, and a `[BT_WPP]` thread with its own lifecycle log lines
  (`"[BT_WPP] Continue thread"`, `"[BT_WPP] Stop thread"`, `"[BT_WPP] Thread
  killed"`).
- `"malloc(%d) failed, free %d batched commands and exit batching mode"`
  and `"calling add_one_batched_cmd() at non-command-batching mode, weird"`
  imply a heap allocator and a command-batching layer, consistent with an
  RTOS task queue rather than a bare superloop.
- **Inferred**: a small, likely vendor-bundled RTOS (consistent with the
  Kinetis MCU guess in [`02-memory-and-boot.md`](02-memory-and-boot.md) and
  the Broadcom Wi-Fi/Bluetooth driver stack below, both of which historically
  ship against MQX, FreeRTOS or a similarly small kernel in this era of
  Withings/Kinetis designs). **Not confirmed** — no kernel object names,
  scheduler entry point or tick-handler symbol was identified.

## Third-party libraries and protocol stacks identified (observed strings)

| Library / stack | Evidence (section) | Role |
| --- | --- | --- |
| **lwIP** (TCP/IP) | `application.bin`: `"tcp_enqueue_flags: need either TCP_SYN or TCP_FIN in flags (programmer violates API)"`, `"dhcp_option: dhcp->options_out_len + 2 + option_len <= DHCP_OPTIONS_LEN"`, `"netif->hwaddr_len must be the same as ETHARP_HWADDR_LEN for etharp!"`, `"dhcp_create_msg: check that first pbuf can hold struct dhcp_msg"` | The scale's own IP/DHCP stack |
| **mbed TLS / PolarSSL**-family OID table | `wifi.bin`: `"id-md5"`, `"id-sha1"`, `"id-sha224"`, `"id-sha256"`, `"id-sha384"`, `"id-sha512"` (ASN.1 OID names), plus `"SHA-1"`/`"SHA1"`/`"SHA-224"`/… and cipher-suite strings `"TLS-RSA-WITH-AES-128-CBC-SHA"`, `"TLS-RSA-WITH-AES-128-CBC-SHA256"`, `"TLS-RSA-WITH-AES-256-CBC-SHA"`, `"TLS-RSA-WITH-AES-256-CBC-SHA256"` | TLS client library used somewhere in the stack — but see [`09-tls.md`](09-tls.md): **WS-30 is documented elsewhere as HTTP-only for its own cloud sync** (`pkg/withings/model/models.go`: `ClassicGates: true`, no `SendsHashMethod`), so this TLS code's actual caller inside this image was not identified; it may be unused/dead code shared from a common SDK build, or used for a narrower purpose (e.g. a captive/update CDN fetch) not confirmed in this pass |
| **Broadcom `wl`/`bcmsdh`/DHD** Wi-Fi driver stack | `wifi.bin`: `"wl%d: Broadcom BCM%04x 802.11 Wireless Controller %s"`, `"%s: Broadcom SDPCMD CDC driver"`; `application.bin`: `"[DHD_RTOS] Firmware block %x : OK"`, `"[WL] wl_event_input: …"`, `"[BCMSDH] Experimental support of chain of packets with unaligned inside packet"` | Host-side driver for the Broadcom Wi-Fi radio (`wifi.bin` is the radio's own downloaded firmware, see [`06-wifi.md`](06-wifi.md)) |
| A Bluetooth stack with **L2CAP** | `application.bin`: `"l2cap_process_sig: conn rsp success, pcb->scid == ((u16_t *)p->payload)[1]"`, `"l2cap_process_sig: conn rsp, active pcb->state == W4_L2CAP_CONNECT_RSP"` | Low-level Bluetooth transport; see [`07-bluetooth.md`](07-bluetooth.md) |
| **iAP** (Apple "Made for iPod/iPhone" accessory protocol) | `application.bin`: an extensive `[iAP]` string family (`"[iAP] NotifyiPodStateChange : Power ON"`, `"[iAP] Error while parsing AckDevAuthenticationStatus"`, `"[iAP] Error while parsing GetDevAuthenticationSignature"`, `"[iAP] Database records count : %d"`, …) | Apple accessory authentication/communication, run inside the `[BT_WPP]` Bluetooth transport — see [`07-bluetooth.md`](07-bluetooth.md) |
| **Withings Pairing Protocol (WPP)** | `wifi.bin`/`application.bin`: `"[WPP] received WPP_TYPE_SCALE_SESSION"`, `"[WPP] process_cmd_scale_session"`, `"[WPP] ctxarg->session: <%s>"`, `"[WPP] Cannot unpack scale session"` | Withings' own device-pairing/session framing, used over both the Wi-Fi and Bluetooth transports |

## Call-graph overview (coverage, not a traced graph)

A true call graph was not built in this pass (that needs live Ghidra
`get_call_graph`/`procedure_callers` queries per function, out of scope for
2,965 unsymbolicated functions at this budget). What is established instead:

- **Every function Ghidra's auto-analysis found was decompiled successfully**
  — `application` 2,240/2,240, `wifi` 637/637, `bootloader` 88/88, 0 failures
  in any `decompile-journal.jsonl` (see [`README.md`](README.md) coverage
  table).
- `application.bin`'s 2,240 functions are **non-contiguous** in a majority of
  cases (e.g. the very first indexed function, `FUN_00004510`, has three
  disjoint ranges `0x4510-0x47a3`, `0x47e0-0x49cf`, `0x49f8-0x4be7`) — Ghidra
  folded in tail-called or shared epilogue blocks; this is typical of
  size-optimised Thumb code and does not by itself indicate obfuscation.
- The distinct string clusters above (`[BT_WPP]`, `[iAP]`, `[WPP]`,
  `[SCREEN]`, `[FWBLK]`, `[DHD_RTOS]`, `[CM]` (likely "connection manager" or
  "calibration module" — **unknown** which), `[AFFINE]`, `[LCD]`,
  `[BOOT_TRACE]`, `[CNLIB]`, `[CRC EXTERNAL …]`) are the practical basis this
  analysis uses to partition the 2,240 application functions into subsystems
  in [`functions.md`](functions.md) — by proximity of a function's code to a
  string reference, not by a traced call graph. This is a **coarser**
  grouping than true call-graph clustering and should be read as "functions
  near this subsystem's log strings", not "functions that import/call this
  subsystem's API".

## What this image is, in one structural sentence

A single flash-resident Cortex-M application (`application.bin`, with its
own bootloader `bootloader.bin`) drives a lwIP-based HTTP/TLS stack over a
Broadcom Wi-Fi radio (firmware in `wifi.bin`) and a Bluetooth link (firmware
in `bluetooth.bin`) carrying both Withings' own WPP session protocol and
Apple's iAP accessory protocol, to sync weight/body-composition
measurements to `wbs03-ws.withings.net` and to receive firmware updates
staged through two external-flash slots plus a factory "gold" image.
