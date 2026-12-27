# WS-50 (WBS02) firmware 1701 — memory map and boot

## CPU / ISA (observed)

- All four sections (`application`, `wifi`, `bluetooth`, `bootloader`) carry
  a Cortex-M-style vector table at file offset 0 with a 128-byte-aligned
  layout, little-endian, `word_size=32` — ARMv7-M, Thumb state
  (`evidence/*/002-inspect_firmware_architecture_candidates.json`,
  detector `cortex-m-vector-table`), except `bluetooth`, where no vector
  table, ELF, uImage or ESP image header matched at all (see
  `03-architecture.md` — `bluetooth` is an opaque radio blob, not a
  standalone ARM image in the usual sense even though its instruction-byte
  histogram also looks like `arm-thumb-le`).
- `application` and `bootloader` both show **initial SP `0x20010000`** in
  their vector table's slot 0 — the same RAM-top value, i.e. they run on the
  same MCU/RAM layout (observed; `0x20010000` = SRAM base `0x20000000` +
  64 KiB, a plausible top-of-RAM for this MCU class).
- `application`: reset vector slot (table word 1) is `0x1461d`
  (Thumb bit set) → reset handler at `0x1461c` (observed,
  `evidence/application/003-inspect_firmware_vector_table.json`). 6 of the
  16 core exception vectors are "valid" by the detector's heuristic; the
  rest are either null or fall outside typical code ranges — consistent
  with a minimal, mostly-unused Cortex-M exception table (most faults wired
  to a default handler, SysTick/PendSV/SVC used, external IRQs not modelled
  without an `.svd` profile).
- `bootloader`: reset vector `0xfc5` → reset handler `0xfc4` (observed,
  `evidence/bootloader/003-inspect_firmware_vector_table.json`); same SP.
- `wifi`: reset vector reported in the per-section evidence resolves to
  `0x6178` (`decompiled/wifi/decompile-index.json`, the single named
  function is `entry` at `0x6178`), but this section's evidence files are
  the ones **copied from `ws30_921_stock`** (`evidence/wifi/copied-from.txt`)
  since the bytes are identical; the SP/reset numbers are a property of the
  Broadcom radio co-processor firmware, not of this scale's own MCU.

## Load-base reconciliation (a discrepancy, resolved)

`sections.json` gives `assumed_base: "0x4000"` for `application` and
`"0x0"` for `wifi`, `bluetooth`, `bootloader`. The central Ghidra run
actually opened `application` as a raw binary with `base_address=0x4000`
(stated verbatim in the decompiler's own limitation text embedded in every
`decompiled/application/functions/*.c` file: *"Headerless raw-binary
analysis maps file offset 0 at 0x4000 and seeds the entry 0x1461c"*), and
all function addresses in `decompiled/application/` (e.g. `FUN_000045a0`,
entry `0x1461c`) are consistent with that base.

The **independent** `architecture-candidates` detector
(`evidence/application/002-…json`), which looks only at the raw section
bytes with no knowledge of `sections.json`, reports its own default guess of
`base_address: "0x0"` for the same vector table ("standard-flash-window"
basis) — a naive default, not a re-derivation disputing `0x4000`. The vector
table's *stored* reset value (`0x1461d`) is an absolute address baked into
the image at link time by the original firmware build, so it reads the same
either way; what the "candidate" base actually claims is where file offset 0
itself is mapped, which the `application` section's checker code settles
independently:

- `pkg/yow/patch/legacy.go` requires `u32(data,0x84)==p.StackPointer` (the
  *first* word of the `application` section, loaded at container offset
  `0x84`) to equal the recipe's pinned stack pointer for `WS50`, and treats
  the reset vector at `u32(data,0x88)` as a Thumb address that must land
  inside `[0x4000, 0x4000+size)` — i.e. the parser itself encodes
  `base_address = 0x4000` for the application section. Since this image
  passes those checks structurally (see `01-container.md`), **`0x4000` is
  the confirmed load base**, matching `sections.json`'s `assumed_base` and
  Ghidra's actual run, not the architecture-candidate detector's generic
  `0x0` default.
- For `wifi`/`bluetooth`/`bootloader`, `assumed_base: 0x0` is each
  co-processor/bootloader's own address space (separate flash/ROM on the
  Wi-Fi radio chip, the Bluetooth radio chip, and the MCU's own
  bootloader region respectively) rather than a window inside the scale
  MCU's main flash map; `0x0` is consistent with each of those being its own
  independent boot image.

## RAM / flash map (observed + inferred)

| Region | Evidence | Status |
| --- | --- | --- |
| Main MCU flash, application region | base `0x4000`, extends to at least `0x4000+480,788 = 0x79694` | observed (vector table + reset target + `legacy.go`'s `flashLimit` check, default ceiling `0x80000` = 512 KiB) |
| Main MCU flash, bootloader region | base `0x0`, 16,384 bytes (`0x0–0x4000`) | inferred — exactly fills the gap below the application's base `0x4000`, i.e. the bootloader occupies the low 16 KiB of the same flash the application starts right after |
| Main MCU SRAM | top at `0x20010000` (both `application` and `bootloader` initial SP) | observed |
| MCU peripheral bus | MMIO accesses cluster at `0x400ff000`-class and `0x447a0000`-class addresses (`evidence/*/004-inspect_firmware_mmio.json`, `basis: address_map_convention`, no `.svd` profile supplied so no register names) | inferred — addresses in the `0x40000000`–`0x5FFFFFFF` band are the conventional Cortex-M "peripheral" memory region; consistent with a Cortex-M3/M4 MCU (brand/part **unknown** — no part-number string found in `application` or `bootloader` strings) |
| Wi-Fi radio (Broadcom) | separate chip, own flash/ROM at base `0x0`; firmware string `"4330b2-roml/sdio-g-idsup-idauth-pno Version: 5.90.195.104"` names the chip family | observed (string in `sections/wifi.bin`) — **BCM4330**-class SDIO Wi-Fi/combo chip, confirmed independently byte-identical to `ws30_921_stock`'s `wifi` section |
| Bluetooth radio | separate chip, opaque patch/firmware blob, base `0x0`, no recognizable header or strings | observed absence of structure; chip identity **unknown** (no vendor string found with the tooling applied) |

## Boot and firmware-update path (inferred from `bootloader` strings + container shape, not fully traced)

`bootloader` (16,384 bytes at container offset `0xB3BF8`, version word
`12`) carries plain-text diagnostic strings that describe a two-image,
CRC-checked update flow:

- `"CRC 1 mismatch (smallest fw)"`, `"CRC 1 Ok (smallest fw)"`,
  `"CRC 2 mismatch (biggset fw)"` [sic], `"CRC 2 OK (biggest firmware)"`,
  `"[CRC EXTERNAL FW1 CHECKING]"`, `"[CRC EXTERNAL FW2 CHECKING]"`,
  `"[CRC EXTERNAL FW CHECKING] unsupported"`, `"@[CRC INTERNAL FW CHECKING]"`,
  `"CRC Mismatch !"`, `"CRC not calculated, no external CRC !"`, `"CRC Ok"`
  — the bootloader keeps **two** candidate firmware images ("smallest"/
  "biggest", or "FW1"/"FW2") and an **internal** vs **external** flash
  distinction, checking each by CRC before accepting it (**inferred**: this
  matches the classic "A/B" or "current/other bank" dual-image scheme also
  named explicitly in the `application` section's own Wi-Fi-firmware-update
  strings, `"FWBLK_IE_WIFI not found (take current_bank)"` /
  `"(take other_bank)"` — the same bank-swap idiom, though that instance
  concerns the Wi-Fi radio's firmware blocks, not the main application).
- `"Blank/corrupted area"`, `"Cannot open flash"`, `"DEFAULT_BOOT"`,
  `"BOOTHELLO"` — a bootloader hello/handshake and a default-boot fallback
  path when the primary/selected image area is blank or fails validation
  (**inferred**).
- The container's own CRC scheme (`01-container.md`) — the whole-file CRC,
  the header CRC and the per-section CRCs — is almost certainly what feeds
  these bootloader checks at the next power-on after an update is written,
  though the exact bootloader code path that reads `sections.json`-equivalent
  offsets was **not traced function-by-function** in this pass (88 functions
  decompiled for `bootloader`; see `functions.md` for the inventory). This is
  an **open question** (see `README.md`).
- No application-side firmware-update function was walked end-to-end either;
  the relevant strings (`"Erase firmware section"`, `"update_state: check
  external flash firmware block status"`, the `wifi_address=0x%08X` /
  `wifi_size=0x%08X` pair) live in the `application` section and point at a
  worker that writes a new Wi-Fi firmware blob into external flash and
  verifies it by CRC before swapping banks — consistent with, but not
  confirmed identical to, the two-CRC scheme the container header itself
  uses for the main container's `wifi` section.
