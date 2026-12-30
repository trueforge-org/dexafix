# Stock firmware catalog

Static inventory of 22 firmware images. The original images and working
artifacts are not included. See the [analysis process](../../developer/32-firmware-analysis.md).

## Thermo thermometer (SCT01)

- [Firmware 1401](sct01/1401/README.md)

## Withings Home camera (WBP02)

- [Firmware 168](wbp02/168/README.md)

## Body Cardio scale (WBS04)

- [Firmware 1751](wbs04/1751/README.md)
- [Firmware 2231](wbs04/2231/README.md)

## Body+ scale (WBS05)

- [Firmware 1651](wbs05/1651/README.md)

## Body+ scale (WBS05S) (WBS05S)

- [Firmware 171](wbs05s/171/README.md)

## Body scale (WBS06)

- [Firmware 551](wbs06/551/README.md)
- [Firmware 1181](wbs06/1181/README.md)

## Body Scan scale (WBS08)

- [Firmware 3201](wbs08/3201/README.md)

## Body Smart scale (WBS13)

- [Firmware 1311](wbs13/1311/README.md)

## WS-30 scale (WS30)

- [Firmware 921](ws30/921/README.md)

## WS-50 scale (WS50)

- [Firmware 1521](ws50/1521/README.md)
- [Firmware 1701](ws50/1701/README.md)
- [Firmware 1721](ws50/1721/README.md)

## Aura Connected Alarm Clock (WSD01)

- [Firmware 607](wsd01/607/README.md)
- [Firmware 905](wsd01/905/README.md)
- [Firmware 1008](wsd01/1008/README.md)
- [Firmware 1206](wsd01/1206/README.md)

## Aura sleep mat (WSM01)

- [Firmware 711](wsm01/711/README.md)
- [Firmware 1231](wsm01/1231/README.md)

## Sleep / Sleep Analyzer mat (WSM02)

- [Firmware 1531](wsm02/1531/README.md)
- [Firmware 6201](wsm02/6201/README.md)

## Body Scan (WBS08) — supplementary research

The stock image is the [3201 entry](wbs08/3201/README.md) above. These pages hold additional
model-level and on-device research for the WBS08:

- [Preparation notes](wbs08/README.md): model-level background and the read-only intake checklist.
- [Bluetooth debug dump](wbs08/bluetooth-debug-dump.md): observed WBS08
  debug-dump container, decoded records, field layouts and capture procedure.

## Blood pressure monitors (WPM series) — preparation notes

No WPM-series stock firmware sample exists in this repository, and no genuine
public firmware address is documented for any WPM model. Each page below is
model-level preparation only, recording what is known and what is still unknown.

- [BPM Core (WPM04)](wpm04/README.md): model-level, not a stock entry. No version or address known.
- [BPM Connect (WPM05)](wpm05/README.md): model-level, not a stock entry. Version 1501 known (size and SHA-256 published), but the download suffix is withheld — no address can be formed.
- [BPM Connect Pro (WPM06)](wpm06/README.md): model-level, not a stock entry. No version or address known.
- [BPM Pro 2 / BPM Vision (WPM07)](wpm07/README.md): model-level, not a stock entry. WPM07 is the regulatory/FCC model code; no version or address known under that naming. The firmware namespace name WPM08 is used for the same hardware family.
- [BPM Vision (WPM08)](wpm08/README.md): model-level, not a stock entry. WPM08 is the firmware/wire-protocol namespace name for the WPM07 hardware family. Version 221 known (size and SHA-256 published), but the download suffix is withheld — no address can be formed.

## Extracted certificates

Images where certificate material was located carry a committed
`certificates/` folder with the recovered bytes and an index. The scale/mat
MCU images hold a compiled-in self-signed Ed25519 model CA (the stock TLS
trust anchor); the Linux images (Aura dock, Home camera) hold server
certificates, firmware-signing public keys and a public-CA trust bundle. No
private keys were found in any image.

| Device | Firmware | What is in `certificates/` |
| --- | --- | --- |
| WBS04 | [2231](wbs04/2231/certificates/README.md) | model CA `CN=WBS04` |
| WBS05 | [1651](wbs05/1651/certificates/README.md) | model CA `CN=WBS05` |
| WBS05S | [171](wbs05s/171/certificates/README.md) | model CA `CN=WBS05s` |
| WBS06 | [1181](wbs06/1181/certificates/README.md) | model CA `CN=WBS06` |
| WBS08 | [3201](wbs08/3201/certificates/README.md) | model CA `CN=WBS08` |
| WBS13 | [1311](wbs13/1311/certificates/README.md) | model CA `CN=WBS13` |
| WSM02 | [6201](wsm02/6201/certificates/README.md) | model CAs `CN=WUP01`, `CN=WSM02` |
| WBP02 | [168](wbp02/168/certificates/README.md) | pubkey, `xmpp.withings.net` cert |
| WSD01 | [607](wsd01/607/certificates/README.md) | firmware-signing pubkey |
| WSD01 | [905](wsd01/905/certificates/README.md) | pubkeys, Withings/USERTRUST certs, CA bundle |
| WSD01 | [1008](wsd01/1008/certificates/README.md) | pubkeys, CA bundle |
| WSD01 | [1206](wsd01/1206/certificates/README.md) | pubkeys, CA bundle |
