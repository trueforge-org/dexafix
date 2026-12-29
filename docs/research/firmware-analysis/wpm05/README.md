# Blood Pressure Monitor Connect (WPM05) — firmware preparation notes

Model-level preparation for the BPM Connect (WPM05). This page is **tracked by git** and rendered by the
app; it records what is known and what is still unknown. Raw artifacts for any sample still belong under
`docs/research/firmware-analysis/_local/wpm05/`, which is ignored by git.

This page is not a catalog entry and not a specimen report: no WPM05 stock
firmware sample exists in this repository, and no genuine public firmware URL
for it is documented anywhere here.

## What is known (from repo sources only)

| Fact | Value | Source |
| --- | --- | --- |
| Device | Blood Pressure Monitor Connect (WPM05) | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Radios | Wi-Fi + BLE | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Cloud import | Supported via the public Withings API | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware version | 1501 | [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |
| File size | 950,756 bytes (`0xE81E4`) | [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |
| SHA-256 | `ba5daa1fc92e6dbc246f73ef57170d4ce175b1e687206c7af751a5283889b307` | [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |
| File name notation | `wpm05_1501_[REDACTED].bin` (suffix withheld) | [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |
| Public firmware address | None — the 6-char download suffix is redacted by the only source | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) |
| Firmware URL fetch security standard | Standard 1: needs MAC + secret, no client certificate | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) §4; [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |
| Bluetooth stack | Open — directly framed WPP messages over BLE; no application-level TLS envelope is visible in the captured setup ([`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md)) | [`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md) |

The package is independently verified Ed25519-signed. The signing may be signed-but-static; the study
did not observe a `0x09B2`/`0x09C1` challenge-bound exchange for WPM05 ([`withings-ble-protocol-study/docs/BPM_CONNECT.md`](../../../../research/withings-ble-protocol-study/docs/BPM_CONNECT.md)).

## What a lookup needs

The one reliable route to the suffixed address is the device itself: a scale logs in
(`POST /once`, then `/session` with `hash = H(mac:secret:once)`), reports an older `currentfw`, and
the session reply carries the offer in `syp.blc` (the URL) and `syp.sha1`. This requires the unit's
**MAC and per-device secret**, which are not published anywhere in this repository or its research
sources — they live only inside the device and reading them out needs a physical unit
([`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) §4).

## Status

Architecture: unknown. Format: unknown. Version: 1501 (known, but no downloadable address).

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
docs/research/firmware-analysis/_local/wpm05/
  <sample-id>/
    source/          # the original stock file, untouched (copy here before any handling)
    work/            # read-only outputs of the intake checklist only
```

Git ignores `_local/`, so these directories are never committed or rendered. Back up this work before
moving it: git cannot recover ignored files.

[Back to the firmware catalog](../README.md).
