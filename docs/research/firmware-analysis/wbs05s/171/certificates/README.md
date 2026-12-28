# Extracted certificates — Body+ scale (WBS05S) firmware 171

Trust anchors carved from the raw application section of this image. Each is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER, the compiled-in root the stock TLS stack checks the server chain against. Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode (`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs05s.{der,pem,txt}` | model CA | Ed25519 | application offset `0x74f91` | CN=WBS05s (self-signed) | 2021-12-06 .. 2121-12-05 | 232 | 9e2a7c2d5bed2995a2be90896fce0bdc28da2e7046ff9058f071409b510260d0 |
