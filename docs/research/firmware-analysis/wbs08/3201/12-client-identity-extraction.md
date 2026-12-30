# The WBS08 client identity in DBLIB

The WBS08's TLS **client** certificate and private key belong to one
physical scale. Both are stored in the device's DBLIB item store, not
in the public firmware image ([storage](05-storage-and-flash.md)). The
model CA embedded in the stock image serves a different purpose: it
lets the scale verify Withings' server chain ([TLS](09-tls.md)).

Offsets below are relative to the application section. The stock
image was inspected statically; no firmware was run.

## What the firmware reads

The application names `DBLIB_IE_TLS_CLIENT_KEYS` at `0xb3362`. Its
picotls initializer `FUN_0007F83C` ([function map](14-function-map.md))
identifies itself as
`ptls_init_ed25519_client_certificate_dynamic:` at `0xac6ad`:

| Application offset | Observed diagnostic |
| --- | --- |
| `0xac6f5` | `Client certif available` |
| `0xac71f` | `Client certif not provisioned` |

These are two cases the firmware can report, not evidence that every
scale is provisioned. The private key accompanying a certificate
would let the client prove possession of the corresponding key, but
the pair was not independently examined here; the item numbering,
lengths and record layout documented for WBS13 1311 were not
independently established for WBS08 3201.

## The public model CA

The only certificate identified in the stock image is the self-signed
Ed25519 model CA at `0xc84ba` (230 bytes of DER). Its issuer and subject
are both `CN=WBS08`, and the certificate has `CA:TRUE`. This is a trust
anchor for verifying the **server**, not a certificate presented to
identify a scale. The CA's private key is not in the stock image. See
[TLS](09-tls.md) for the certificate's metadata and the verification
diagnostics.

## Device capture and limits

Earlier notes refer to a device capture from a real unit, distinct
from the public 3201 image. That capture was not independently
reassessed here, and no credential material is reproduced in this
catalog. The stock image does not show whether a server checks a
binding between the presented certificate and a specific scale
identifier.
