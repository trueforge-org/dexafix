# Stock firmware TLS verification on HTTPS scales

Status: **analysis only, no hardware tested.** This page records what the *stock*
Withings firmware does when it makes an HTTPS connection, model by model, so we
can judge whether DexaFix could re-enable server-certificate verification with
its **own CA**. Today [YourOwnWeigh](https://github.com/yourownweigh/YourOwnWeigh)
(YOW) patches that verification *off* for the owner's server (see
[device security improvements](28-device-security-improvements.md), finding S1):
HTTPS to a self-hosted server is encrypted but not authenticated, so anyone who
can redirect a scale's traffic can impersonate the server.

## Why this page exists

YOW's per-model `firmware/<model>/README.md` files describe the stock TLS path
and name the code addresses they patch. This page **verifies those claims
against the real stock binaries** and **fills the gaps** YOW left open — chiefly
what the stock verifier actually checks (hostname? validity? which algorithm?)
and how big a certificate the stock record buffers can hold. That tells us the
exact constraints on a DexaFix CA and server certificate.

## Method

For each model we downloaded the public stock image from the Withings CDN at the
URL and SHA-256 pinned in
[`pkg/yow/profile/firmware.go`](../../pkg/yow/profile/firmware.go), verified size
and hash, and disassembled the Thumb-2 code windows around the addresses YOW
cites, using `capstone`. Compiled-in certificates were parsed with
`openssl x509`. We did **not** execute any firmware, and this page reproduces no
firmware bytes — it describes behaviour and cites addresses only. The reverse
engineering here is for interoperability and a defensive security improvement on
scales the operator runs.

## The shared picture

All five HTTPS models (WBS13, WBS05, WBS05S, WBS06, WBS04) follow the same
pattern, now confirmed against each binary:

- The stock TLS stack offers **Ed25519 only** in its ClientHello and verifies the
  server against a **single compiled-in, self-issued Ed25519 model CA** — not a
  public root store.
- The trust anchor is one fixed DER certificate (about 230 bytes), self-signed,
  `CA:TRUE`, with a ~100-year validity window and a `CN` that is the model name,
  not a DNS name.
- On WBS13, optional hostname/SAN matching exists in the chain walker but the
  stock installer passes a null name context, so it is skipped; on the other
  models the analysis below found no hostname or SAN comparison. The verifier's
  inner date checks were not fully traced on any model; WBS13 enforces
  path-length constraints and a depth cap of 8.
- The record buffers are small — an 800-byte encrypted-record cap and a
  ~512–534-byte reader — sized for the vendor's tiny Ed25519 certificate.

YOW's patch, only when an owner server is configured, disables the verifier and
the factory client identity, widens the ClientHello to the common RSA/ECDSA/
Ed25519 schemes, and raises the record limits so a public-CA chain fits.

So re-enabling verification against a DexaFix CA means, per model: **keep the
stock verifier installed** (do not apply YOW's bypass), **replace the embedded
model-CA bytes** with our own **Ed25519** CA, and have the DexaFix TLS server
present an **Ed25519** leaf signed by it. A publicly trusted (RSA/ECDSA)
certificate cannot work without further patching: the stock verifier has only an
Ed25519 code path. A single small Ed25519 leaf fits the stock record cap; adding
any chain certificate overflows it and needs the record-limit bump too. Every
model needs its own patch, its own CA location, and **its own test on a real
scale** — a wrong image can stop a scale syncing or brick it, and WBS04 has no
recovery path. WS-30 and WS-50 are HTTP-only and out of scope.

`dexafix secrets init` already makes an Ed25519 CA of this layout for each model, and a
server certificate from it ([certificates for devices](../admin/05-reverse-proxy.md#device-certificates)).
No firmware carries them yet.

The per-model detail follows. Addresses are runtime Thumb virtual addresses; each
section gives its application base. For every model, all of YOW's pinned stock
patch-site bytes were read back from the real binary and matched.

## WBS13 Body Smart (stock 1311)

Application base `0x08008000`, file offset `VA - 0x08008000 + 0x58`.

**Stock verification path.** HTTPS setup is at `0x0805E670`. It writes the TLS
callback table into the connection object at `+0x29C`, calls the verifier
installer `0x08028640(obj+0x29C, 0)`, then the client-identity initializer via
the trampoline `0x08070F1A` (`b.w 0x08028654`). The installer stores a verifier
descriptor pointer at `(obj+0x29C)+0x24` (`obj+0x2C0`; TLS context slot `+0x24`,
the `verify_certificate` hook YOW's `tls_http_read.c` zeroes) with the wrapper
Thumb pointer `0x080285FD` (function `0x080285FC`) and context word `0`. The
wrapper logs `[verify_cert] rootca
only CA`, sets the CertificateVerify callback pointer `0x080284DD`, and invokes
the body at `0x08028534`; the body parses the compiled-in model CA and the
server chain with the X.509 parser `0x0804C2E0`, then calls the chain/signature
verifier `0x0804BC40` (options object `0x08081AB0`, walker `0x0804BAB4`);
failure returns error `0x2a`. The walker contains optional hostname/SAN
matching when its name argument is non-null (SAN `dNSName` entries or CN with
OID `2.5.4.3`, exact or `*.` wildcard), but the wrapper passes the installer's
context word `*(self+4)`, which is `0` in stock, so the comparison is skipped.
The walker enforces path-length constraints (certificate offset `+0x100`) and a
depth cap of 8 (`0x0804B8B4`, error `0xFFFFD900`); no date comparison was
observed in `0x0804BAB4`, `0x0804B8B4` or `0x080763B4`, and the parser's date
handling was not traced. The CertificateVerify callback `0x080284DC` accepts
only a 64-byte signature (`cmp r2, #0x40`) and calls the Ed25519 verifier
`0x08070BA8`.

**The model CA.** Compiled in at `0x080A9BF7`, 230-byte DER: version 3, serial
16, issuer == subject `CN=WBS13`, Ed25519 key and signature, `CA:TRUE` (critical)
with no other extensions, valid 2022-11-03 .. 2122-11-02. The scale also loads a
factory client identity (DBLIB items `0x12B`/`0x12C`, an Ed25519 cert plus key)
for client auth to the vendor host.

**ClientHello and algorithm.** The signature-scheme writer at `0x0804CD82` emits
a single 2-byte entry, Ed25519 (`0x0807`); the CertificateVerify algorithm check
at `0x0804E776` is `cmp #0x807`. Stock is Ed25519-only end to end.

**Record limits.** max_fragment_length acceptance is checked for value 1
(`0x0804E374`); the record buffers cap at 800 bytes for content type 23 and 512
otherwise (`0x0804E98E`, `0x0804EA0A`); the whole-record reader limit is 534
bytes (`0x0805EB24`). YOW bumps these to 4096.

**What YOW disables.** Only with an owner target, `yow_tls_client_init` zeroes
TLS context slots `+0x24` (verify), `+0x10`/`+0x14` (client-cert iovec and count)
and `+0x20` (sign). Owner HTTPS is then encrypted but unauthenticated and sends
no client certificate. Without an owner target the stock verifier and client
identity stay active.

**Installing our own CA.** Keep `verify_certificate` (`0x080285FC`) installed and
replace the model-CA bytes at `0x080A9BF7`. The CA must be Ed25519, self-issued,
`CA:TRUE`; a short-CN Ed25519 CA lands near 230 bytes and fits the slot (a larger
cert needs relocation). The server must present an Ed25519 leaf signed by this CA
and sign CertificateVerify with Ed25519. A single small leaf (the CA is the
built-in anchor) fits the ~512/534-byte record limit; an extra chain cert or any
RSA/ECDSA cert overflows it and needs the record-limit bump at `0x0804E98E`,
`0x0804EA0A` and `0x0805EB24`. Open unknowns: whether the chain verifier
`0x0804BC40` or the X.509 parser `0x0804C2E0` enforces notBefore/notAfter (no
comparison was observed in the walker), and which read path bounds the TLS 1.3
Certificate record. Stock skips the walker's optional hostname/SAN comparison; a
patch that wanted name checking would have to supply a name context through the
installer.

**Firmware downloads.** Stock WBS13 1311 parses the scheme in the offered
`syp.blc` URL: `http` uses a plain connection, while `https` goes through this
same TLS setup and installs the model-CA verifier and client identity. A
self-signed download server therefore fails before the HTTP request on stock
firmware. The YOW owner-target patch that disables the verifier also suppresses
vendor update offers; see [capturing a WBS13 firmware
URL](36-capturing-wbs13-firmware-url.md).

## WBS05 Body+ (stock 1651)

Application base `0x4000`, file offset `VA - 0x4000 + 0x84`.

**Stock verification path.** At `0x4c568` the handshake loads a verify-callback
pointer (`[[r5]+0x24]`) and, if non-null, calls it with the chain pointers at
`[r5+0x158]`/`[r5+0x15c]`; a non-zero return goes to the handshake error path
`0x4c0ce`. The surrounding block enforces Ed25519: `0x4c716` compares a scheme
field to `0x807`, `0x4c732` invokes the verify pointer, `0x4c75c` turns a
non-zero verify result into error 7. YOW's patch branches over the callback,
`nop`s the scheme check, and forces "verified OK".

**The model CA.** Embedded at VA `0x7e285` (file `0x7a309`), 230-byte DER:
self-signed `CN=WBS05`, serial 5, Ed25519 key and signature, `CA:TRUE`
(critical), valid 2020-03-24 .. 2120-03-23. (A separate ~155-byte Ed25519
structure near file `0x71942` is not a parseable certificate — device key or
CSR-style material, not a trust anchor.)

**ClientHello and algorithm.** The scheme-list writer at `0x4b12e` writes a
single scheme `0x0807` (Ed25519) via the byte-append helper `0x6235c`. Stock
advertises Ed25519 only. Stock also requires the server to accept
max_fragment_length (`0x4c1d8`: the acceptance byte must equal 1).

**Record limits.** The record-length validator caps at 800 bytes (`0x320`) for
one content type or 512 otherwise (`0x4cd4a`, `0x4cdee`), rejecting over-length
records with TLS error `0x16`. The receive hook `0x2ee0c` reads 512 bytes via the
stock reader `0x4e26c` into the HTTP parser `0x7910`. YOW raises both caps to
4096. (YOW also reports a stock reader overflow — more bytes copied than the
caller's capacity — reproduced by emulation; not re-derived here since we do not
execute the firmware.)

**What YOW disables.** The TLS patches turn the verifier, the Ed25519 scheme
check, the MFL requirement and the client identity off for owner HTTPS, leaving
it encrypted but unauthenticated.

**Installing our own CA.** Do not apply YOW's TLS patches. Replace the CA at file
`0x7a309` (VA `0x7e285`) with our own self-signed Ed25519 `CA:TRUE` root; keep the
DER small (230 bytes) or the surrounding length field and the app/container CRCs
must be recomputed. The server certificate must be Ed25519 and its TLS
Certificate message must fit the 800-byte record cap (a single short leaf fits;
a two-cert chain risks exceeding 800). The server must support RFC 6066
max_fragment_length and echo it, with fragments inside 512 bytes. Open unknowns:
hostname/SAN matching (the CA has no SAN, suggesting none), notBefore/notAfter
enforcement, and chain depth.

## WBS05S Body+ (stock 171)

Application base `0x08004000`, file offset `VA - 0x08004000 + 0x68`. Of all the
models this is the clearest case: server verification hangs off two adjacent
install calls, so re-enabling it with our own CA is nearly a one-line change.

**Stock verification path.** At set-up the firmware installs two things in a row:
`0x0804b714` (`bl 0x0801ec60`) installs the chain **verifier**, whose callback
`0x0801ec1c` loads a trust-anchor descriptor at `0x08062f78` — a `{pointer,
length}` pair `{0x08078f91, 232}` — and tail-calls the chain checker `0x0801eb54`;
`0x0804b71e` (`bl 0x08054a98`) installs the scale's factory client identity. The
per-device client certificate is not in the firmware; only the anchor is.

**The model CA.** At VA `0x08078f91`, 232-byte DER: self-signed `CN=WBS05s`,
serial 13, Ed25519 key and signature, `CA:TRUE` (critical), valid 2021-12-06 ..
2121-12-05.

**ClientHello and algorithm.** The ClientHello writer `0x0803bb02` emits a single
scheme, Ed25519 (`0x0807`); the CertificateVerify handler `0x0803d4f8` accepts
only `0x0807`. Stock demands max_fragment_length be accepted (`0x0803d0f4`).

**Record limits.** The encrypted-record limit is 800 bytes (`0x320`) in two
places (`0x0803d70e`, `0x0803d78a`); the HTTP reader limit is 534 bytes
(`0x0804bb88`, read call `0x08024136`). YOW reports a live Let's Encrypt chain's
Certificate message is ~4,347 bytes — far over these limits and even over an
interim 4096 — so it raises the record limit to 8192 and the reader to 4101 with
a 4,352-byte staging buffer.

**What YOW disables.** For owner HTTPS only, YOW's shim at `0x0804b71e` skips the
factory client identity **and** zeroes the verifier slot the preceding
`0x0804b714` call set. It also (always) widens the ClientHello to 13 schemes,
accepts a declined fragment, bumps the limits, and NOPs a stock server-triggered
Wi-Fi firmware download/flash (`0x0802d658` → `0x0802cfc4`).

**Installing our own CA.** Because the anchor is a single `{ptr,len}` descriptor
(`0x08062f78`) to one 232-byte cert, keep the `0x0804b714`/`0x0804b71e` calls as
stock (no disable shim) and swap the embedded anchor for our own self-signed
Ed25519 `CA:TRUE` cert, updating the descriptor's length word. Our CA and server
leaf should be Ed25519. The record limits very likely need YOW's 8192/4101 bump
once a leaf + intermediate are sent (the buffer grows by doubling, so this is a
policy limit, not a fixed allocation); a single-cert setup might fit stock limits
but is untested. Open unknowns: hostname/SAN matching (none located; the CN is a
model name), the chain-depth policy in `0x0801eb54`, and whether real replies stay
under the limits.

## WBS06 Body and WBS04 Body Cardio (stock 1181 / 2231)

These two scales run the same compiler build, so their TLS code is identical and
YOW's patches differ only in address. Application base `0x4000`, file offset
`VA - 0x4000 + 0x84` for both. The stock path uses mbedTLS
(`mbedtls_x509_crt_verify_with_profile`, called at WBS06 `0x26B7C` → `0x463FC`,
WBS04 `0x2BA0C` → `0x50D58`).

**Stock verification path.** The ClientHello writer advertises one scheme,
Ed25519 `0x0807` (WBS06 `0x474BE`, WBS04 `0x51E1A`). The Certificate handler
invokes an X.509 parse/chain callback (WBS06 `0x488F8` `cbz r0` guarding
`blx r4`, WBS04 `0x53254`) that verifies the server chain against one embedded
Ed25519 model CA. The CertificateVerify scheme must equal `0x0807` (WBS06
`0x48AA6`, WBS04 `0x53402`), the leaf's Ed25519 key verifies the signature (WBS06
`0x48AD6`, WBS04 `0x5341E`), and a non-zero result aborts.

**The model CA.**

| Field | WBS06 | WBS04 |
| --- | --- | --- |
| Location (file) | `0x74D40`, 230 bytes | `0x8757B`, 230 bytes |
| Pointer / length | ptr VA `0x78CBC`, len 230 | ptr VA `0x8B4F7`, len 230 |
| Subject = Issuer | `CN=WBS06` (self-signed) | `CN=WBS04` (self-signed) |
| Serial | 7 | 6 |
| Key / signature | Ed25519 / Ed25519 | Ed25519 / Ed25519 |
| Validity | 2019-10-24 → 2119-10-23 | 2020-03-24 → 2120-03-23 |
| CA:TRUE | yes (critical) | yes (critical) |

Each image references its CA through a `(pointer VA, length)` pair, so the anchor
is one fixed 230-byte blob, not a multi-cert store.

**Record limits.** The encrypted-record cap is 800 bytes (`0x320`; WBS06
`0x490DA`/`0x4917E`, WBS04 `0x53A36`/`0x53ADA`), the other arm 512; the HTTP
receive loop reads in 512-byte chunks (WBS06 `0x2C724`, WBS04 `0x317D0`);
max_fragment_length must be accepted (WBS06 `0x48568`, WBS04 `0x52EC4`). An
Ed25519 leaf plus the 230-byte anchor fits one ≤800-byte record; an RSA/ECDSA
chain does not, which is why YOW also raises the limit to 4096 and stages reads in
a 6144-byte buffer.

**WBS04 == WBS06.** The TLS dispatcher, CertificateVerify and fragment code are
the same compiler output; every stock byte at the patched opcodes is identical
across the two models, as is each YOW replacement. The only differences inside
these windows are PC-relative `BL` displacements to model-specific helper
addresses; relative conditional branches are byte-identical. This confirms YOW's
"byte-identical dispatcher, addresses differ" claim.

**What YOW disables.** The release patch skips the X.509 chain callback
unconditionally (`cbz` → `b.n`), replaces the single-Ed25519 ClientHello with a
table of RSA/ECDSA schemes, NOPs the CertificateVerify scheme check, skips the
Ed25519 verify call, and forces the result to success — so the scale
authenticates nothing.

**Installing our own CA.** Overwrite the 230-byte DER at WBS06 `0x74D40` / WBS04
`0x8757B` with our own self-signed Ed25519 `CA:TRUE` cert (short CN, ~230 bytes to
match the stock length so the pointer/length pair is untouched) and recompute
every CRC (app, header, descriptor, section and whole-image, as in YOW's
`recalculate_crcs`); keep the callback and `verify_with_profile` call stock. The
reverse-proxy leaf and its signature must be Ed25519, issued directly by our model
CA with no intermediate, and the Certificate message must stay within the 800-byte
record cap. Open unknowns: hostname/SAN checking (not determined; identity is
bound through the private CA, not a name) and the exact chain-depth and expiry
flags in the mbedTLS verify profile. **Flashing risk:** WBS04 has no UART
recovery; its dual-slot "lowest version wins" scheme is the only safety net, so
test on a WBS06 (recoverable) first.

## WBS08 Body Scan (stock 3201)

Application base `0x4000`, file offset `VA - 0x4000 + 0x84`. WBS08 is the
one HTTPS model where DexaFix **ships a recipe**, and that recipe takes
YOW's **bypass**, not the CA-replacement this page recommends for the
five models above.

**Stock verification path.** The verifier installer `FUN_00029db4`
stores a verifier descriptor pointer into TLS context slot `+0x24` — the
same `verify_certificate` hook YOW zeroes — with `str r3,[r0,#0x24]` at
VA `0x29db8`, then fills the descriptor (`strd r2,r1,[r3]`) with the
wrapper `FUN_00029d40` (`0x29d41`) and a context word. The wrapper
returns `0x2a` when the certificate count is zero and otherwise calls the
chain body `FUN_00029c78`; its diagnostics are `[verify_cert] origin
CA`/`redir CA` and `[CRTVFY] …`. The installer's only caller is the
HTTPS-init `FUN_0006b524` (`0x6b564`), where `r1` is `0`
(`0x6b55e: movs r1,#0`) and the next instruction is the client-identity
initializer (`bl 0x7f83c`). picotls skips server verification when
`ctx+0x24` is null.

**The model CA.** Compiled in at file `0xC84BA` (app-relative
`0xC84BA`), 230-byte DER: self-signed `CN=WBS08`, serial 10, Ed25519 key
and signature, `CA:TRUE` (critical), valid 2021-02-16 .. 2121-02-15.
SHA-256 `03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6`.

**The df1 and df2 recipes (bypass).** Both DexaFix WBS08 recipes clear the verifier with the same one in-place edit: `str r3,[r0,#0x24]` (`0x6243`) becomes `str r1,[r0,#0x24]` (`0x6241`), and `r1` is `0` at the sole call site, so `ctx+0x24` is stored as `0` — exactly YOW's WBS13 `context[0x24/4] = 0`. The byte is at file offset `0x25e3c` (`0x43` to `0x41`); the recipe then repairs the application-section CRC (preamble `0x14`, section record `0x3c`), the inner-header CRC (`0x80`) and the whole-file trailer CRC (`n-4`). The scheme writer and the record-reader cap are **not** touched, because DexaFix presents a single Ed25519 leaf (the model's own certificate from `secrets init`) within the handshake-record budget: the Ed25519-only ClientHello negotiates, and with the verifier null the server's CertificateVerify is not checked. TLS is then encrypted but not authenticated, as on every YOW HTTPS scale.

- [`pkg/recipes/WBS08/3201/df1.json`](../../pkg/recipes/WBS08/3201/df1.json) makes only this edit: an in-place patch that still reports version 3201.
- [`pkg/recipes/WBS08/3201/df2.json`](../../pkg/recipes/WBS08/3201/df2.json) includes the same edit and adds the BLE owner-host extension described below. It expands the application by 4096 bytes, shifts the following sections and reports version 3202.

Both have `releaseStatus` `candidate` and are unverified on real hardware.

**The df2 owner-host extension.** The module's source and build script are in [`tools/yowfirmware/wbs08`](../../tools/yowfirmware/wbs08/README.md). The recipes and image layout are:

- **Expansion.** 4096 zero bytes are inserted at the end of the stock application (file `0xc9378`, app-relative offset `0xc92f4`). The new application size is `0xca2f4` (828,148 bytes) and the patched image is 1,329,988 bytes with SHA-256 `90331e2ecefc71d2a730c2a2d1c1a530fe2970ab7e5fee06824d1ff77602af58`. The bootloader, Wi-Fi and Bluetooth sections start 4096 bytes later (`0xca378`, `0xce378`, `0x13900c`). The recipe updates the preamble size, version, application size and CRC; the application record's start/size/CRC/version and the other records' starts; the inner-header and trailer CRCs. It writes version 3202 into the old runtime version word at VA `0xcd2f0` (file `0xc9374`) and into the new application end-4 word at VA `0xce2f0` (file `0xca374`). The injected module is linked at VA `0xcd2f4`, the start of the expansion, and must stay within 4092 bytes because the last four bytes are that version word; it is 1608 bytes today.
- **WPP dispatcher hook.** Stock `FUN_00049820` dispatches command `0x170`; the call to the stock helper chain at VA `0x49860` (file `0x458e4`) is replaced by a BL to `wbs08_wpp_hook`. The hook handles command `0x170` in `wbs08_wpp_handle` and jumps to the stock helper at `0x4a948` for every other command.
- **Restricted command gate.** The stock restricted state accepts only commands `0x101`, `0x128` and `0x155`. The eight bytes at VA `0x49894` (file `0x45918`) call `wbs08_restricted_gate` (which moves the command in `r5` to `r0` and tail-calls `wbs08_restricted_continue`), test its result and branch as the stock gate did. The helper allows `0x155` and `0x170` and refuses the rest as before.
- **Owner-host command.** `wbs08_wpp_handle` implements the same `0x170` owner protocol as the WBS13 and OpenThings patches: operation 0 reads the whole stored host, 1 writes the whole host, 2 starts a staged write (`id`, `mode`, total length), 3 writes a staged chunk (`id`, `offset`, length, bytes), 4 commits the staged host, and 5 reads a slice (`offset`, up to six bytes). Mode 0 is HTTP and 1 is HTTPS. Host names are 1 to 48 lowercase ASCII letters, digits, hyphens and dots, with non-empty labels not starting or ending with a hyphen; no port is accepted. The reply is built in `wbs08_owner_reply`, installed as the WPP callback at `ctx+0x190` while the state is in the stock WPP area at `base+0x360`; it uses the stock reply initializer (`FUN_00084d1c`) and reply helper (`FUN_00048c54`, flag 1, as the stock callbacks do), with the TLV payload `[1,0x70,0,5+count,1,operation,status,mode,host_len,chunk…]` and the total length stored at reply offset `0x100`.
- **Host and scheme hooks.** The stock host builder `FUN_0003596c` is called at VA `0x4d29c` (file `0x49320`); its BL is replaced by `wbs08_host_build`. When that call is mode 1 and a valid owner record is stored, the hook copies the owner host into the output buffer, clears its trailing bytes and reports success (`flag = 0`); otherwise it calls the stock builder unchanged, including its fallback `wbs08-bs%s.withings.net`. The 22 bytes of scheme selection at VA `0x4d2a0`..`0x4d2b5` (file `0x49324`, inside the URL builder `FUN_0004d278`) become a branch to `wbs08_scheme_entry` plus NOPs. The entry chooses `https://%s/%s` (`0xbd481`) or `http://%s/%s` (`0xbd48f`) from the stored owner transport when a valid owner host is stored, falls back to the stock seventh argument otherwise, sets up the stock `snprintf` arguments (`dest`, `0x1b8`, host, path) and returns to the stock continuation.
- **Storage.** The owner record is DBLIB item `0x1f0` and the staging record item `0x1f1`; both are 72-byte records with a 32-bit magic (`YOW1` `0x31574f59` and `STG1` `0x31475453`), a transfer id/transport/length byte and a 64-byte host field. The module reads with `FUN_0007fba0`, updates with `FUN_0002ab70` and creates with `FUN_0002ab14`, trying update then create. The stock image does not name either item id; they are assumed free, which is not verified on a device.
- **Deviation from OpenThings.** The OpenThings patches gate writes with a setup-window `write_allowed` check. This module does not replicate that gate: a write is accepted whenever the dispatcher reaches `0x170` (the stock restricted gate still applies, with `0x170` added to its allowed commands). Whether the gate matters on this firmware is untested.

**Deviation from this page's direction.** The five models above are analysed for CA-replacement (keep the verifier, swap the embedded CA, serve an Ed25519 leaf signed by it). WBS08's shipped recipes deliberately take the bypass instead, to produce a **fixed, install-independent** sealed image that fits the recipe format and matches YOW's WBS13 patch. CA-replacement stays available as a later alternative: `secrets init` already issues a per-model Ed25519 CA and leaf for WBS08, and the CA location (`0xC84BA`, 230 bytes) is known, so another recipe could keep verification on. See the [WBS08 TLS analysis](../research/firmware-analysis/wbs08/3201/09-tls.md) and [function map](../research/firmware-analysis/wbs08/3201/14-function-map.md).

**Pointing a patched WBS08 at DexaFix.** df1 clears only the server-certificate verifier; it does **not** set the destination host. It still formats its host in code from `wbs08-bs%s.withings.net` (`FUN_0003596c`; file `0xB1901`, app-relative `0xB187D`) and has no owner-settable item. df2 adds the owner host: with it, the bridge's `device.set_server` and `device.read_server` work over WPP `0x170`, and the stored host and transport replace the Withings host and scheme in the URL builder. A df2 scale reports version 3202, so the wizard uses the normal set-server step; stock and df1 both report 3201 and report no server capabilities, so the wizard treats them as needing firmware. This is the one place WBS08 differs operationally from WBS13's stock firmware:

- **WBS13** reads its cloud host from a stored DBLIB item (item 2, `FUN_080459CC`), which the owner sets over the BLE owner protocol (host command `0x170`, section 2 of [the design document](12-yow-design.md)).
- **WBS08 stock and df1** have no owner-settable host item; df2 adds one in items `0x1f0`/`0x1f1`, populated only through WPP `0x170`. See the research catalog's [cloud protocol](../research/firmware-analysis/wbs08/3201/08-cloud-protocol.md) and [network endpoints](../research/firmware-analysis/wbs08/3201/15-network-endpoints.md).

A df1-patched WBS08 (or stock with the verifier problem handled another way) is routed to DexaFix by:

1. **Name redirection on the owner's network.** Resolve `wbs08-bs*.withings.net` to the DexaFix gateway on the LAN (local DNS, or a DNS/route override). This works **because** df1 nulls the verifier: with `ctx+0x24` zero, picotls runs no server verification at all, so neither the certificate chain nor the server name is checked, and the scale accepts DexaFix's Ed25519 leaf even though the certificate name is a `withings.net` host the DexaFix CA did not sign. The gateway already accepts every configured device host in the `Host` header (section 20 of the design document). It is unverified on hardware.
2. **The firmware's MPFM redirect** (`redir=1`; the `origin CA` / `redir CA` and Body-Scan platform diagnostics). This is WBS08's built-in server-set "go talk to this other origin" path, but its state transitions and the CA it validates a redirect against were **not traced** ([WBS08 TLS analysis](../research/firmware-analysis/wbs08/3201/09-tls.md), "MPFM redirects"), so DexaFix does not rely on it.

With df2, the owner-host path is the intended route: the wizard runs probe, install `df2`, Wi-Fi, **set server**, clock, enrolment and complete setup. That route, the host and scheme hooks, the expanded image, version 3202, the DBLIB item ids and the write gate have not been tried on real hardware.

## What this does not establish

This is static analysis of the stock images, cross-checked against YOW's
published patches; no scale or Bluetooth hardware was involved. On WBS13 the
walker contains hostname/SAN code but stock passes a null name context, path
length and a depth cap of 8 are enforced, and no date comparison was observed in
the walker (the parser's date handling was not traced). On the other models the
verifier's inner checks (validity dates, chain depth, any hostname logic) were not
fully traced. The record-overflow behaviour YOW reports rests on YOW's emulation.
Nothing here has been flashed or tested on a real scale, and the firmware changes
above are described, not built. The next step with no
hardware is to prototype the per-model CA swap and CRC recompute in a patcher and
diff it against a known-good YOW image; a real scale is required before any of
this is called working.
