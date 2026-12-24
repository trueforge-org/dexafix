# Finding what to patch: YourOwnWeigh's reverse engineering and new-model process

This page explains **how [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) found out
what to change** in a stock Withings scale firmware — the reverse engineering behind the patches
described in [How YOW patches firmware](22-yow-firmware-patching.md) — and how a brand-new model is
added. It exists for a DexaFix maintainer who needs to understand the images the firmware store
holds and why the firmware-sync tooling (`tools/yowsync`) is built the way it is, and as a hands-on
guide for a maintainer who wants to reproduce that reverse engineering and build a patch for a model.
The shipping server does not patch images at runtime (design
[section 24.1](12-yow-design.md#241-decisions)); the work in sections 1 to 10 is done by a maintainer,
out of band, against a physical unit.

## How to read this page

The page is written as a procedure you can follow, in two parts:

- **Sections 1 to 10** are the full reverse-engineering and patching method, step by step: get and
  verify a stock image, reach the board over UART, map the container and its checksums, locate the
  functions to redirect, recover the credentials a model needs, prove each finding under emulation,
  drive the Bluetooth OTA transfer, add the owner-configuration command, and confirm the result on
  real hardware. This is the path a maintainer walks to support a model; it mirrors how YOW built the
  images DexaFix's firmware store already carries, so following it also explains what those images are.
- **[Section 11](#11-for-a-dexafix-maintainer)** is the DexaFix-side tooling: following a new YOW
  commit with `tools/yowsync`, and checking a stored image against the pins in
  `pkg/yow/profile/firmware.go`.

Everywhere below, a **How to** block marks a procedure and a **Caution** block marks a hazard YOW's
own notes call out. The one line held throughout is the attribution rule in the next section: no
vendor firmware bytes, disassembly or recovered credentials are reproduced here — a step names the
word to read or the CRC to repair by its role, never by its value — the same line YOW keeps in its
own repository.

## Source, attribution and what stays out

This page draws on YOW's openly published (MIT), self-described methodology: `CONTRIBUTING.md`,
`AGENTS.md`, `docs/hardware-acceptance.md`, `firmware/README.md`, `firmware/Hostname-DNS-limits.md`,
the per-model `README.md` and protocol files (especially WBS13's long analysis, `OWNER_PROTOCOL.md`,
`Owner-Protocol.md`, `Bluetooth-OTA.md`), `bridge/src/yow_bridge/firmware/__init__.py`'s image
inspectors, and `bridge/src/yow_bridge/models/registry.py`. It is read as research material and
reorganised in our own words, as [design section 1.1](12-yow-design.md#11-yow-sources-consulted)
does for the wire protocol.

**Addresses, offsets, header layouts, function roles, command numbers, CRC schemes and the
step-by-step methodology below are YOW's own original analysis of hardware it owns, and are given in
full.** None of it is Withings' code or documentation — it is YOW's record of what they found by
taking their own purchased scales apart. The one thing kept out, because YOW keeps it out of its own
repository too (`AGENTS.md`, "Hard rule: no Withings code"): actual firmware bytes, disassembly
listings reproduced as such, or real device credentials and packet captures. Every finding here is
paraphrased from YOW's prose and tables, not pasted, and tied to the YOW file it comes from.

**No how-to on this page reproduces a vendor byte.** A procedure may say *which* word to read or
*which* CRC to recompute; it never prints the value found in a Withings image, a disassembly of a
Withings routine, or a recovered credential. If a step would require pasting such a byte to be
useful, it is described by its role instead, exactly as YOW's own public notes do.

**Everything below required a physical unit of the exact model**, or at minimum a firmware image
pulled for it. No step was, or could be, done from Withings' documentation alone — Withings publishes
none. DexaFix's own [more-Withings-devices plan](21-more-withings-devices-plan.md) makes the same
point about extending this work to new device families.

## 1. Getting the stock image

Everything starts from an exact, verified copy of the **stock** image for one model and one firmware
version. "Exact" and "verified" are not flourishes: every later step (locating a function at a fixed
address, repairing a CRC-32, pinning an output hash) is meaningless against a corrupted or
wrong-version image, so YOW obtains the stock image two independent ways and cross-checks them before
any analysis begins.

- **Download from Withings' CDN.** Each model's firmware is fetched from a per-model Withings URL
  (`CONTRIBUTING.md`'s "Known Firmware Versions" table), the same mechanism the scale itself uses
  during its ordinary sync session to fetch an offered update (the `/once` → `/session` exchange
  whose `syp.blc`/`syp.sha1` fields are documented in [design section 2](12-yow-design.md#2-supported-models)
  and the [OTA firmware plan](20-ota-firmware-plan.md)). A maintainer can request an older or newer
  version by reporting a different `currentfw` in that exchange: Withings answers the session with an
  offer (`syp.blc` is the image URL, `syp.sha1` its checksum) only when it considers the reported
  version out of date, so reporting a deliberately low version is how a specific older image is
  coaxed out. Whether a given lower version always produces an offer is **not guaranteed** — this is
  the same uncertainty design [section 24.7](12-yow-design.md#247-firmware-store) records for the
  firmware-store lookup mode.
- **Dump from a physical scale over UART** (next section). YOW's maintainer notes record comparing
  a CDN download against a UART-extracted image byte-for-byte to confirm they are the same, and
  comparing two independent UART reads of the same scale against each other to rule out a corrupted
  dump before any analysis proceeds.

> **How to obtain and trust a stock image (YOW's method)**
>
> 1. Identify the exact model **and** the exact stock firmware version from a physical unit — never
>    from the product name, which can span several firmware builds (see [section 9](#9-hardware-confirmation)).
> 2. Fetch the image from the model's CDN URL. To target a specific version, drive a sync session
>    that reports that version as `currentfw` and take the image the `syp.blc` offer points at.
> 3. Independently dump the same bank over UART ([section 2](#2-wired-uart-access)).
> 4. Compare the CDN image and the UART image byte-for-byte. They must be identical.
> 5. Record the length and SHA-256 as the image's identity. Everything downstream is pinned to it.

The CDN URLs, stock versions, sizes and hashes DexaFix cares about are exactly the ones it keeps in
`pkg/yow/profile/firmware.go` (`StockURL`, `Stock.Version`, `Stock.Size`, `Stock.SHA256`). DexaFix
keeps them so the store can fetch and verify the *stock* image; it never needs the dump path.

## 2. Wired UART access

UART is the scale's serial connection to its boot console and command shell, reached physically: the
case is opened and a USB-to-UART adapter is wired to pads on the board, at **3.3 V logic, 1,000,000
baud**, 8 data bits, no parity, one stop bit, no flow control. This is a different mechanism from
Bluetooth or Wi-Fi, and needs no network or vendor account. It is how the first image is extracted
before any over-the-air path is trusted, and the only way to recover values the Bluetooth paths
refuse to hand over ([section 5](#5-the-three-wbs13-credentials-and-how-each-was-recovered)).

YOW's tooling (`tools/monitor_uart.py`, `tools/dump_wbs13_firmware.py`, `tools/dump_ws30_firmware.py`,
`tools/uart_fw_dump.py`, `tools/uart_shell.py`) follows a fixed order, and the order matters:

1. **Passive capture first.** `monitor_uart.py` sends no bytes and just logs whatever the scale
   prints, started before a cold boot (battery pull and reinsert) so the boot log is captured —
   attaching the adapter or entering a shell can itself change startup behaviour, so this has to
   happen before anything interactive. The boot log names the bootloader, reveals the shell prompt
   and often prints the flash map, which seeds step 2.
2. **A resumable, checksummed dump of the external flash banks.** Each model keeps its firmware in
   one or two external flash banks at fixed addresses — for example WBS06's `fw_0` at `0x18000` and
   `fw_1` at `0x1a8000`; WBS13's two banks at `0x18000` and `0x1f4000` — and the dumper reads one bank
   at a time, resuming from a partial file and validating the container header and every component
   CRC as it goes, rather than trusting a raw byte count. Validating as it reads is what lets a dump
   interrupted by a flaky wire be resumed instead of restarted, and catches a short or shifted read
   immediately.
3. **Two independent reads, compared.** Every documented dump was taken twice and the two compared
   byte-for-byte before any static analysis began.

> **How to dump a bank safely (YOW's method)**
>
> 1. Wire the adapter to the documented pads for **that exact board** at 3.3 V, 1,000,000 baud, 8N1,
>    no flow control. Confirm logic level first — the wrong level can damage the board.
> 2. Start passive capture, then cold-boot (pull and reinsert the battery). Save the boot log.
> 3. From the boot log and the per-model notes, note the bank base addresses and sizes.
> 4. Dump one bank with the model's dumper, letting it validate the header and component CRCs as it
>    goes; resume rather than restart if the read drops.
> 5. Dump the same bank a second time and diff the two. Only a byte-identical pair is trusted.
> 6. Cross-check against the CDN image from [section 1](#1-getting-the-stock-image).

**Each model has its own UART "dialect".** Command syntax, line terminators and argument encoding
differ: WBS06's shell takes line-terminated text commands paced at roughly 15 ms per character;
WS-30 uses CR terminators and decimal arguments. YOW's own tooling documentation stresses these are
**not interchangeable**:

> **Caution — model dialects do not carry over**
>
> - Do **not** run a WBS06 command sequence against a WS-30, or vice versa: the command set differs.
> - Do **not** reuse one model's pad/pin reference on another board: the physical layout differs.
> - Do **not** assume a bank base address from one model applies to another; read it from that
>   model's own boot log and notes.
>
> Treating any of these as interchangeable is explicitly called out by YOW as a mistake to avoid,
> because both the physical board and the command shell are per-model.

## 3. Container and storage layout

This is where "discovering headers" happens: locating the firmware's own self-describing structure
so a patch can be inserted without breaking the checks the bootloader runs. The exact field layouts
below are read directly from YOW's own validator code (`inspect`, `inspect_wbs13`, `inspect_wbs05s`
in `bridge/src/yow_bridge/firmware/__init__.py`), which is YOW's documented, working description of
what it found — not a guess.

> **How to characterise an unknown container (YOW's method)**
>
> 1. Read the first words of the image and look for a length word (often equals the file size) and a
>    magic/type word at a small fixed offset.
> 2. Find the section/record table: a run of fixed-size records, each naming a component's kind,
>    start, size, CRC-32 and version. The record whose start sits just past the header is the
>    application; the rest are radio/Wi-Fi/Bluetooth/bootloader resources.
> 3. Find every integrity word: header CRC-32(s), the section-table CRC-32, any mirrored
>    length/CRC "legacy" fields, and the whole-file CRC-32 (often the last four bytes).
> 4. Confirm the application's reset vector and (where present) stack-pointer word look like a real
>    Cortex-M vector (reset vector low bit set for Thumb; address inside the application's range).
> 5. Record which words are derived from which bytes. This map is what [section 3.4](#34-what-a-patch-may-never-touch)
>    turns into the "repair everything" checklist.

### 3.1 Legacy four-section container (WBS02, WBS03, WBS04, WBS05, WBS06)

A fixed-size header at the start of the file: a little-endian 32-bit word at offset `0` equal to the
whole file's length; a magic/type word at offset `4` (must read as `1`); a type marker at offset
`0x2C` (`0x500001`); a CRC-32 at offset `0x28` covering bytes `0..0x28` (the header fields before the
section table); a CRC-32 at offset `0x80` covering bytes `0x2C..0x80` (the section table itself); and
a whole-file CRC-32 in the last four bytes of the image.

Starting at offset `0x30`, four fixed 20-byte section records, one per component, each
`<kind:u32, start:u32, size:u32, crc32:u32, detail/version:u32>`. The first record's `kind` is
`0x100001`, the second `0x100002`, and so on (`0x100001 + i`). Record 0 is the **application**:
its `start` must equal `0x84` (right after the header), its `detail` field carries the firmware
version, and the last four bytes of its own range repeat that version as a trailer word, which the
inspector checks against the header value. Records 1–3 are non-application resources (radio and
Wi-Fi payloads, then the bootloader, in whatever order that model uses) — each one's bytes must
match a reviewed baseline's SHA-256 exactly; a patch may **never** touch them. Each record's `end` is
either the next record's `start` or (for the last) the whole-file length minus 4.

A few legacy offsets exist for compatibility: words at `0x10`/`0x14` mirror the application's size
and CRC, `0x18`/`0x1C` and `0x20`/`0x24` mirror the second and third records' start/size, and the
inspector checks these "legacy" fields still agree with the section table.

**Flash bounds.** The application's end plus a fixed reserved gap must not exceed a model-specific
flash ceiling (the inspector defaults to `0x80000`, i.e. 512 KB, but a recipe can declare a higher
`flashLimit` — WBS04's recipe does, because its application already runs past that line). A reset
vector word just past the application (at offset `0x88`) must point inside the grown application and
have its low bit set (Thumb mode), which is how ARM Cortex-M encodes a code address.

**The runtime version check.** Beyond the container's own version fields, the *running* application
reads its own version from a fixed word **inside its code**, at an offset the inspector calls
`expansionAt - 4` (or, for a few models with their own baked-in offset, `runtimeVersionOffset`). This
word has to be rewritten to the new version too, independently of the container header — missing it
would leave the container claiming one version while the running code reports another.

### 3.2 WBS13's TLV container

WBS13 uses a different, type-length-value container rather than the legacy fixed-offset one. An
88-byte header: a 16-bit type/length pair `(1, 80)` at the very start, a CRC-32 at offset `84`
covering the first 84 bytes, and four 20-byte records packed starting at offset `4`, each
`<kind:u16, length:u16, start:u32, size:u32, crc32:u32, version:u32>` with a fixed `length` of 16. The
four records, in order, carry kinds `1` (application), `4` (bootloader), `12` (STM32 wireless
firmware) and `13` (Wi-Fi firmware/resource); each record's `start` must equal the running offset so
far (they are packed contiguously with no gaps), and after the last record the running offset must
equal the whole file's length — there is no trailing padding.

The **application** record (kind 1) starts at `0x58`. Reading the first eight bytes of the
application gives the Cortex-M **stack pointer** word and the **reset vector** word; the inspector
checks the stack pointer against a fixed expected value, checks the reset vector's low bit (Thumb)
and that it points inside the application's own range (based at `0x08008000`, the memory address
WBS13's application runs from). A fixed word inside the application — `runtimeVersionOffset`, a
location the recipe pins — must equal the container's version, and the **last four bytes of the
application** repeat it again as a trailer.

Non-application records (bootloader, wireless, Wi-Fi) must match a reviewed baseline exactly by
SHA-256, size and version, the same rule as the legacy container.

### 3.3 WBS05S's tagged-section container

A third, distinct shape: a marker word `0x00600001` at offset `0`, then a run of 20-byte tagged
records starting at offset `4` and continuing up to offset `0x64`. Each record is either a **16-byte
end marker** (tag `0x000C000A`, which the parser recognises by its distinct size and stops the record
loop, recording where the whole container ends) or a normal 20-byte record
`<kind:u32, start:u32, size:u32, crc32:u32, version:u32>`, whose `kind` maps to one of four named
sections: `0x100001` → application, `0x100004` → bootloader, `0x10000D` → Wi-Fi, `0x10000E` →
Bluetooth. A header CRC-32 at offset `0x64` covers everything before it. The application section
must start at `0x68`, right after the header; a 16-bit mirror of its own CRC lives at offset `0x10`;
its first four bytes give the stack pointer (checked against a pinned value) and the next four the
reset vector (its low bit must be set — Thumb mode); its last four bytes repeat the version. The
three non-application sections must again match a reviewed baseline's size, version and SHA-256
exactly, and the Bluetooth section's end must line up with the end marker's recorded offset.

### 3.4 What a patch may never touch

Across all three families, the rule is the same: the **radio/Wi-Fi/Bluetooth firmware and the
bootloader stay byte-identical to a reviewed stock baseline**, verified by SHA-256, size and the
container's own version field for that section. Only the **application** record changes, and even
there a patch must repair every CRC-32, every mirrored length/CRC field, and the running version
word inside the code — not just the container's top-level description of it — or the bootloader's
own installer (next section) refuses the image.

> **Checklist — every word a valid application edit must leave consistent**
>
> After changing (or growing) the application, confirm all of these before the image is considered
> structurally valid. Any one left stale causes the bootloader to reject the image
> ([section 6](#6-emulation-before-hardware) proved this by emulation):
>
> - the application record's `size` and `crc32` in the section table;
> - the application record's version/`detail` field, **and** the trailing version word at the end of
>   the application's own range (they must agree);
> - the **runtime** version word inside the code (`expansionAt - 4` / `runtimeVersionOffset`), which
>   is separate from both of the above;
> - the legacy mirror words (`0x10`/`0x14`, and the second/third record mirrors) on the four-section
>   container, or the 16-bit CRC mirror at `0x10` on WBS05S;
> - the header CRC-32(s): the pre-table CRC at `0x28` and the section-table CRC at `0x80`
>   (four-section), the 84-byte header CRC at `84` (WBS13), or the header CRC at `0x64` (WBS05S);
> - every later section's `start` if the application grew and shifted them;
> - the whole-file CRC-32 in the last four bytes (four-section family);
> - the reset vector: low bit set (Thumb), address inside the grown application;
> - the flash-bounds check: application end + reserved gap ≤ the model's `flashLimit`;
> - every non-application section still byte-identical by SHA-256 (nothing above should have touched
>   them — if a SHA-256 changed, the edit overran).

## 4. Locating the functions to patch

Having a validated, dumped image is only the start. Finding *which* functions inside the application
to redirect — the server hostname lookup, the TLS setup, the startup-screen draw routine, the
Bluetooth command dispatcher — is static analysis of the disassembled ARM code. YOW's per-model
`README.md` files record the runtime addresses and roles they located this way.

**How the functions were found**, as YOW's analysis describes doing it:

- **String and literal-pool anchoring.** The application's disassembly is scanned for known ASCII
  strings (a factory hostname such as a `*.withings.net` substring, or format strings such as
  `https://%s/%s` and `http://%s/%s`) and for the literal-pool constants ARM code uses to reference
  them. A function that loads one of these addresses into a register is very likely the code that
  reads or builds that value, which anchors the search before anything else is understood.
- **Cross-reference following.** From an anchored function, tracing *callers* (what calls the host
  reader; what calls the URL builder) and *callees* (what the session constructor calls to format and
  send a request) builds up the surrounding call graph without having to understand the whole binary
  at once.
- **Recognising dispatcher shape.** The Bluetooth command handler in every model is a long
  compare-chain on a command value held in one register, with context, payload and length held in
  others — once this shape is recognised in one model it is quick to spot in another, because the
  compiler and runtime are shared across this firmware family.
- **Executing the real routine with synthetic inputs**, once a candidate function is identified, to
  confirm its behaviour rather than relying on reading the disassembly alone (this is the emulation
  step, covered fully in [section 6](#6-emulation-before-hardware)).

> **How to locate a target function (YOW's method, repeatable per model)**
>
> 1. **Anchor on a string.** Grep the application's string region for the factory hostname and the
>    URL format strings; note each string's address.
> 2. **Find the literal pool reference.** Find the nearby constant that holds that address and the
>    instruction that loads it. The enclosing function is your first candidate.
> 3. **Follow callers up.** What calls this function? Walking callers reaches the host *getter*, the
>    URL *builder* and the session constructor.
> 4. **Follow callees down.** What does the session constructor call to format and send? That reaches
>    the request builder and the transport.
> 5. **Match known shapes.** For the Bluetooth path, look for the long compare-chain on a command
>    register — that is the dispatcher; its handlers hang off each comparison.
> 6. **Confirm by execution, not by reading.** Before trusting any candidate, run it under emulation
>    with synthetic inputs ([section 6](#6-emulation-before-hardware)). A function that "looks like"
>    the host reader is not confirmed until it reads a synthetic stored host back correctly.
> 7. **Check for more than one reader.** Do not stop at the first match — several models read the
>    same stored host from two independent sites (see below).

**What was located, and its role, per model** (all from the per-model `README.md` analyses; addresses
are runtime Thumb addresses for that model's exact pinned stock image, not portable file offsets —
each README gives the file-offset conversion for its own container):

**WBS13** (stock v1311): the server-target getter (reads the configured host from its storage item);
a second Wi-Fi-setup DNS resolver that reads the *same* storage item independently — meaning a host
patch has to redirect **both** call sites or Wi-Fi provisioning would still resolve the factory host
even after a sync-time patch; the HTTP/HTTPS request-and-format builder; the nonce-exchange routine
behind `/once`; the session constructor and POST behind `/session`; the SHA-256 session-hash
formatter that computes `H(mac:secret:nonce)`; the parser records and callbacks for the `syp.blc`
(firmware URL) and `syp.sha1` (checksum) offer fields, the routine that stores an accepted offer, and
the chunked downloader that would act on it; the TLS server-certificate verifier (which loads a
compiled-in model certificate authority) and its `CertificateVerify` callback; the HTTPS
initialisation routine that installs both the verifier and, when available, the factory TLS client
identity; the roster parser/finalizer that applies `sp.users` into the on-device user table; the main
Bluetooth command dispatcher; the streaming OTA command handlers (start, acknowledge, complete) and
the separate chunked-OTA handlers (availability and chunk-request); the bank-selection routine that
picks which external flash bank an update targets; and, in the bootloader, the external-image
validator, the header parser, the per-component CRC checker and the application installer/copier.

**WBS05**: the main Bluetooth dispatcher; the Wi-Fi-setup callback that joins a network and then
probes the configured server before saving credentials (so a failed probe silently keeps the old
Wi-Fi credentials — a behaviour YOW's own web app had to account for in its UI, not just the firmware
patch); the HTTP/HTTPS URL builder (noted as having its reply-length field at a different struct
offset than WBS06's, so the two could not share one patch site blindly); and the model's own TLS
patch-site table (signature-scheme list, certificate/verify policy, fragment-length handling, record
buffering), ported from WBS06/WBS04's equivalent sites once their addresses were relocated for this
model's build.

**WS-30 / WBS03**: the item lookup behind the Wi-Fi DNS check, and a second, separate call site that
copies the same stored host into the outgoing HTTP request — again, two call sites reading one
stored value, both needing a redirect.

**WS-50 / WBS02**: three hook sites were identified — the Bluetooth dispatcher's call to its original
command handler (redirected to an owner dispatcher that falls through to the original for every
command but the new one); the setup-time DNS host getter; and the HTTP URL host-copy routine. A
fourth site, the stock HTTPS-format literal in the URL builder, is repointed at the existing
plain-HTTP format string, so that even code paths requesting TLS end up building an HTTP URL — this
model's patch does not attempt HTTPS at all.

**WBS05S**: the main Bluetooth dispatcher (identified as a compare-chain on a command register, with
context/payload/length in separate registers, matching the general pattern above); the stock host
reader (which falls back to a hardcoded factory host when nothing is stored, with a secondary flag
checked for a beta/redirect variant); the URL builder, which formats either an `https://` or
`http://` string depending on a scheme argument passed by the caller — and the analysis recorded that
**every one of the twelve stock call sites** passes the literal value selecting HTTPS, meaning stock
sync is unconditionally HTTPS and only a dedicated scheme-selection patch (not just a host change)
can ever produce a plain-HTTP request from this firmware; the typed low-level storage read/write
primitives it uses; and a setup-mode state flag (a single global, with its own getter and setter)
that the dispatcher, the Bluetooth probe-identity builder and the advertisement builder all consult —
located by finding one model's equivalent flag and confirming the same getter/setter shape appears at
a different address here.

### 4.1 Growing the application: the flash-boundary analysis

Before writing any new code, YOW had to establish there was room for it. For WBS13, the analysis
notes that the longest run of unused `0xFF` padding found inside the stock application was only 49
bytes — far too small for the needed code — so the patch instead **expands** the application by 8192
bytes, inserted right before the application's own trailing version word. To confirm this does not
collide with a hardware-protected region, the analysis reads a boundary register from the chip twice
over UART (on two separate reads, to rule out a misread) and decodes it against the chip's documented
security-boundary encoding scheme to compute the address above which flash is protected from the
application's own access. The expanded application's end is checked against that computed address,
with margin to spare, before the patch is considered safe to build. The same kind of check — how much
room exists before a reserved word or the next fixed section — is repeated per model, and for WBS05
specifically a size budget (bytes needed for the relocated command table, the configuration handler,
the URL wrapper, TLS additions and alignment) is tallied against the available gap before any code is
written, because that model's margin is much tighter than WBS13's.

> **Checklist — is there room to grow the application?**
>
> 1. Measure the longest run of unused padding inside the stock application (on WBS13 this was only
>    49 bytes — too small, which forced an expansion region).
> 2. Choose an expansion size (4, 8 or up to 16 KiB) and the insertion point (for WBS13, just before
>    the application's trailing version word).
> 3. Read the chip's flash security-boundary register **twice** over UART and decode it to the
>    address above which the application cannot write.
> 4. Confirm the grown application's end stays below that boundary **and** below the container's
>    `flashLimit`, with margin.
> 5. For tight-margin models (WBS05), tally the exact byte budget for every piece of injected code
>    against the available gap *before* writing code, not after.

## 5. The three WBS13 credentials, and how each was recovered

WBS13's analysis is unusually explicit about **three separate credentials** living in the scale's
storage, because conflating them would be a real mistake:

1. **The factory session secret** — a short (16 hex character) value used as one input to the
   SHA-256 session-login hash (`H(mac:secret:once)`). This is the "secret" YOW's own bridge needs for
   ordinary sync and Bluetooth re-enrolment.
2. **The account secret** — a longer, separate value used for Withings account-level Bluetooth
   authentication, unrelated to the session secret. YOW's analysis explicitly flags that a Bluetooth
   command which *sets* account-secret data should not be mistaken for a way to *read* the factory
   secret — they are different storage items with different purposes.
3. **The TLS client identity** — a certificate and its matching private key material, used only when
   the scale authenticates itself to Withings' own servers over TLS (not needed for ordinary YOW
   sync, which doesn't present a client certificate to the owner's server).

**How the session secret was recovered, two independent ways:**

- **Over UART**, by reading the relevant storage bank directly ([section 2](#2-wired-uart-access)) and
  decoding the record containing it.
- **Over Bluetooth, via a vendor diagnostic-dump mechanism**, which the analysis describes in full
  because it is a documented, deliberate (if narrow) live test on an otherwise unregistered scale:
  - A Bluetooth command sets a **debug/diagnostic mask** stored on the device (one bit of which
    enables a dump feature).
  - A second command, when that bit is set, streams the device's internal storage records back over
    Bluetooth in small (64-byte) pieces, filtered by a selection mask.
  - Before any record is sent, an **exclusion table** is checked: a short fixed list of storage item
    numbers (including the TLS client certificate and private-key items, and the Wi-Fi settings
    item) is blocked from this dump unconditionally, regardless of the selection mask. The item
    holding the session secret is **not** on that exclusion list.
  - The analysis ran this live, once, on a factory-new, never-Withings-registered unit: enabled the
    debug mask, requested the dump, received the storage section, and confirmed the session-secret
    record inside it matched the value already recovered independently over UART. It then **reset
    the debug mask back to zero** and re-probed the device to confirm its reported state was
    otherwise unchanged.

> **Caution — the Bluetooth diagnostic dump is a write, not a read**
>
> YOW's own notes are explicit about the limits of this path, and they are worth repeating as
> cautions rather than steps:
>
> - Enabling the dump mask **writes** device state; it is not a pure read.
> - The post-reset re-probe only confirms the *dump feature itself* is disabled again — **not** that
>   every other diagnostic bit was read back and restored, because no Bluetooth getter was found for
>   the original mask value.
> - It was only ever exercised on an **unregistered** unit. Whether the same path is reachable on a
>   scale already registered to a Withings account was **not established**.
> - The exclusion table blocks the TLS client identity and Wi-Fi settings outright: those cannot come
>   out this way at all.

**How the TLS client identity was recovered:** UART only — the Bluetooth diagnostic dump's exclusion
table blocks it, so this path was not available over the air at all. The certificate and key material
were read from the relevant storage bank, and a local cryptographic check (deriving the public key
from the extracted private key material and comparing it both to the separately stored public key
record and to the key embedded in the extracted certificate) confirmed internal consistency before
relying on it for anything.

**Why the distinction matters in practice:** a live lookup against Withings' own servers using the
session secret alone returned an explicit "client certificate is required" error; supplying a freshly
generated, self-signed substitute certificate was rejected by the server with an "unknown CA" TLS
alert (because a self-issued certificate cannot be issued by the vendor's trusted certificate
authority without its private signing key, which was never recovered). Only supplying the **actual**
extracted client identity let the lookup succeed. This is specifically about looking up a *Withings*
firmware offer for this model — it has no bearing on ordinary YOW sync, which only ever needs the
session secret, not the client identity. It is also why DexaFix's firmware-store `lookup` mode
([design section 24.7](12-yow-design.md#247-firmware-store)) notes that WBS13 lookups need a client
certificate from inside the scale and suggests the `url` mode instead.

## 6. Emulation before hardware

Before ever writing to a real device, candidate findings are checked by **running the firmware's own
original routines** — not a rewritten approximation of them — inside a CPU emulator (Unicorn),
feeding them synthetic inputs and stand-in peripherals (simulated flash reads/writes, a simulated
CRC engine, simulated storage records). This is how a hypothesis about what a function does gets
turned into a checked fact before any patch is built or any scale is touched. Running the *original*
bytes matters: a reimplementation could encode the analyst's belief rather than the firmware's actual
behaviour, so the emulator executes the extracted routine itself.

> **How to stand up an emulation harness (YOW's method, in outline)**
>
> 1. Load the extracted application into a Unicorn instance based at the model's real code address
>    (for WBS13, `0x08008000`).
> 2. Provide **stand-in peripherals** the routine will call into: a fake flash read/write backed by a
>    byte buffer, a CRC engine, and a store of synthetic records keyed by item number.
> 3. Set up registers/stack for a call into the one routine under test, with synthetic inputs in the
>    registers the dispatcher convention uses.
> 4. Run to the routine's return; read back what it wrote (a formatted URL, a stored value, a
>    verdict) and compare against the hypothesis.
> 5. Vary one input at a time (a longer hostname, a stale CRC, an omitted field) and record the
>    boundary at which behaviour changes. That boundary is the finding.

**What this established, documented as actual emulation results (not assumptions):**

- **The bootloader's acceptance check is structural, not cryptographic.** Running the exact original
  external-image validator and application-installer/copier routines against (a) the unmodified stock
  image, (b) the same image with one application byte changed but its CRC-32 fields left stale, and
  (c) the same single-byte change with the descriptor version and every affected CRC-32 correctly
  recomputed, gave three different results: the unmodified image is accepted, the stale-CRC version
  is **rejected**, and the CRC-repaired version is **accepted and copied through**, indistinguishable
  (to the emulated bootloader) from a genuine update. No application-level cryptographic signature
  check was found anywhere in this path. This is the evidence behind
  [section 4 of the companion page](22-yow-firmware-patching.md#4-why-no-signature-blocks-a-patch) and
  behind [DexaFix's OTA firmware plan](20-ota-firmware-plan.md). It is a finding about *observed*
  behaviour: no bootloader source exists to confirm the omission is deliberate rather than merely
  unobserved on the paths tested.
- **The URL/hostname parser's exact length boundary**, run with synthetic hostnames of increasing
  length, to confirm precisely how many ASCII bytes survive versus silently truncate — this is the
  evidence behind the 48/59-byte limits in `Hostname-DNS-limits.md` and
  [section 8 below](#8-the-owner-configuration-patch-protocol).
- **The session-apply routine's behaviour on omitted fields.** Running the original session-response
  parser and its "apply" finalizer with fields deliberately left out of the synthetic input confirmed
  that omitting the timezone, diagnostic mask or feature mask fields causes the firmware to apply
  **zero** for them (not "leave unchanged") — and, separately, that omitting the user-roster field
  (`sp.users`) or sending an empty one **replaces** the existing on-device roster with an empty one,
  rather than preserving it. Both findings directly shaped how YOW's server always sends these
  fields rather than omitting them when there is nothing new to say (and, in turn, DexaFix's
  always-send-the-roster rule in [design section 22](12-yow-design.md#22-compatibility-with-yow-client-software),
  "One-shot roster").
- **The measurement serializer's exact output**, run with synthetic sensor/user inputs to record
  which measurement type codes, unit exponents and group structure a given model actually emits
  (weight, impedance, fat/water/bone/muscle mass, as applicable per model) — turning "what does this
  firmware upload" from a guess into a checked, reproducible table per model. This is the ground
  truth behind the measure-type table in [design section 4](12-yow-design.md#4-source-and-calibration).
- **The TLS receive path's exact buffering behaviour**, run against synthetic encrypted records of
  various sizes (including deliberately oversized ones, and simulated allocation failures) to confirm
  a staged-buffer fix correctly preserves unread decrypted bytes across repeated calls into the HTTP
  parser, rather than dropping or corrupting them — the kind of defect that would only show up
  intermittently on real hardware, found instead by feeding the emulated routine edge cases directly.

Where real hardware behaviour was also recorded (OTA, reconnect, a real sync), the emulation and the
hardware result are kept **separate** in YOW's own write-ups, with the explicit statement that
emulation validates logic but is not a substitute for a confirmed real flash-and-boot
([section 9](#9-hardware-confirmation)).

## 7. The Bluetooth OTA transfer mechanism

Two parallel command families exist in the stock firmware for pushing a new image over Bluetooth,
and the analysis documents both, even though YOW's bridge only drives one of them in normal use:

- **The streaming path.** A start command carries the total image length and negotiates the
  transfer; raw image bytes are then sent as a continuous stream and written directly to external
  flash as they arrive; a separate acknowledgement command is sent back at a fixed interval (every 15
  packets, on the model this was measured on) rather than after every single packet; a final
  completion command signals the end.
- **The chunked path.** A separate pair of commands — one announcing a firmware's availability, one
  requesting a specific chunk by index — exist alongside persistent download-progress state and a
  retry mechanism, with a SHA-1 integrity check over the assembled image and its own reboot command.
  This path exists in the firmware and is documented, but YOW's bridge uses the streaming path for
  its actual OTA flow; the chunked path is recorded as present, not as exercised.
- **Transport framing differs by Bluetooth mode.** BLE models negotiate a maximum transfer unit and
  fall back to a fixed packet size (256 bytes) when that negotiation doesn't happen; Classic
  (serial-port-profile) models wrap each protocol frame in a fixed three-byte-plus-length envelope
  over an RFCOMM connection instead.
- **Bank selection is the bootloader's decision, not the bridge's.** Once a transfer completes, which
  of (typically two) external flash banks actually gets booted is chosen by logic inside the
  bootloader itself — observed, across the models analysed, to prefer whichever bank reports the
  lower version when both banks are otherwise valid, with a tie going to whichever bank was not most
  recently recorded as active. Bluetooth has no visibility into, or control over, that choice; the
  only way to confirm which bank is actually running is a UART read after the fact.

> **How a streaming OTA transfer proceeds (and where it can bite)**
>
> 1. Send the start command with the total image length; the transfer is negotiated.
> 2. **Caution — the target bank is erased immediately.** Starting a transfer triggers a flash erase
>    on the target bank *before* any image bytes are written. An interrupted or deliberately
>    truncated "just testing" start is therefore **not** a harmless no-op: the old image on that bank
>    is already gone.
> 3. Stream raw image bytes; the firmware writes them straight to the erased bank as they arrive.
> 4. Expect the acknowledgement roughly every 15 packets, not per packet.
> 5. Send the completion command.
> 6. **Confirm by UART which bank actually booted** — the bootloader, not the sender, chose it (lower
>    reported version wins; tie goes to the bank not most recently active). A clean transfer
>    acknowledgement alone does not prove the new application booted ([section 9](#9-hardware-confirmation),
>    step 7).

## 8. The owner-configuration patch protocol

What the patch itself *adds* on top of the stock Bluetooth command set, documented in full in YOW's
`OWNER_PROTOCOL.md` / `Owner-Protocol.md` files, per model:

- **One new Bluetooth command/object number** is reused as both the command code and, where the
  model's protocol distinguishes them, the matching TLV type.
- **A small operation set inside that one command**, selected by a leading operation byte: read the
  currently committed server target; atomically replace it in one short message (for models whose
  transport allows a single message big enough); and, for models constrained to very short Bluetooth
  payloads, a **staged** alternative — begin a staged write naming a transfer id and the total
  length, send the new hostname a few bytes at a time across several messages (bounded by the
  Bluetooth payload size after protocol overhead), then commit the staged value atomically only once
  all of it has arrived intact — plus the mirror-image staged **read**, for retrieving a value longer
  than fits in one reply. The previously committed value is preserved until a commit succeeds, so a
  partial or abandoned staged write can never leave the scale with a corrupted target.
  Each reply carries a small status code distinguishing success, invalid input, "nothing committed
  yet" and a storage failure.
- **New, model-local storage records** hold the committed value and (separately) the in-progress
  staged value, each tagged with its own short magic marker so the firmware can tell a genuine
  record from leftover or corrupted storage.
- **A setup-mode gate on writes only.** The commands that change the stored target are rejected
  unless the scale is currently in its own vendor "setup" mode (the same mode a factory-fresh scale
  enters for its initial out-of-box configuration); read-only operations are not gated this way. For
  at least one model, the analysis separately notes that the setup-mode check alone was **not
  sufficient** by itself to close every unintended path — a session that had already completed the
  stock factory-secret handshake could still reach certain state outside setup mode — so the final
  patch adds the explicit gate on top of, not instead of, relying on session state.

> **How to exercise the owner command (reading YOW's `OWNER_PROTOCOL.md`)**
>
> - **Read the committed target:** send the owner command with the "read" operation byte; no setup
>   mode needed. A short reply carries the value and a status code.
> - **Replace it in one shot** (models with a large enough payload): put the scale in setup mode,
>   send the "replace" operation with the new host and transport in one message, read the status.
> - **Replace it staged** (short-payload models): put the scale in setup mode; send "begin" with a
>   transfer id and total length; send the host in several bounded fragments; send "commit". The old
>   value survives until commit succeeds, so a dropped fragment is safe — just restart.
> - **Read a long value staged:** the mirror of the above, for values that do not fit one reply.
> - Status codes distinguish success, invalid input, "nothing committed yet" and storage failure —
>   branch on them rather than assuming success.

**Hostname limits, and why they are what they are.** The patch's own accepted hostname length (48
bytes on most models, 59 on the two HTTP-only Classic models) is set **below** what the stock
firmware's internal buffers could technically hold, because the analysis found the *downstream*
consumer — the actual URL/DNS resolution code — uses a smaller fixed-size field than the buffer that
reads a value back for display. One model's analysis records a concrete example: a stored value a few
bytes over the display buffer's limit read back successfully over Bluetooth, but failed to resolve
over the network, because the network-facing copy used a shorter field and silently truncated it —
which is exactly the gap the patch's own, stricter, limit is set to avoid ever reaching.

> **How the hostname limit was chosen (and how to choose one for a new model)**
>
> 1. Emulate the display read-back buffer to find how many bytes it accepts.
> 2. Emulate the **network-facing** copy (the URL/DNS path) to find its field size — this is the one
>    that silently truncates.
> 3. Set the patch's accepted limit at or below the *smaller* of the two, so a value that reads back
>    fine can never fail to resolve. The gap between "reads back" and "resolves" is the trap; the
>    stricter limit closes it.

These downstream limits are the reason DexaFix refuses an over-length host at the
`device.set_server` step and in [design section 2](12-yow-design.md#2-supported-models) ("Host name …
at most 48 bytes, or 59 on WS-30 and WS-50").

## 9. Hardware confirmation

YOW's rule, stated directly in `AGENTS.md`: **"works" means tested on real hardware** of that exact
model, with the model, firmware version and what was specifically checked named in the record.
Emulation and unit tests back up a finding; they do not replace this step. `docs/hardware-acceptance.md`
gives the fixed checklist every model is run through before YOW calls it supported.

> **Checklist — YOW's hardware acceptance run, per model**
>
> 1. Connect and read the model, MAC, bootloader and currently-running firmware version; confirm an
>    unsupported model cannot accept any device-changing command.
> 2. Read back the currently stored server and Wi-Fi settings; confirm controls track the live
>    connection, not a stale one, after a reconnect.
> 3. Run the vendor's own "complete setup" flow **without changing anything**; confirm the scale
>    exits setup mode normally.
> 4. Import the device (and, for models with an on-device roster, select which people sync to it).
> 5. Save the intended server/transport, connect Wi-Fi, set the time zone, complete setup; confirm
>    the scale actually reaches the server.
> 6. Take one real weigh-in; confirm the stored reading has the right person, value and timestamp.
> 7. **For a firmware update specifically:** generate the release, check its reported
>    model/version/hash, flash it, then reconnect and confirm the running version — a successful
>    transfer acknowledgement by itself does **not** prove the new application booted (tie this back
>    to the bank-selection point in [section 7](#7-the-bluetooth-ota-transfer-mechanism)).

Per-model results recorded this way include, among others: WBS13 (Body Smart) confirmed end-to-end
on one unit — OTA, reconnect-confirms-version, setup completion, settings readback, a real HTTP
capture of an unassigned and then a recognised weigh-in with body composition and heart rate, and a
direct HTTPS sync to a live test server; WBS06 and WS-30 confirmed on Linux (BlueZ) with recorded
adapter and library versions; WS-50 confirmed with an exact timed OTA transfer (about 100 seconds)
and both an assigned and an unassigned weigh-in reaching the server with the correct value and
timestamp. Each record names the exact firmware versions and what was and wasn't checked, so a gap
(for example: a model's HTTPS path tested only on one OS, or a cold-restart persistence check not yet
repeated after a later firmware revision) stays visible rather than being quietly assumed closed.

## 10. Adding a brand-new model

YOW's `CONTRIBUTING.md` ("Adding Model Support") and `AGENTS.md` lay out the same sequence this page
has walked through, as a checklist for a new model, with one addition: **nothing above is assumed to
carry over from an already-supported model.** Each new model gets its own container-layout analysis
(it may be a different one of the three families in [section 3](#3-container-and-storage-layout), or a
variant of one), its own function discovery pass ([section 4](#4-locating-the-functions-to-patch) —
addresses and even relative ABI details, like which struct offset holds a Bluetooth reply's length
field, have already been observed to differ between otherwise very similar models), and its own
emulation and hardware confirmation (sections [6](#6-emulation-before-hardware) and
[9](#9-hardware-confirmation)) before it's accepted.

> **How to add a new model (YOW's checklist, each step mapped to its section)**
>
> 1. Confirm the model, firmware and bootloader version read **directly from a physical unit** —
>    never assumed from a product name ([section 9](#9-hardware-confirmation), step 1).
> 2. Obtain and verify the stock image ([section 1](#1-getting-the-stock-image)).
> 3. Identify the container layout, sections and checksums ([section 3](#3-container-and-storage-layout));
>    it may be a new family or a variant.
> 4. Locate every function to patch ([section 4](#4-locating-the-functions-to-patch)) — including
>    **every** independent reader of the factory host, which is routinely more than one call site
>    (WBS13 and WS-30 both have two).
> 5. Patch the startup-screen draw call, and make the server host and transport persistent and
>    configurable ([section 8](#8-the-owner-configuration-patch-protocol)).
> 6. Confirm there is room to grow the application ([section 4.1](#41-growing-the-application-the-flash-boundary-analysis)).
> 7. Wire up Bluetooth setup and OTA ([section 7](#7-the-bluetooth-ota-transfer-mechanism)), reusing
>    the existing Wi-Fi command set where its shape already matches rather than inventing a new one.
> 8. Verify the server-side protocol for this model (authentication scheme, roster shape, measurement
>    parsing, timestamp handling) by emulation ([section 6](#6-emulation-before-hardware)).
> 9. Package both the maintainer build and the portable recipe, and confirm the two produce
>    byte-identical output (companion page,
>    [section 5](22-yow-firmware-patching.md#5-the-patch-pipeline-maintainer-build-and-portable-recipe)).
> 10. Only then test end-to-end on physical hardware ([section 9](#9-hardware-confirmation)).

YOW's registry of supported models (`bridge/src/yow_bridge/models/registry.py`) is the single place
all of this converges into code: each entry names the model's Bluetooth transport (BLE or Classic),
a pattern used to recognise the model's advertised name during a scan, the expected bootloader
version, a hardware-identifier check, the Bluetooth MTU to use, the device-export format, the
hostname length limit, and two separate firmware-version lists — which versions the bridge will
actively **enrol** (flash onto) versus merely **recognise** (identify, without offering to change
anything). `AGENTS.md`'s explicit rule is to put a new model's differences into this registry (or
an equivalent per-model table elsewhere), not into scattered conditional checks spread through the
rest of the code, and to enable a given behaviour for a model only once someone has confirmed it on
that model's own hardware — never by assuming it from another model's result.

DexaFix keeps its own, independent equivalents of that registry data — the model traits in
`pkg/withings/model` and the firmware pins in `pkg/yow/profile/firmware.go` — written by hand and
tested against the embedded YOW data, not generated from it ([section 11](#11-for-a-dexafix-maintainer)).

## 11. For a DexaFix maintainer

This section is the DexaFix-side tooling that supports the work above. Once a model's patched image
exists, DexaFix **stores, transfers and hash-checks** it and follows YOW's recipes as pinned
metadata. These steps touch no scale and no firmware bytes.

**Where the facts from this page live in DexaFix:**

- `pkg/yow/profile/firmware.go` — the per-model pins: stock and patched version, size, SHA-256 and
  the stock CDN URL, each carrying a `// yow:mirror …#outputSha256` comment back to the YOW recipe it
  mirrors. The patch data itself (the replacement bytes) is deliberately **not** copied, as
  `pkg/yow/upstream/UPSTREAM.md` records.
- `pkg/yow/profile/testdata/firmware-pins.json` — the fixture a test compares the pins against, so a
  drift from upstream fails CI rather than shipping silently.
- `pkg/withings/model` — the hand-written model traits (container family, transport, host limit)
  cross-checked against the embedded YOW model data.

> **How to follow a new YOW commit (the real maintainer procedure)**
>
> 1. Run `go run ./tools/yowsync -commit <40 hex digits> -dry-run` first to see, without writing
>    anything, which mirrored files and data changed and a per-symbol diff of the translated functions.
> 2. Run it again without `-dry-run` to update the embedded data files and bump the pinned commit in
>    `pkg/yow/upstream/UPSTREAM.md`.
> 3. If the firmware pins changed, reconcile `pkg/yow/profile/firmware.go` and
>    `firmware-pins.json`; the pins test shows exactly which values moved.
> 4. Revisit any Go function whose mirrored YOW source the per-symbol diff flagged.
> 5. Land it as a single `chore(yow): sync with YourOwnWeigh <short sha>` commit touching only
>    `pkg/yow/`, `pkg/withings/` and docs (design
>    [section 16.5](12-yow-design.md#165-updating-from-yow)).

The other maintainer task is trusting an image, which is pure hashing — no build, no patch:

> **How to verify a firmware image DexaFix holds or moves**
>
> A stored or transferred image is trusted **only** by its size and SHA-256 against the pin for its
> model and kind in `pkg/yow/profile/firmware.go`:
>
> 1. Compute the image's SHA-256 and byte length.
> 2. Look up the model's `Firmware`; compare against `Stock` for a stock image or `Patched` for a
>    patched one (version, `Size`, `SHA256`).
> 3. A mismatch means the image is **not** the reviewed one — refuse it. This is exactly what the
>    firmware store does on every read and on every image a bridge hands back
>    ([design section 24.7](12-yow-design.md#247-firmware-store)): "The hash is checked on every
>    read", and only an image whose SHA-256 is pinned is stored from a bridge.

When a new model needs the work in sections 1 to 10, a maintainer follows those steps against a
physical unit; the result reaches the firmware store as a patched image and a pinned recipe, which
these tooling steps then verify and distribute.

## 12. What remains unconfirmed

Per-model gaps that stay open even after the above — exact TLS cipher/curve acceptance on some
proxied deployments, a few cold-restart persistence checks, Linux Bluetooth transport confirmation
for the newest model added — are tracked in [design section 1.1](12-yow-design.md#11-yow-sources-consulted)'s
"to verify" list and [section 22](12-yow-design.md#22-compatibility-with-yow-client-software)'s
compatibility table, rather than repeated here.

## 13. What this page is

This page is a hands-on guide to the reverse-engineering and new-model process behind the images in
the firmware store ([design section 24.7](12-yow-design.md#247-firmware-store)), written so a DexaFix
maintainer can both understand what those images are and reproduce the work for a new model. The
procedural **How to** and **Checklist** blocks are the method itself, not merely a record of it.

Two things hold throughout. First, the method rests on YOW's published analysis of hardware YOW owns,
and much of it — the per-model addresses especially, and the credential recovery — has not been
repeated independently by DexaFix; a maintainer following it must confirm every step against their
own unit, as [section 9](#9-hardware-confirmation) requires, rather than trusting a value copied from
here. Second, no vendor firmware bytes, disassembly or recovered credentials are reproduced on this
page: a step names the word to read or the CRC to repair by its role, never by its value — the same
line YOW keeps in its own repository.
