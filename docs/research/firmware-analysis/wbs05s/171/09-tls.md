# TLS setup and what it verifies

Status: **inferred from strings** (library identity is solid; the exact
verification logic is not, because no function covering it is in the
decompiled set — every string below sits at `0x8068*`–`0x8077*`, above the
`0x805e100` coverage boundary, see `02-memory-and-boot.md`).

## Library: picotls, TLS 1.3

The TLS-handshake-internal label strings are picotls's own (see
`03-architecture.md`): `tls13 `, `TLS 1.3, client CertificateVerify`,
`TLS 1.3, server CertificateVerify`, `CLIENT_HANDSHAKE_TRAFFIC_SECRET`,
`SERVER_HANDSHAKE_TRAFFIC_SECRET` (`0x8073a2b`–`0x8073b5a`) — these are the
HKDF label strings TLS 1.3 itself defines for deriving handshake traffic
secrets, which picotls (and other TLS 1.3 stacks) surface verbatim; their
presence, together with `ptls_init_ed25519_client_certificate_dynamic:`
(`0x8068f26`, an exact picotls API-shaped symbol name) is strong evidence
this device's cloud connection uses **picotls**, not a vendor-proprietary
TLS stack, and that it supports **ed25519** client certificates
dynamically (i.e. generated/loaded at runtime rather than compiled in).

## Device client certificate: generated on-device (observed)

- `"-----BEGIN CERTIFICATE REQUEST-----\n"` / `"\n-----END CERTIFICATE
  REQUEST-----"` (`0x806cb5b`, `0x806cb80`) — the device can emit a PEM
  CSR (Certificate Signing Request) itself.
- `"[sign_certif] %s\n"` (`0x8068fd2`), `"[emit_certif] %s\n"`
  (`0x8068f86`), `"cert:"` (`0x8068f54`) — a certificate-emission/signing
  step is logged.
- `"Client certif available"` / `"Client certif not provisioned"`
  (`0x8068f6e`, `0x8068f98`) — a clear two-state gate: the device checks
  whether it already has a provisioned client certificate before using one.
- `hmac=` (`0x806cb55`, immediately before the CSR markers in the string
  table) is **inferred** to be part of how the CSR or its enrolment request
  is authenticated (an HMAC over the CSR, or over an enrolment payload that
  accompanies it) — not confirmed by code.
- Per `05-storage-and-flash.md`, the item name `DBLIB_IE_TLS_CLIENT_KEYS`
  in `application`'s own `erase` command help text is **inferred** to be
  exactly this client certificate/key pair's storage slot, deliberately
  preserved by a factory erase.

This matches the "ed25519 client certificate, dynamic" picotls API call
above: **inferred** overall picture is that each device generates its own
ed25519 keypair and a CSR at (or before) first use, and the resulting
signed client certificate is what it later presents to the cloud for
mutual TLS, rather than every unit shipping with a pre-baked identical
client cert. This was not independently confirmed by tracing the code that
calls `ptls_init_ed25519_client_certificate_dynamic`.

## Server/CA certificate verification (observed)

- `"[verify_cert] rootca only CA"` (`0x8068f09`) — a check that a presented
  CA certificate is (only) a root CA, i.e. some chain-depth or
  basic-constraints validation exists.
- `"[CRTVFY] Unable to parse CA cert"` (`0x806d004`), `"[CRTVFY] Unable to
  parse cert"` (`0x806d025`), `"[CRTVFY] Certificate verification
  failed"` (`0x806d043`), `"Wrong certificate length"` (`0x806cfcb`) —
  explicit parse/verify failure paths exist and are distinguished from
  each other (CA parse vs. leaf parse vs. verification vs. length), which
  is at minimum evidence that **some** certificate-chain verification is
  attempted, not skipped outright; the precise checks performed (hostname
  match, validity window, key usage enforcement, pinning) could not be
  confirmed from strings alone.
- `"Certificate Verify FAILURE"` (`0x8068ed3`) — a second, shorter failure
  message, possibly from a different call site than `[CRTVFY]` above;
  **unknown** whether these are the same check logged twice or two
  distinct verification steps.
- X.509 extension/OID name tables are present for ECDSA (SHA-1 through
  SHA-512: `ecdsa-with-SHA1`…`ecdsa-with-SHA512`, `0x80734a0`–`0x8073562`),
  `TLS Web Server Authentication` / `TLS Web Client Authentication`
  (`0x80735a3`, `0x80735db`, the standard `id-kp-serverAuth`/
  `id-kp-clientAuth` EKU names), `id-netscape-certtype` /
  `Netscape Certificate Type` (`0x8073741`, `0x8073756`, a legacy
  Netscape cert-type extension some embedded X.509 parsers still decode),
  and `Key Encipherment` (`0x806d0c9`, a KeyUsage bit name). These are
  **library OID-name tables**, not evidence of what the device's *own*
  certificates actually use — they are present because the X.509 parser
  this firmware links knows how to name many OIDs, not necessarily because
  every one of them appears in a real certificate here.

## Runtime handshake logging (observed)

`"TLS error:"` (`0x807759f`), `"No mem for TLS cnx"` (`0x80775c0`),
`"Handshake error:"` (`0x80775e0`), `"Handshake started"` (`0x80775f1`),
`"Handshake success"` (`0x8077620`) are a straightforward connection-level
log sequence, consistent with a bounded memory pool for TLS connections
(`"No mem for TLS cnx"` implies a fixed-size connection pool that can be
exhausted, not an unbounded allocator). `WSLIB_SSL_CONNECT_ERROR`
(`0x8071d2f`, see `08-withings-cloud-protocol.md`) is the cloud-protocol
layer's own name for a failed TLS connect.

## Open questions

- *Unknown*: exact certificate-chain validation depth/policy (pinning vs.
  full root-CA validation) — the `[verify_cert] rootca only CA` message
  implies *some* depth restriction, but not its precise semantics.
- *Unknown*: whether hostname verification is performed at all (no string
  naming "hostname"/"SNI"/"CN mismatch" was found).
- *Unknown*: the picotls release/version in use, and whether any
  ciphersuite other than the implied ed25519/ECDSA set is supported.
- *Unknown*: where the CA root(s) the device trusts are stored (DbLib item,
  or compiled-in constant) — not traced to an address.
