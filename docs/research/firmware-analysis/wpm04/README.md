# Blood Pressure Monitor Core (WPM04) — firmware preparation notes

Model-level preparation for the BPM Core (WPM04). This page is **tracked by git** and rendered by the
app; it records what is known and what is still unknown. Raw artifacts for any sample still belong under
`docs/research/firmware-analysis/_local/wpm04/`, which is ignored by git.

This page is not a catalog entry and not a specimen report: no WPM04 stock
firmware sample exists in this repository, and no genuine public firmware URL
for it is documented anywhere here.

## What is known (from repo sources only)

| Fact | Value | Source |
| --- | --- | --- |
| Device | Blood Pressure Monitor Core (WPM04) | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Radios | Wi-Fi + BLE | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Cloud import | Supported via the public Withings API | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware version | none known | — |
| Public firmware address | None known | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) |
| Firmware URL fetch security standard | Likely standard 1 (MAC + secret, no client certificate) — inferred: Withings tends to introduce newer security standards with newer models past a cut-off date, and the BPM Core is a newer Wi-Fi + BLE device; no reverse-engineering source confirms this | — |
| Bluetooth stack | Likely open — inferred: directly framed WPP messages over BLE, no application-level TLS envelope; no reverse-engineering source confirms this | — |
| Bluetooth identifiers | Not documented | — |

No reverse-engineering source covers the BPM Core specifically. GitHub code search for
`cdnfw.withings.net/wpm04`, the Wayback Machine's CDX index of `withings.net`, and general web
search all came up empty ([`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md)
§10.3).

## Status

Architecture: unknown. Format: unknown. Version: unknown.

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
docs/research/firmware-analysis/_local/wpm04/
  <sample-id>/
    source/          # the original stock file, untouched (copy here before any handling)
    work/            # read-only outputs of the intake checklist only
```

Git ignores `_local/`, so these directories are never committed or rendered. Back up this work before
moving it: git cannot recover ignored files.

[Back to the firmware catalog](../README.md).
