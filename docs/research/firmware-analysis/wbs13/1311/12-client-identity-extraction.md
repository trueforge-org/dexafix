# Extracting the WBS13 client identity from DBLIB

The WBS13 presents a per-device Ed25519 client certificate and key to
`scalews.withings.net` when the server asks for one ([TLS](09-tls.md)).
Both are factory data stored in the device's DBLIB item store; they are
not in any public firmware image ([storage](05-storage-and-flash.md)).
This page records where the firmware reads them and how to recover them
from a real scale for DexaFix's lookup
([client certificate for a lookup](../../../../admin/12-yow-scales.md#yow-firmware-client-cert)).

Nothing here was tried on hardware. Only the static image was inspected.

## What the firmware reads

The initializer `FUN_08070F1A` (application offset `0x70F1A`) calls the
DBLIB getter `FUN_080298A0(item, buffer, maximum)` twice:

| DBLIB item | Hex | Buffer | Contents |
| --- | --- | ---: | --- |
| `299` | `0x12B` | `0x202` bytes | Two-byte **little-endian** certificate length (at most `0x200`), then the certificate bytes (X.509, almost certainly DER). |
| `300` | `0x12C` | `0x40` bytes | The Ed25519 private key, passed straight to picotls. No length prefix is read. An Ed25519 private key for picotls is a 32-byte seed. |

- The certificate item is read first. A failed read logs
  `Client certif not provisioned` and returns `0x207`; the key item is
  only read when the certificate was there. A scale may therefore hold
  no identity at all.
- The item ids are 16-bit values passed to `FUN_080298A0`, which is why
  the string `DBLIB_IE_TLS_CLIENT_KEYS` covers both items.
- The public model CA in [`certificates/model-ca/`](../../../../../certificates/model-ca/README.md) is a
  different thing: it is a `CA:TRUE` trust anchor the scale uses to
  verify **Withings'** server chain, has no private key, and is not a
  client identity.

## Reading the two items from a scale

The public image does not map the on-flash layout of the DBLIB item
store: there are two banks with validity and dirty markers, the record
encoding was not traced, and no console command to print an item was
found in the strings ([storage](05-storage-and-flash.md),
[display and console](11-display-recognition-console-power.md)). So a
flash dump of the device is needed, taken with whatever access the
hardware allows (a debug header, SWD, or a flash programmer).

1. Search the dump for the two-byte little-endian item id
   (`2b 01` for `0x12B`, `2c 01` for `0x12C`). A DBLIB record carries
   its id in the clear, so there are few candidates.
2. Check the candidate for `0x12B` as a certificate: the two bytes after
   the id are a little-endian length, and the certificate starts after
   them. Save those bytes and run `openssl x509 -inform der`; the
   subject, the public key and the certificate itself tell a real match
   from noise.
3. Check the candidate for `0x12C` as the key: the 32 bytes after the
   record header are the Ed25519 seed. Its public key must equal the
   public key in the certificate (`openssl pkey -pubout` against
   `openssl x509 -pubkey`). If the record holds 64 bytes, the first 32
   are the seed and the rest is the public key (RFC 8032's expanded
   form).
4. If the console shows `Client certif not provisioned` at boot, the
   scale holds no certificate and there is nothing to extract for it.

Whether Withings' server checks anything beyond the chain of the
presented certificate (a subject, a serial or a binding to the MAC) is
not known from the image.

## Turning the items into the PEM pair DexaFix asks for

`0x12B` with its two-byte length prefix saved as `item-0x12B.bin`:

```bash
L=$(od -An -tu2 --endian=little -N2 item-0x12B.bin | tr -d ' ')
dd if=item-0x12B.bin of=cert.der bs=1 skip=2 count="$L"
openssl x509 -inform der -in cert.der -out cert.pem
```

The 32-byte seed saved as `seed.bin`, wrapped in the PKCS#8 header of
RFC 8410 (`302e020100300506032b657004220420` followed by the seed):

```bash
(printf '\x30\x2e\x02\x01\x00\x30\x05\x06\x03\x2b\x65\x70\x04\x22\x04\x20'; cat seed.bin) > key.der
openssl pkey -inform der -in key.der -out key.pem
```

Check that they match and that the certificate is a leaf:

```bash
openssl pkey -in key.pem -pubout -out keypub.pem
openssl x509 -in cert.pem -pubkey -noout > certpub.pem
cmp keypub.pem certpub.pem
openssl x509 -in cert.pem -noout -subject -issuer -text | grep -E 'CA:|Public Key Algorithm'
```

These commands were run on a synthetic Ed25519 key and certificate of
the same shape, not on a real scale. Paste `cert.pem` and `key.pem` into
**Admin → Firmware**, on the model's row (**Add certificate**). The
server refuses a certificate authority and a key that does not match
the certificate, and keeps both encrypted at rest like every setting.

The pair belongs to one physical scale: keep a copy, do not commit it
(`docs/developer/32-firmware-analysis.md`: no credentials in the
catalog), and note that the same scale's certificate may be accepted by
Withings only for that scale.
