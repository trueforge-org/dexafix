# 09 — TLS stack and certificate verification (WBS13 stock 1311)

The stock TLS stack is **picotls** (TLS 1.3) configured for **Ed25519 only**,
end to end, verifying the server against **one compiled-in, self-signed Ed25519
"model CA"** — not a public root store, and with **no hostname/SAN check**. This
section re-derives `docs/developer/31-stock-tls-verification.md` directly from
the decompiled functions and the bytes. Every address the doc cites was found to
be a real function or data object in this image. Addresses are application VAs
(base `0x08008000`).

## It is picotls, TLS 1.3

Strings: `ptls_init_ed25519_client_certificate_dynamic:`, `TLS 1.3, client
CertificateVerify`, `TLS 1.3, server CertificateVerify`, and the complete TLS
1.3 key-schedule label set (`CLIENT_EARLY_TRAFFIC_SECRET`,
`CLIENT_HANDSHAKE_TRAFFIC_SECRET`, `CLIENT_TRAFFIC_SECRET_0`,
`SERVER_HANDSHAKE_TRAFFIC_SECRET`, `SERVER_TRAFFIC_SECRET_0`,
`EXPORTER_SECRET`). These are picotls' label constants verbatim.

## HTTPS setup installs the callbacks — `FUN_0805E670`

Confirmed by pseudocode. For a non-zero connection it writes four function
pointers into the connection object (slots `+0x29C`, `+0x2A0`, `+0x2A4`,
`+0x2A8`), then calls the **verifier installer `FUN_08028640`** on the callback
sub-object (`+0x29C`), then the **client-identity initializer** via the
trampoline `FUN_08070F1A`; if that returns `0x201` it fails with `-2`. This is
exactly the "callback table → verifier installer `0x08028640` → client-identity
init via `0x08070F1A`" sequence the doc describes. `+0x298` is set to
`0xFFFFFFFF` (a sentinel) afterwards.

## The server verifier — `FUN_080285FC` (body from `0x08028534`)

Confirmed by pseudocode. Its logic:

1. If the server chain count `param_6 == 0` → **return `0x2A`** (error 42,
   handshake `bad_certificate`).
2. Parse the **model CA** with the X.509 parser `FUN_0804C2E0`, from the
   `{pointer,length}` pair held at `DAT_0802863C` → `VA 0x08083598` =
   **`{0x080A9BF7, 230}`** (verified by reading the bytes).
3. Loop over the server chain (`param_6` entries, each an 8-byte `{ptr,len}`),
   parse each with `FUN_0804C2E0`.
4. Run the chain/signature verifier **`FUN_0804BC40`**; on failure log via
   `FUN_0802CE64(5, …)` (tag `[verify_cert] rootca only CA`, string at
   `0x080905F3`, held in `DAT_08028634`) and **return `0x2A`**.
5. On success, allocate 32 bytes and copy the leaf's **32-byte Ed25519 public
   key** out (the `do{…}while` copying `local_94+0x20..+0x40`) into `*param_4`,
   for the later CertificateVerify step.

**There is no hostname or SAN comparison anywhere in this routine** — confirmed
by reading the full body. Identity is bound solely by the private model CA. The
verifier hook pointer stored into the connection is `FUN_080285FC` (`0x080285FC`
= `0x80285FD | thumb`); the CertificateVerify callback pointer is `DAT_08028638`
= `0x080284DD` (i.e. `FUN_08028290`/`0x080284DC`, which carries the strings
`Certificate Verify FAILURE` and `[ed25519] %s`), and it calls the Ed25519
signature verifier `FUN_08070BA8`.

## The model CA (trust anchor)

| Field | Value |
| --- | --- |
| Location | section offset `0xA1BF7` / VA `0x080A9BF7` |
| Length | 230 bytes (from the `{ptr,len}` pair) |
| DER prefix | `30 81 …` (SEQUENCE, long form) — well-formed X.509 |
| SHA-256 of the 230 bytes | `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab` |

Per `docs/developer/31-stock-tls-verification.md` this is a version-3,
self-signed `CN=WBS13`, serial 16, Ed25519 key+signature, `CA:TRUE` (critical),
valid 2022-11-03 .. 2122-11-02 certificate. The certificate **value is not
reproduced here** (only its kind, location and hash), per the task rules. It is
stored in plaintext (not in the high-entropy runs).

## Client identity — `FUN_08070F1A`

The client-identity init (strings `Client certif available`, `Client certif not
provisioned`, `[emit_certif] %s`, `[sign_certif] %s`, `cert:`,
`ptls_init_ed25519_client_certificate_dynamic`) loads the scale's **factory
Ed25519 client certificate + key from DBLIB** (items `0x12B`/`0x12C` per the
doc) and signs the TLS 1.3 client CertificateVerify with Ed25519. This per-device
identity is **not** in the public image; the image only contains the trust
anchor. `[AES_CMAC] set aes key error !!` (`FUN_080287C4`) is a separate CMAC
helper. The image also carries a `-----BEGIN CERTIFICATE REQUEST-----` template
(in `FUN_080344D0`), suggesting the device can generate a CSR for provisioning.

## What stock does and does NOT verify (summary)

| Checked by stock | Not checked (observed) |
| --- | --- |
| Server chain parses as X.509 (`FUN_0804C2E0`) | **Hostname / SAN** — no comparison in the verify path |
| Chain/signature against the embedded `CN=WBS13` Ed25519 CA (`FUN_0804BC40`) | Public root store — only the single model CA is trusted |
| Non-empty chain (empty → `0x2A`) | notBefore/notAfter, chain-depth — **not fully traced** inside `FUN_0804BC40` (open unknown, as the doc states) |
| CertificateVerify is Ed25519, 64-byte sig (`FUN_08070BA8`) | RSA/ECDSA — no code path exists |

## Record limits

Per the doc (not re-measured byte-for-byte here, but the owning functions were
located): max_fragment_length is forced to 1 (512-byte fragments, in
`FUN_0804DDBC`), record buffers are 800 bytes (`FUN_0804E950`), and the
whole-record reader limit is 534 bytes (`FUN_0805EAFC`). These are sized for the
tiny Ed25519 certificate.

## Consequence for DexaFix

To re-enable verification against a DexaFix CA: keep `FUN_080285FC` installed
(do **not** apply YOW's bypass, which zeroes the verify/sign/client-cert slots at
`+0x29C`-area), replace the 230-byte DER at `0x080A9BF7` with an own self-signed
**Ed25519** `CA:TRUE` cert of similar size, and present an Ed25519 leaf. A
larger (RSA/ECDSA or multi-cert) chain needs the record-limit bumps and does not
fit the stock Ed25519-only code path. This exactly matches
`docs/developer/31-stock-tls-verification.md`'s WBS13 section; this analysis adds
the full pseudocode confirmation of `FUN_0805E670` and `FUN_080285FC` and the
verified CA `{ptr,len}` object and SHA-256.
