# Public CAs

Root certificates of public certificate authorities that Withings ships on the Aura clock (WSD01). They were not issued by Withings; the files are unmodified copies of what is on the device.

## Inventory

| File | Contents | Valid (UTC) | Where it comes from | Bytes | SHA-256 |
| --- | --- | --- | --- | --- | --- |
| [`UTN-USERFirst-Hardware.pem`](utn-userfirst-hardware/UTN-USERFirst-Hardware.pem) | one root, `CN=UTN-USERFirst-Hardware` (The USERTRUST Network), self-signed, RSA 2048 | 1999-07-09 .. 2019-07-09 (expired) | `/etc/ssl/certs/UTN-USERFirst-Hardware.pem` in [WSD01 905](../../docs/research/firmware-analysis/wsd01/905/README.md) | 1632 | `12ab8bbfa497f4af3ade3c16da04eec107feb3551e5f73a93e71808672b6e50c` |
| [`wsd01-905-1008/cert.pem`](wsd01-905-1008/cert.pem) | bundle of 49 roots | differs | `/usr/etc/ssl/cert.pem` in [WSD01 905](../../docs/research/firmware-analysis/wsd01/905/README.md) and [WSD01 1008](../../docs/research/firmware-analysis/wsd01/1008/README.md), the same file | 230001 | `bb5ee12db1845347a7cbe4157410d13c68c26332b3984bf9b69f2d59ec4932fa` |
| [`wsd01-1206/cert.pem`](wsd01-1206/cert.pem) | bundle of 77 roots (OpenBSD's `cert.pem`) | differs | `/usr/etc/ssl/cert.pem` in [WSD01 1206](../../docs/research/firmware-analysis/wsd01/1206/README.md) | 196928 | `74063ca94767753c84e736afec633302e6d37aed20b2163229fcec417c41fa80` |

`UTN-USERFirst-Hardware.pem.txt` is an `openssl` decode of the first.
