# Subsystem: TLS setup and verification

**Observed** from `strings` on `sections/application.bin`; identical to `wbs04_2231_stock`'s TLS
string surface in content, confirming the same TLS client code is shared across models.

- `"TLS 1.3, client CertificateVerify"`, `"TLS 1.3, server CertificateVerify"`, `"Certificate
  Verify FAILURE"` — the device implements a **TLS 1.3** client that both sends and checks a
  CertificateVerify message, i.e. it does its own certificate-chain verification rather than
  trusting the transport blindly.
- `"[verify_cert] rootca only CA"` — a specific check/log line: the verifier recognises a
  "root CA only" trust mode (the device is pinned to trust only a root CA, not any intermediate,
  or it accepts a leaf-is-root-signed shortcut — the exact semantics were not traced to a
  function).
- `"-----BEGIN CERTIFICATE REQUEST-----"` — a PEM CSR template/boilerplate string exists in the
  image, implying the device can *generate* a certificate signing request (for device identity
  provisioning), not only verify a server certificate.
- `"[CHUNKED_UPDATE] malloc error when verifying"` ties certificate/signature verification into
  the chunked firmware-update receive path from `04-boot-and-update.md` — an updated firmware
  blob is itself verified (checksum and/or signature) as it streams in, in addition to the
  container's own CRCs.
- Certificate-field name strings are also present (`"TLS Web Server Authentication"`, `"TLS Web
  Client Authentication"`, `"ecdsa-with-SHA1"`, `"ECDSA with SHA1"`, `"ecdsa-with-SHA224"`, and
  `CLIENT_EARLY_TRAFFIC_SECRET`/`CLIENT_HANDSHAKE_TRAFFIC_SECRET`/`CLIENT_TRAFFIC_SECRET_0` TLS 1.3
  key-schedule label strings) — consistent with an embedded X.509/TLS library that at minimum
  parses OIDs and names TLS 1.3 traffic-secret derivation steps by their RFC 8446 label names.

No TLS library name/version banner (mbedTLS, wolfSSL, etc.) was found, so which stack backs these
strings is **unknown** (see `03-architecture.md`). No certificate, key or credential bytes are
reported here by kind/offset/SHA-256 because none were specifically located and extracted as a
discrete blob in this pass. `evidence/application/000-inspect_byte_entropy.json` flags exactly
**one** high-entropy 1024-byte-block run in the application section — file offset `387072`
(`0x5e800`), length `3072` bytes (`0x5e800`–`0x5f3ff`), classification `"high"` (entropy ≥ the
7.2-bits/byte threshold; whole-file entropy 7.1997) — this is the only candidate location for
embedded key/certificate/compressed material flagged by entropy in this section, and is **not**
further identified here: treat as unknown, not as a confirmed secret, until someone extracts and
hashes that exact byte range. (`wbs04_2231_stock` had two such runs at different offsets; this
image has one, at a different offset again — consistent with each build embedding its own
per-model/per-build data in that slot, not a fixed shared blob.)

## Open questions

- Identity of the TLS library.
- Whether the single high-entropy run in the application section (file offset `0x5e800`, length
  3072 bytes) is a certificate, a key, packed code, or something else — not dereferenced to a
  specific data structure in this pass.
- What exactly "rootca only CA" gates (hostname check bypass? single fixed pinned root only?).
