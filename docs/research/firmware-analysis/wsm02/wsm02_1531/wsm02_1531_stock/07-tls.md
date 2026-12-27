# 07 — TLS / cryptography

Static analysis. Strings from `sections/application.bin`. No key or certificate
value is reproduced here; any credential is recorded by kind + location only.

## 1. TLS client — observed

The application links a TLS stack used for `https://%s/%s` to `ws.withings.net`
(`06-network-protocol.md`). Cipher-suite name strings present:

- `TLS-RSA-WITH-AES-128-CBC-SHA`
- `TLS-RSA-WITH-AES-128-CBC-SHA256`
- `TLS-RSA-WITH-AES-256-CBC-SHA`
- `TLS-RSA-WITH-AES-256-CBC-SHA256`

**Observation:** only **RSA key-exchange** suites appear (no ECDHE/DHE forward
secrecy, no AES-GCM). This is consistent with an older embedded TLS 1.0/1.2
client. (observed; the exact library is unknown — the suite-name spelling with
`TLS-RSA-WITH-…` dashes and the OID descriptor set below resemble a wolfSSL- or
mbedTLS-style stack, but no library banner string was found.)

## 2. Crypto primitives — observed

- Symmetric: `AES-128/192/256` in `CBC`, `CTR`, `ECB` modes.
- Hash: `id-sha256`, `sha256` OID descriptors; `md5`/`md2`/`md4`/`sha1`
  descriptors present (legacy, likely only for certificate-chain parsing).
- Public key / signatures: `rsaEncryption`, `RSASSA-PSS`,
  `ecdsa-with-SHA256` / `ECDSA with SHA256`, `md{2,4,5}WithRSAEncryption`,
  `RSA with SHA1/SHA-224`. These are ASN.1 **OID description** strings from the
  X.509 certificate parser. (observed)

## 3. What is verified — observed / unknown

- X.509 parsing is present: `Common Name`, `v2/certificate` endpoint,
  `verify` / `reverify` console verbs. (observed)
- The `v2/certificate` cloud path (`06-network-protocol.md`) suggests the device
  obtains/refreshes its **own** client certificate from Withings and can
  `reverify` it. (inferred)
- **Server-certificate validation detail is unknown** from static strings alone:
  whether the client pins a Withings root CA, checks the hostname against the
  `Common Name`/SAN, and which trust anchor it carries was not resolved. A
  trust-anchor/root-CA blob was **not** positively located in the application
  strings; confirming the verification policy would require decompiling the TLS
  handshake/verify callback (unnamed functions). This mirrors the open question
  that `docs/developer/31-stock-tls-verification.md` tracks for stock images.

## 4. Credentials present — recorded by kind + location only

- **Device login secret**: not stored as plaintext in this image; the
  `action=new&auth=%s&hash=%s` login `hash` is computed at runtime
  (`06-network-protocol.md`). No extractable secret bytes were identified, so
  there is nothing to hash here.
- No embedded private key, password, or certificate value was located in the
  application section during this string-level review. If a root-CA or device
  certificate is embedded, it lives in a data region not surfaced by the string
  scan; locating it is an **open question** (would be recorded as
  kind + offset + SHA-256 if found). (unknown)
