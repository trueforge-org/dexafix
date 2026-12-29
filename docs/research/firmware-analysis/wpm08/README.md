# Blood Pressure Monitor Vision (WPM08) — firmware preparation notes

Model-level preparation for the BPM Vision (WPM08). This page is **tracked by git** and rendered by the
app; it records what is known and what is still unknown. Raw artifacts for any sample still belong under
`docs/research/firmware-analysis/_local/wpm08/`, which is ignored by git.

This page is not a catalog entry and not a specimen report: no WPM08 stock
firmware sample exists in this repository, and no genuine public firmware URL
for it is documented anywhere here.

## Naming

**WPM07 is the regulatory/FCC model code** (FCC filing XNAWPM07, "BPM Pro 2"); **WPM08 is the firmware
and wire-protocol namespace** for the consumer product sold as BPM Vision. They refer to the same
hardware family, in different namespaces — the CDN path would use `wpm08/`, not `wpm07/`.

## What is known (from repo sources only)

| Fact | Value | Source |
| --- | --- | --- |
| Device | Blood Pressure Monitor Vision (WPM08) | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Regulatory model | WPM07, reference WPM07-08, FCC XNAWPM07 | [`developer/21-more-withings-devices-plan.md`](../../../developer/21-more-withings-devices-plan.md) |
| Firmware namespace | WPM08 (image and protocol paths), WM08 (application firmware-check) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| Firmware version | 221 | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| Retained older build | 121 (component header CRC `31441CCD`, no file hash) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| File size (221) | 1,247,316 bytes (`0x130854`) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| SHA-256 (221) | `51c582f252c52ddb15185970cf0d39986c8b6d5aff6fb086ecc1da8de55e1830` | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| File name notation | `wpm08_221_[REDACTED].bin` (suffix withheld) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| Public firmware address | None — the 6-char download suffix is redacted by the only source | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) |
| Firmware URL fetch security standard | MAC + secret + device-proof challenge-response (0x09B2 Ed25519 signing over a fresh challenge); no TLS client certificate involved — closer to standard 1 with added replay protection, not standard 3 (WBS15-style cert) | [`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) §4; [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |
| Bluetooth stack | Open — directly framed WPP messages over BLE; the study explicitly states the Body Scan 2 TLS-over-BLE transport must not be copied into BPM Vision's setup as though established here ([`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) §3.3) | [`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md) |

The image uses a little-endian version-1 container with a 100-byte directory, five 20-byte entries,
and matching header + component CRC-32s (corruption detection, not signature authorization).
Challenge-bound Ed25519-signed update approval is used
(`SHA-512(firmware)[64] || device MAC[6] || fresh_update_challenge[32]`)
([`withings-ble-protocol-study/docs/BPM_VISION.md`](../../../../research/withings-ble-protocol-study/docs/BPM_VISION.md)).

## What a lookup needs

The one reliable route to the suffixed address is the device itself: a scale logs in
(`POST /once`, then `/session` with `hash = H(mac:secret:once)`), reports an older `currentfw`, and
the session reply carries the offer in `syp.blc` (the URL) and `syp.sha1`. This requires the unit's
**MAC and per-device secret**, which are not published anywhere in this repository or its research
sources — they live only inside the device and reading them out needs a physical unit
([`developer/33-firmware-download-sources.md`](../../../developer/33-firmware-download-sources.md) §4).

## Status

Architecture: unknown. Format: unknown. Version: 221 (known, but no downloadable address).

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
docs/research/firmware-analysis/_local/wpm08/
  <sample-id>/
    source/          # the original stock file, untouched (copy here before any handling)
    work/            # read-only outputs of the intake checklist only
```

Git ignores `_local/`, so these directories are never committed or rendered. Back up this work before
moving it: git cannot recover ignored files.

[Back to the firmware catalog](../README.md).
