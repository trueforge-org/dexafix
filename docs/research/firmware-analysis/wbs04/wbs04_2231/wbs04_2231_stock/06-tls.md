# Subsystem: TLS setup and verification

**Observed** from `strings` on `sections/application.bin`:

- `"TLS 1.3, client CertificateVerify"`, `"TLS 1.3, server CertificateVerify"`,
  `"Certificate Verify FAILURE"`, `"Verify error"`, `" verify"`, `" reverify"`,
  `" verify_0s"` — the device implements a **TLS 1.3** client that both sends and checks a
  CertificateVerify message, i.e. it does its own certificate-chain verification rather than
  trusting the transport blindly.
- `"[verify_cert] rootca only CA"` — a specific check/log line: the verifier recognises a
  "root CA only" trust mode (the device is pinned to trust only a root CA, not any
  intermediate, or it accepts a leaf-is-root-signed shortcut — the exact semantics were not
  traced to a function).
- `"-----BEGIN CERTIFICATE REQUEST-----"` — a PEM CSR template/boilerplate string exists in the
  image, implying the device can *generate* a certificate signing request (for device identity
  provisioning), not only verify a server certificate.
- `"[CHUNKED_UPDATE] malloc error when verifying"` ties certificate/signature verification into
  the chunked firmware-update receive path from `04-boot-and-update.md` — i.e. an updated
  firmware blob is itself verified (checksum and/or signature) as it streams in, in addition to
  the container's own CRCs.

No TLS library name/version banner (mbedTLS, wolfSSL, etc.) was found, so which stack backs these
strings is **unknown** (see `03-architecture.md`). No certificate, key or credential bytes are
reported here by kind/offset/SHA-256 because none were specifically located and extracted as a
discrete blob in this pass — the high-entropy byte runs noted in `01-container.md`'s source data
(`evidence/application/000-inspect_byte_entropy.json`: two "high" runs at file offsets
`0x68800`(428032)+1024 and `0x6bc00`(441344)+3072 within the application section) are the only
candidate locations for embedded key/certificate material flagged by entropy, and are **not**
further identified here — treat as unknown, not as a confirmed secret, until someone extracts and
hashes that exact byte range.

## Open questions

- Identity of the TLS library.
- Whether the two high-entropy runs in the application section are a certificate, a key, packed
  code, or something else (not dereferenced to a specific data structure in this pass).
- What exactly "rootca only CA" gates (hostname check bypass? single fixed pinned root only?).
