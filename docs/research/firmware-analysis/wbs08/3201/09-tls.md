# TLS, certificates and tables

Offsets are relative to the application section. The findings below
come from the stock image and certificate metadata, not a captured
handshake.

## TLS stack and algorithms

`ptls_init_ed25519_client_certificate_dynamic:` (`0xAC6AD`) identifies
picotls. The application has `TLS 1.3, client CertificateVerify`
(`0xBBCE4`) and `TLS 1.3, server CertificateVerify` (`0xBBD20`), plus
the TLS 1.3 key-schedule labels at `0xBBD42`–`0xBBDB6`.

- **Signature scheme:** Ed25519 is identified in the client-identity
  diagnostics and the model CA uses Ed25519. The complete advertised
  signature scheme list was not traced, so this does not establish
  Ed25519 as the only supported path.
- **Cipher:** `CHACHA20_POLY1305` (`0xAC62D`) and `CHACHA20`
  (`0xAC63F`) are observed algorithm labels. The negotiated suite was
  not observed on hardware.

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
