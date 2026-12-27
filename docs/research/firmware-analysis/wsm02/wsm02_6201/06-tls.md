# TLS setup and certificate verification

## TLS library: picotls

**Observed**: `ptls_init_ed25519_client_certificate_dynamic:` is a literal string carrying
picotls's own `ptls_` function-naming convention. Combined with `"TLS 1.3, client
CertificateVerify"` / `"TLS 1.3, server CertificateVerify"` and `"[ed25519] %s"`, this image
embeds **picotls**, an open-source TLS 1.3 library, configured for an **Ed25519 client
certificate**. This resolves, for this specific device, an open question the sibling `WBS04`
review left unresolved ("TLS library itself is unidentified") — picotls strings were searched for
in `WBS04`'s application section and are **absent** there (checked for this page), so this is a
**device-specific** finding, not evidence that `WBS04` also uses picotls.

This also lines up with `rworne/withings-ble-protocol-study`'s own finding (cited in
`docs/developer/21-more-withings-devices-plan.md` section 10) that several *newer* Withings
devices (BeamO, Body Scan 2) ship a picotls-based TLS 1.3 stack with Ed25519 client certificates
for their "WPPS" (TLS-over-BLE) channel — see `07-ble-setup.md` for why this same stack appears to
be used over BLE on this older `WSM02` image too, which was previously treated as uncertain by
that same document.

## Two TLS surfaces found

1. **HTTPS to the Withings cloud** (`05-network-protocol.md`'s `wsm02-bs%s.withings.net` host).
   `"TLS 1.3, client CertificateVerify"` / `"TLS 1.3, server CertificateVerify"` and the
   certificate-chain strings below apply here.
2. **"WPPS" — TLS 1.3 carried over the BLE WPP transport** (`07-ble-setup.md`): the same picotls
   handshake machinery (`"[WPPS] Handshake started"`, `"[WPPS] Handshake success"`,
   `WPPS_HANDSHAKE_SUCCESS_EVT`) runs over the BLE link used during setup, not only over Wi-Fi.
   Whether both surfaces share one picotls context/certificate or use two independently configured
   ones is **unconfirmed** in this pass.

## Certificate handling

**Observed**, all from `evidence/application/bundle.json` strings:

- **CSR generation**: `"-----BEGIN CERTIFICATE REQUEST-----"` / `"-----END CERTIFICATE
  REQUEST-----"` — the device can produce its own PKCS#10 certificate signing request, consistent
  with a client that generates its own keypair and gets a certificate issued to it (rather than
  shipping a pre-baked client certificate), the same device-provisioning shape described for newer
  Withings devices by `rworne`'s research.
- **Certificate-chain parsing**: a large table of X.509 signature-algorithm name strings
  (`sha256WithRSAEncryption`, `ecdsa-with-SHA256`, `RSASSA-PSS`, `id-sha256`, `Basic Constraints`,
  `Digital Signature`, `Netscape Certificate Type`, …) — a generic ASN.1/X.509 parser's algorithm
  table, not evidence of which algorithm this device's *own* certificate actually uses (that is a
  property of the specific cert/CSR, not of the parser's capability list).
- **Server/root verification**: `"[CRTVFY] Certificate verification failed"`, `"Certificate Verify
  FAILURE"`, `"[verify_cert] rootca only CA"`, `"[WS] Redirect: invalid/too big rootca"`,
  `"Wrong certificate length"`. The `"rootca only CA"` string (also present, unexplained, in
  `WBS04`'s review) reads as a policy name — **inferred**: the device trusts exactly one root CA
  ("root CA only"), rejecting any chain that doesn't terminate there — but the exact
  validation depth (full chain vs. a single pinned root, hostname checking) was not traced to
  specific decompiled code in this pass.

## No key/certificate value recorded

Per the brief's rule, no cryptographic key, certificate or credential **value** was extracted. Four
high-entropy byte runs were found in the application section by the entropy scan
(`evidence/application/000-inspect_byte_entropy.json`), any of which could plausibly hold embedded
key/cert material, but none was confidently identified as a discrete, offset-bounded secret (none
begins with a recognisable ASN.1 DER `SEQUENCE` tag `0x30` at its start, so these are not
obviously a raw DER certificate):

| Section offset | Length | First 16 bytes | SHA-256 of the run |
| --- | --- | --- | --- |
| `0x58000` | 1024 | `8003a381019bc4e904075bb1b4f90e10` (17 hex chars shown; 16 bytes) | `195cfb95327c041023e472b61154349c9581a0cec4c9a16a485a572c73a8409e` |
| `0x5A400` | 4096 | `0707090e1212362480809b1be2e23ddf` | `c82e2e96594bfb829e15f72c9d4d5faefcf2797d3e18a8f428d298ea1c375452` |
| `0x5D000` | 1024 | `5033be2e30285cac61acc696e629502e` | `27808006eacb4583cb80a999077c76e8a35fb1234d6209f38d35a33870f14f7a` |
| `0x5E400` | 1024 | `24b4772e23ac812cde2c0631da3354a6` | `286173b465074b9ba14dbf53aec43cf39e9e33a941f50c68a0a4709338f58248` |

These are recorded as **unknown** candidates (possibly key material, possibly compressed data or a
constant table), never as "the certificate" or "the key" — no procedure to extract a live device's
secret is given or implied here.

## Open questions

- Whether the HTTPS-to-cloud and BLE-WPPS TLS surfaces share one certificate/context or two.
- The exact validation depth of `"[verify_cert] rootca only CA"`.
- Identity of the four high-entropy byte runs above.
