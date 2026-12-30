# Server certificates

Certificates of Withings' own servers. The camera and the clock carry a copy in their firmware and accept only that one (pinning). The one for the Body Scan was captured from the live server.

## Inventory

| File | Subject | Issuer | Key | Valid (UTC) | Where it comes from | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| [`xmpp.withings.net.pem`](xmpp.withings.net/xmpp.withings.net.pem) | `CN=xmpp.withings.net` | self-signed | RSA 2048 | 2014-11-13 .. 2019-11-12 (expired) | `/etc/ssl/certs/xmpp.withings.net.pem` in [WBP02 168](../../docs/research/firmware-analysis/wbp02/168/05-networking.md) (Home camera) and [WSD01 905](../../docs/research/firmware-analysis/wsd01/905/README.md) (Aura clock), the same file | 1505 | `ff4976d9f2ff2a58c70ec6acfee71c0a65cf519a078b75b064ff36e2998ea205` |
| [`xmpp.corp.withings.net.pem`](xmpp.corp.withings.net/xmpp.corp.withings.net.pem) | `CN=xmpp.corp.withings.com` | self-signed | RSA 2048 | 2015-01-27 .. 2016-01-27 (expired) | `/etc/ssl/certs/xmpp.corp.withings.net.pem` in [WSD01 905](../../docs/research/firmware-analysis/wsd01/905/README.md) | 1521 | `e53324eaeeab732691996c3d6999ed4e62f276a666fc69e31ae6ddd71f699ee1` |
| [`wbs08-ws.withings.net.pem`](wbs08-ws.withings.net/wbs08-ws.withings.net.pem) | `CN=wbs08-ws.withings.net` | `CN=WBS08`, the [model CA](../model-ca/README.md) | Ed25519 | 2022-05-11 .. 2027-05-10 | taken out of the captured handshake below | 639 | `38faa10b879c5e7992fa0a87cff5a0defb584ed13fbdcb2ba3dbe841751d322e` |
| [`wbs08-chain.txt`](wbs08-ws.withings.net/wbs08-chain.txt) | the handshake as captured | | | | `openssl s_client` output of a connection to `wbs08-ws.withings.net` | 1895 | `a19a11a40d541d5d6ceaa44f44b0ee103a915fb0fbb462f93797fdcfc3294980` |

Each certificate has an `openssl` decode beside it, `<name>.pem.txt`.

## Notes

- The file name `xmpp.corp.withings.net.pem` ends in `.net` as on the device, but the name in the certificate ends in `.com`.
- The certificate of `wbs08-ws.withings.net` also names `wbs08-bsws`, `wbs08-wsbeta`, `wbs08-bswsbeta` and `wbs08-fw`, all under `withings.net`.
