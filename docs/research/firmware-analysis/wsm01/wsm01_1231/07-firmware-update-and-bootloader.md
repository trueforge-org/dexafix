# 07 — Firmware update and bootloader

Static analysis. Strings observed; flow inferred. Two cooperating pieces: the
resident **bootloader** (the `bluetooth` container section, VA `0x0`) and the
**update manager** inside the application.

## Resident bootloader — the `bluetooth` section (observed)

`bluetooth.bin` (12 KiB, VA `0x0`, SP `0x20008000`, reset `0xEDC`) is a small
Cortex-M bootloader, mis-labelled "bluetooth" by the container kind `0x100004`.
Its strings:

- `BOOTHELLO` — boot banner.
- Image validation: `[CRC INTERNAL FW CHECKING]`, `[CRC EXTERNAL FW1 CHECKING]`,
  `[CRC EXTERNAL FW2 CHECKING]`, `[CRC EXTERNAL FW CHECKING] unsupported`,
  `CRC 1 Ok/mismatch (smallest fw)`, `CRC 2 OK/mismatch (biggest firmware)`,
  `CRC Mismatch !`.
- Flash access: `Cannot open flash`, `Blank/corrupted area`.

On reset it runs from `0x0`, CRC-checks the candidate application images (a
"smallest" and a "biggest" firmware — i.e. two banks / sizes), and jumps to a
valid application at VA `0x4000`. (inferred; strings observed)

## Update manager — in the application (observed)

The application carries the full updater (the same log prefixes seen in
`02-memory-and-boot.md` and `05-storage-vasistas-flash.md`):

### Bank model

- Two application banks + a golden/factory image:
  `fw_1_corrupted=%d, fw_info_1.is_gold=%d, fw_info_1.fw_version=%d`,
  `fw_2_corrupted=%d, fw_info_2.is_gold=%d, fw_info_2.fw_version=%d`,
  `factory_fw`, `[LWBT] current_fw = FW0/FW1`.
- `FIRMWARE 1:` / `FIRMWARE 2:` banners.

### External firmware-block table (`fwblk`)

- The authoritative descriptor in external SPI flash (`[FWBLK] …`, see
  `05-storage-vasistas-flash.md`): per-entry id, size, version, CRC.
- Entry ids include the BT controller FW (`FWBLK_IE_BT`) and the bootloader.

### Bootloader self-update (`[FLASHBL]`)

- Compares the bootloader version in `fwblk` against the running one
  (`Bootloader is up to date (fwblk=%lu, current=%d)`,
  `Update bootloader from version %d to %lu`,
  `Bootloader version mismatch (ext.table=%lu, bin=%lu)`).
- CRC-checks (`Bootloader CRC OK/NOK (0x%x/0x%x)`), then erases and rewrites
  internal flash (`Erase flash error`, `First Write flash error`,
  `Write flash error`), retrying (`***** TRY %d *****`), with the honest failure
  note `Update failed, the bootloader is now dead :(` and
  `Internal Bootloader is corrupted !!`.

### Download / staging

- `[INIT UPDATE] Downloading firmware at %x` — new images are fetched (by the
  Wi-Fi coprocessor; this MCU has no network stack) and staged in external flash.
- `%swifi_address=0x%08X`, `%swifi_size=0x%08X`, `Wifi address 0x%x`,
  `Wifi size 0x%x` — the Wi-Fi coprocessor image's location/size in flash, used
  to re-flash the Wi-Fi module.
- `[IFLASH] Erase firmware section`.

### Console control (observed)

The UART console exposes update operations directly:

- `erase <fw|bl|all>` — erase a firmware bank, the bootloader, or everything.
- `boot_trace <cmd>`, `bkp <cmd>` / `[BKP] Dump bkp`, `bl_version=%d`,
  `[BT_UP] Disconnect and reboot!`, `[BT_UP] Reset`.

## In-application programming helper

The only external call target in the application is `EXT_FUN_1fff856c` at ROM
address `0x1FFF856C` (reached via thunks at `0x2928E` and `0x2C000`). A routine in
mask ROM at `0x1FFF8xxx` is the vendor's **in-application flash programming** entry
(common on several Cortex-M families). The flash erase/write of the updater
ultimately calls into it. (inferred)

## DexaFix relevance

DexaFix's patcher targets scale models and would rewrite the application CRC and
version words after patching. The WSM01 container uses a different header layout
(see `01-container.md`), so the existing `pkg/yow/patch` recipes do **not** apply;
a WSM01 recipe would need: application at `0x70`, the 3-section table at `0x30`,
the header CRC at `0x28`, the duplicated size/CRC at `0x10`/`0x14`, the duplicated
radio offsets at `0x18`–`0x24`, and the whole-file CRC trailer at `len-4`.
(inferred from the bytes and `legacy.go`)
