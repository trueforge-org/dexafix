# Extracted certificates — Aura Connected Alarm Clock (WSD01) firmware 905

Certificate and public-key files copied verbatim from the extracted root
filesystem (`extracted/ubi/…`). No private keys are present in the image.

## Files

| File | Kind | Key | Source in image | Subject | Validity (UTC) | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `pubkey.pem` | public key | RSA 1024 | `etc/pubkey.pem` | (firmware-signing public key) | — | 272 | b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5 |
| `usb_hd_hotplug.pub.pem` | public key | RSA 4096 | `etc/usb_hd_hotplug.pub.pem` | (USB hot-plug image-signing public key) | — | 800 | c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72 |
| `xmpp.withings.net.pem` | server cert | RSA 2048 | `etc/ssl/certs/xmpp.withings.net.pem` | CN=xmpp.withings.net (self-signed) | 2014-11-13 .. 2019-11-12 | 1505 | ff4976d9f2ff2a58c70ec6acfee71c0a65cf519a078b75b064ff36e2998ea205 |
| `xmpp.corp.withings.net.pem` | server cert | RSA 2048 | `etc/ssl/certs/xmpp.corp.withings.net.pem` | CN=xmpp.corp.withings.com (self-signed) | 2015-01-27 .. 2016-01-27 | 1521 | e53324eaeeab732691996c3d6999ed4e62f276a666fc69e31ae6ddd71f699ee1 |
| `UTN-USERFirst-Hardware.pem` | CA cert | RSA 2048 | `etc/ssl/certs/UTN-USERFirst-Hardware.pem` | CN=UTN-USERFirst-Hardware (USERTRUST root) | 1999-07-09 .. 2019-07-09 | 1632 | 12ab8bbfa497f4af3ade3c16da04eec107feb3551e5f73a93e71808672b6e50c |
| `cert.pem` | CA bundle | — | `usr/etc/ssl/cert.pem` | 49 public-CA roots | — | 230001 | bb5ee12db1845347a7cbe4157410d13c68c26332b3984bf9b69f2d59ec4932fa |

## Notes

- Each single server/CA certificate has a sibling `<name>.pem.txt`
  `openssl` decode.
- `cert.pem` is the device's generic public-CA trust store (standard
  third-party roots), copied unmodified; it is not Withings-issued.
