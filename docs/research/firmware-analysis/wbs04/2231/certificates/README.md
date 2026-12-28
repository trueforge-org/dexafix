# Extracted certificates — Body Cardio scale (WBS04) firmware 2231

Trust anchors carved from the raw application section of this image. Each
is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER,
the compiled-in root the stock TLS stack checks the server chain against.
Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode
(`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wbs04.{der,pem,txt}` | model CA | Ed25519 | application offset `0x874f7` | CN=WBS04 (self-signed) | 2020-03-24 .. 2120-03-23 | 230 | b3b4787d36d1baafcf58c3878a1d375e843fbe2869965b812d98ba53395c8027 |
