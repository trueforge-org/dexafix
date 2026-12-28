# TLS and binary tables

## What the application contains

The application names a dynamic Ed25519 client-certificate initializer at
`0x6e87e`, uses the `ptls_` naming convention and includes both TLS 1.3
CertificateVerify context labels. Together these point to picotls or a
related implementation. Certificate request delimiters, X.509 algorithm
names and verification diagnostics show support for certificate handling.
They do not establish how a particular mat obtained its certificate.

The service-redirect path has separate certificate-verification
diagnostics: `[verify_cert] redir CA`, `[verify_cert] origin CA` and
`[verify_cert] rootca only CA`. The session JSON parser also decodes a
`ca` field into at most 280 bytes and logs `"Redirect: invalid/too big
rootca"` on failure (see [network protocol](05-network-protocol.md#service-host-and-redirect-setting)).
These strings show that a redirected connection and the origin
connection can use different CA modes; they do not establish the
certificate type, chain, hostname checks or trust store used by a live
6201.

The image contains both [cloud client](05-network-protocol.md) and
[BLE WPPS](07-ble-setup.md) code. A WPPS handshake success diagnostic is at
`0x6e5b4`. The strings alone do not identify the negotiated TLS version,
client identity, trust policy or whether the two transports share a context.
No device session was observed.

## What the four entropy windows cover

The REA scan measured fixed windows, not object boundaries. These offsets
are **relative to the application section**, before adding `0x4000`.
The earlier suggestion that these were four possible credentials is not
supported by their contents and references.

| Offset | Window | Identification |
| --- | ---: | --- |
| `0x58000` | 1,024 B | End of Thumb code and literals, then the first 576 bytes of the SHA-512 round table. All 80 little-endian 64-bit constants match at `0x581c0`, extending beyond this window. |
| `0x5a400` | 4,096 B | Starts 224 bytes into four AES-style lookup tables at `0x5a320`, `0x5a720`, `0x5ab20`, `0x5af20`. Each contains 256 words. All three rotations agree for every word. The last 224 bytes of the window are outside the tables. |
| `0x5d000` | 1,024 B | Inside a 108 × 13 matrix of 16-bit coefficients at `0x5cdfa`. |
| `0x5e400` | 1,024 B | Inside an 88 × 12 matrix of 16-bit coefficients at `0x5e222`. |

The AES table references are in `0x32c6c`. The two matrices belong to
[the application's numeric pipeline](08-measurement-display-power.md),
not to a TLS classification based on entropy. These findings do not
classify every adjacent byte or constitute an inventory of credentials.
