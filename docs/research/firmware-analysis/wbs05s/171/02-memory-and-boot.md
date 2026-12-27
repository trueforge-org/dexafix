# Memory map and boot path

Status: mixed observed/inferred, marked per claim.

## CPU, ISA, load base — `application`

**Observed** (`evidence/application/003-inspect_firmware_vector_table.json`,
and by hand-reading the first 0x70 bytes of `sections/application.bin`):

- `architecture`: `armv7e-m` (Ghidra's raw-binary loader decoded it as
  `ARM:LE:32:Cortex` in Thumb state — the tool's own limitation note says it
  "does not refuse instructions that this profile lacks", so this is the
  caller-supplied profile, not an independently derived ISA; it is however
  *consistent* with every observed instruction and with the STM32 peripheral
  strings/addresses below).
- `base_address`: `0x8004000` (the application does not start at `0x0`; this
  matches the container's `app.start` field *plus the vendor's own flash
  offset*, i.e. the images are built to run from a fixed flash address, not
  position-independent).
- `initial_stack_pointer` (vector[0]): `0x20030000`.
- `reset_code_address` (vector[1], Thumb bit stripped): `0x801010c`. The raw
  word at file offset `0x6c` (= load address `0x8004000+0x6c`, vector[1]) is
  `0x0801010d` (odd — Thumb bit set), confirmed by hand from the raw bytes.
- `vtor_aligned`: true; `examined_entries`: 256 (first 1024 bytes only —
  the tool does not interpret anything past the first 256-entry table).
- `active_arm_entry_count`: 220 of 256 slots non-zero; 33 "anomalies" are
  flagged by the vector-table tool but not itemised in the summary view used
  here — **unknown** in detail without pulling the full (non-summary) vector
  dump, which this task did not do.
- The decompiled **reset handler is at `0x801010c`** itself
  (`decompiled/application/functions/0x801010c.c`, named `entry` by Ghidra
  because it matches the seeded entry point). It is long (continues past
  what is reproduced in the excerpt below) and ends with a sequence of calls
  into `thunk_FUN_0802604c`, `FUN_080581cc` (twice, on two different data
  pointers), three calls into `FUN_08056fe6` (an init routine taking small
  integer flags — looks like a staged subsystem bring-up, consistent with
  "init driver A, then B, then C" patterns), a call into
  `FUN_0805b6d4` with seven arguments including a `0x900`-byte-sized
  parameter (plausibly a buffer/stack size for a thread or heap region —
  **inferred**, not confirmed), then `FUN_0803de6c` and finally
  `FUN_0804d604`. None of these eight callees carry any debug symbol; their
  purpose is **unknown** beyond "boot-time subsystem init calls" without
  deeper analysis this task did not perform.

**RAM note**: `0x20030000` as the initial stack pointer, combined with STM32
peripheral addresses observed in MMIO evidence (`0x402e0000`, `0x40310000`,
both in the `cortex_m_peripheral` region per
`evidence/application/004-inspect_firmware_mmio.json`), is **inferred** to
point at an STM32 part with SRAM ending near `0x20030000` (i.e. ~192 KiB of
SRAM below that address) and an APB/AHB peripheral bus in the
`0x4000 0000`–`0x5FFF FFFF` Cortex-M peripheral region — standard for an
STM32L4/F4-class device. **Unknown**: the exact STM32 part number; this task
did not attempt to resolve `0x402e0000`/`0x40310000` to specific named
peripherals (RCC, QUADSPI, …) because no SVD/peripheral profile was supplied
to the MMIO tool (`"svd_xml profile was supplied: false"` is implied by the
absence of `peripheral_name` on every access record it returned).

## CPU, ISA, load base — `bootloader`

**Observed**: same `armv7e-m` profile, `base_address: 0x8000000`,
`initial_stack_pointer: 0x20030000` (identical SRAM top to the application —
consistent with both images running on the same physical MCU, the
bootloader simply occupying flash below the application), `reset_code_address:
0x8000918`. The bootloader's reset handler **is** in the decompiled set,
named `entry` (`decompiled/bootloader/functions/0x8000918.c`):

```c
undefined1 * entry(void)
{
  undefined1 uStack00000000;
  *DAT_08000950 = 0;
  enableIRQinterrupts();
  FUN_08000b74();
  FUN_080005dc();
  FUN_08000afc();
  FUN_08000b20();
  FUN_08000fdc();
  FUN_08000a0c();
  FUN_0800069c();
  return &uStack00000000;
}
```

This is a textbook CMSIS/ChibiOS-style Reset_Handler: clear one flag word
(`*DAT_08000950 = 0`, **inferred** to be zeroing a status/boot-mode flag,
not confirmed), unmask IRQs, then a chain of seven init calls — the last of
which, by convention and by the fact nothing follows it, is almost certainly
the jump into `main()` (**inferred**, unconfirmed: none of the seven callees
carry a name). Flash/CRC/update logic (see below) is **not** among the 136
functions Ghidra found in this section (see the coverage gap noted under
"Open questions — coverage gap", below), so the actual boot-mode decision
and firmware-update application logic could not be traced function-by-function
in this pass; it is inferred entirely from strings.

## CPU, ISA, load base — `wifi`

**Observed, but the tool's own numbers should be read skeptically here**:
`evidence/sections.json` reports `assumed_variant: armv7-m` and
`assumed_base: 0x0`, and the vector-table tool reports
`initial_stack_pointer: 0x0`, `reset_code_address: 0x2258`. A stack pointer
of `0x0` is not a plausible real boot vector for a running Cortex-M core —
combined with the section's own strings (`'wl%d: Broadcom BCM%s 802.11
Wireless Controller %s (%s)\n'`, `'43430a1-roml/sdio-g-pool-…Version:
7.45.96_TOB … Ucode Ver: 1043.20736 FWID: 01-cb831533\n'`,
`'Broadcom-0.0'`), this is **inferred** to be firmware for the *separate*
Broadcom **BCM43430A1** Wi-Fi/combo radio chip, loaded into that chip's own
RAM by the WICED/`mhd_*` host driver running on the STM32 (see
`04-wifi-and-ble.md`), not a directly bootable image at a fixed flash
address on the main MCU. The "armv7-m" ISA call and "`0x0`" base in
`sections.json` reflect only what the raw-binary loader was told to assume
when it opened this blob headerlessly — **this task did not independently
verify the WLAN core's actual ISA** (Broadcom's wlan cores in this chip
family are commonly an internal ARM Cortex-R4/ARM7TDMI-class CPU with their
own relocation/trampoline scheme, which this task did not reverse). Treat
`assumed_base`/`assumed_variant` for `wifi` as **unconfirmed convenience
values**, not as evidence the section boots like the application/bootloader
sections do.

## `bluetooth` — not a bootable image

**Observed**: the blob begins with ASCII tags `BRCMcfgS` (offset 7) and
`BRCMcfgD` (offset 80), and contains the string
`'4BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]'` at offset 98 — this
is a Broadcom "BRCM" configuration/patch structure for a **BCM43436S**
Bluetooth 5.2 controller, the format Broadcom/Cypress ships as a `.hcd`-style
config+patchram blob that a host loads into the BT controller over
UART/HCI at startup; it is not a standalone Cortex-M firmware image, has no
vector table of its own, and (per the brief's expectation) has no
`decompiled/bluetooth/` directory. Its architecture-candidate scan
(`evidence/bluetooth/002-inspect_firmware_architecture_candidates.json`)
found only a low-confidence Thumb opcode census across the whole blob, which
the tool itself flags as insufficient evidence of a real M-profile image
(`raw_binary_support.admitted_today: false`) — consistent with "not
independently executable code", i.e. the hits are coincidental byte
patterns inside what is mostly binary config/patch data, not a disassembled
program.

## Flash layout (inferred from container offsets + load addresses)

| Region | Flash address (observed where an app/bl base is known) | Size |
| --- | --- | --- |
| Bootloader | `0x8000000`–`0x8003FFF` | 16 KiB |
| (gap/reserved) | `0x8004000` boundary is exactly where `application` starts | — |
| Application | `0x8004000`–`0x80799FF`* | 469.5 KiB (481,728 B) |
| — | *end address computed as base+size; not independently confirmed by a second vector table or linker-script artifact* | |

The bootloader's own strings make the update story explicit (**observed**,
`evidence/bootloader/…`, see `strings.md` for full addresses):
`[BL] Can't open ext. flash`, `[BL] Version mismatch (ext.table=%u, bin=%u)`,
`[FW] Erasing internal flash: %08x/%08x`, `[FW] Flashing`,
`[FW] INTERNAL FLASH WRITING error`, `[FW] UPDATE BOOT CRC Failed`, and the
boot-mode names `FIRST_BOOT`, `NORMAL_BOOT`, `UPDATE_BOOT_1`,
`UPDATE_BOOT_2`, `DEFAULT_BOOT`, `BOOTHELLO`. This describes a classic
A/B-style updater: a new application image is staged on **external** flash
(`Can't open ext. flash` implies a SPI/QSPI external flash chip the
bootloader also talks to), its version and CRC are checked against the
internal copy (`[CRC] FWBLK%d CRC %s`, `[CRC] Internal vs FWBLK%d`), the
internal flash is erased and rewritten, and a post-write compare/CRC gate
(`[FW] INTERNAL FLASH COMPARING error`, `[FW] UPDATE BOOT CRC Failed`) must
pass before the new image is trusted. The boot-mode string set
(`FIRST_BOOT`/`NORMAL_BOOT`/`UPDATE_BOOT_1`/`UPDATE_BOOT_2`/`DEFAULT_BOOT`)
is **inferred** to be a persisted state machine (most likely itself an entry
in the `DBLIB`/flash key-value store described in `05-storage-and-flash.md`)
that survives reboots across an update attempt, but this task did not trace
the actual mode-selection code because it falls in the undiscovered tail of
the bootloader's function space (see below).

`[Withings] Bootloader version : %d` and the version-mismatch check both
corroborate the container's own `bl.detail = 8` field from `01-container.md`
— i.e. "bootloader version 8" is both the container metadata and a value
this exact bootloader image prints about itself.

The hard-fault/NMI strings in the bootloader
(`UNHANDLED NMI EXCEPTION`, `[Hard fault handler: %p]`, `BFAR = %08x`,
`CFSR = %08x`, `HFSR = %08x`, `DFSR = %08x`, `AFSR = %08x`, `SP   = %08x`)
are the standard Cortex-M fault-register names, which is further (weak,
corroborating) **observed** evidence this is a genuine Cortex-M core, not
just a caller-asserted profile.

## Open questions — coverage gap (important, read before trusting any "no X was found" claim)

**Observed**: the centrally-produced Ghidra auto-analysis did not find
functions across the *entire* code range of any of the three ARM/Thumb
sections. The highest-addressed function Ghidra recognised, versus the
section's real end address:

| Section | Highest recognised function | Section's real end | Gap |
| --- | --- | --- | --- |
| `application` | `0x805e100` | `0x8075a80` (`0x8004000+0x759c0`... i.e. `0x68`-relative end of the app payload) | ~94 KiB of the ~470 KiB application never got a Ghidra function |
| `bootloader` | `0x8002d08` | `0x8004000` | ~5 KiB of the 16 KiB bootloader never got a function |
| `wifi` | `0x5efda` | `0x6ad14` | ~11 KiB tail never got a function |

This was cross-checked two ways: the `decompile-index.json` function list
(2416/143*/1531 functions respectively; *136 real + 7 `EXTERNAL:` stub
entries into RAM addresses `0x20000078` etc., which are not code in this
image at all) and the raw `list_procedures` evidence both stop at the same
addresses, so this is Ghidra's own auto-analysis function search giving up,
not a `decompile_all` selection limit.

This matters because essentially every string this task used to ground the
Withings cloud protocol, the WICED Wi-Fi host driver, TLS/picotls, the BLE
GATT/SMP code and the on-device screen state machine (`04`–`09`) sits in
`application` at addresses **above** `0x805e100` — i.e. **the code that
implements those subsystems was never decompiled in the central run**, and
could not be attributed to specific function addresses in this pass. The
`functions.md` table for `application` therefore only covers the lower
~62% of the section (startup, libc-style primitives, and whatever
higher-level code Ghidra's linear/recursive sweep did reach before stopping);
everything this document and `04`–`09` say about cloud/Wi-Fi/BLE/display
*behaviour* is grounded in **strings and library-identity evidence only**,
not in decompiled call graphs, and is marked as such throughout.

*Unknown*: why Ghidra's auto-analysis stopped at those specific addresses in
all three sections (a plausible, unconfirmed guess is that a large
data-dominated run — e.g. a string/constant table, a certificate store, or a
lookup table — sits right at each boundary and defeated the linear sweep's
resumption into the following code region; this was not independently
verified, and doing so would require a fresh, targeted disassembly pass the
brief asks not to re-run in bulk). Resolving it was out of scope for this
pass.
