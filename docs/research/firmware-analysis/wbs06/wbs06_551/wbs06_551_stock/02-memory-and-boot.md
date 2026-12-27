# Memory map and boot path — WBS06 v551

Status: observed/inferred/unknown marked per item. Evidence files cited are
under `evidence/<section>/`.

## CPU / ISA

- **CPU:** ARM Cortex-M, Thumb-2 instruction stream (observed,
  `evidence/application/002-inspect_firmware_architecture_candidates.json`:
  `instruction-signature-census` → "Top profile arm-thumb-le (3676 hits)" for
  `application`, matching the `armv7-m` variant REA's central pass assumed in
  `evidence/sections.json`). No ELF/u-Image headers anywhere in the file
  (all four `*-header` / `embedded-elf-census` detectors report `no_match`
  for every section) — this is a **raw, headerless** flash image, consistent
  with the legacy four-section container documented in `01-container.md`
  being the only structure.
- `cortex-m-vector-table` detector: **matched** for `application` (1
  candidate, 65,536-byte scan window) and for `bootloader` (1 candidate,
  full 16,384-byte section). **no_match** for `wifi` ("No qualifying
  128-byte aligned Cortex-M vector table found") — see "Wi-Fi/Bluetooth are
  not Cortex-M code the MCU executes" below.

## Application section (the WBS06 MCU firmware)

- **Load base:** `0x4000` (observed/confirmed). `evidence/sections.json`
  assumes this; the vector-table evidence
  (`evidence/application/003-inspect_firmware_vector_table.json`) confirms it
  independently: `vector_table_address: 0x4000`, `vtor_aligned: true`
  (128-byte minimum VTOR alignment holds for `0x4000`).
- **Initial SP (vector slot 0, file offset `0x84` = `0x4000+0x84`):**
  `0x20010000` (observed). This is SRAM — a 64 KiB RAM top
  (`0x20000000`-based Cortex-M SRAM region, top at `+0x10000`) is the
  simplest reading, but the exact SRAM size was not independently confirmed
  from MMIO/peripheral evidence (**inferred**, consistent with a part in the
  "WBS06 is a 512 KB [flash] part" class per `pkg/yow/patch/legacy.go`'s
  `defaultFlashLimit = 0x80000` comment).
- **Reset vector (slot 1, file offset `0x88`):** raw word `0x00016E55`
  (Thumb bit set) → reset handler at **`0x16E54`**. The vector-table
  evidence's own computed `reset_code_address` is `0x16E54` — **matches**.
  Ghidra's own auto-analysis also names the function at `0x16E54` plain
  `entry` (the only function in `decompile-index.json` with a
  human-readable, non-`FUN_`/non-thunk name besides the `<EXTERNAL>` stub),
  i.e. Ghidra's own seeded-entry heuristics converge on the same address
  three independent ways (reset vector math, REA's vector-table summary, and
  the symbolicated function name).
  - REA's own `decompile-index.json` limitations note: "Headerless
    raw-binary analysis maps file offset 0 at 0x4000 and seeds the entry
    0x16e54" — this was the **seed**, so it is not independent evidence by
    itself; the computed `reset_code_address` from the vector-table bytes
    (above) is what actually confirms the seed was correct.
- **Active vector slots:** `arm_entry_count: 256`, `active_arm_entry_count:
  201`, `anomaly_count: 32` (observed,
  `003-inspect_firmware_vector_table.json`). 201 of 256 possible
  Cortex-M3/M4 exception/IRQ slots hold a plausible handler pointer; the
  other slots and the 32 flagged anomalies were not individually resolved
  here (**unknown** in detail — REA flags only that an anomaly exists per
  slot, e.g. an address outside the mapped window, not what it means).
- **Reset-code bounds check (confirmed against `legacy.go`):** the container
  parser requires `0x4000 <= (reset_vector & ~1) < app.size + 0x4000`.
  `440796 + 0x4000 = 0x6F9DC`; `0x16E54` falls inside `[0x4000, 0x6F9DC)` —
  **confirmed in range**.

### RAM/flash map (as the container and the vector table imply)

| Region | Base | Size | Evidence |
| --- | --- | --- | --- |
| Internal flash, application image | `0x4000` | up to `defaultFlashLimit = 0x80000` (512 KiB) minus `0x4000` | `pkg/yow/patch/legacy.go` (`defaultFlashLimit`), container header |
| Internal flash, bootloader | unknown absolute base (section itself is stored at base `0x0` in the evidence bundle, i.e. analysed standalone) — on the real MCU it occupies the **low** flash region below `0x4000`, since the application's own vector table starts exactly at `0x4000` and the reset-vector bound check treats `0x4000` as the first address the application may legitimately branch into (**inferred**, not independently confirmed from a separate bootloader-relocation table) | 16,384 bytes | `evidence/sections.json` (`assumed_base: 0x0` is REA's standalone-analysis convention for a section with no sibling layout info, not a claim about the real SoC map) |
| SRAM | `0x20000000`-class, top used as initial SP `0x20010000` | ≥ 64 KiB (inferred from the SP value only) | vector table `0x84` |

The console command strings `iflash`, `mcuflash`, `get_size : Print the
flash size`, `flash_size=0x%x` (application strings, `evidence` +
`strings.md`) show the firmware itself has a debug-console path that prints
the **real** internal flash size and offsets at runtime; that printed value
was not captured here (static image only), so the exact flash part size
beyond the 512 KiB legacy ceiling is **unknown**, not just inferred.

## Bootloader section

- **Entry / reset vector:** `reset_code_address: 0x9D8` (observed,
  `evidence/bootloader/003-inspect_firmware_vector_table.json`), initial SP
  `0x20010000` — the **same** SP as the application, consistent with the
  bootloader and application sharing one SRAM map and the bootloader simply
  handing off to the application's own vector table after it validates and
  jumps (see "Boot path" below).
  `active_arm_entry_count: 92`, `anomaly_count: 5` of 256 vector slots.
- **Identity strings** (observed, `strings.md`): `'[Withings] Bootloader
  version : %d'`, `'[Withings] Compile info : 2018-11-27
  17:51:39+01:00 on laptop-GCO'` — the bootloader prints its own build
  date/host at boot, giving an approximate build date (2018-11-27) for this
  bootloader revision (version 4, per the container's `detail` field and
  `pkg/yow/profile/profile.go`'s `Bootloader: 4` for WBS06).
- **Update verbs** (observed, strings): `'[FLASH FIRMWARE]'`, `'UPDATE BOOT
  - Erasing internal flash'`, `'UPDATE BOOT - Flashing firmware'`,
  `'UPDATE BOOT - Ready to boot'`, and a parallel `'GOLD BOOT'` path
  (`'GOLD BOOT - Erasing internal flash'` / `'...Flashing firmware'` /
  `'...Ready to boot'`) plus `'[GET GOLD] Getting firmwares info'`,
  `'[GET GOLD] Choosing firmware'`, `'[GET GOLD] Update boot 1'` / `'Update
  boot 2'`, `'[GET GOLD] No gold Update boot 1/2'`. This shows (**inferred**
  from the verb pairing, bootloader pseudocode not individually walked
  function-by-function in this pass) a **dual-bank / golden-image recovery
  scheme**: the bootloader can flash a new application from an external-flash
  staged firmware block ("UPDATE BOOT"), and separately can fall back to a
  known-good "gold" image reading firmware info from external flash and
  choosing between two boot banks ("GOLD BOOT"), reading/writing "boot 1" and
  "boot 2" slots. This mirrors the application-side strings `'update
  bootmode <int>: set the specified bootmode in bkp'` and `'update
  test_choice: test which bank would be used in case of update'` — the dual
  bank selection is tracked in a backup/battery-backed register (`bkp`),
  not purely in flash content.
- `[GET GOLD] Can't open ext. flash` / application's `[FWBLK] Can't open
  ext. flash` show the staged firmware blocks for both the MCU application
  update **and** the Wi-Fi firmware block (`'[WIFIMFW] Opening flash'` /
  `'Firmware block %x : CORRUPTED'` / `'...OK'`) live in an **external**
  (SPI, per application string `'spiflash'`) flash chip, separate from
  internal MCU flash. (observed: strings; **inferred**: the external chip
  is SPI NOR specifically, from the `spiflash` console-command string and
  `'Err open flash'`/`'Fail to open flash'` pairing with `spiflash`, rather
  than from a bus-level trace.)

## Boot path (inferred from the above; no live trace was taken — static only)

1. Cortex-M reset vector of the **whole device** points into the
   **bootloader** (flash offset below `0x4000`); its own reset vector at
   `0x9D8` runs first.
2. The bootloader reads its backup-register bootmode / "gold" selection,
   picks a bank, optionally stages a firmware update from external SPI
   flash into internal flash (`'UPDATE BOOT'` / `'GOLD BOOT'` sequences),
   and then jumps to the **application**'s reset vector at `0x16E54`
   (relocating `VTOR`/`SP` to the application's own vector table at
   `0x4000`, consistent with `vtor_aligned: true` for the application
   section and the shared initial SP `0x20010000`).
3. The application brings up Wi-Fi (`'Init wifi'`, `'wifi_chip_enable'`)
   and Bluetooth (BCM4343A1, see `04-bluetooth.md`) coprocessors by loading
   their firmware blobs — the `wifi` and `bluetooth` container sections —
   into those chips' own RAM over whatever bus connects them (not
   established here; WICED/`wwd_*` strings point at a standard
   Broadcom WICED SDIO/SPI host interface, **inferred**, not confirmed from
   a bus trace).
4. The application itself can later re-run a firmware update in the field:
   strings `'[UPDATE] Set boot mode: %d'`, `'update state: check external
   flash firmware block status'`, `'update bootloader_from_external: update
   internal bootloader with the one in external flash'` show the
   **running application** can also stage a new bootloader/application into
   external flash and set the bootmode, for the bootloader to pick up on the
   next reset — this is the OTA update path referenced from the cloud
   protocol (`'[WS] FW update needed at <%s>'`, see `05-cloud-protocol.md`).

## Wi-Fi / Bluetooth sections are not Cortex-M code the MCU executes directly

- **Wi-Fi section:** `cortex-m-vector-table` detector returns `no_match`
  ("No qualifying 128-byte aligned Cortex-M vector table found"); the raw
  first words (`00000000 00002085`) are **not** a valid SP/reset pair (SP=0
  is not a legal Cortex-M stack pointer). Combined with the strings evidence
  (`wl%d: Broadcom BCM%s 802.11 Wireless Controller`, `'RTE
  (%s-%s%s%s) %s on BCM%s r%d @ ...MHz'`, and a full Broadcom ucode/ROM
  banner `'43430a1-roml/sdio-g-pool-p2p-idsup-idauth-pno-pktfilter-
  keepalive-aoe-lpc-swdiv-srfast-fuart Version: 7.45.45.17 CRC: 7fde6310
  Date: Sun 2016-06-19 22:42:14 PDT Ucode Ver: 1043.2079 FWID: 01-f3ac5915'`
  — observed, `strings.md`), this section is a **Broadcom BCM43430A1 Wi-Fi
  coprocessor RAM-overlay image** ("roml" = ROM+RAM-overlay), dated
  2016-06-19, downloaded by the MCU into the combo chip at bring-up, not
  something the Cortex-M itself branches into. `assumed_base: 0x0` in
  `evidence/sections.json` is REA's placeholder for "unknown base", not an
  asserted real load address; Ghidra's instruction census still recognises
  ARM-Thumb code inside it (the BCM43430A1's own internal CPU is itself an
  ARM core), but there is no meaningful "boot path" for this blob from the
  scale MCU's point of view — it is fed over the WICED host bus, not
  mapped into the MCU's address space.
- **Bluetooth section:** 17,405 bytes, only one string recovered
  (`' BCM4343A1 UART 26 MHz wlbga_ref'`, at offset `0x62`) — a classic
  Broadcom Bluetooth "patch RAM"/HCD blob naming convention (reference
  design string for a WLBGA-package part on a 26 MHz crystal, loaded over
  UART at bring-up via an `hcicmd`-style vendor download, consistent with
  the application's own `'hcicmd <ogf> <ocf> ...'` console command). No
  `decompiled/bluetooth/` directory exists because this is flagged a
  data/radio blob kind, not disassembled code (confirmed: no
  `008-decompile_all.json` step in `evidence/bluetooth/`, unlike the three
  code sections).

## Open questions

- The bootloader's own absolute flash base and the external SPI flash's
  exact layout (firmware-block IDs, `FWBLK_IE_WIFI`, backup bootmode
  register address) were not walked function-by-function; this pass
  confirms their *existence and names* from console strings, not their
  exact offsets.
- Whether the Wi-Fi/Bluetooth blobs are pushed over SDIO, SPI, or a mix
  (WICED supports both) was not independently confirmed; the `spiflash`
  string belongs to the *external storage* path, not necessarily the
  Wi-Fi/BT *download* bus.
