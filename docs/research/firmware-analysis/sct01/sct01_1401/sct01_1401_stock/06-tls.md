# TLS and certificate handling — `sct01_1401_stock`

Observed from application strings; library identity **unknown**.

## What is present (observed)

- A TLS handshake path: `handshake`, `ERROR : Certificate invalid`,
  `ERROR : Certificate permissions invalid`, `Bad authentication version`.
- A full x509/ASN.1 OID string table, implying certificate parsing and signature
  verification:
  - Signature algorithms: `md2/md4/md5WithRSAEncryption`,
    `sha1/sha224/sha256/sha384/sha512WithRSAEncryption` (observed subset),
    `ecdsa-with-SHA1/224/256/384/512`.
  - Digest OIDs: `id-sha1`, `id-sha224`, `id-sha256`, `id-sha384`, `id-sha512`.
- Symmetric primitives: `AES-128/192/256` in `CBC`, `CTR`, `ECB`.
- MFi/accessory certification: `Accessory_rf_certification`,
  `[IAP][ERROR] probleme d'envoi du certificat` (certificate send failure on the
  iAP link — a separate Apple MFi authentication certificate, not the TLS one).

## What verifies, and what is unknown

- The device **does** validate the server certificate: the `Certificate
  invalid` / `Certificate permissions invalid` error paths exist and the OID
  table shows chain/signature checking. **Observed** that verification code is
  present; the exact policy (pinned root, hostname check depth, allowed sig algs)
  was **not traced to a function** here — the host-name guard
  (`DNS response for wrong host name`, `HPE_INVALID_HOST`, `05-cloud-protocol.md`)
  is the only verification detail confirmed.
- The **TLS library is not identified**: no `mbedtls`/`wolfssl`/`openssl`/`axtls`
  banner string. The OID/cipher vocabulary is generic. **Unknown**.
- No embedded PEM certificate or private-key block was found by string scan
  (`BEGIN CERTIFICATE` / `BEGIN ... KEY` absent). Any trusted root would be stored
  in DER form; see the high-entropy regions in `strings.md` /
  `09-...`-style data note below.

## Keys / certificates / credentials (per brief — kind + offset + SHA-256 only)

No discrete, offset-bounded key or certificate blob was positively located, so
none is "the certificate". Two **unidentified high-entropy regions** in the
application section are recorded as candidates only (could be compressed display
assets, a DER trust store, or packed tables — **unknown**):

| Kind | Location (section offset / file offset) | Length | SHA-256 of bytes |
| --- | --- | --- | --- |
| unidentified high-entropy data | app `0x4e000` / file `0x4e084` | 1024 | `2cc46f12815a295f1df544c04160bad11df953704590556cd3ff88cebb7bbeaa` |
| unidentified high-entropy data | app `0x50c00` / file `0x50c84` | 7168 | `37aef1a85c782cebd81987c1fed831abb536feb5305049ec7c76837d01f81782` |

Source: `evidence/application/000-inspect_byte_entropy.json` (`file_entropy
7.2096`, three runs; the two "high" runs above sit just past the end of the code
at address `~0x52000`). **No secret value is reproduced here**, only these SHA-256
digests of the regions, and no device-extraction procedure is given.

## Unknowns

- TLS library and version; the exact certificate-verification policy and trust
  anchor.
- Identity/content of the two high-entropy regions (data vs. trust store).
- The iAP (MFi) authentication coprocessor/certificate details beyond the error
  string.
