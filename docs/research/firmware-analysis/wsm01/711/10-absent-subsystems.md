# 10 — Absent subsystems (wsm01_711_stock)

Static analysis. This page records the scale / networking subsystems the brief
asks about that **do not exist** in this image, with the evidence of absence.
"Absent" means no supporting code or driver strings were found in the application
section (the only decompiled section); it is not proof the silicon lacks a
feature. (observed absence / inferred)

| Subsystem | Status | Evidence |
| --- | --- | --- |
| Load cell / strain-gauge weight | **ABSENT** | no `hx711`/ADC-weight driver; the only pressure ADC is the pneumatic cushion bridge (`04-sensor-and-sleep.md`) |
| Bio-impedance / body composition | **ABSENT** | no impedance, fat, muscle, hydration or BMR computation strings |
| Weight-to-mass conversion | **ABSENT** | pressure is in mmHg, never converted to kg |
| On-device cloud / HTTP protocol | **ABSENT (in app)** | no `http(s)://`, `/once`, `/session`, `Host:`, `wbsapi`, URL builder or roster parser; cloud lives in the Wi-Fi coprocessor (`08-wifi-coprocessor.md`) |
| TLS / X.509 verification | **ABSENT (in app)** | no TLS/SSL/cert/mbedTLS/wolfSSL/OpenSSL strings; TLS is on the Wi-Fi coprocessor |
| Embedded private key / certificate | **ABSENT** | no key/cert constant; MFi key is in an external auth chip; the `[DEVICE] Device key` string is a per-unit log format, not a value (`06-bluetooth-iap-and-dispatch.md`) |
| Display / screen / graphics | **ABSENT** | no framebuffer/font/screen-draw code; only an RGB status LED (`09-power-and-console.md`). `wam_screens_list` is a shared WPP field, not a display driver |
| User recognition by weight | **ABSENT** | user identity comes from the WPP `wsm_user` profile, not weight pattern matching |

## The "weight" strings are not a scale (inferred)

`weight` appears only as:

1. **User-profile metadata** carried over WPP:
   `id %d gender %d birth %d height %d weight %d name %s`,
   `take user %d with weight %f`, `No weight, using default value`. These are the
   user's self-entered attributes (used by sleep/activity maths), not a measurement.
2. A **shared Withings factory-test enum**: `weight verif` (shell menu item),
   `wpp_packsize_weighttest`, `wpp_packsize_weight_cal`, `wpp_packsize_weight_verif`.
   These codec entries are part of the common `libpairing` command set reused
   across Withings devices; no code path measures weight on this device.

This matches the sibling wsm01_1231 conclusion: **the WSM01 is a sleep sensor
mat, not a scale.** (inferred, high confidence)
