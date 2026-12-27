# Storage / flash layout — "DbLib"

Status: **inferred from strings**; same coverage caveat as `04` — none of
the quoted strings' call sites are in the decompiled function set.

## What it is

The `application` section implements an in-house flash-backed key/value
store the strings call **DbLib** (and, in log lines, "DBLIB"). It is
dual-bank with a redundant default bank, used for both small device-identity
items and (per the bootloader's own erase-options string) at least one
cryptographic item:

- `"DbLib_init already done"` (`0x80691ca`)
- `"[INITDBLIB] default bank valid"` / `"default bank invalid"` /
  `"bank1 valid"` / `"bank1 dirty"` / `"bank1 invalid"` / `"bank2 valid"` /
  `"bank2 dirty"` / `"bank2 invalid"` (`0x80691e2`–`0x806929c`)
- Recovery logic that can copy one bank onto another:
  `"[INITDBLIB] Copying Bank2 on Bank1"` (`0x80692f0`),
  `"[INITDBLIB] Emptying Bank1"` (`0x8069313`),
  `"[DBLIB] Recover ROM from Bank%d\n"` (`0x8069163`),
  `"[DBLIB] Recover error %d\n"` (`0x8069184`),
  `"[DBLIB] Recover OK"` (`0x80691b7`),
  `"[INITDBLIB] ROM recover failed"` / `"ROM recover OK"`
- Per-item integrity checks: `"[DBLIB] Element duplicate id : %d\n"`
  (`0x8069119`), `"[DBLIB] Element size mismatch id : %d\n"` (`0x806913c`),
  `"[DBLIB] Validation error"` (`0x806919e`)

This is **inferred** to be a classic "two banks + a default/golden bank"
wear-levelled or crash-safe key/value store: each item has a numeric id, a
fixed size, and the store can detect and repair a `dirty`/`invalid` bank by
recovering from the other, or from the golden "default bank".

## Items known by name (observed)

Only identified from strings, not from a schema dump:

- `DBLIB_IE_FACTORY_MODE` — `"[GUI] DBLIB_IE_FACTORY_MODE deleted "`
  (`0x806490c`); ties to the `factory_mode` shell command in
  `10-measurement-and-display.md`.
- `DBLIB_IE_MACADDRESS`, `DBLIB_IE_SECRET`, `DBLIB_IE_TLS_CLIENT_KEYS` — all
  three named together in **`application`**'s own `erase` shell-command help
  text, at `0x806d130`: `"erase\t\t\t: same as erase_all, but preserve these
  factory settings:\n\t\t\t  DBLIB_IE_MACADDRESS, DBLIB_IE_SECRET,
  DBLIB_IE_TLS_CLIENT_KEYS"` — i.e. a flash-management `erase` command
  exists that wipes application data but is designed to **not** destroy the
  device's MAC address, a device secret, and the TLS client key material.
  Per the rule against ever recording a secret's value: this task did not
  attempt to locate or hash these items' live storage offsets in this image
  (they are DbLib *item identifiers*, named by this help text, not bytes
  this task extracted) — their presence is **observed as named identifiers
  in a help string**, not as located key material.
- One high-entropy ~3 KiB blob was found in `application` at file offset
  `0x5d400`–`0x5dfff` (load address `0x8061400`–`0x80620FF`,
  3072 bytes, SHA-256
  `54e94db8d9afcb59134ffcd9d9a21f9ebbe61d9df1c44343c376d9c02289545a`), the
  only entropy-tool blocks above 7.5 bits/byte anywhere in the section
  (`evidence/application/000-inspect_byte_entropy.json`). Its content is a
  repeating-byte-pair pattern, not uniformly random — **inferred** more
  consistent with a compressed table or bitmap resource (it sits just below
  the `[SCREEN]`-string cluster at `0x8064xxx`, so a display icon/bitmap
  table is plausible) than with key material, but this is **unconfirmed**;
  recorded here by offset and hash only, per the rule, regardless.

## Relationship to the firmware-update "FWBLK" table

The bootloader's own "ext. table" / "FWBLK" bookkeeping (see
`04-boot-and-firmware-update.md`) is a **separate** structure on the
external flash chip, tracking staged firmware blocks — it is not the same
thing as DbLib, which lives in `application`'s own flash region and holds
device/factory settings, not firmware images. **Unknown**: whether the two
share the same physical flash chip/region or are on genuinely distinct
storage.

## Open questions

- *Unknown*: DbLib's on-flash binary layout (header format, bank size,
  item table format) — no function covering it was decompiled.
- *Unknown*: the exact meaning and format of the high-entropy 3 KiB blob at
  `0x8061400`.
- *Unknown*: whether `DBLIB_IE_SECRET` and `DBLIB_IE_TLS_CLIENT_KEYS` are
  one item each or small families of items (the bootloader string lists
  them as three names, giving no cardinality beyond that).
