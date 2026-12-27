# 08 — TLS / X.509 stack

This is the most significant **difference from the v2231 baseline**. App addresses
= file offset + 0x4000; cipher/OID strings **observed**, negotiated behaviour
**inferred**.

## What is in v1751 (observed)

A classic **RSA/ECDSA X.509** TLS stack with an mbedTLS-style ciphersuite naming:

- Offered/supported ciphersuites (@app 0x7d8af–0x7d90c):
  - `TLS-RSA-WITH-AES-128-CBC-SHA256`
  - `TLS-RSA-WITH-AES-256-CBC-SHA256`
  - `TLS-RSA-WITH-AES-128-CBC-SHA`
  - `TLS-RSA-WITH-AES-256-CBC-SHA`
- A full X.509 signature-algorithm / OID table (@0x7d243–0x7d631):
  `rsaEncryption`, `md5WithRSAEncryption`, `sha-1/224/256/384/512WithRSAEncryption`,
  `ecdsa-with-SHA1/224/256/384/512`, digest OIDs `id-md5/sha1/sha224/256/384/512`,
  name OIDs `id-at-commonName / countryName / organizationName`.
- Verification hooks: `ERROR : Certificate invalid` (@0x75875), `ERROR :
  Certificate permissions invalid` (@0x75891), `verify` / `reverify` (@0x78b62).
- Key handling: `[WITHINGS] swap rsa keys` (@0x7bf8f), `pubkey=` (@0x78420),
  `[WSLIB] Cannot get server public key in DBLIB` (@0x7be8d), `[WSLIB] Load key
  failed`. The connect error code is `WSLIB_CURLE_SSL_CONNECT_ERROR` (@0x7bd11) —
  a **curl-style** error namespace.

**No Ed25519 / X25519 / curve-25519 string exists anywhere in the image**
(confirmed by exhaustive string search). The only elliptic references are the
ECDSA OID table entries.

## What it means (inferred)

- The v1751 server-authentication path is **RSA-based**: the scale fetches/holds
  the Withings **server public key** in DBLIB/external flash ("Cannot get server
  public key in DBLIB", "swap rsa keys", endpoint `v2/certificate`) rather than
  carrying a single compiled-in CA cert. The RSA/ECDSA OID table is consistent
  with parsing a conventional X.509 certificate.
- DexaFix's `docs/developer/31-stock-tls-verification.md` analysed WBS04 at
  **v2231** and found an **Ed25519-only** ClientHello verifying against a single
  compiled-in, self-issued Ed25519 **model CA** (~230-byte DER). **This v1751
  image has none of that** — so **Withings migrated WBS04's TLS from an RSA/ECDSA
  X.509 path (v1751) to the Ed25519 model-CA scheme (v2231)** at some point between
  these versions. This should be factored into any TLS-interoperability plan for
  older-firmware WBS04 units.

## Caveats / limits

- The X.509 OID/name table is a **library table**; its presence proves the parser
  *can* handle those algorithms, not which the server presents. The **ciphersuite**
  strings (`TLS-RSA-WITH-AES-*`) are the concrete offered suites and are the
  stronger evidence that the actual path is RSA + AES-CBC.
- The verifier's inner checks (hostname/SAN, validity dates, chain depth) were
  **not traced** (stripped, literal-pool string refs not retained) — **unknown**.
- Record-buffer sizes were **not measured** here (the v2231 doc found ~800-byte
  caps; not re-derived for v1751) — **unknown**.

## Key / certificate material

Per the brief, any key/cert is recorded as **kind + offset + SHA-256 only**. A DER
scan of `sections/application.bin` for ASN.1 `30 82` SEQUENCE headers found **5
coincidental matches, none a valid certificate** (declared lengths exceed the
section or are code bytes). **No embedded X.509 certificate, CA or private/public
key was found in the image.** The server public key appears to be provisioned at
runtime into DBLIB/external flash (not present in this static image), so there is
nothing to hash. (observed absence.)
