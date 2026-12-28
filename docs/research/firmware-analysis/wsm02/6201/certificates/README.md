# Extracted certificates — Sleep / Sleep Analyzer mat (WSM02) firmware 6201

Trust anchors carved from the raw application section of this image. Each
is a self-signed Ed25519 `CA:TRUE` certificate stored as plaintext DER,
the compiled-in root the stock TLS stack checks the server chain against.
Provided as raw DER (`.der`), PEM (`.pem`) and an `openssl` decode
(`.txt`).

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `model-ca-wup01.{der,pem,txt}` | model CA | Ed25519 | application offset `0x6a93c` | CN=WUP01 (self-signed) | 2019-10-25 .. 2119-10-24 | 230 | 5de8f0b3c352588beb5f563931649269beb9547e75b6a09bbda49b74e1c37687 |
| `model-ca-wsm02.{der,pem,txt}` | model CA | Ed25519 | application offset `0x78e71` | CN=WSM02 (self-signed) | 2019-10-24 .. 2119-10-23 | 230 | 269c8c23b23d3cb8dd6c84bf3773b8eb6f221e43ece04dab8b99fa2f1e01b978 |

## Notes

- Two compiled-in CAs are present: `CN=WUP01` and `CN=WSM02`. Both are
  Ed25519 self-signed roots in the same application section.
