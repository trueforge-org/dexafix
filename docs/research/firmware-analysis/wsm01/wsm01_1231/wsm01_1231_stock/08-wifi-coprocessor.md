# 08 — Wi-Fi coprocessor blob

Static analysis. The `wifi` section is a data blob, not decompiled (correctly — it
is not this MCU's code).

## The `wifi` section (observed)

- Container record: kind `0x100003`, file range `0x35DC0`–`0x3A27E`, **17598
  bytes**, CRC-32 `0xC0F6E901` (matches with 2 trailing padding bytes),
  version 0.
- SHA-256: `8f7e63e24459339916a5cdcf7ec4f82fcdf705399c84dc1c48f0abc91190af71`.
- Byte entropy 6.72 bits/byte over 18 KiB — moderately high, uniform (no
  low-entropy runs), i.e. compressed or dense code/data.

## Architecture (observed)

`inspect_firmware_architecture_candidates` returns **no match** for every
detector:

- not a Cortex-M vector table (so not armv7-m like the other two sections),
- not an ELF32/64, not a U-Boot uImage, not an ESP-IDF image,
- no recognised instruction-prologue signature.

Strings extraction yields only short high-entropy fragments (no readable
identifiers). The ISA and vendor are **unknown** from this image alone. (observed)

## Role (inferred)

- It is the firmware for a **separate Wi-Fi module** on the board. The MCU stages
  and flashes it via the `wifi_address` / `wifi_size` values and the `[INIT
  UPDATE]` path (see `07-firmware-update-and-bootloader.md`).
- **All networking lives here, not in the MCU application.** No HTTP, URL,
  `/once`, `/session`, `Host:`, `wbsapi`, TLS or cloud string exists in any
  section (verified by searching all three). Therefore the Withings cloud/owner
  protocol, the `/once` and `/session` login hash, the roster parser and TLS
  verification — the things the brief lists as "cloud protocol" — are **not
  present in decompilable form** in this image. They would be inside this Wi-Fi
  blob (or handled wholly cloud-side). (observed absence; inferred location)

## Open questions

- Which Wi-Fi chip (and thus which ISA) this blob targets. Candidates common to
  Withings devices of this era are not confirmable from the bytes here.
- Whether the blob is compressed/encrypted on top of being an unknown ISA.
