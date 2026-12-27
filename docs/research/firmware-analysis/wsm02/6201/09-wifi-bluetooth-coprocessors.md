# The `wifi` and `bluetooth` sections: vendored Broadcom radio firmware, shared with `WBS04`

## Byte-identical to `WBS04`

**Observed**: both sections are byte-for-byte identical to the already-analysed `WBS04`
(`wbs04_2231_stock`) image's sections of the same name:

| Section | This image's SHA-256 | `WBS04`'s SHA-256 | Identical? |
| --- | --- | --- | --- |
| `wifi` | `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af` | `a85fe6d9393a932711513ca4efb9164524ce1cf0dba15eb897852792c2a309af` | yes |
| `bluetooth` | `6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74` | `6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74` | yes |

The folder's own `evidence/wifi/copied-from.txt` and `evidence/bluetooth/copied-from.txt` record
this directly: *"identical section, analysed as wbs04_2231_stock/wifi"* and *"...bluetooth"*
respectively — this pass's evidence for these two sections was carried over, not re-run, per the
brief's instruction not to re-run the bulk decompile, and is re-confirmed here by independently
recomputing both SHA-256 values from each image's own carved `sections/*.bin` file.

**This means `WSM02` (a sleep-tracking mat) and `WBS04` (a weighing scale) share the exact same
Wi-Fi/Bluetooth combo-chip firmware blob**, despite being functionally unrelated products — strong
evidence both use the same physical Wi-Fi/Bluetooth radio module (most likely a Broadcom/Cypress
BCM4343x-family combo chip, per `WBS04`'s own identification of its `wifi` section as a "Broadcom
BCM43430A1 Wi-Fi co-processor ucode blob" and its `bluetooth` section as a "Broadcom BCM4343A1
Bluetooth patch blob"), reused as a stock radio module across Withings' product line rather than
redesigned per product. This is **inferred** by analogy to `WBS04`'s own identification work, not
independently re-derived from these bytes in this pass (which would be redundant with that
existing analysis).

## Why these are not main-MCU code

As `WBS04`'s own `09-wifi-bluetooth-coprocessors.md` found: despite `sections.json` labelling both
with `assumed_variant: armv7-m` and `assumed_base: 0x0` (the carving step's generic default for
an unrecognised blob), these are **not** boot images for this device's own main application MCU.
They are vendored, third-party firmware for the **separate CPU cores inside the Wi-Fi/Bluetooth
combo radio chip** — `wifi` for its WLAN subsystem, `bluetooth` for its Bluetooth Controller/HCI
subsystem — pushed into the radio chip by the main MCU's driver code at runtime (the `wwd_`-
prefixed WICED driver glue documented in `03-architecture.md` and `05-network-protocol.md`), not
executed in place on the main MCU.

`bluetooth` has **no recovered function graph** (`decompiled/bluetooth/` does not exist for this
image, matching `WBS04`'s own finding that no Cortex-M vector table was found in that blob) —
consistent with it being an opaque HCI firmware-download image for the radio chip's own
(non-Cortex-M, or at least non-recognised) internal processor, not a disassemblable application.
`wifi` **does** have a recovered function graph (1,411/1,412 functions decompiled; see
`functions.md`), the same situation `WBS04`'s review flagged as "superficially matching a Cortex-M
vector-table shape" despite being radio ucode, not main-MCU boot code — this pass treats that as
already resolved by `WBS04`'s own analysis, not re-litigated here.

## What this corroborates for the main-application identification

Because the radio firmware is identical across both products, **none of the strings or functions
in `wifi`/`bluetooth` are specific to the Sleep Analyzer** — every piece of evidence in `README.md`
for "this is a sleep mat, not a scale" comes from the **application** section only
(`08-measurement-display-power.md`'s pressure/sleep/apnea strings, the complete absence of
weight/impedance/body-composition strings, `07-ble-setup.md`'s `WPP_CMD_WSM_GENERAL_SETTINGS`
command name, and `05-network-protocol.md`'s `wsm02-bs%s.withings.net` host string).

## This radio firmware is shared across several products, not just `WBS04`

**Observed**: checking every other image's own `evidence/sections.json` in this repository's
`firmware-files/` tree for the same two SHA-256 values found the identical `wifi` blob reused by
`WBS04`, `WBS05` (`wbs05_1651_stock`) and `WBS06` (`wbs06_1181_stock`); the identical `bluetooth`
blob reused by `WBS04` and `WBS05`. `WSM02` is the only **non-scale** product in that set. This
further supports treating the radio module as a stock, cross-product component, not something
specific to any one product line.

## Open questions

- The exact Broadcom/Cypress chip part number (carried over as an open question from `WBS04`'s own
  review, not independently re-derived here).
- Why `wbs06_551_stock` has the same `wifi` blob but was not checked for the `bluetooth` one in
  this quick pass (its `sections.json` was not opened for the `bluetooth` entry specifically) —
  left for a future pass, not central to this device's own identification.
