# Blood Pressure Monitor Pro 2 / BPM Vision (WPM07) — firmware preparation notes

Model-level preparation for the BPM Pro 2 / BPM Vision (WPM07). This page is **tracked by git** and rendered by the
app; it records what is known and what is still unknown. Raw artifacts for any sample still belong under
`docs/research/firmware-analysis/_local/wpm07/`, which is ignored by git.

This page is not a catalog entry and not a specimen report: no WPM07 stock
firmware sample exists in this repository, and no genuine public firmware URL
for it is documented anywhere here.

## Naming

**WPM07 is the regulatory/FCC model code** (FCC filing XNAWPM07, titled "BPM Pro 2", the clinical
channel variant that adds a cellular daughtercard). **WPM08 is the firmware and wire-protocol
namespace** used by the same hardware family for the consumer product (BPM Vision). The two spellings
occur in different namespaces and should not be silently treated as an error — the CDN path would use
`wpm08/`, not `wpm07/`.

| Fact | Value | Source |
| --- | --- | --- |
| Device | Blood Pressure Monitor Pro 2 / BPM Vision | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Regulatory model | WPM07, reference WPM07-08 | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| FCC ID | XNAWPM07 (2024) | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware namespace | WPM08 (wire protocol), WM08 (application firmware-check) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| Radios | Wi-Fi + BLE, no TLS-over-BLE in the captured setup | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Cloud import | unconfirmed | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware version | none known under WPM07; see WPM08 for version 221 | — |
| Public firmware address | None known | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware URL fetch security standard | Likely MAC + secret + device-proof challenge — inferred: WPM07 is the regulatory sister device of WPM08 (BPM Vision), which uses challenge-bound Ed25519 device-proof signing over a fresh challenge; no reverse-engineering source confirms this for WPM07 specifically | — |
| Bluetooth stack | Likely open — inferred: WPM08, the same hardware family under its firmware namespace, uses directly framed WPP messages over BLE with no TLS-over-BLE; no reverse-engineering source confirms this for WPM07 specifically | — |

See the [BPM Vision (WPM08)](wpm08/README.md) page for the firmware version 221 that belongs to this
same hardware family.

## Status

Architecture: unknown. Format: unknown. Version: unknown (under WPM07 naming).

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
docs/research/firmware-analysis/_local/wpm07/
  <sample-id>/
    source/          # the original stock file, untouched (copy here before any handling)
    work/            # read-only outputs of the intake checklist only
```

Git ignores `_local/`, so these directories are never committed or rendered. Back up this work before
moving it: git cannot recover ignored files.

[Back to the firmware catalog](../README.md).
