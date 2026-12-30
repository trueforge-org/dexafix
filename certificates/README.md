# Withings device certificates

Certificates and keys that were recovered from Withings firmware images and devices, sorted by type. They are Withings' material, kept for the [firmware research](../docs/research/firmware-analysis/README.md). DexaFix itself uses none of them and protects nothing with them.

Only the material that is still useful for future work is kept:

| Folder | Type | What it is for | Used for | Kept |
| --- | --- | --- | --- | --- |
| [`device-client/`](device-client/README.md) | certificate and private key of one device | the device identifies itself to Withings' server | fetching that scale's firmware from Withings (`lookup`); the certificate is a per-device credential | locally, not in git (see [`.gitignore`](../.gitignore)) |
| [`signing-keys/`](signing-keys/README.md) | public keys, not certificates | the device checks the signature of firmware and USB files | verifying that a downloaded image is Withings-signed (public keys only: they cannot sign) | in git |

Removed, as they are public and need no keeping (no private key; not needed to fetch a firmware image):
the model CAs the firmware trusts to verify Withings' server, the certificates of Withings' own servers
(some devices pin them), and the public CA roots of the Aura clock. The research pages under
[`docs/research/firmware-analysis/`](../docs/research/firmware-analysis/README.md) still give their
details, and how to find them again in a firmware image or a handshake.

The README of each folder lists every file with its details, its SHA-256 and where it comes from.

## By device

| Device | Firmware | What there is |
| --- | --- | --- |
| Body Scan (WBS08) | not from an image | [client identity of one scale](device-client/README.md) (local, not in git) |
| Home camera (WBP02) | 168 | [signing key](signing-keys/README.md) |
| Aura clock (WSD01) | 607 to 1206 | [signing keys](signing-keys/README.md): the firmware key from 607, the USB key from 905 |

## Adding a file

- Put it in the folder of its type, in a subfolder named after the model or the host. Keep the name it has on the device.
- Store a file that several devices share once, and list every device and firmware version in the README.
- Add a row with where it comes from: the firmware version with the offset or path, or how it was captured.
- A private key or other per-device credential goes into `.gitignore` and is kept locally only.

To look at a file, use `openssl x509 -in <file> -noout -text`, or `openssl pkey -pubin -in <file> -noout -text` for a signing key.
