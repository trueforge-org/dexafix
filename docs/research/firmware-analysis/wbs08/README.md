# Body Scan (WBS08) — firmware preparation notes

Model-level preparation for the Body Scan (WBS08). This page is **tracked by git** and rendered by the
app; it records what is known and what is still unknown. Raw artifacts for any sample still belong under
`docs/research/firmware-analysis/_local/wbs08/`, which is ignored by git.

A stock WBS08 image is now analysed: see the [3201 catalog entry](3201/README.md) for the full
static analysis, and [`firmware-offer.md`](firmware-offer.md) for how it was obtained. This page
keeps the model-level background and the read-only intake checklist. The observed
[Bluetooth debug dump](bluetooth-debug-dump.md) is documented separately,
including decoded records, field layouts and how to repeat the capture with
`dexafix-scale-diag`.

## What is known (from repo sources only)

| Fact | Value | Source |
| --- | --- | --- |
| Device | Body Scan (WBS08) | `pkg/yow/bridge/ble/ble.go` (`withingsModels[10]`) |
| Model ID | `10` | `pkg/yow/bridge/ble/ble.go` |
| FCC ID | `XNAWBS08` (2023, permissive change) | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Radios | Wi-Fi + BLE | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Cloud import | Supported via the public Withings API | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Bridge / wire protocol | **Not supported.** DexaFix refuses the scale ("This is a Body Scan (WBS08), which is not supported …") | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md); [`admin/12-yow-scales.md`](../../../admin/12-yow-scales.md) |
| Stock firmware | Version **3201** analysed | [3201 entry](3201/README.md), [`firmware-offer.md`](firmware-offer.md) |
| Impedance frequencies | 5, 6.25, 50 and 250 kHz are kept; whether the WBS15's 1, 500 and 800 kHz can be added | [comparison with the WBS15](3201/18-wbs15-comparison.md) |
| Main MCU | ARM Cortex-M, NXP Kinetis (inferred) | [3201 memory and boot](3201/02-memory-and-boot.md) |
| `wbs08/wbs08_1181.bin` | Placeholder fixture in YourOwnWeigh's tests; not a real release | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) |

The repository identifies `wbs08/wbs08_1181.bin` as a placeholder, not a real firmware file. No network check
for a WBS08 address has been made as part of this page, and none is claimed here.

## Status

Architecture: ARM Cortex-M (NXP Kinetis, inferred). Format: Withings TLV container with an outer
preamble and a whole-file trailer CRC. Version: 3201. Full analysis in the
[3201 entry](3201/README.md).

Do not treat the cloud-import path as firmware access: it is a different, already-authenticated channel
to Withings' cloud, not the scale's wire protocol, and it yields no stock image.

## Read-only intake checklist (once a sample exists)

This first pass is inventory and file inventory only: identify the file and record what it is. Do not
flash or execute the sample, and do not open or modify its contents beyond reading size and hash.

| # | Check | Record |
| --- | --- | --- |
| 1 | Source of the file (manufacturer, user, URL) | source name/date |
| 2 | Date received and reported version | reported version string |
| 3 | File size in bytes | size |
| 4 | SHA-256 (lower-case hex) | hash — identity only, not authenticity |
| 5 | Benign file-type / outer-container identification | container name, if recognizable |

Size and SHA-256 establish identity between two copies of the same bytes; they do not prove the file is
genuine or untampered. Keep the original file byte-for-byte and never write into it.

## Directory layout (per sample)

Store each sample under its own source/work pair, kept offline and isolated from the rest of the repo:

```text
docs/research/firmware-analysis/_local/wbs08/
  <sample-id>/
    source/          # the original stock file, untouched (copy here before any handling)
    work/            # read-only outputs of the intake checklist only
```

Git ignores `_local/`, so these directories are never committed or rendered. Back up this work before
moving it: git cannot recover ignored files.

[Back to the firmware catalog](../README.md).
