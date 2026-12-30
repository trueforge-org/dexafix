# WBS13 1311 — Body Smart

The WBS13 is a Withings smart scale (Body Smart). This entry describes the
stock 1311 image; it is not a hardware test or a DexaFix support profile.

- File: `wbs13_1311_stock.bin`
- Image size: 1,213,984 bytes
- SHA-256: `e9a98ceb50f18b5dc2e439296b6133fec9f33ae5362785763da232b9e92b6217`
- Format: TLV container; application 1311, bootloader 2, wireless
  `0x010E0E01`, wifi version 0.
- Integrity: the header CRC and all four section CRCs match; the sections
  are contiguous and the file has no trailing bytes. DexaFix's parser
  classifies the image as `known_stock`.
- Build banner: `2025-07-08 14:25:11+02:00 on psiclet-P15v`.

## Findings

- [Cloud protocol](08-cloud-protocol.md): the HTTP(S) client uses a host
  string from DBLIB item 2. DBLIB item `0xD1` enables a rewrite of
  `ws.withings.net` to `ws.beta.withings.net`. `/once` (`action=get`)
  supplies a nonce; `/session action=new` sends `hashmethod=sha256` and a
  SHA-256 hex digest of `auth:secret:once`, using DBLIB item 1 for `auth`
  and item 3 for the secret. The request builder appends
  `appliver=...&appname=WBS13&apppfm=device`.
- [TLS](09-tls.md): picotls identifiers and TLS 1.3 labels, Ed25519-only
  scheme and verification, and one compiled-in self-signed `CN=WBS13`
  Ed25519 CA (230-byte DER at `0x080A9BF7`, SHA-256
  `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab`).
  The chain walker contains optional hostname/SAN matching, but the stock
  installer passes a null context, so the stock path compares no host
  name. Path-length constraints and a depth cap at 8 are enforced; no
  validity-date comparison was observed.
- [Measurement](10-measurement-body-composition.md): weight and MAX30009
  BioZ driver strings, two impedance frequencies, a `suizei` BIA console
  command and `FUN_0801361C`, which emits measure records with Withings
  type codes (weight, impedance magnitudes/phases, composition, BMR,
  metabolic age and status).
- [Boot and update](04-boot-and-firmware-update.md): the bootloader has
  CRC, version and FUS checks and external-flash staging strings. The
  application's chunked update stores an offered URL and 40-hex SHA-1,
  verifies the digest, and selects HTTP or TLS from the URL scheme.
- [Client identity](12-client-identity-extraction.md): DBLIB items `0x12B`
  and `0x12C` hold the per-device TLS client certificate (two-byte length,
  then DER) and key; not in the public image.
- [Storage](05-storage-and-flash.md): DBLIB items, two banks with
  valid/dirty/invalid flags, flash cache/CFS logs, and the only credential
  in the public image (the model CA). The two high-entropy windows are
  Thumb code and AES lookup tables, not key material.
- [Wi-Fi](06-wifi.md) and [Bluetooth/WPP](07-bluetooth-wpp.md): WICED,
  lwIP and `bcm43438_request` strings in the host code; the wifi section
  is byte-identical to WBS05S 171. One wifi function lacks pseudocode,
  but its local Thumb decode reaches a branch outside the image. The WPP
  dispatcher, command switch and handler functions are identified.
- [Memory](02-memory-and-boot.md), [architecture](03-architecture.md),
  [display/console](11-display-recognition-console-power.md),
  [function coverage](functions.md) and [strings](strings.md) cover the
  remaining inventory.

## Open questions

- The exact MCU part number and physical flash alias are not established
  from the image; the vector tables establish an ARM M-profile, while
  `armv8-m.main` is the REA decoder variant.
- Whether the X.509 parser or chain walker enforces notBefore/notAfter.
  No date comparison appears in the chain-walk helpers; the parser was
  not traced exhaustively.
- The format and internal version decomposition of the `wireless`
  section, which has no decompile directory.
- The complete mapping of every `WPP_*` name to a handler, and the exact
  protocol of the personalization/CSR code in the unindexed region around
  `0x08034A00` and `0x08035900`.
- Whether Withings currently offers firmware URLs over `http` or `https`
  and how it decides to offer an update; that is server-side behaviour.

## Scope and reproducibility

The [container map](01-container.md) accounts for every byte. Local
sections were compared with the corresponding slices of the stock file.
[Function coverage](functions.md) records the retained REA/Ghidra
exports: 4,636 pseudocode files matched their journal hashes. One Wi-Fi
function has body ranges in the journal but no pseudocode; a local Thumb
decode is recorded in [the Wi-Fi notes](06-wifi.md). No firmware was
executed and no device was contacted. For the local inventory procedure
and artifact policy, see
[stock firmware analysis](../../../../developer/32-firmware-analysis.md).

## Document set

`01-container.md`, `02-memory-and-boot.md`, `03-architecture.md`,
`04-boot-and-firmware-update.md`, `05-storage-and-flash.md`, `06-wifi.md`,
`07-bluetooth-wpp.md`, `08-cloud-protocol.md`, `09-tls.md`,
`10-measurement-body-composition.md`,
`11-display-recognition-console-power.md`,
`12-client-identity-extraction.md`, `functions.md`, `strings.md`.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
