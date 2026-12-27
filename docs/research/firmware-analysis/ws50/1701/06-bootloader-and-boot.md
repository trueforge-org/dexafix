# WS-50 (WBS02) firmware 1701 — bootloader and main-image boot/update

See `02-memory-and-boot.md` for the confirmed load base (`0x0`), vector
table (reset `0xfc4`, SP `0x20010000`) and size (16,384 bytes, container
version word `12`) of the `bootloader` section. This page covers its
behaviour as inferred from its 88 decompiled functions' strings; no
function body was walked line-by-line in this pass (that is listed as an
open question in `README.md`).

## Boot sequence (inferred)

1. Reset vector `0xfc4` (own address space, base `0x0`) runs first — this is
   the second-stage bootloader, occupying the low 16 KiB of the MCU's
   flash (below the `application` section's base `0x4000`; see
   `02-memory-and-boot.md` for why `0x0` and `0x4000` do not overlap).
2. `"BOOTHELLO"` — a handshake/banner string logged on entry (**inferred**
   to be a startup banner from its name and isolation among otherwise
   binary-looking strings; not confirmed against a specific print call).
3. The bootloader validates one or more candidate application images by
   CRC before jumping to the application's reset vector (`0x1461c`,
   `02-memory-and-boot.md`):
   - `"[CRC INTERNAL FW CHECKING]"` — checks the application image already
     in internal flash (the normal "just boot it" path).
   - `"[CRC EXTERNAL FW1 CHECKING]"`, `"[CRC EXTERNAL FW2 CHECKING]"`,
     `"[CRC EXTERNAL FW CHECKING] unsupported"` — checks one or two
     candidate images staged in **external** flash (an update just
     downloaded by the application and waiting to be installed), with an
     "unsupported" branch for a configuration this bootloader build does
     not handle.
   - `"CRC 1 mismatch (smallest fw)"` / `"CRC 1 Ok (smallest fw)"` and
     `"CRC 2 mismatch (biggset fw)"` [sic, observed exactly as spelled] /
     `"CRC 2 OK (biggest firmware)"` — two image slots distinguished by
     size ("smallest"/"biggest"), each independently CRC-checked.
   - `"CRC Mismatch !"`, `"CRC Ok"`, `"CRC not calculated, no external CRC
     !"` — generic pass/fail/skip outcomes.
4. `"DEFAULT_BOOT"` and `"Blank/corrupted area"` / `"Cannot open flash"`
   — a fallback path when the normal image(s) fail validation or the flash
   read itself fails, presumably booting a last-known-good or a minimal
   recovery image (**inferred**; which image "default boot" actually means
   was not determined — open question).
5. Once a validated image is selected, control transfers to its reset
   vector; for the main application this is `0x1461c` (confirmed structurally
   by `pkg/yow/patch/legacy.go`'s own reset-vector bounds check passing on
   this file, `01-container.md`).

## Relationship to the container-level CRCs (`01-container.md`)

The container header's CRC scheme (header CRC at `0x28`, record-table CRC at
`0x80`, per-section CRCs, whole-file CRC at `file_len-4`) is what a *host
tool* (and `pkg/yow/patch`) uses to validate a downloaded `.bin` file as a
complete container before ever writing it to the device. The *bootloader's*
own CRC checks above are necessarily a **separate, on-device** scheme
operating directly on raw flash contents after the container has already
been unpacked into internal/external flash section-by-section (a bootloader
executing from 16 KiB of flash has no reason to re-parse a 752 KB
host-side container format) — the two schemes are related in spirit
(CRC-gated acceptance of a new image) but are **not shown to be the same
CRC call or the same byte ranges** in this pass; confirming that would need
tracing the bootloader's CRC functions and comparing their polynomial/seed
against the container CRC-32 used in `legacy.go` (both are very likely the
same simple CRC-32 variant used throughout this firmware family, but that
equivalence was not independently verified here — open question).

## Battery / power strings seen nearby (bootloader-adjacent, `application`-side)

`"Battery level not found"`, `get_battery` (console command, `"get_battery:
get battery level"`) and `batterylvl=%d` (in the cloud `action=new&…`
template, `04-network-and-login.md`) show a battery-level read feeding both
the console and the cloud "new device" announcement; no boot-time
battery-level gating (e.g. refusing an update below some charge threshold)
was found as a string (open question; would need tracing update-trigger
functions, not done in this pass).
