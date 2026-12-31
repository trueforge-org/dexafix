# TLS, certificates and tables

Offsets are relative to the application section. The findings below
come from the stock image and certificate metadata, not a captured
handshake.

## TLS stack and algorithms

`ptls_init_ed25519_client_certificate_dynamic:` (`0xAC6AD`) identifies
the stack as **picotls**. The application has `TLS 1.3, client
CertificateVerify` (`0xBBCE4`), `TLS 1.3, server CertificateVerify`
(`0xBBD20`), the HKDF-Expand-Label prefix `tls13` (with a trailing
space, at `0xBBC67`), and the standard TLS 1.3 key-schedule secret
labels in order:

| Offset | Label |
| --- | --- |
| `0xBBD42` | `CLIENT_EARLY_TRAFFIC_SECRET` |
| `0xBBD5E` | `CLIENT_HANDSHAKE_TRAFFIC_SECRET` |
| `0xBBD7E` | `CLIENT_TRAFFIC_SECRET_0` |
| `0xBBD96` | `SERVER_HANDSHAKE_TRAFFIC_SECRET` |
| `0xBBDB6` | `SERVER_TRAFFIC_SECRET_0` |

These are the names an `SSLKEYLOGFILE` records; their presence shows the
standard TLS 1.3 key schedule (early, handshake and application
secrets) over the `tls13` (trailing-space) HKDF label space. `EARLY_RESULT = %s`
(`0xA281C`) and `No early result` (`0xA2DC9`) indicate early-data /
resumption handling is present in the client, though whether a session
ticket is used was not traced.

- **Protocol version:** TLS 1.3 (the CertificateVerify and key-schedule
  labels are 1.3-specific). No TLS 1.2 handshake labels were found.
- **Cipher:** `CHACHA20_POLY1305` (`0xAC62D`) and `CHACHA20`
  (`0xAC63F`) are the AEAD labels; no `AES-GCM` suite label was found,
  so ChaCha20-Poly1305 is the suite seen. The negotiated suite was not
  observed on hardware.
- **Signature scheme:** Ed25519 — `[ed25519] %s` (`0xAC663`),
  `id-EdDSA25519` (`0xBB544`), and the Ed25519 model CA. On WBS13 the
  traced client writes the single scheme `0x0807` (Ed25519) and the
  verifier accepts a 64-byte Ed25519 signature; WBS08 shows the same
  labels but the scheme writer and the complete advertised list were
  not traced here.
- **Key-exchange group:** no `x25519`/`secp256r1` group label was
  located as a discrete string; the group is not established from the
  image. (A picotls Ed25519 build commonly pairs with X25519, but that
  is not evidenced here.)
- **X.509 OID table:** the application carries a parser OID table
  (`rsaEncryption`, `sha256WithRSAEncryption`, `ecdsa-with-SHA1`,
  `id-sha1`, `id-EdDSA25519`, …, `0xBB4EA`–`0xBB6EF`). This is the
  certificate *parser's* algorithm table, not the TLS handshake's
  offered set; do not read it as the negotiated parameters.

## Server verifier

The `[CRTVFY]` diagnostics identify separate CA-parse, certificate-parse
and verification failures, plus a public-key comparison:

| Application offset | Diagnostic |
| --- | --- |
| `0xB31F4` | `[CRTVFY] Unable to parse CA cert` |
| `0xB3215` | `[CRTVFY] Unable to parse cert` |
| `0xB3233` | `[CRTVFY] Certificate verification failed` |
| `0xB325C` | `[CRTVFY] Public key does not match` |

**Stock path:** `[verify_cert] origin CA` (`0xAC695`) and
`[verify_cert] redir CA` (`0xAC67E`) distinguish the origin and
redirect trust paths. The compiled-in WBS08 model CA is the stock
origin trust anchor. The diagnostics and anchor together indicate
chain verification against the selected CA and a public-key check;
the exact comparison inputs and the complete chain walker were not
traced. Whether stock checks the server hostname or X.509 validity
dates remains open. WBS13's traced behaviour does not establish
those checks for WBS08.

## The verifier installer and the df1 bypass

The verifier callback is installed by `FUN_00029db4` (application VA
`0x29db4`), the twin of WBS13's installer. Its three instructions load
the verifier descriptor pointer (`0x1fff5a08`, a RAM slot) and the
wrapper address (`0x29d41`, `FUN_00029d40 | 1`), then:

| VA | Instruction | Bytes | Effect |
| --- | --- | --- | --- |
| `0x29db8` | `str r3,[r0,#0x24]` | `43 62` | `ctx->verify_certificate = descriptor` |
| `0x29dba` | `strd r2,r1,[r3]` | — | `descriptor = {wrapper, ctx_arg}` |

The wrapper `FUN_00029d40` returns `0x2a` when the certificate count is
zero and otherwise calls the chain body `FUN_00029c78`; its diagnostics
are the `[verify_cert] origin CA`/`redir CA` and `[CRTVFY]` strings
above. The installer's only caller is the HTTPS-init `FUN_0006b524`
(`0x6b564`), where `r1` is `0` (`0x6b55e: movs r1,#0`) and the next
instruction is the client-identity initializer (`bl 0x7f83c`).

picotls skips server-certificate verification when the
`verify_certificate` slot at `ctx+0x24` is null. The **df1** recipe
clears it with one in-place edit: `str r3,[r0,#0x24]` (`0x6243`) becomes
`str r1,[r0,#0x24]` (`0x6241`), and `r1` is `0` at the sole call site,
so `ctx+0x24` is stored as `0`. This is exactly YourOwnWeigh's WBS13
bypass (`context[0x24/4] = 0` in `tls_http_read.c`). The edit is at
**file offset `0x25e3c`** (`0x84 + (0x29db8 - 0x4000)`); the recipe then
repairs the application-section CRC (preamble `0x14` and record `0x3c`),
the inner-header CRC (`0x80`) and the whole-file trailer CRC. Nothing
else changes.

The scheme writer and the record-reader cap are left untouched because
DexaFix presents a single Ed25519 leaf (the model's own certificate from
`secrets init`, well within the 4096-byte handshake-record budget): the
Ed25519-only ClientHello negotiates, and with the verifier callback null
the server's CertificateVerify is not checked, so the compiled-in
`CN=WBS08` CA no longer has to sign the chain. TLS is then encrypted but
not authenticated, as on every YourOwnWeigh HTTPS scale. This is the
[`WBS08/3201/df1`](../../../../developer/31-stock-tls-verification.md)
recipe, which the `df2` owner-host recipe includes as well; it is
unverified on real hardware.

## The model CA

| Field | Value |
| --- | --- |
| Location | application section offset `0xC84BA` |
| Length | 230 bytes of DER |
| SHA-256 | `03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6` |

OpenSSL reports issuer and subject `CN=WBS08`, serial 10 (`0x0A`),
Ed25519 key and signature, and critical `CA:TRUE`. The self-signed CA
is valid from 2021-02-16 00:00:00Z to 2121-02-15 23:59:59Z. These are
the encoded dates, not proof that the firmware enforces them. It is
a trust anchor, not a per-device client credential. See
[client identity](12-client-identity-extraction.md).

## Client identity

The dynamic picotls initializer is `FUN_0007F83C` ([function
map](14-function-map.md)); it has `Client certif available`
(`0xAC6F5`), `Client certif not provisioned` (`0xAC71F`) and
`Client keys not provisioned` messages.
`[emit_certif] %s` (`0xAC70D`) and `[sign_certif] %s` (`0xAC759`)
identify certificate emission and signing diagnostics. The per-device
client certificate and key are provisioned in DBLIB rather than
shipped with this stock image. The behaviour of an unprovisioned
connection was not tested.

## Certificate-request strings

`csr=` (`0xB2E2A`), `hmac=` (`0xB2E2F`),
`-----BEGIN CERTIFICATE REQUEST-----` (`0xB2E35`) and
`-----END CERTIFICATE REQUEST-----` (`0xB2E5B`) are contiguous in the
string area. They identify a PEM CSR template and provisioning field
names. The full request assembly and wire format were not traced.

## MPFM redirects

The MPFM diagnostics distinguish session redirects, environment-only
redirects and clearing the redirect. The default cloud host template
is `wbs08-bs%s.withings.net` (`0xB187D`; see
[cloud protocol](08-cloud-protocol.md)).

| Application offset | Redirect diagnostic |
| --- | --- |
| `0xB17CF` | `[MPFM] Redirect: no target !` |
| `0xB17EC` | `[MPFM] Env-only redirect: domain/CA are set !` |
| `0xB1861` | `[MPFM] Redirect: no CA !` |
| `0xB189B` | `[MPFM] Clear redirect` |
| `0xB18B1` | `[MPFM] Session redirect` |
| `0xB18C9`, `0xB1923` | `[MPFM] Redirect: cur. target is not BS !` / `cur. target is BS !` |
| `0xB18F2`, `0xB190D` | `[MPFM] Wrong platform env.` / `Wrong platform` |

The `BS` and wrong-platform messages identify a Body Scan platform
guard in the redirect state machine. Together with the verifier's
origin/redirect labels, they indicate a separate CA for a redirect.
The state transitions and CA selection conditions were not traced
end to end.

## Reimplementation reference

What a server endpoint — or a replacement TLS implementation on either
side — must satisfy for the WBS08 client, with the confidence each item
carries. "Traced on WBS13" means the item is established on WBS13 1311
and the WBS08 strings match, so it is the baseline to confirm on WBS08
hardware.

| Parameter | WBS08 evidence | To confirm |
| --- | --- | --- |
| Version | TLS 1.3 (observed labels) | that 1.3 is the only version offered |
| AEAD suite | ChaCha20-Poly1305 label present; no AES-GCM label | the exact suite list and order |
| Key exchange | not located in the image | the offered group(s) (X25519 likely, unverified) |
| Signature scheme | Ed25519 labels and CA; `0x0807` traced on WBS13 | the WBS08 scheme writer and list |
| Server auth | chain verified to the compiled-in `CN=WBS08` Ed25519 CA; public-key check (`[CRTVFY]`) | whether a full chain or a pinned key is required |
| Hostname | not established; WBS13 skips SNI/hostname in the stock path | whether WBS08 checks the name |
| Validity dates | CA carries dates; enforcement not established (nor on WBS13) | whether notBefore/notAfter are checked |
| Record size | not located; WBS13 caps the record reader at 534 bytes, and the family rule is a 4096-byte handshake-record ceiling | the WBS08 cap |
| Resumption / early data | `EARLY_RESULT`/`No early result` present | whether tickets/0-RTT are used |
| Client auth | per-device Ed25519 client certificate + key from DBLIB, provisioned via a CSR (`FUN_0007F83C`); not shipped in the image | the client-cert wire and whether the server requires it |
| Transport over TLS | HTTP/1.1, chunked, keep-alive, `User-Agent: Mozilla/4.0` (see [endpoints](15-network-endpoints.md)) | — |

The practical server rule the family imposes (from WBS13 and the YOW
work) is an **Ed25519 (or short-chain) leaf within a 4096-byte
handshake-record budget**, presented by a TLS 1.3 endpoint offering
ChaCha20-Poly1305. A DexaFix TLS endpoint built to those constraints is
the design to test against a real WBS08; the items marked "to confirm"
are the ones a capture or a hardware test must settle before relying on
them.

## WBS13 parity

The TLS stack is shared with WBS13 1311 at the string level: both carry
`ptls_init_ed25519_client_certificate_dynamic:`, the `tls13`
label prefix, the same five key-schedule secret labels, both CertificateVerify
labels, `CHACHA20_POLY1305`, `id-EdDSA25519`, and the same client-cert
provisioning diagnostics. WBS13's entry
([WBS13 TLS](../../wbs13/1311/09-tls.md)) additionally **traced** the
signature-scheme writer (`0x0807`), the record-reader cap (534 bytes),
the verifier that installs a null hostname context (so the stock path
compares no server name), and the client-identity initializer
(`FUN_08070F1A`, DBLIB getter `FUN_080298A0`). WBS08 shows the same
building blocks but those specifics were not re-traced, so they are the
WBS13-derived baseline to verify on WBS08, not WBS08 findings. Covering
both models from one TLS implementation is therefore reasonable: the
handshake shape and trust model are the same, and only the per-model CA
and any WBS08-specific record/scheme details differ.

## Evidence limits

| Evidence in the stock image | Not established |
| --- | --- |
| CA and certificate parsing, verification and public-key diagnostics | Exact chain-walker checks and comparison inputs |
| Compiled-in `CN=WBS08` model CA; distinct origin/redirect CA diagnostics | Hostname/SAN and validity-date enforcement |
| Ed25519 and `CHACHA20_POLY1305` labels | Complete advertised schemes and negotiated suite |
| Body Scan platform guard and missing-CA diagnostics in MPFM | Complete redirect state transitions |

## Consequence for DexaFix

The stock cloud client has separate code paths for server trust and
per-device client identity. The model CA is a trust anchor; its
private key is not in the stock image, so it cannot by itself serve
as a client credential. The observed radio overlap with WBS13 does
not establish that the two models share TLS verifier settings or
redirect behaviour.
