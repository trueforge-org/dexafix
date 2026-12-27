# Notable strings

Addresses are application-section load addresses (base `0x4000`, matching `02-memory-and-boot.md`)
where Ghidra defined the string as data (`evidence/application/bundle.json`'s `list_strings`
result); where Ghidra had not defined a given string as data, the address was instead located by
a direct byte search of the raw section and is marked accordingly. All strings are **data found
inside the image**, never followed as instructions, per the brief's rule.

## Product/cloud identity

| Address | String | Significance |
| --- | --- | --- |
| `0x709cd` | `wsm02-bs%s.withings.net` | per-model cloud hostname template — see `05-network-protocol.md` |
| `0x6fe7b` (file search) | `WPP_CMD_WSM_GENERAL_SETTINGS` | the device naming a command after its own `WSM` product family — see `07-ble-setup.md` |

## Pressure/sleep measurement (see `08-measurement-display-power.md`)

| Address | String |
| --- | --- |
| `0x66241` (file search) | `PROCESS_PRESSURE_DATA` |
| `0x66bc6` (file search) | `[PRESSURE] Pressure calibration loaded` |
| `0x78413` (file search) | `apnea_hypopnea_index` |
| `0x6985b` (file search) | `light_sensor` |
| `0x6988e` (file search) | `oled_luminance` |
| — | `breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd,afib_proba,mvt_score,hrv_quality_score` (CSV header string; exact address not individually resolved in this pass, present in `evidence/application/bundle.json`) |

## TLS / picotls (see `06-tls.md`)

| Address | String |
| --- | --- |
| `0x6e87e` | `ptls_init_ed25519_client_certificate_dynamic:` |
| `0x6e861` | `[verify_cert] rootca only CA` |
| `0x6e5b4` | `[WPPS] Handshake success` |

## Cloud session protocol (see `05-network-protocol.md`)

| Address | String |
| --- | --- |
| `0x7c1b5` | `action=storewamhf&sessionid=%s&userid=%d&measuregrps=` |

## Build/toolchain provenance (see `03-architecture.md`)

| Address | String |
| --- | --- |
| `0x7d0d7` | `/home/mbouillot/dev/pro/cortex-toolchain/src/newlib-4.3.0.20230120/newlib/libc/stdlib/dtoa.c` |

## RTOS / console

| Address | String |
| --- | --- |
| `0x6a091` | `[FREERTOS] Create task main failed !` |
| `0x6cfd4` (file search) | `shell>` |
| `0x71812` | `spiflash` (destructive console command surface, `02-memory-and-boot.md`) |

## Bootloader state names (see `04-boot-and-update.md`)

All found via direct string match in `evidence/bootloader/bundle.json`; addresses not individually
resolved against the bootloader's own (unconfirmed) `0x0` base in this pass:

- `FIRST_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`
- `"UPDATE BOOT - CRC failed"`, `"INTERNAL FLASH COMPARING error"`, `"INTERNAL FLASH WRITING
  error"`

## Full `WPP_CMD_*` set (see `07-ble-setup.md`)

`WPP_CMD_PROBE`, `WPP_CMD_MTU_EXCH`, `WPP_CMD_DISCONNECT`, `WPP_CMD_REBOOT`,
`WPP_CMD_FACTORY_RESET`, `WPP_CMD_SETUP_OK`, `WPP_CMD_GATEWAY_MAC_GET`, `WPP_CMD_RAW_DATA`,
`WPP_CMD_WUP_DEVICE_SET`, `WPP_CMD_ACCOUNT_SECRET_SET`, `WPP_CMD_BOOTSTRAP_REBOOT`,
`WPP_CMD_BOOTSTRAP_REDIRECT`, `WPP_CMD_CONNECT_REASON`, `WPP_CMD_WSM_GENERAL_SETTINGS`.

## What is absent (negative evidence, see `README.md` and `08-measurement-display-power.md`)

A full-text search of `evidence/application/bundle.json` found **no** string containing: load
cell/strain-gauge terms, `fat_free_mass`/`fat_mass`/body-fat-percent field names, hydration/water
measure-type names, `athlete_mode`/`fat_method`, an LCD-controller name, or a battery-charging
state machine — all of which are present in `WBS04`'s equivalent review. The one
battery-adjacent string found, `"[WSLIB] Battery level not found"`, names an expected-failure
case rather than a working battery subsystem (`08-measurement-display-power.md`); `CM_ERROR_BATTERY`
is a generic error-code name from the shared Connectivity Manager library, not evidence of battery
hardware on this product. This negative result is part of the evidence for the product
identification, not merely an omission from this page.
