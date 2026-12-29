# Extracted certificates — Body Smart scale (WBS13) firmware 1311

Trust anchors carved from the raw application section of this image. Each
is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER,
the compiled-in root the stock TLS stack checks the server chain against.
Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode
(`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs13.{der,pem,txt}` | model CA | Ed25519 | application offset `0xa1bf7` | CN=WBS13 (self-signed) | 2022-11-03 .. 2122-11-02 | 230 | cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab |

## Notes

- The WBS13 model CA is described in [`../09-tls.md`](../09-tls.md) ("The
  model CA"); the SHA-256 here matches that record.
- The model CA is a `CA:TRUE` trust anchor for verifying Withings' server
  chain, not a client credential. The per-device client certificate and
  key are in the scale's DBLIB items `0x12B` and `0x12C`; see
  [extracting the client identity](../12-client-identity-extraction.md).
