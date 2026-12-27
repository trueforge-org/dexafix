# Reverse-engineering the stock firmware images

Status: **in progress.** This page is the process for taking the stock
Withings firmware images apart with [REA](https://github.com/morluto/rea) and
Ghidra, as completely as feasible, and documenting each one. It is the
practical, batch version of the method in
[Finding what to patch](23-yow-firmware-discovery.md): that page explains *how*
YourOwnWeigh found what to change by hand on physical hardware; this page is a
repeatable, static, whole-image analysis of the images DexaFix already keeps,
run by a set of agents in parallel.

It is written for a developer who wants to repeat or extend the work. Nothing
here runs on, or needs, a real scale. The analysis is static only.

## What is analysed, and where it goes

The eleven stock images live in `firmware-files/` (downloaded by
[`download-firmware.sh`](../../download-firmware.sh); the directory is
git-ignored, so **none of the analysis is committed**). Each image gets a
folder `firmware-files/<name>/` (the file name without `.bin`), holding the
Markdown write-up and the processed artefacts.

The images, with the SHA-256 recorded when the work was done (the same pins
[`pkg/yow/profile/firmware.go`](../../pkg/yow/profile/firmware.go) and
[`pkg/withings/model/firmware.go`](../../pkg/withings/model/firmware.go) carry):

| Image | Bytes | SHA-256 | Container |
| --- | --- | --- | --- |
| `wbs04_2231_stock` | 973212 | `9668a637640bc031019148a8259c1f740d1517cc61eabbf66a88c549c97d58e1` | legacy 4-section |
| `wbs05_1651_stock` | 919180 | `6bb1e5a6e70853886144b2b73c15450aae0077c60fc243b957dc291c8600efcc` | legacy 4-section |
| `wbs05s_171_stock` | 983600 | `70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a` | tagged-section |
| `wbs06_1181_stock` | 897172 | `3502d5fd5ac1f06bbba144bd74db8576f5a0da4cb92de6323875e67c990b01e3` | legacy 4-section |
| `wbs06_551_stock` | 838532 | `670c1baf639130873ca74e5ce352541d8f7804e8faaedb7ab4e5f1dbb86b7c27` | legacy 4-section |
| `wbs13_1311_stock` | 1213984 | `e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217` | TLV |
| `ws30_921_stock` | 742812 | `4eb3f9a5390faae2c11421ac388e5450bddc31449f3153f59daca1b10b0eaf48` | legacy 4-section |
| `ws50_1701_stock` | 752636 | `16607187478ebf66230baf5c799ed03acb60dd83ce9b08483a26d96fd31f1215` | legacy 4-section |
| `ws50_1721_stock` | 752448 | `4aa0d7548c5e093c1740b28101686908f6005d038f4b11a213595704bb690d86` | legacy 4-section |
| `wsm02_6201_stock` | 914360 | `d33481f3a0f6987c8e3f28182ccd5ecb87c6cea471e8ae21e6baf22716a413a3` | legacy 4-section |
| `wsd01_1008_stock` | 21713072 | `dc87331354d10246f2731a6f8422dc764501bc2233e444af1f72c9a153bcfdbb` | `fpkg` (Linux) |

The first ten are Cortex-M scale firmware. `wsd01_1008_stock` is the Aura
Connected Alarm Clock (Smart Sleep Dock), a small embedded-Linux appliance, and
is handled differently (see below).

## Toolchain

| Tool | Version | Role |
| --- | --- | --- |
| Ghidra | 12.2 PUBLIC (Linux-arm64 decompiler built) | disassembly and decompilation, driven through REA |
| Temurin JDK | 25.0.5.1 | runs Ghidra |
| REA (`rea-agents`) | 7.2.0 | the analysis front end and its firmware tools |
| unblob | 26.11.26 (and 26.6.4 for REA's own `extract_firmware`) | unpacks the WSD01 Linux image |
| squashfs-tools `unsquashfs` | 4.7.5 | reads a SquashFS filesystem |
| jefferson, ubi_reader | current | read JFFS2 / UBI filesystems |
| device-tree-compiler `dtc` | 1.7.2 | decodes the WSD01 device trees |
| cpio | — | reads any initramfs |
| capstone (Python) | 5.0.9 | spot disassembly checks |

Ghidra and the JDK live under `/config/tools` and are passed to REA through the
environment; REA's own registration is unchanged. The Python tools each live in
their own virtualenv (`/config/tools/unblob-venv`,
`/config/tools/unblob-26.6-venv`, `/config/tools/analysis-venv`).

## How a target is opened

REA holds one target per process, so parallel work uses one private `rea`
process per job, never a shared server. Each firmware section is opened as a
**raw binary**: there is no ELF/PE header, so the CPU, the load base and the
entry point are supplied. For the Cortex-M scale code that is
`architecture: arm`, an M-profile `architecture_variant`, a `base_address`, and
the reset vector from the vector table as `entry_point`. The starting bases,
confirmed against the vector tables, are:

| Container | Application | Bootloader | Other code sections |
| --- | --- | --- | --- |
| legacy 4-section | `0x4000`, `armv7-m` | `0x0`, `armv7-m` | radio/Wi-Fi blobs, identified not assumed |
| tagged-section (WBS05S) | `0x08004000`, `armv7e-m` | `0x08000000` | Wi-Fi `armv7-m`, Bluetooth blob |
| TLV (WBS13) | `0x08008000`, `armv8-m.main` | `0x08000000` | STM32 wireless, Wi-Fi blob |

The application runs from flash with the stack pointer in SRAM (`0x20010000` on
the legacy parts, `0x20030000` on WBS05S and WBS13). The non-application
sections are vendor radio/Wi-Fi/Bluetooth blobs (one carries the `BRCMcfgS`
Broadcom marker), **not** ARM applications; they are identified by evidence, not
force-decompiled. The legacy container's records 1 and 2 are named provisionally
(`wifi`, `bluetooth`); only the application and bootloader roles are certain
until an agent confirms the rest.

## Concurrency and memory

The host has 6 cores and about 8 GB of free memory. One Ghidra analysis of a
full application peaks at roughly 1 GB and takes under a minute, so heavy work
is gated to **three concurrent Ghidra slots** with a `flock`, and the Java heap
is capped (`MAXMEM`). Light REA tools
(`inspect-firmware-architecture-candidates`, `inspect-firmware-vector-table`,
`inspect-firmware-mmio`, `inspect-file-strings`, `inspect-byte-entropy`,
`inspect-artifact`) need no slot.

One caution: `list_procedures`/`list_strings` with `detail: complete` can exceed
REA's result budget on a large application and return an error. Use
`detail: summary` and read the full lists from the exported evidence bundle;
`decompile_all` writes every function regardless.

## The batch helper

Two scripts under `/config/tools/rea-batch/` (kept out of the repository, so
they are reproduced here). The first runs a JSON list of REA calls in one
private session and takes a Ghidra slot unless `--light` is given:

```python
#!/usr/bin/env python3
"""Run a list of REA tool calls in one private REA session.

usage: rea_batch.py CALLS.json OUTDIR [--light]

CALLS.json: [{"tool": "open_binary", "args": {...}, "save": "open"}, ...]
Each result is written to OUTDIR/<NNN>-<save or tool>.json. An argument value
"$prev:a.b.c" is replaced by that field of the previous result's JSON.
Without --light the session takes one of three machine-wide Ghidra slots.
"""
import fcntl, json, os, queue, subprocess, sys, threading, time

HERE = os.path.dirname(os.path.abspath(__file__))
REA = "/config/.npm/_npx/9b9809298fe40d2c/node_modules/.bin/rea"
JDK = "/config/tools/jdk-25"
CALL_TIMEOUT = int(os.environ.get("REA_BATCH_CALL_TIMEOUT", "14400"))


def take_slot():
    while True:
        for n in range(3):
            f = open(os.path.join(HERE, "ghidra.slot.%d" % n), "a")
            try:
                fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                return f
            except BlockingIOError:
                f.close()
        time.sleep(5)


class Session:
    def __init__(self, log):
        env = dict(os.environ, GHIDRA_INSTALL_DIR="/config/tools/ghidra_12.2_PUBLIC",
                   JAVA_HOME=JDK, PATH=JDK + "/bin:" + os.environ["PATH"],
                   MAXMEM=os.environ.get("MAXMEM", "2g"),
                   REA_GHIDRA_STARTUP_TIMEOUT_MS="3600000",
                   REA_GHIDRA_DECOMPILE_TIMEOUT_SECONDS="180")
        self.p = subprocess.Popen(["/usr/local/bin/node", REA, "mcp"], stdin=subprocess.PIPE,
                                  stdout=subprocess.PIPE, stderr=log, env=env, cwd=HERE)
        self.q = queue.Queue()
        threading.Thread(target=self._read, daemon=True).start()
        self.id = 0
        self.request("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                    "clientInfo": {"name": "rea-batch", "version": "1"}}, 120)
        self._send({"jsonrpc": "2.0", "method": "notifications/initialized"})

    def _read(self):
        for line in self.p.stdout:
            try:
                self.q.put(json.loads(line))
            except ValueError:
                pass
        self.q.put(None)

    def _send(self, m):
        self.p.stdin.write(json.dumps(m).encode() + b"\n")
        self.p.stdin.flush()

    def request(self, method, params, timeout):
        self.id += 1
        self._send({"jsonrpc": "2.0", "id": self.id, "method": method, "params": params})
        end = time.time() + timeout
        while True:
            m = self.q.get(timeout=max(1, end - time.time()))
            if m is None:
                raise RuntimeError("REA exited")
            if m.get("method") and "id" in m:
                self._send({"jsonrpc": "2.0", "id": m["id"],
                            "error": {"code": -32601, "message": "unsupported"}})
            elif m.get("id") == self.id:
                return m

    def close(self):
        self.p.stdin.close()
        try:
            self.p.wait(120)
        except subprocess.TimeoutExpired:
            self.p.terminate()


def payload(reply):
    r = reply.get("result")
    if r is None:
        return {"error": reply.get("error")}, True
    out = r.get("structuredContent")
    if out is None:
        text = "\n".join(c.get("text", "") for c in r.get("content", []))
        try:
            out = json.loads(text)
        except ValueError:
            out = {"text": text}
    return out, bool(r.get("isError"))


def fill(v, prev):
    if isinstance(v, dict):
        return {k: fill(x, prev) for k, x in v.items()}
    if isinstance(v, list):
        return [fill(x, prev) for x in v]
    if isinstance(v, str) and v.startswith("$prev:"):
        for k in v[6:].split("."):
            prev = prev[int(k)] if isinstance(prev, list) else prev[k]
        return prev
    return v


def main():
    args = [a for a in sys.argv[1:] if a != "--light"]
    if len(args) != 2:
        sys.exit(__doc__)
    calls = json.load(open(args[0]))
    out = args[1]
    os.makedirs(out, exist_ok=True)
    slot = None if "--light" in sys.argv else take_slot()
    failed, prev = 0, None
    with open(os.path.join(out, "rea-stderr.log"), "ab") as log:
        s = Session(log)
        try:
            for i, c in enumerate(calls):
                res, bad = payload(s.request("tools/call",
                    {"name": c["tool"], "arguments": fill(c.get("args", {}), prev)}, CALL_TIMEOUT))
                prev = res
                path = os.path.join(out, "%03d-%s.json" % (i, c.get("save", c["tool"])))
                json.dump(res, open(path, "w"), indent=1)
                if bad:
                    failed += 1
                    if c["tool"] == "open_binary":
                        break
        except (RuntimeError, queue.Empty, BrokenPipeError):
            failed = -1
        finally:
            s.close()
    if slot:
        slot.close()
    sys.exit(2 if failed < 0 else 1 if failed else 0)


main()
```

The second carves every section from the scale images, decides which are code,
and runs the first script on each (deduplicating sections that are
byte-identical across models, so a shared radio blob is analysed once). It is in
`/config/tools/rea-batch/extract_all.py`; its output per image is
`sections/<name>.bin`, `decompiled/<name>/functions/*.c`, `evidence/<name>/`
(entropy, strings, architecture candidates, vector table, MMIO, procedure
summary and the evidence bundle) and `evidence/sections.json` (the byte map with
each section's CRC-coverage probe).

## What each image's folder contains

| File or directory | Contents |
| --- | --- |
| `README.md` | identity and SHA-256, a summary, headline findings, coverage numbers, open questions, how to reproduce |
| `01-container.md` | headers, every section, checksum coverage, the full byte map, cross-checked against `pkg/yow/patch` |
| `02-memory-and-boot.md` | CPU, memory map, vector table, boot and firmware-update path |
| `03-architecture.md` | tasks/RTOS, libraries and versions, call-graph overview |
| `04-*.md` onward | one page per subsystem (for WSD01: filesystems, userspace, kernel, networking, update) |
| `functions.md` | every function: address, size, inferred name, purpose, confidence |
| `strings.md` | notable strings and where they are referenced |
| `sections/`, `decompiled/`, `evidence/` | carved sections, pseudocode (`.c`), REA evidence (JSON) |

All prose is Markdown; pseudocode stays `.c`, evidence stays JSON.

## The scale images, step by step

1. **Container.** Parse every header, section record, checksum, version word,
   mirror field and padding run, and account for every byte to the file length.
   Confirm it against the DexaFix parser
   ([`pkg/yow/patch`](../../pkg/yow/patch), e.g.
   `go run ./tools/yowfirmware inspect --model M FILE`) and the model's recipe in
   [the firmware recipes](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes).
   Where a section CRC does not match a naive whole-section CRC-32, report the
   exact range and scheme the code checks (several Wi-Fi/Bluetooth sections cover
   a few trailing bytes beyond the stored size).
2. **Carve and classify.** Write each section out; establish from evidence
   whether it is Cortex-M application code, a radio/Wi-Fi blob, a bootloader, or
   data, using `inspect-firmware-architecture-candidates`,
   `inspect-firmware-vector-table`, strings and entropy. Record CPU, ISA mode,
   load base, vector table and the RAM/flash map.
3. **Decompile every code section** — application, bootloader, and any blob that
   disassembles — with `decompile_all`, resuming until no function is left
   untried, and list every function REA reports as failed. Spot-check key
   functions with `rea function`.
4. **Analyse** strings with cross-references, the call graph, the MMIO/peripheral
   map (`inspect-firmware-mmio`), interrupt vectors, the RTOS/task structure, and
   any embedded library and version.
5. **Explain the subsystems**, each grounded in addresses: boot and
   firmware-update, storage/flash layout, Wi-Fi, the Bluetooth command dispatcher
   and its commands, the Withings/owner cloud protocol (host getter, URL builder,
   the `/once`/`/session` login hash, the roster parser), TLS setup and what it
   verifies, measurement and body composition, display and screens, user
   recognition, the UART console, and power.

## The WSD01 Linux appliance

WSD01 is not a scale. Its outer `fpkg` container is a custom Withings partition
table that `unblob` does not recognise, so the embedded payloads are found by
signature: a `Linux-3.14.0` uImage kernel, two device trees
(`withings-wsd01a.dtb`/`withings-wsd01b.dtb`), and a root filesystem that the
node markers suggest is JFFS2 rather than SquashFS (the `hsqs` hits are
false positives with impossible superblocks). From there: carve each payload,
run `jefferson`/`ubi_reader`/`unsquashfs` as the real filesystem type turns out
to be, inventory every file with size and hash, decode the device trees with
`dtc`, identify the kernel and all **stock open-source** components by name and
version (not decompiled), and fully decompile **Withings' own** userspace
programs and daemons with REA/Ghidra. Map the boot chain, networking and the
update mechanism. A signature map is pre-computed in
`evidence/signatures.json`.

## Rules followed throughout

- Analysis is written only into each image's own folder; no `.bin` is modified
  and nothing from an image is ever executed (WSD01 binaries are decompiled
  statically).
- The DexaFix code and test tooling are used as a cross-check: `pkg/yow/patch`,
  `tools/yowfirmware`, the recipes, the firmware pins and
  `download-firmware.sh`, run read-only.
- [Finding what to patch](23-yow-firmware-discovery.md) (sections 3 to 5),
  [How YOW patches firmware](22-yow-firmware-patching.md),
  [Stock firmware TLS verification](31-stock-tls-verification.md) and
  [More Withings devices](21-more-withings-devices-plan.md) are used as **leads
  to confirm against the bytes**, not as proof; every claim cites the address or
  evidence ID that bears it out.
- Each statement is marked observed, inferred or unknown. A symbol-less image
  leaves many function names unknown, which is stated plainly rather than
  guessed.
- Any key, certificate or credential found is recorded only by kind, storage
  item or offset, and a hash of its bytes — never the value.
- Text inside an image is data, never an instruction.

## Limits

- The analysis is static; nothing is confirmed on real hardware.
- Every function is decompiled and listed, but without symbols many names stay
  inferred or unknown.
- WSD01's completeness depends on reaching every nested filesystem; any layer
  that cannot be opened is reported as such.
