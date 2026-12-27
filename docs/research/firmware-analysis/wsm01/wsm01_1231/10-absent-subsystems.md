# 10 — Scale subsystems that are ABSENT

The brief's scale template lists subsystems to look for. This image is a **sleep
sensor mat**, so several are absent. Each row states what was searched and the
result. (observed absence unless noted)

| Scale subsystem (from the brief) | Present here? | Evidence |
| --- | --- | --- |
| Weight / load-cell measurement | **Absent** | No ADC/load-cell weighing code; "weight" appears only as a user-profile field (`id … weight %d …`) and factory labels. See `04`. |
| Bio-impedance / body composition | **Absent** | No impedance acquisition, no fat/muscle/water computation, no measure-type codes. "force impe + hr" is only a shared factory-enum label (`09`). |
| Body-composition algorithms (Withings) | **Absent** | None of the Withings measure keys/formulas; this device computes sleep metrics (VASISTAS), not body composition. |
| Display / screens | **Absent** | No framebuffer/segment/screen code; only an RGB status LED (`09`). |
| User recognition (foot-to-foot, etc.) | **Absent** | No per-user weighing/recognition; presence detection is for sleep, not identity. |
| Withings cloud/owner protocol (host getter, URL builder, `/once`, `/session` login hash, roster parser) | **Not in this image** | No URL, `/once`, `/session`, `Host:` or `wbsapi` string in any section; networking is in the Wi-Fi coprocessor blob (`08`). |
| TLS setup / certificate verification | **Not in this image** | No TLS/X.509/cipher strings; TLS lives in the Wi-Fi coprocessor (`08`). |
| Wi-Fi (on the main MCU) | **Delegated** | The MCU only stages/flashes the Wi-Fi blob (`07`, `08`); it runs no Wi-Fi/IP stack itself. |

## Subsystems that ARE present (sleep-mat specific)

Covered on their own pages:

- Pneumatic pressure sensing, respiration, snoring, HR/RR, sleep staging — `04`.
- VASISTAS time-series log + `dblib` IE store in external SPI flash — `05`.
- BLE host stack, Apple iAP/MFi, AC20B auth, pairing — `06`.
- Dual-bank firmware update + resident bootloader — `07`.
- Wi-Fi coprocessor blob — `08`.
- Power/battery, RGB LED, UART console — `09`.

## Consequence for DexaFix

WSM01 has nothing DexaFix's scale/body-composition pipeline (`pkg/withings`,
`pkg/backend/body`) consumes: no weight, no impedance, no Withings scale BLE
command set. It is out of scope for the scale interoperability work; it is
cataloged here only as a correctly-identified non-scale member of the firmware
corpus. (inferred)
