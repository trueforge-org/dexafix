# Extracted certificates — Body Scan (WBS08) firmware 3201

Trust anchor carved from the raw application section of this image. It is a
self-signed Ed25519
`CA:TRUE` certificate stored as plaintext DER, the compiled-in root the stock
TLS stack checks the
server chain against. Provided as raw DER (`.der`), PEM (`.pem`) and an
`openssl` decode (`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs08.{der,pem,txt}` | model CA | Ed25519 | application offset `0xc84ba` | CN=WBS08 (self-signed) | 2021-02-16 .. 2121-02-15 | 230 | `03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6` |

## Notes

- The model CA is described in [`../09-tls.md`](../09-tls.md); the SHA-256 here
  matches that record.
  It was recomputed over the carved DER and the certificate was decoded with
  `openssl x509`.
- It is a `CA:TRUE` trust anchor for verifying Withings' server chain, serial
  10, not a client
  credential. The per-device TLS **client** certificate and key are not in the
  public image: they
  live in the scale's DBLIB items; see
  [extracting the client identity](../12-client-identity-extraction.md).
- No private key was found in this image. The structure matches the WBS13 1311
  model CA exactly
  (a self-signed Ed25519 `CN=<model>` root), differing only in key, subject and
  validity dates.
