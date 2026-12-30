# Device client identities

The certificate and private key with which one device identifies itself to Withings' server (TLS client authentication). They are different for each unit and are written to the device's own storage (DBLIB), so they are not in a firmware image.

The files under `wbs08/` are a per-device credential and are **kept locally, not in git** (see the root [`.gitignore`](../../.gitignore)); this README stays tracked as the record of what they are.

## Inventory

All files belong to one Body Scan (WBS08).

| File | What it is | Bytes | SHA-256 |
| --- | --- | --- | --- |
| [`wbs08/certificate.der`](wbs08/certificate.der) | client certificate, the bytes from the device | 268 | `f918e946c8b41c96d03fc483e7381fc777ba39dc85b52446b830f18f86f2e00d` |
| [`wbs08/certificate.pem`](wbs08/certificate.pem) | the same certificate as PEM | 420 | `c9ff88535c10a1e873c367e13481977cc7723018551d324ffcd29b23daaf621f` |
| [`wbs08/certificate.txt`](wbs08/certificate.txt) | `openssl` decode of it | 1116 | `2b1b0b89287908670f8eb8791ba8bffad13fc38f8bcd6e6db7078193dcbc1480` |
| [`wbs08/private_key.pem`](wbs08/private_key.pem) | Ed25519 private key of the certificate | 119 | `b67b34a2b2c814cde55cc2967f5f7e4543b79f0605e122e08d04e4120d06ab20` |

| Certificate | Value |
| --- | --- |
| Subject | `CN=a4:7e:fa:43:d8:2c` (the MAC address of the scale) |
| Issuer | `CN=WBS08`, the WBS08 model CA embedded in the stock firmware (its file was removed from the repository; see [`certificates/README.md`](../README.md)) |
| Key | Ed25519, `CA:FALSE` |
| Valid (UTC) | 2025-03-21 .. 2121-02-15 |

## Where it comes from

- **Certificate:** DBLIB item 299 (`0x12B`) of the scale: a two-byte little-endian length, then the DER. [`extract.py`](../../docs/research/firmware-analysis/wbs08/tools/extract.py) reads it from a text dump of the items.
- **Private key:** DBLIB item 300 (`0x12C`) of the same dump: 64 bytes, of which the private key is the last 32 as dumped, after the public key.
- The dump itself is not in the repository. The [Bluetooth debug dump](../../docs/research/firmware-analysis/wbs08/bluetooth-debug-dump.md) is another capture, and holds neither item.

The pair was used to ask Withings for the [WBS08 firmware](../../docs/research/firmware-analysis/wbs08/firmware-offer.md). See also the notes on the client identity of the [WBS08](../../docs/research/firmware-analysis/wbs08/3201/12-client-identity-extraction.md) and the [WBS13](../../docs/research/firmware-analysis/wbs13/1311/12-client-identity-extraction.md).
