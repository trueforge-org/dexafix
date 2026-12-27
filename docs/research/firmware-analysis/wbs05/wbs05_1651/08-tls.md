# TLS setup and certificate verification — `wbs05_1651_stock`

Scope: the application section's TLS client stack, client-certificate provisioning, and
certificate-chain verification. See `docs/developer/31-stock-tls-verification.md` for DexaFix's
existing, broader findings on stock TLS verification behaviour across models — this page records
only what is directly observable in *this* image's strings; it does not re-run or re-confirm that
document's conclusions against this specific firmware.

## TLS library

No `mbedtls`, `wolfssl`, or `polarssl` literal library-name string was found in
`application.bin` (checked explicitly). The OID/algorithm-name strings found
(`ecdsa-with-SHA1`, `ECDSA with SHA1`, `ecdsa-with-SHA256`, `ECDSA with SHA256`, `id-ecDH`) are
generic X.509 names used by many TLS stacks, so the specific library is **unknown** from this
pass. WICED's SDK (already evidenced elsewhere in this image, `03-architecture.md`) historically
bundles its own TLS stack; **inferred**, not confirmed by name here.

## Client identity: EC key pair + CSR, not a pre-baked client certificate

```
EC key for ECDH
Generic EC key
advertise_key
BundleSeedIDPrefToken
-----BEGIN CERTIFICATE REQUEST-----
-----END CERTIFICATE REQUEST-----
[emit_certif] %s
Client certif not provisioned
Client keys not provisioned
Encryption key is missing.
```

The presence of a CSR (Certificate Signing Request) PEM template, plus `[emit_certif]` and the
two distinct "not provisioned" error strings (keys vs. certificate), indicates this device
**generates its own EC key pair on-device** and emits a CSR (`emit_certif`) to obtain a client
certificate from Withings' infrastructure, rather than shipping with a static pre-baked client
certificate and key pair in the firmware image. This is consistent with a per-device identity
provisioning flow (one key pair/certificate per physical scale, established at first boot /
first cloud contact), not a shared firmware-wide secret — **inferred** from the strings' shape;
the actual provisioning call sequence was not traced in pseudocode.

`[DEVICE] Device key: %02x:%02x:...` (16 hex-byte format string) is a separate, 16-byte
("device key") value logged in hex — **unknown** whether this is the same EC private key, a MAC-
derived identifier, or an unrelated device secret; not traced further. Per the brief's rule on
credentials, no attempt was made to locate or hash any actual embedded key material — only the
template/log strings around a client-identity flow are reported.

## Server certificate verification

```
[CRTVFY] Certificate verification failed
[CRTVFY] Public key does not match
[CRTVFY] Unable to parse CA cert
[CRTVFY] Unable to parse cert
ERROR : Certificate invalid
ERROR : Certificate permissions invalid
Certificate Verify FAILURE
Extended Key Usage
```

A dedicated `[CRTVFY]` module performs certificate parsing and verification with at least three
distinct failure modes logged separately (CA cert unparsable, leaf cert unparsable, public key
mismatch) plus a generic verification-failed case, and the chain is checked against Extended Key
Usage. This is consistent with genuine chain-of-trust validation against an embedded/pinned CA
(**inferred** — "pinned" is an inference from the dedicated CA-cert-parse error existing
separately from a generic trust-store lookup failure; no explicit "pin mismatch" string was
found, and no embedded CA certificate PEM/DER blob was located and hashed in this pass — see
"Open questions").

`WSLIB_SIGNATURE_ERROR` (documented in `07-cloud-protocol.md`) is a **separate** error code from
any of the `[CRTVFY]` strings above, i.e. the application-layer response-signature check (whatever
it verifies) is distinct from the TLS certificate chain check; both must presumably pass for a
cloud call to be accepted as genuine.

## HTTPS client wiring

```
[HTTPS_CLIENT] %s
[HTTPS_CLIENT] %s %d
[HTTPS_CLIENT] Parser error %s
[WS] Https_client browsing <%s>
[WS] Https_client err <%d>
WSLIB_SSL_CONNECT_ERROR
```

The `[HTTPS_CLIENT]` module sits between WsLib (`07-cloud-protocol.md`) and the raw HTTP parser
(`[HTTPD]`/`http_parser`-style strings documented in `03-architecture.md`), wrapping the TLS
handshake (`WSLIB_SSL_CONNECT_ERROR` is WsLib's own code for a failure at this layer) around the
plain HTTP request/response parsing.

## Open questions

- No embedded CA certificate (PEM or DER) was located and hashed in this pass; per the brief's
  rule on credentials this report would record only its offset and a SHA-256 of its bytes, never
  the value — but the byte search for a certificate blob (e.g. a `30 82` DER SEQUENCE header, or
  a `-----BEGIN CERTIFICATE-----` PEM marker distinct from the CSR template) was not performed in
  this pass. This is a concrete next step for anyone continuing this analysis.
- Whether verification is pinned to a single embedded CA or uses a small trust store was not
  determined; only that CA-cert parsing has its own distinct failure path.
- The TLS library in use (version, exact source) remains unidentified.
- No pseudocode function was individually attributed by address to any `[CRTVFY]`/`[HTTPS_CLIENT]`
  string in this pass.
