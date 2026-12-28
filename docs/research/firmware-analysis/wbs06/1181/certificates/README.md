# Extracted certificates — Body scale (WBS06) firmware 1181

Trust anchors carved from the raw application section of this image. Each
is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER,
the compiled-in root the stock TLS stack checks the server chain against.
Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode
(`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs06.{der,pem,txt}` | model CA | Ed25519 | application offset `0x74cbc` | CN=WBS06 (self-signed) | 2019-10-24 .. 2119-10-23 | 230 | 4afc214c08f0c4da5494d1f47637a3ca7688522123c4be252bc5713a9a139e91 |
