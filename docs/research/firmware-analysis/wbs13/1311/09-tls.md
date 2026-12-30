# TLS, certificates and tables

Application addresses use base `0x08008000`.

## TLS stack and algorithms

The application contains picotls identifiers and TLS 1.3 labels:
`ptls_init_ed25519_client_certificate_dynamic:`, `TLS 1.3, client
CertificateVerify`, `TLS 1.3, server CertificateVerify`, and the
key-schedule labels `CLIENT_EARLY_TRAFFIC_SECRET`,
`CLIENT_HANDSHAKE_TRAFFIC_SECRET`, `CLIENT_TRAFFIC_SECRET_0`,
`SERVER_HANDSHAKE_TRAFFIC_SECRET`, `SERVER_TRAFFIC_SECRET_0` and
`EXPORTER_SECRET`. These point to picotls or a related implementation.

The handshake is Ed25519-only in the code observed:

- The signature-scheme writer at `0x0804CD82` (inside `FUN_0804C944`)
  appends the two-byte scheme `0807` (Ed25519).
- The CertificateVerify handler checks the scheme against `0x0807` at
  `0x0804E776` (`FUN_0804DDBC`).
- Maximum-fragment-length acceptance is checked for value 1 at
  `0x0804E374` (`FUN_0804DDBC`).
- Record-buffer limits are 800 bytes when the content type is 23
  (`application_data`) and 512 otherwise, at `0x0804E98E` and
  `0x0804EA0A` (`FUN_0804E950`).
- The record-reader cap is 534 bytes (`0x0805EB24`, `FUN_0805EAFC`).

## HTTPS setup — `FUN_0805E670`

For a nonzero scheme, `FUN_0805E670` writes four callbacks into
connection slots `+0x29C`, `+0x2A0`, `+0x2A4` and `+0x2A8`, calls the
verifier installer `FUN_08028640(obj+0x29C, 0)`, then calls the
client-identity initializer `FUN_08070F1A(obj+0x29C)`. A return of
`0x201` from the latter makes `FUN_0805E670` return `-2`. It sets
`*(obj)` to the scheme value and `*(obj+0x298)` to `-1`.

`FUN_08028640(param_1, param_2)` writes the verifier descriptor at
`0x2000555C` to `{0x080285FD, param_2}` and stores a pointer to it at
`obj+0x2C0`; the caller passes `param_2 = 0`. The descriptor's second
word is the context that the verifier later reads as its expected name.

## Server verifier — `FUN_080285FC` / body `0x08028534`

Ghidra indexes the wrapper and body as one non-contiguous function,
`FUN_080285FC`, with ranges `0x8028534–0x80285E7` and
`0x80285FC–0x8028633`. The wrapper:

1. Logs `[verify_cert] rootca only CA`.
2. Clears `*param_4` and sets `*param_3 = 0x080284DD` (the
   CertificateVerify callback, Thumb entry of `0x080284DC`).
3. Returns `0x2A` if the certificate count (6th argument) is zero.
4. Passes the CA `{pointer, length}` pair at `0x08083598` and the
   server certificate chain to the body at `0x08028534`.

The body parses the embedded CA with `FUN_0804C2E0`, parses the server
chain with the same parser, and calls `FUN_0804BC40` (a thin thunk that
passes options object `0x08081AB0` to `FUN_0804BAB4`). It returns
`0x2A` on a parse or verify failure. On success it copies a 32-byte
Ed25519 public key from the verifier context into an allocated 32-byte
buffer for the CertificateVerify check. The callback at `0x080284DC`
accepts only a 64-byte signature (`cmp r2,#0x40`) and calls the Ed25519
verifier `FUN_08070BA8`. Related TLS diagnostics include `Certificate
Verify FAILURE` (`0x885BD`) and `[ed25519] %s` (`0x885D8`).

### What the chain walker checks

`FUN_0804BAB4` (with `FUN_0804B8B4`, `FUN_080763B4` and
`FUN_08076318`) walks issuer/subject names and signatures, checks
signature and key algorithm masks against the options object, and
processes certificate extensions. Observed checks include:

- Path-length constraints at certificate offset `+0x100` in
  `FUN_0804B8B4` and `FUN_080763B4`.
- A recursion-depth cap in `FUN_0804B8B4`: when the depth argument
  reaches 8, it sets flag 8 and returns error `0xFFFFD900`.
- Optional hostname matching when the name argument (`param_5`) is
  non-null: it compares against SAN `dNSName` entries (tag `0x82`) or,
  depending on a flag, CN entries with OID `2.5.4.3`; it supports an
  exact match and a `*.` wildcard prefix (`DAT_0804BC30` is `*.`).

**Hostname in the stock path:** the wrapper passes `*(self+4)` as the
name; the self descriptor is at `0x2000555C` and `FUN_08028640` stores
the installer's second argument there. The only observed caller,
`FUN_0805E670`, passes `0`. The wrapper therefore passes a null name
and the hostname/SAN comparison loop is skipped. Stock WBS13 therefore
does not compare the server hostname, although the walker contains the
code. This corrects the earlier statement that the routine has no
hostname/SAN code at all.

No time or date comparison appears in `FUN_0804BAB4`, `FUN_0804B8B4`
or `FUN_080763B4` (no clock call is made in these functions); whether
the X.509 parser `FUN_0804C2E0` itself rejects out-of-range validity
dates was not determined.

## The model CA

| Field | Value |
| --- | --- |
| Location | application offset `0xA1BF7` / VA `0x080A9BF7` |
| Length | 230 bytes, from pair `{0x080A9BF7, 0xE6}` at `0x08083598` |
| DER prefix | `30 81 ...` (well-formed X.509 SEQUENCE) |
| SHA-256 | `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab` |

OpenSSL parses it as version 3, serial 16, self-signed, issuer and
subject `CN=WBS13`, Ed25519 key and signature, critical `CA:TRUE`,
valid 2022-11-03 00:00:00Z to 2122-11-02 23:59:59Z. It is stored as
plaintext DER and is the only compiled-in trust anchor. The carved bytes
(DER, PEM and an `openssl` decode) are not kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md).

## Client identity — `FUN_08070F1A`

This routine loads a factory Ed25519 client certificate and key from
DBLIB items `0x12B` and `0x12C` (item 299 and 300; the certificate
buffer is allocated at 0x202 bytes and the key buffer is 0x40 bytes).
Strings include `Client certif available`, `Client certif not
provisioned`, `[emit_certif] %s`, `[sign_certif] %s` and
`ptls_init_ed25519_client_certificate_dynamic:`. The per-device identity
is not in the public image; how to recover it from a device is in
[extracting the client identity](12-client-identity-extraction.md).

The string `[AES_CMAC] set aes key error !!` is referenced by
`FUN_080287C4`, which zeroes a 0x168-byte context, calls
`FUN_08049F34(..., 0x80)`, `FUN_0804A0D4` (AES tables) and key-schedule
helpers; its role in the protocol was not traced.

## Certificate-request strings

`csr=` (`0x8CF48`), `hmac=` (`0x8CF4D`),
`-----BEGIN CERTIFICATE REQUEST-----` (`0x8CF53`) and
`-----END CERTIFICATE REQUEST-----` (`0x8CF79`) are present in the
string area. Their literal pointers are in unindexed code around
`0x08034A00` and `0x08035900`, together with calls that mix DBLIB items
1 and 3 into buffers. The earlier attribution of the CSR template to
`FUN_080344D0` was wrong: `FUN_080344D0` logs device-information lines
(`bl_version=`, `mac=`, `mfg_id=`, `name=`, `secret=`, `mcu_id=`,
`soft_version=`, `commit hash=`, `soft_build=`). The personalization
wire format was not traced.

## What stock checks and does not check

| Checked in the stock path | Not checked or not established |
| --- | --- |
| Server chain parses as X.509 (`FUN_0804C2E0`) | Hostname/SAN in practice: the optional match exists, but `FUN_08028640` installs with null context |
| Chain signatures/names against the single `CN=WBS13` CA | Public root store; only the model CA is trusted |
| Non-empty chain (empty returns `0x2A`) | Validity dates: no comparison observed in the chain walker; parser not fully traced |
| Ed25519 scheme and CertificateVerify (`0x0807`, 64-byte signature) | RSA/ECDSA path; the code advertises and checks Ed25519 only |
| CA path-length constraints and depth cap at 8 | — |

## Consequence for DexaFix

Keep `FUN_080285FC` installed (do not apply YOW's bypass), replace the
230-byte CA at `0x080A9BF7` with a self-signed Ed25519 `CA:TRUE` CA of
similar size, and present an Ed25519 leaf. Stock refuses a certificate
not signed by the embedded CA and accepts any hostname if the
certificate chain verifies. A larger chain or RSA/ECDSA key needs the
record-limit changes. Whether an expired leaf is accepted depends on
the parser's untraced date handling; it was not tested on hardware.
