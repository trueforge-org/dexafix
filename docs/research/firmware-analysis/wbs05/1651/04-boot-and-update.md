# Boot and firmware update — `wbs05_1651_stock`

This page expands the boot flow already summarised (with addresses) in `02-memory-and-boot.md`;
see that page for the vector-table/entry evidence. This page focuses on the **update** mechanics
observed in `bootloader.bin`'s strings and cross-references to the application section and
`pkg/yow/patch`.

## Flash layout as the bootloader sees it (inferred from strings only)

- **Internal MCU flash**: holds the bootloader (based at `0x0`) and the application (based at
  `0x4000`), per the container layout in `01-container.md`. The bootloader's own strings
  distinguish `"INTERNAL FLASH WRITING error"` / `"INTERNAL FLASH COMPARING error"` /
  `"[CRC] INTERNAL FW CHECKING"` from an **external** flash chip (`"[FLASH FIRMWARE] Can't open
  ext. flash"`, `"[GET GOLD] Can't open ext. flash"`, `"[CRC] EXTERNAL FW1/FW2 CHECKING"`).
- **External flash**: holds staged update images and/or the "gold" factory-recovery image, and
  at least two external firmware blocks (`"[CRC] EXTERNAL FW1 CHECKING"`,
  `"[CRC] EXTERNAL FW2 CHECKING"`, `"[CRC] EXTERNAL FW UNSUPPORTED"`). The same external flash (or
  a logically similar block store) holds numbered `FWBLK%d` blocks referenced both by the
  bootloader's CRC checker (`"[CRC] FWBLK%d CRC %s"`, `"[CRC] match fwblk %d: %s"`) and by the
  **application**'s own Bluetooth stack when it switches between two BT radio firmware banks
  (`"[LWBT] FWBLK_IE_BT not found (take current_bank)"` / `"... (take other_bank)"`,
  `"[LWBT] current_fw = FW0"` / `"FW1"`) — i.e. the external flash's `fwblk` block store is a
  **shared mechanism** used by both the MCU's own firmware update and the Bluetooth radio's
  firmware update, not two independent schemes. **Inferred** from the shared naming
  (`fwblk_init`, `FWBLK_IE_BT`); not traced through pseudocode to prove the exact same function
  implements both.

## Boot-mode state machine (strings only; not traced in pseudocode this pass)

Observed boot-mode literals, in the order they appear in `bootloader.bin`:

```
UPDATE_BOOT_1
UPDATE_BOOT_2
GOLD_BOOT
NORMAL_BOOT
DEFAULT_BOOT
Unknown mode
```

Paired with the narrative strings:

```
BOOTHELLO
******** FIRST BOOT ********
[Withings] Bootloader version : %d
[Withings] Compile info : 2018-11-27 17:43:29+01:00 on laptop-GCO
mfgid corrupted
******** UPDATE BOOT 1 ********
UPDATE BOOT - CRC failed
UPDATE BOOT - Erasing internal flash
UPDATE BOOT - Flashing firmware
mfgid write error
UPDATE BOOT - Ready to boot
******** UPDATE BOOT 2 ********
******** GOLD BOOT ********
GOLD BOOT - Erasing internal flash
GOLD BOOT - Flashing firmware
GOLD BOOT - Ready to boot
Reboot to
```

**Inferred** sequence (never confirmed against actual pseudocode control flow in this pass — see
`functions.md` coverage notes):

1. `BOOTHELLO` / `FIRST BOOT` — first-ever boot banner, printed once (likely gated on a
   first-boot flag, not re-derived).
2. The bootloader reads a persisted mode selector. `NORMAL_BOOT` and `DEFAULT_BOOT` are the
   steady-state paths that simply jump to the application at `0x4000` after the version/CRC
   checks in `01-container.md` (the *bootloader's own* equivalent of what
   `pkg/yow/patch/legacy.go`'s `inspectLegacy` re-checks off-device).
3. `UPDATE_BOOT_1` then `UPDATE_BOOT_2` are a two-pass internal-flash update: pass 1 CRC-checks
   the staged image and, on success, erases and writes internal flash; pass 2 (on the next boot
   cycle, implied by the separate banner and `mfgid` re-check) verifies the written image and
   marks it `"Ready to boot"`. This two-cycle shape is the kind of design that survives a power
   loss mid-flash (the device always has a known-good mode to fall back to on the next reset),
   but that resilience property is **inferred**, not proven from pseudocode.
4. `GOLD_BOOT` is a separate, presumably rarer, factory-recovery path: `"[GET GOLD] Getting
   firmwares info"` → `"Choosing firmware"` → erase/flash internal flash from the external "gold"
   copy → `"Ready to boot"`. `"No gold Update boot 1"` / `"No gold Update boot 2"` are the
   fallback log lines when no gold image is staged for that slot, i.e. gold recovery can target
   either boot slot independently.
5. `mfgid` (manufacturing ID) is checked/written during the update path specifically
   (`"mfgid corrupted"`, `"mfgid write error"`), suggesting the bootloader re-provisions or
   validates a factory identity value as part of flashing — plausible as a tamper/mismatch guard,
   **inferred**, not confirmed.
6. Any unmapped persisted value falls through to `"Unknown mode"`.

## DexaFix's own update path for this model

`pkg/yow/patch/legacy.go`'s `inspectLegacy` (see `01-container.md`) is read-only verification: it
confirms a candidate image is genuine `WBS05` stock before DexaFix will patch it. `patch.Apply`
(in `pkg/yow/patch/apply.go`, not read in depth this pass — out of this brief's per-image scope)
is what actually produces a YOW-enabled image from stock; this report does not re-derive that
logic, only confirms (via the successful `inspect` run in `01-container.md`) that this exact file
is a valid input to it.

## Open questions

- No pseudocode function in `decompiled/bootloader/` was individually attributed to a specific
  boot-mode string in this pass (95 functions total, almost all still named `FUN_<addr>`, see
  `functions.md`); the sequence above is inferred from string order and naming only.
- Whether `UPDATE_BOOT_1`/`UPDATE_BOOT_2` map onto two physical flash banks (A/B) for the
  application image, or onto two sequential boot cycles of a single staging area, was not
  resolved.
- The external flash chip's type/bus (SPI NOR vs. SPI NAND vs. something else) was not
  identified; only that one exists and holds `FWBLK%d` entries and a gold-recovery image.
