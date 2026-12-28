# Extracted certificates — Withings Home camera (WBP02) firmware 168

Certificate and public-key files copied verbatim from the extracted root
filesystem (`extracted/ubi/…`). No private keys are present in the image.

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `pubkey.pem` | public key | RSA 1024 | `etc/pubkey.pem` | (firmware-signing public key) | — | 272 | 16b1c77e89d46a47827a8ff73ec0ef67f43ea27ab331797ea88145bc73543a7a |
| `xmpp.withings.net.pem` | server cert | RSA 2048 | `etc/ssl/certs/xmpp.withings.net.pem` | CN=xmpp.withings.net (self-signed) | 2014-11-13 .. 2019-11-12 | 1505 | ff4976d9f2ff2a58c70ec6acfee71c0a65cf519a078b75b064ff36e2998ea205 |

## Notes

- Each single server/CA certificate has a sibling `<name>.pem.txt`
  `openssl` decode.
