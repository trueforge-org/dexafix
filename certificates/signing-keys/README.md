# Signing keys

Public keys with which a device checks that a firmware image or a USB file was signed by Withings. They are bare RSA public keys, not certificates, so they have no subject, issuer or dates. The private keys are not on the devices.

## Inventory

| File | Key | Checks | Where it comes from | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- |
| [`wbp02/pubkey.pem`](wbp02/pubkey.pem) | RSA 1024 | firmware images | `/etc/pubkey.pem` in Home camera WBP02 [168](../../docs/research/firmware-analysis/wbp02/168/06-update.md) | 272 | `16b1c77e89d46a47827a8ff73ec0ef67f43ea27ab331797ea88145bc73543a7a` |
| [`wsd01/pubkey.pem`](wsd01/pubkey.pem) | RSA 1024 | firmware images | `/etc/pubkey.pem` in Aura clock WSD01 [607](../../docs/research/firmware-analysis/wsd01/607/README.md), [905](../../docs/research/firmware-analysis/wsd01/905/README.md), [1008](../../docs/research/firmware-analysis/wsd01/1008/README.md), [1206](../../docs/research/firmware-analysis/wsd01/1206/README.md), the same file | 272 | `b569751dec1e2be629a31f10ca5c877b1158bc6a9db124e37feaedc6980b90d5` |
| [`wsd01/usb_hd_hotplug.pub.pem`](wsd01/usb_hd_hotplug.pub.pem) | RSA 4096 | what is run from a USB drive | `/etc/usb_hd_hotplug.pub.pem` in Aura clock WSD01 [905](../../docs/research/firmware-analysis/wsd01/905/README.md), [1008](../../docs/research/firmware-analysis/wsd01/1008/README.md), [1206](../../docs/research/firmware-analysis/wsd01/1206/README.md), the same file | 800 | `c554054513f3b4c2b5d0780e49e2c4365f1f2dcb1fbeac7c745b7b5c03a50d72` |

The camera and the clock have different firmware keys. Firmware 607 of the clock has no USB key.
