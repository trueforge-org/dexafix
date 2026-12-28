# Extracted certificates — Aura Connected Alarm Clock (WSD01) firmware 1206

Certificate and public-key files copied verbatim from the extracted root
filesystem (`extracted/ubi/…`). No private keys are present in the image.

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `pubkey.pem` | public key | RSA 1024 | `etc/pubkey.pem` | (firmware-signing public key) | — | 272 | b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5 |
| `usb_hd_hotplug.pub.pem` | public key | RSA 4096 | `etc/usb_hd_hotplug.pub.pem` | (USB hot-plug image-signing public key) | — | 800 | c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72 |
| `cert.pem` | CA bundle | — | `usr/etc/ssl/cert.pem` | 77 public-CA roots | — | 196928 | 74063ca94767753c84e736afec633302e6d37aed20b2163229fcec417c41fa80 |

## Notes

- `cert.pem` is the device's generic public-CA trust store (standard
  third-party roots), copied unmodified; it is not Withings-issued.
