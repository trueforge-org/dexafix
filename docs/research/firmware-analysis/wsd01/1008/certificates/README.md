# Extracted certificates — Aura Connected Alarm Clock (WSD01) firmware 1008

Certificate and public-key files copied verbatim from the extracted root
filesystem (`extracted/rootfs/…`). No private keys are present in the
image.

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `pubkey.pem` | public key | RSA 1024 | `etc/pubkey.pem` | (firmware-signing public key) | — | 272 | b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5 |
| `usb_hd_hotplug.pub.pem` | public key | RSA 4096 | `etc/usb_hd_hotplug.pub.pem` | (USB hot-plug image-signing public key) | — | 800 | c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72 |
| `cert.pem` | CA bundle | — | `usr/etc/ssl/cert.pem` | 49 public-CA roots | — | 230001 | bb5ee12db1845347a7cbe4157410d13c68c26332b3984bf9b69f2d59ec4932fa |

## Notes

- `cert.pem` is the device's generic public-CA trust store (standard
  third-party roots), copied unmodified; it is not Withings-issued.
