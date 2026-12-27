# ws50_1701_stock — Withings WS-50 (WBS02) firmware 1701

- **File**: `firmware-files/ws50_1701_stock.bin`, 752,636 bytes.
- **Whole-file SHA-256**: `16607187478ebf66230baf5c799ed03acb60dd83ce9b08483a26d96fd31f1215`.
- **Model**: WS-50 / Withings body-analysis scale, internal model code
  `WBS02` (`pkg/withings/model/firmware.go`), firmware version **1701**,
  confirmed directly by the literal string `WS50SCREEN` inside the image
  (`strings.md`).
- **Transport**: plain **HTTP** (no evidence found in this pass that the
  scale itself uses HTTPS for its own login/measurement traffic, though the
  firmware links an HTTPS URL-builder and a small X.509/crypto library —
  see `04-network-and-login.md`).
- **Login hash**: the brief's "MD5 login hash" expectation was **not**
  directly confirmed by string evidence; what is directly observed is a
  `method=sha` challenge/response query template plus a generic crypto-OID
  table that merely *names* MD5 among several hash algorithms. See
  `04-network-and-login.md`, "reconciling MD5 vs SHA" — flagged as an open
  question, not resolved in this pass.

## Summary

This is the legacy four-section Withings scale container
(`application`/`wifi`/`bluetooth`/`bootloader`), structurally identical in
layout to the WS-30 image already analysed in this project
(`ws30_921_stock`), and in fact shares **byte-identical** `wifi` and
`bluetooth` radio sections with it. The `application` section is a
symbol-less ARMv7-M/Thumb bare-metal firmware (no RTOS fingerprint beyond
its own task names) running at load base `0x4000`, with a Broadcom
BCM4330-class Wi-Fi combo chip, an opaque Bluetooth radio blob, a small
16 KiB dual-image CRC-checking bootloader at base `0x0`, and a rich
engineering debug console reachable over UART (raw HCI, SDIO, ADC, flash
dump and forced-screen commands). The firmware implements the Withings
cloud protocol as HTTP form-POST `action=…` calls to
`wbs02-ws.withings.net/cgi-bin`, a device-roster (`getforscale`), a
weather-forecast fetch for the display, and a Wi-Fi-firmware-update path
with its own CRC/dual-bank scheme separate from the main-image bootloader's.

## Headline findings

1. **Container parses cleanly** under both the central byte-map
   (`sections.json`) and DexaFix's own `pkg/yow/patch` legacy-container
   checker; every byte of the 752,636-byte file is accounted for, including
   a 2-byte pad after the `bluetooth` section that the device's own CRC
   check (`crc_matches_with_padding_bytes: [2]`) also covers
   (`01-container.md`).
2. **`go run ./tools/yowfirmware inspect --model WS50 …` reports "Runtime
   or bootloader version differs"** — expected, not a bug: this image
   (version 1701) is older than the only baseline YOW currently pins for
   WBS02 (version 1721, `pkg/yow/profile/firmware.go`), so the
   radio/bootloader-identity comparison against that specific pinned
   baseline fails by design, while every container-shape check the tool
   performs along the way succeeds (`01-container.md`).
3. **Load base `0x4000` for `application` is confirmed**, reconciling a
   surface discrepancy between `sections.json`'s `assumed_base` (which
   matches) and the independent architecture-candidate detector's own
   generic `0x0` default guess, by cross-checking against
   `pkg/yow/patch/legacy.go`'s structural stack-pointer/reset-vector checks,
   which only pass at base `0x4000` (`02-memory-and-boot.md`).
4. **`wifi` and `bluetooth` sections are byte-identical to
   `ws30_921_stock`'s** — the same Broadcom radio firmware and Bluetooth
   blob ship across at least these two scale models (`01-container.md`,
   `functions.md`).
5. **100% of all functions in the three decompiled sections are
   covered** (2,380 in `application`, 637 in `wifi`, 88 in `bootloader` —
   3,105 total, 0 decompile failures); `bluetooth` has no decompiled
   functions by design (data/radio blob, `kind: 0x100003`).
6. The cloud protocol, Wi-Fi/BT setup flow, firmware-update scheme,
   measurement/display subsystem and the engineering debug console are all
   documented from direct string evidence in `04`–`07`; **no function body
   was traced end-to-end** to a specific protocol step in this pass (see
   "Open questions").

## Coverage

| Section | Functions | Decompiled | Failures | Named (non-`FUN_*`) |
| --- | --- | --- | --- | --- |
| `application` | 2,380 | 2,380 (100%) | 0 | 28 |
| `wifi` | 637 | 637 (100%) | 0 | 1 |
| `bootloader` | 88 | 88 (100%) | 0 | 14 |
| `bluetooth` | n/a (data blob, not decompiled by design) | — | — | — |

(The "1 failure" that a naive journal-line-count would suggest per section
is actually a `header` metadata record in `decompile-journal.jsonl`, not a
function; see `functions.md`.)

## Open questions

- Whether the login hash is actually MD5, SHA (per the `method=sha` string),
  or both depending on the step — not traced to a specific hashing function
  (`04-network-and-login.md`).
- The exact wire format `getforscale` returns for the user roster (field
  names/count) — no matching strings found.
- Which transport the `hcicmd`/`hcicmd2` HCI console commands actually use
  to reach the Bluetooth radio (UART vs SDIO) — not determined from
  strings alone.
- Whether the bootloader's on-device CRC scheme is literally the same
  CRC-32 variant as the container-level CRCs `pkg/yow/patch` checks, or a
  separate implementation — plausible but not independently verified.
- What `wifi_crc_1` vs `wifi_crc_2` actually cover in the Wi-Fi-firmware
  update path (header vs payload, or two redundant copies) — not
  disambiguated.
- What the `CO2 BUTTON` physical button does on a body-composition scale
  with no documented air-quality sensor — possibly inherited naming from a
  shared firmware codebase and unused on this model.
- The content of the one flagged high-entropy run in `application`
  (7,168 bytes at load address `0x66000`) — no strings inside it; not
  identified as a specific key/cert/compressed table.
- No full call graph, no cross-reference from a specific string to the
  specific function that references it, and no instruction-level trace of
  any function were built in this pass; the "optional, deeper REA" helper
  (`rea_batch.py`) was **not** invoked. All subsystem findings in `04`–`07`
  are string-level evidence, clearly marked as such, not function-level
  confirmation.

## How to reproduce

- Byte map / evidence: already produced centrally, see
  `evidence/sections.json` and `evidence/<section>/*.json`.
- Strings in this report: `strings -a -n4 sections/application.bin |
  grep -i …` (or `-n5`/`-n6` for the longer banner strings), and the same
  against `sections/bluetooth.bin` (returns nothing ≥4 chars).
- Container/parser cross-check:
  `cd /workspaces/dexa-fix && go run ./tools/yowfirmware inspect --model
  WS50 firmware-files/ws50_1701_stock.bin` (read-only; reports the expected
  "Runtime or bootloader version differs" for this older, unpinned stock
  version — see headline finding 2).
- Section-identity cross-check:
  `sha256sum firmware-files/ws50_1701_stock/sections/{wifi,bluetooth}.bin
  firmware-files/ws30_921_stock/sections/{wifi,bluetooth}.bin` (confirms the
  byte-identical radio sections).
- Function inventory / coverage counts: iterate
  `decompiled/<section>/decompile-index.json`'s `functions` array (`len`,
  `body.available`, and filter `name` not starting with `FUN_`), and
  `decompile-journal.jsonl` (first line is a `header` record, not a
  function).
