# Storage and flash layout

Status: inferred from console-command strings and the MMIO scan; no flash
controller register map was resolved (no SVD profile supplied to REA, so
peripheral names at `0x40047000`-class addresses are unidentified — see
`evidence/application/004-inspect_firmware_mmio.json`,
`svd_profile.supplied: false`).

## Two flash chips

| Chip | Role | Evidence |
| --- | --- | --- |
| Internal MCU flash | holds the bootloader (low flash) and the application (from `0x4000`) — see `02-memory-and-boot.md` | container layout, `iflash`/`mcuflash` console commands |
| External SPI NOR flash, part **MX25R1635F** (named explicitly) | staging area for firmware updates (application + Wi-Fi firmware blocks) and presumably persistent measurement/config storage | `'lp <on|off> : switch between high performance mode and low power mode (MX25R1635F only)'` (offset `0x63be1`), `'spiflash'` console command (`0x63d91`) |

The MX25R1635F is a real, named Macronix ultra-low-power 16 Mbit (2 MB) SPI
NOR flash part with a software-selectable high-performance/low-power mode —
the `lp <on|off>` console command toggles exactly that mode, which only
exists on this part family (hence "MX25R1635F only" in the help text).

## Internal flash console commands (observed, `strings.md`)

- `iflash <cmds>` — top-level internal-flash command group.
- `write <offset> <size> <data> : write <data> into flash ex: write 0x0 4 DEADBEEF`
- `get_size : Print the flash size`, `flash_size=0x%x`, `Total size 0x%x` / `Total size = %d (rom=%dB, cur=%dB)`
- Error strings guarding bounds: `[IFLASH] Offset + length > MCU_FLASH_SIZE`,
  `[IFLASH] BL erase forbidden` (the bootloader region is explicitly excluded
  from console-driven erase), `[IFLASH] Erase firmware section`,
  `[IFLASH] Erase internal flash error`, `[IFLASH] Offset + size >
  MCU_FLASH_SIZE`, `[IFLASH] Try to write more than one byte - exit`,
  `[IFLASH] First Write flash error -%d-`, `[IFLASH] KO writing 0x%x at
  0x%x` / `Successfuly writing 0x%x at 0x%x`.

These confirm the application firmware carries its own in-field internal
flash writer (used by the OTA update path, `02-memory-and-boot.md`) and that
the console exposes the same primitive for debugging, with the bootloader
region fenced off from console-driven erase as a safety check (`BL erase
forbidden`).

## External flash / firmware-block console commands

- `[FWBLK] Can't open ext. flash` (application), `[GET GOLD] Can't open ext.
  flash` (bootloader) — both sides open the same external chip.
- Wi-Fi firmware blocks specifically: `[WIFIMFW] Opening flash`, `Flash
  opened`, `Firmware block %x : CORRUPTED` / `Firmware block %x : OK`,
  `Wifi Offset %x, lenght %x [sic]`, `FWBLK_IE_WIFI not found (take
  current_bank)` / `(take other_bank)`, `wifi_crc_1: %d` / `wifi_crc_2: %d`
  — the Wi-Fi coprocessor's own firmware blob (the `wifi` container
  section) is **not** flashed to the Broadcom chip directly from the
  container; it is first staged into one of two banks in external flash
  (an "IE" — information element — keyed block store, `FWBLK_IE_WIFI`),
  each bank independently CRC-checked, and the current/other bank picked at
  runtime.
- `update state: check external flash firmware block status`, `update
  bootloader_from_external: update internal bootloader with the one in
  external flash`, `update bootmode <int>: set the specified bootmode in
  bkp`, `update test_choice: test which bank would be used in case of
  update` — the same bank-selection scheme is used for the **application and
  bootloader** update path, not just Wi-Fi, with the active choice recorded
  in a battery-backed register (`bkp`, read by the bootloader's "GOLD BOOT"
  logic, `02-memory-and-boot.md`).

## Open questions

- No flash controller register addresses were resolved (peripheral names at
  `0x40047000` etc. are `null` in the MMIO evidence because no SVD profile
  was supplied) — the exact bus/controller used to talk to the MX25R1635F
  (dedicated SPI peripheral vs. bit-banged) is **unknown**.
- The exact layout/size of the "firmware block" bank area in external flash
  (offsets, number of banks beyond the two named "current"/"other") was not
  determined; only the names and that there are two banks are confirmed.
