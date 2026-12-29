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
