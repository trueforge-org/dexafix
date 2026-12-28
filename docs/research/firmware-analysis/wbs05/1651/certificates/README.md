# Extracted certificates — Body+ scale (WBS05) firmware 1651

Trust anchors carved from the raw application section of this image. Each
is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER,
the compiled-in root the stock TLS stack checks the server chain against.
Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode
(`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs05.{der,pem,txt}` | model CA | Ed25519 | application offset `0x7a285` | CN=WBS05 (self-signed) | 2020-03-24 .. 2120-03-23 | 230 | 72887ab99a4f27c7dacc57d1a76431c3ddf74530d4e859e3de2d4890164c1f48 |
