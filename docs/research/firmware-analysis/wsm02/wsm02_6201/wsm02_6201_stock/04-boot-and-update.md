# Boot and firmware update

16,384-byte bootloader section, 110/111 functions decompiled (one external ROM thunk, see
`functions.md`). SHA-256 `c67c877d4c2fbc3bd7538237bbc381fc47f8f5e8d223b8d0d85e841f0d028cfa`;
declared version `6` (at the container record's `detail` field and independently at the section's
own last 4 bytes, both confirmed in `01-container.md`).

**Note**: this bootloader is a *different* 16 KiB blob than `WBS04`'s (different SHA-256) despite
reporting the identical version number `6` — version numbers are evidently per-product-family, not
globally unique across the whole legacy-container device line (**observed**: 11,605 of 16,384
bytes differ between the two images byte-for-byte; **inferred**: each product keeps its own
bootloader source with a version counter that happens to coincide).

## Boot states, from console/debug strings (`evidence/bootloader/bundle.json`)

| State string | Evidence | Role (inferred from the string and the surrounding `[GET GOLD]`/flash-erase/CRC strings) |
| --- | --- | --- |
| `FIRST_BOOT` | `"******** FIRST BOOT ********"` | First boot after a blank/erased application slot |
| `GOLD_BOOT` | `"******** GOLD BOOT ********"`, `"GOLD BOOT - Erasing internal flash"`, `"GOLD BOOT - Flashing firmware"`, `"GOLD BOOT - Ready to boot"` | Factory-recovery path: restore a known-good ("gold") firmware image from external flash when the normal application is missing/corrupt |
| `UPDATE_BOOT_1` | `"******** UPDATE BOOT 1 ********"`, `"[GET GOLD] Update boot 1"` / `"[GET GOLD] No gold Update boot 1"` | First of two update-staging steps |
| `UPDATE_BOOT_2` | `"******** UPDATE BOOT 2 ********"`, `"[GET GOLD] Update boot 2"` / `"[GET GOLD] No gold Update boot 2"`, `"UPDATE BOOT - CRC failed"`, `"UPDATE BOOT - Erasing internal flash"`, `"UPDATE BOOT - Flashing firmware"`, `"UPDATE BOOT - Ready to boot"` | Second update-staging step: CRC-check the staged image, then erase and flash internal flash from it |
| (implicit) normal boot | Not named by a banner string in what this pass searched; the default path when none of the above triggers | Jump straight to the application at `0x4000` |

This is the same shape as `WBS04`'s bootloader state machine (`04-boot-and-update.md` there): a
small set of named states driven by flags checked at boot, reading a staged update image from
**external flash** (`"[FLASH FIRMWARE] Can't open ext. flash"`, `"[GET GOLD] Can't open ext.
flash"` — the same external SPI flash chip named in `02-memory-and-boot.md`'s console strings),
verifying it with a CRC check (`"UPDATE BOOT - CRC failed"`), then erasing and reprogramming
internal flash (`"INTERNAL FLASH COMPARING error"`, `"INTERNAL FLASH WRITING error"`).

## Update path, end to end (combining bootloader strings with the application's own update code)

1. **Download**: the application fetches a new firmware image over its existing HTTPS session to
   the Withings cloud (`05-network-protocol.md`), using `WsLib_FirmwareUpdateChunked` (named
   string, `"WsLib_FirmwareUpdateChunked retry"`) — a chunked-transfer download into the external
   SPI flash staging area, not directly into internal flash.
2. **Stage**: the chunked image is written to external flash; `"[CHUNKED_UPDATE] init failed"` and
   `" WSLIB_SIGNATURE_ERROR"` are both named failure strings along this path — `**observed, but
   whether `WSLIB_SIGNATURE_ERROR` corresponds to an actual cryptographic signature check on the
   downloaded image, or just a CRC/length mismatch repurposing the word "signature", is
   unconfirmed** in this pass; no RSA/ECDSA/Ed25519 verification call was traced from the update
   path specifically (the `ed25519`/`RSA`/`ECDSA` strings found elsewhere in the application
   section are TLS certificate-related, see `06-tls.md`, and are not shown here to be the same code
   path as the firmware-update check).
3. **Reboot into bootloader**: on the next boot, the bootloader reads a flag/marker (not
   individually traced to a specific memory address in this pass) and enters `UPDATE_BOOT_1` then
   `UPDATE_BOOT_2`.
4. **CRC-check, erase, flash**: `UPDATE_BOOT_2` CRC-checks the staged image
   (`"UPDATE BOOT - CRC failed"` on mismatch — this is the per-section CRC-32 scheme from
   `01-container.md`, reused as the update-integrity check, **inferred** by analogy with the
   container's own self-consistency checks, not independently confirmed from the bootloader's
   decompiled code in this pass), erases internal flash, and reprograms it from the staged image.
5. **Gold fallback**: if the staged/current application is unusable, `GOLD_BOOT` restores a
   factory image the same way, from a separate external-flash location
   (`"[GET GOLD] Choosing firmware"`, `"[GET GOLD] Getting firmwares info"`).

## Bootloader's own signing posture

**Unconfirmed, not "CRC-only" by assumption.** As
`docs/developer/21-more-withings-devices-plan.md` already notes for this exact model (section
10.4), firmware signing was not discussed by any source consulted for that page, and `WSM02`'s
bootloader generation (version 6) differs from the disassembled-scale generation that page already
catalogued. This pass found only CRC-32 checks named in the bootloader's own strings
(`"UPDATE BOOT - CRC failed"`), no signature-verification string specific to the firmware-update
path itself (the `ed25519`/RSA/ECDSA material found is TLS-certificate code, a different
subsystem — see `06-tls.md`). Whether a cryptographic signature check exists elsewhere in the
update flow that this pass's string-based review did not surface is **unknown**, not ruled out.

## Open questions

- Whether `WSLIB_SIGNATURE_ERROR` reflects an actual cryptographic signature check on firmware
  updates, or a CRC/length check using that name.
- The exact boot-state-selection flag/address the bootloader reads to choose
  `FIRST_BOOT`/`GOLD_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2` vs. normal boot.
- Why this bootloader (version 6) differs byte-for-byte from `WBS04`'s (also version 6).
