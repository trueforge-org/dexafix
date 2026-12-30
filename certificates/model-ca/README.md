# Model CAs

The trust anchor that is built into the stock firmware of a scale or a Sleep mat. The device checks the certificate of Withings' server against it. Each is a self-signed Ed25519 certificate with `CA:TRUE`, one for each model.

It is a public certificate: no firmware image holds the private key of a CA.

## Inventory

Each folder holds the certificate as raw DER (`.der`, the bytes from the image), PEM (`.pem`) and an `openssl` decode (`.txt`). The size and SHA-256 are those of the `.der` file. Subject and issuer are the same.

| File | Subject and issuer | Serial | Valid (UTC) | Device | Where it comes from | Analysis | Bytes | SHA-256 of the DER |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| [`wbs04/model-ca-wbs04`](wbs04/) | `CN=WBS04` | 6 | 2020-03-24 .. 2120-03-23 | Body Cardio (WBS04) | firmware 2231, application offset `0x874f7` | [TLS](../../docs/research/firmware-analysis/wbs04/2231/06-tls.md) | 230 | `b3b4787d36d1baafcf58c3878a1d375e843fbe2869965b812d98ba53395c8027` |
| [`wbs05/model-ca-wbs05`](wbs05/) | `CN=WBS05` | 5 | 2020-03-24 .. 2120-03-23 | Body+ (WBS05) | firmware 1651, application offset `0x7a285` | [TLS](../../docs/research/firmware-analysis/wbs05/1651/08-tls.md) | 230 | `72887ab99a4f27c7dacc57d1a76431c3ddf74530d4e859e3de2d4890164c1f48` |
| [`wbs05s/model-ca-wbs05s`](wbs05s/) | `CN=WBS05s` | 13 | 2021-12-06 .. 2121-12-05 | Body+ (WBS05S) | firmware 171, application offset `0x74f91` | [TLS](../../docs/research/firmware-analysis/wbs05s/171/09-tls.md) | 232 | `9e2a7c2d5bed2995a2be90896fce0bdc28da2e7046ff9058f071409b510260d0` |
| [`wbs06/model-ca-wbs06`](wbs06/) | `CN=WBS06` | 7 | 2019-10-24 .. 2119-10-23 | Body (WBS06) | firmware 1181, application offset `0x74cbc` | [TLS](../../docs/research/firmware-analysis/wbs06/1181/06-tls.md) | 230 | `4afc214c08f0c4da5494d1f47637a3ca7688522123c4be252bc5713a9a139e91` |
| [`wbs08/model-ca-wbs08`](wbs08/) | `CN=WBS08` | 10 | 2021-02-16 .. 2121-02-15 | Body Scan (WBS08) | firmware 3201, application offset `0xc84ba` | [TLS](../../docs/research/firmware-analysis/wbs08/3201/09-tls.md) | 230 | `03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6` |
| [`wbs13/model-ca-wbs13`](wbs13/) | `CN=WBS13` | 16 | 2022-11-03 .. 2122-11-02 | Body Smart (WBS13) | firmware 1311, application offset `0xa1bf7` | [TLS](../../docs/research/firmware-analysis/wbs13/1311/09-tls.md) | 230 | `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab` |
| [`wsm02/model-ca-wsm02`](wsm02/) | `CN=WSM02` | 63 | 2019-10-24 .. 2119-10-23 | Sleep / Sleep Analyzer mat (WSM02) | firmware 6201, application offset `0x78e71` | [TLS](../../docs/research/firmware-analysis/wsm02/6201/06-tls.md) | 230 | `269c8c23b23d3cb8dd6c84bf3773b8eb6f221e43ece04dab8b99fa2f1e01b978` |
| [`wup01/model-ca-wup01`](wup01/) | `CN=WUP01` | 100 | 2019-10-25 .. 2119-10-24 | Sleep / Sleep Analyzer mat (WSM02) | firmware 6201, application offset `0x6a93c` | [TLS](../../docs/research/firmware-analysis/wsm02/6201/06-tls.md) | 230 | `5de8f0b3c352588beb5f563931649269beb9547e75b6a09bbda49b74e1c37687` |

## Notes

- All were carved from the raw application section of the stock image, where they are stored as plain DER.
- The Sleep mat's image holds two CAs, `CN=WSM02` and `CN=WUP01`. The folder `wup01` is named after its certificate, not after a device we have firmware of.
- `CN=WBS08` issued both the [client certificate of a scale](../device-client/README.md) and the [certificate of `wbs08-ws.withings.net`](../server/README.md); `openssl verify` accepts both.
