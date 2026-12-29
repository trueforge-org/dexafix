# Storage, DBLIB and credentials

Application addresses use base `0x08008000`.

## DBLIB item store

The firmware keeps persistent settings and secrets in a tagged item
store called DBLIB (`[DBLIB]`, `[INITDBLIB]`). Accessors observed in
code include `FUN_080298A0(item, buffer, length)`, which takes an item
id, buffer and maximum length and returns zero on success in the
checked call sites, and `FUN_0807127E`, a four-argument getter that
prepares a context with `FUN_08029160` and fetches through
`FUN_080291EC` (its argument roles were not determined). Strings name three
items: `DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS`
(at application offset `0x8D471`) and `No IE FIRMWARE_VERSION (try to
erase)`.

Observed item ids and uses:

| Item | Observed use |
| --- | --- |
| `1` | Read into an 18-byte buffer by `FUN_080165FC`; used as the `auth` field and hash material in `/session`, and in personalization code. The fallback string is `00:24:e4:00:00:00`. |
| `2` | Host name buffer read with a 64-byte limit by `FUN_080459CC`; `:80` is removed in place and item `0xD1` controls the beta rewrite ([cloud protocol](08-cloud-protocol.md)). |
| `3` | Read into a 17-byte buffer by `FUN_0806AF60`; zeroed on failure. It is the secret in the login hash `auth:secret:once` and is also used in personalization code. |
| `0xD1` (209) | One-byte flag read by `FUN_080459CC`; value 1 enables the `ws.beta.withings.net` rewrite. |
| `0x12B` / `0x12C` | TLS client certificate and key buffers loaded by the client-identity initializer `FUN_08070F1A` ([TLS](09-tls.md)); item format in [client identity](12-client-identity-extraction.md). |
| `0x58` | Two-byte value compared with the bootloader-version helper by `FUN_080166A0`; a change logs `New bootloader version = %d`. |

Storage uses two banks with validity and dirty markers:
`[INITDBLIB] default bank valid/invalid`, `bank1 valid/dirty/invalid`
and `bank2 valid/dirty/invalid`. The application update-stat strings
`fw_1_corrupted=...` / `fw_2_corrupted=...` carry `is_gold` and
version fields ([boot and update](04-boot-and-firmware-update.md)).
The exact flash layout is not mapped by this static image.

## Flash cache and CFS

Flash-backed cache/filesystem strings include `[FLASH CACHE] Post
Update`, `[FLASH_CACHE_TEST] Invalid params/ id pr type`, `[CFS][WARN]
Corrupted el blk=%lu off=%lu (skipping)`, `[CFS][WARN] Post update
erase needed`, `[CFS][WARN] Init force erase type=%hu`, `[SCALE] Flash
cache erased, invalidate last update ts` and `[TIME] Time is invalid`.
They show a flash-backed cache for readings/state; the exact record
format and batch flow were not traced.

## External flash

The bootloader stages firmware through external flash (`Can't open ext.
flash`). The project's discovery notes record WBS13 application banks
at external-flash offsets `0x18000` and `0x1F4000`
(`docs/developer/23-yow-firmware-discovery.md` §2); that layout is not
independently confirmed against a flash dump here.

## Credentials in the image

Only the kind, location, size and hash are recorded. The per-device
secret and the factory TLS client certificate/key are stored in DBLIB on
the device; they are not in this public image. The item format and how
to recover them are in [client identity](12-client-identity-extraction.md).

| Kind | Location (application offset / VA) | Size | SHA-256 |
| --- | --- | ---: | --- |
| Self-signed Ed25519 model CA (`CN=WBS13`, `CA:TRUE`), DER | `0xA1BF7` / `0x080A9BF7` | 230 B | `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab` |

The CA is referenced by the `{pointer, length}` pair at `0x08083598`
(`{0x080A9BF7, 230}`) and is parsed and checked by `FUN_080285FC`;
see [TLS](09-tls.md).

The two high-entropy windows in the application are not credentials:

- offset `0x72400`, 1 KiB: Thumb code overlapping functions
  `FUN_0807A39E` through `FUN_0807A5E8`.
- offset `0x788C0`, 4 KiB: part of four 1,024-byte AES lookup tables
  spanning `0x78820`–`0x79820` (and the start of the following pointer
  table). The tables are used by `FUN_0804A0D4`.

The compiled-in `[AES_CMAC] set aes key error !!` string is referenced
by `FUN_080287C4`, which initializes a 0x168-byte state and calls
`FUN_0804A0D4`; it is code for a keyed crypto helper, not a stored key.
