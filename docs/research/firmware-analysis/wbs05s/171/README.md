# `wbs05s_171_stock` — static analysis of a Withings Body+ (WBS05S) stock firmware image

Authorized static reverse-engineering, for the DexaFix interoperability
project, of a scale firmware image already in this repository's
`firmware-files/`. Static only: nothing from the image was executed, no
`.bin` was modified, and every string/text found inside the image was
treated as data, never as instructions (see `strings.md`'s closing note —
nothing of that shape was found anyway).

## Identity

| | |
| --- | --- |
| File | `firmware-files/wbs05s_171_stock.bin` |
| Size | 983,600 bytes (`0xF0230`) |
| SHA-256 | `70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a` |
| Container | tagged-section, magic `0x00600001` (see `01-container.md`) |
| DexaFix model | `WBS05S` |
| Application version | 171 |
| Bootloader version | 8 |
| DexaFix classification | **`known_stock`** — this file's SHA-256 is byte-identical to `pkg/yow/profile/firmware.go`'s pinned `pinWBS05S.Stock` image, itself sourced from `http://cdnfw.withings.net/wbs05s/wbs05s_171_jm1oTs.bin` |

Confirmed live against the real tool:

```console
$ go run ./tools/yowfirmware inspect --model WBS05S firmware-files/wbs05s_171_stock.bin
{
  "model": "WBS05S", "version": 171, "size": 983600,
  "sha256": "70cba1120995f65ff2d2efb7a7b2aae397b759632fd16ec666403a1de917df2a",
  "bootloader": 8, "classification": "known_stock"
}
```

## Summary

The container holds four payload sections plus a header and a trailing
hash, and every byte of the 983,600-byte file is accounted for
(`01-container.md`). Three sections are STM32 Cortex-M code for the main
MCU — **`bootloader`** (16 KiB, flash `0x8000000`), **`application`**
(469.5 KiB, flash `0x8004000`) — the third, **`wifi`** (427 KiB), turned
out on inspection to actually be the **Broadcom BCM43430A1** combo
Wi-Fi/radio chip's own internal firmware, carved into the container
alongside the MCU code rather than running on the MCU itself. The fourth
section, **`bluetooth`** (46.8 KiB), is a **Broadcom BCM43436S** Bluetooth
5.2 controller config/patch blob, not executable MCU code at all — exactly
the "data/radio blob" case the task brief anticipated, with no decompiled
function set.

The `application` section's strings paint a full picture of what this
scale does: it runs a WICED-style Wi-Fi host driver and an in-house
Bluetooth/BLE stack (each driving its respective radio-chip section above),
a hand-rolled HTTP client talking TLS 1.3 via **picotls** with a
dynamically-generated ed25519 client certificate (mutual TLS to Withings'
cloud), the Withings/owner cloud protocol itself (`/once` → `/session`
login, then `action=`-keyed query-string calls for enrolment, session
management, measurement upload, weather/forecast, and device-roster sync),
an in-house flash key/value store ("DbLib") that deliberately survives a
factory erase for the MAC address, a device secret and the TLS client
keys, on-device weight/bioimpedance measurement producing fat/muscle/bone/
water-mass figures, a screen/display state machine (still internally named
`wbs04_screen`, evidence this code is shared across Withings scale SKUs),
and a substantial UART developer console exposing GPIO, clock-trim,
battery, Wi-Fi and raw-HCI/Bluetooth test commands.

**The central Ghidra auto-analysis run did not reach the code that
implements most of this.** In all three ARM/Thumb sections, Ghidra's
function discovery covers only the lower portion of the address range —
`application` 0x8004630–0x805e100 of 0x8004000–0x8075a80 (~94 KiB tail
uncovered), `bootloader` 0x8000198–0x8002d08 of 0x8000000–0x8004000 (~5 KiB
tail uncovered), `wifi` 0x21d0–0x5efda of 0x0–0x6ad14 (~11 KiB tail
uncovered) — and essentially every subsystem string this report cites for
the Wi-Fi driver, Bluetooth/BLE, the cloud protocol, TLS, and the
display/measurement state machine sits in that uncovered tail. So every
claim in `04`–`11` about *behaviour* rests on strings and library-identity
evidence, cross-checked against DexaFix's own discovery notes where
possible, never on a traced call graph. See `02-memory-and-boot.md`
("Open questions — coverage gap") for the full detail and the
cross-check methodology.

## Coverage numbers

| Section | Functions decompiled | Decompile failures | Journal rows marked non-written (other than failures) |
| --- | --- | --- | --- |
| `application` | 2,416 | 0 confirmed | 1 unexamined row (not individually triaged) |
| `bootloader` | 136 | 0 | 7 `EXTERNAL:` stub rows (RAM thunk targets, not real functions in this image — expected) |
| `wifi` | 1,531 | 1 (`0x200e0`, decompiler payload-size limit, `execution_failure`) | 0 further |
| `bluetooth` | n/a (no decompiled set — vendor radio config blob) | n/a | n/a |

Full per-function detail: `decompiled/<section>/decompile-index.json` and
`decompile-journal.jsonl`; grouped human-readable summary in
`functions.md`.

## Cross-check with DexaFix's own code (result)

- `tools/yowfirmware inspect --model WBS05S` accepted the file directly
  (the brief's worry that `--model WBS05S` might not be accepted did not
  materialize — it is a first-class case in `pkg/yow/patch/inspect.go`).
- `pkg/yow/patch/wbs05s.go`'s `inspectWBS05S` logic (header CRC, four
  20-byte section records, end marker, application identity checks) was
  hand-verified against the real file byte-for-byte and matches exactly;
  see `01-container.md` for every check and its result.
- The classification (`known_stock`) and the exact SHA-256 match against
  `pkg/yow/profile/firmware.go`'s pin confirm this is precisely the
  release DexaFix already recognises — no divergence from the pinned stock
  image was found.

## Keys / credentials (per the brief's rule — kind + offset + SHA-256 only, never a value)

- A 64-byte trailing container value at offset `0xf01f0` (container-level
  "hash that is not the vendor's", per `inspectWBS05S`'s own comment).
  SHA-256 of those 64 bytes: `15ff2cb2efef83b566118f20e28c65d102d32f4b5dd15ab48c0147949ce322e1`.
  See `01-container.md`.
- A ~3 KiB high-entropy blob in `application` at load address
  `0x8061400`–`0x80620FF` (file offset `0x5d400`–`0x5dfff`), the only
  entropy outlier (>7.5 bits/byte) found in the section. SHA-256:
  `54e94db8d9afcb59134ffcd9d9a21f9ebbe61d9df1c44343c376d9c02289545a`. Its
  content pattern (repeating byte pairs) is **inferred**, not confirmed, to
  be a compressed resource/bitmap table rather than key material — recorded
  here regardless, per the rule, since this was not confirmed either way.
  See `05-storage-and-flash.md`.
- Three **named** (not located) DbLib item identifiers that a factory
  `erase` command preserves: `DBLIB_IE_MACADDRESS`, `DBLIB_IE_SECRET`,
  `DBLIB_IE_TLS_CLIENT_KEYS` — named in a help string at `0x806d130`; this
  task did not locate or extract their live storage bytes. See
  `05-storage-and-flash.md`.
- No other key, certificate or credential bytes were located or extracted
  in this pass; the device's own CSR/client-certificate generation
  (`09-tls.md`) is described only by its logging strings, not by any key
  material this task recovered.

## Open questions (see each doc's own "Open questions" section for detail)

- Why Ghidra's auto-analysis stopped at the same relative point in all
  three code sections (`02-memory-and-boot.md`).
- The exact byte layout of the `/once`→`/session` login hash
  `H(mac:secret:nonce)` (`08-withings-cloud-protocol.md`).
- The device's certificate-chain validation policy in detail, and where
  its trusted root(s) are stored (`09-tls.md`).
- DbLib's on-flash binary layout, and the meaning of the high-entropy blob
  noted above (`05-storage-and-flash.md`).
- The bootloader's exact boot-mode state machine and whether it can update
  itself as well as `application` (`04-boot-and-firmware-update.md`).
- Whether the ECG/heart-rate factory test paths found in this WBS05S image
  are wired to real sensor hardware on this SKU or are inherited dead code
  (`10-measurement-and-display.md`).
- An apparent MCU-family naming inconsistency between STM32-style
  `stop0/1/2` and NXP-style "VLLS" standby commands
  (`11-uart-console-and-power.md`).

## Reproduce

```console
$ cd /workspaces/dexa-fix
$ go run ./tools/yowfirmware inspect --model WBS05S firmware-files/wbs05s_171_stock.bin
$ python3 -c "import hashlib; print(hashlib.sha256(open('firmware-files/wbs05s_171_stock.bin','rb').read()).hexdigest())"
```

Every other number in this document set (section boundaries, CRCs, vector
tables, string/function addresses) was either read directly from the
centrally-produced `evidence/`/`decompiled/` artefacts in this folder, or
hand-recomputed from the raw file bytes with a short Python snippet
(standard-library `hashlib`/`struct`/`zlib.crc32`), as shown inline in
`01-container.md`.

## Extracted certificates

What was recovered from this image is described in its research pages. The
public certificates are no longer kept in the repository; see
[`certificates/README.md`](../../../../../certificates/README.md) for what is.

- model CA (not kept)
