# Withings device certificates

Certificates and keys that were recovered from Withings firmware images and devices, sorted by type. They are Withings' material, kept for the [firmware research](../docs/research/firmware-analysis/README.md). DexaFix itself uses none of them and protects nothing with them.

| Folder | Type | What it is for |
| --- | --- | --- |
| [`model-ca/`](model-ca/README.md) | CA built into the firmware, one for each model | the device checks Withings' server with it |
| [`device-client/`](device-client/README.md) | certificate and private key of one device | the device identifies itself to Withings' server |
| [`server/`](server/README.md) | certificates of Withings' servers | the server identifies itself; some devices pin them |
| [`public-ca/`](public-ca/README.md) | roots of public CAs | the Aura clock checks public servers with them |
| [`signing-keys/`](signing-keys/README.md) | public keys, not certificates | the device checks the signature of firmware and USB files |

The README of each folder lists every file with its details, its SHA-256 and where it comes from.

## By device

| Device | Firmware | What there is |
| --- | --- | --- |
| Body Cardio (WBS04) | 2231 | [model CA](model-ca/README.md) |
| Body+ (WBS05) | 1651 | [model CA](model-ca/README.md) |
| Body+ (WBS05S) | 171 | [model CA](model-ca/README.md) |
| Body (WBS06) | 1181 | [model CA](model-ca/README.md) |
| Body Scan (WBS08) | 3201 | [model CA](model-ca/README.md) |
| Body Scan (WBS08) | not from an image | [client identity of one scale](device-client/README.md), [certificate of its server](server/README.md) |
| Body Smart (WBS13) | 1311 | [model CA](model-ca/README.md) |
| Sleep mat (WSM02) | 6201 | [two model CAs](model-ca/README.md), `WSM02` and `WUP01` |
| Home camera (WBP02) | 168 | [server certificate](server/README.md), [signing key](signing-keys/README.md) |
| Aura clock (WSD01) | 607 | [signing key](signing-keys/README.md) |
| Aura clock (WSD01) | 905 | [server certificates](server/README.md), [public CAs](public-ca/README.md), [signing keys](signing-keys/README.md) |
| Aura clock (WSD01) | 1008, 1206 | [public CAs](public-ca/README.md), [signing keys](signing-keys/README.md) |

## Adding a file

- Put it in the folder of its type, in a subfolder named after the model or the host. Keep the name it has on the device.
- Store a file that several devices share once, and list every device and firmware version in the README.
- Add a row with where it comes from: the firmware version with the offset or path, or how it was captured.

To look at a file, use `openssl x509 -in <file> -noout -text`, or `openssl pkey -pubin -in <file> -noout -text` for a signing key.
