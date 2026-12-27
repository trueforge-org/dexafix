# 05 — Storage, DBLIB and credentials (WBS13 stock 1311)

Addresses are application VAs (base `0x08008000`).

## DBLIB — the key/value item store

The firmware keeps its persistent settings and secrets in a tagged item store
called **DBLIB** (`[DBLIB]`, `[INITDBLIB]`), read and written through a getter
`FUN_0807127E(item_id, buf, len)` seen across the code. Observed item names and
numeric ids:

- `DBLIB_IE_MACADDRESS`, `DBLIB_IE_SECRET`, `DBLIB_IE_TLS_CLIENT_KEYS` (string
  `DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET, DBLIB_IE_TLS_CLIENT_KEYS`).
- `FIRMWARE_VERSION` (string `No IE FIRMWARE_VERSION (try to erase)`).
- Item **`0xD1` (209)** — an owner/host-override flag, read by the host getter
  `FUN_080459CC` (`FUN_0807127E(0xd1, &flag, 1)`); when it reads `1` the scale
  uses a configured host instead of the default `ws.withings.net` (see
  `08-cloud-protocol.md`). (**Observed** call; the flag's exact semantics are
  **inferred** from the surrounding host-building code.)
- TLS client identity items **`0x12B`/`0x12C`** per
  `docs/developer/31-stock-tls-verification.md` (the Ed25519 factory client cert
  + key); the firmware logs `Client certif available` / `Client certif not
  provisioned` and `ptls_init_ed25519_client_certificate_dynamic` when loading
  them (see `09-tls.md`).

Storage is organised in **two banks** with validity + "gold" (recovery) flags
(`[INITDBLIB] bank1 valid/invalid`, `default bank valid/invalid`), matching the
dual-bank firmware scheme (`04-boot-and-firmware-update.md`).

## Flash cache / CFS (reading buffer)

A flash-backed cache/filesystem buffers readings and state between syncs:
`[FLASH CACHE] Post Update`, `[FLASH_CACHE_TEST] Invalid params/ id pr type`,
`[CFS][WARN] Corrupted el blk=%lu off=%lu (skipping)`, `[CFS][WARN] Post update
erase needed`, `[SCALE] Flash cache erased, invalidate last update ts`,
`[TIME] Time is invalid`. Readings taken offline are stored here and batch-sent
later (`suizei offline …`, see `10-…` and the `batchstore` path in `08-…`).

## External flash

A separate **external (SPI) flash** stages firmware images for the bootloader
(`Can't open ext. flash`, see `04-…`). The WBS13 discovery notes record two
application banks at external-flash offsets `0x18000` and `0x1F4000`
(`docs/developer/23-yow-firmware-discovery.md` §2); not independently confirmed
here (no UART dump), marked **inferred from the project docs**.

## Credentials present in the image

Per the task rules, only kind / location / a SHA-256 of the bytes is recorded —
never the value, and no procedure to extract a live device's secret. The scale's
own per-device secret and factory TLS client key are **not** in this public CDN
image; they live in DBLIB on the device (`DBLIB_IE_SECRET`,
`DBLIB_IE_TLS_CLIENT_KEYS`).

| Kind | Location (section offset / VA) | Size | SHA-256 of bytes |
| --- | --- | --- | --- |
| Compiled-in TLS trust anchor: self-signed Ed25519 **model CA** (`CN=WBS13`, `CA:TRUE`), DER | section off `0xA1BF7` / VA `0x080A9BF7` | 230 B | `cda443d1c928135dccb8c98b0e486dc07111f3d7b050b5b00a6d233316605eab` |

The CA is referenced by a `{pointer,length}` pair at VA `0x08083598` =
`{0x080A9BF7, 230}` (read by the verifier `FUN_080285FC`, see `09-tls.md`). Its
DER begins `30 81 …` (SEQUENCE, long form) — a well-formed certificate, stored
in plaintext (not in the high-entropy runs). Two small high-entropy blobs in the
application (section offsets `0x72400` = 1 KiB and `0x788C0` = 4 KiB) are packed
or encrypted tables of **unknown** content; they are not the CA and were not
identified as keys.
