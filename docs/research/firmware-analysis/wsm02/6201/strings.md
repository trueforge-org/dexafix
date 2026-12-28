# Notable strings

All application addresses include the `0x4000` base, including matches
inside longer strings. The build path is abbreviated.

## Product/cloud identity

| Address | String | Significance |
| --- | --- | --- |
| `0x709cd` | `wsm02-bs%s.withings.net` | per-model cloud hostname template — see `05-network-protocol.md` |
| `0x73e7b` | `WPP_CMD_WSM_GENERAL_SETTINGS` | the device naming a command after its own `WSM` product family — see `07-ble-setup.md` |

## Pressure/sleep measurement (see `08-measurement-display-power.md`)

| Address | String |
| --- | --- |
| `0x6a241` | `PROCESS_PRESSURE_DATA` |
| `0x6abc6` | `[PRESSURE] Pressure calibration loaded` |
| `0x7c413` | `apnea_hypopnea_index` |
| `0x6d85b` | `light_sensor` |
| `0x6d88e` | `oled_luminance` |
| `0x7c3f7` | `breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd,afib_proba,mvt_score,hrv_quality_score` (CSV header fragment) |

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
| `0x7d0d7` | `…/cortex-toolchain/src/newlib-4.3.0.20230120/newlib/libc/stdlib/dtoa.c` |

## RTOS / console

| Address | String |
| --- | --- |
| `0x6a091` | `[FREERTOS] Create task main failed !` |
| `0x70fd4` | `shell>` |
| `0x71812` | `spiflash` |

## Bootloader state names (see `04-boot-and-update.md`)

These are bootloader strings, not application addresses:

- `FIRST_BOOT`, `GOLD_BOOT`, `UPDATE_BOOT_1`, `UPDATE_BOOT_2`
- `"UPDATE BOOT - CRC failed"`, `"INTERNAL FLASH COMPARING error"`, `"INTERNAL FLASH WRITING
  error"`

## Selected `WPP_CMD_*` names (see `07-ble-setup.md`)

`WPP_CMD_PROBE`, `WPP_CMD_MTU_EXCH`, `WPP_CMD_DISCONNECT`, `WPP_CMD_REBOOT`,
`WPP_CMD_FACTORY_RESET`, `WPP_CMD_SETUP_OK`, `WPP_CMD_GATEWAY_MAC_GET`, `WPP_CMD_RAW_DATA`,
`WPP_CMD_WUP_DEVICE_SET`, `WPP_CMD_ACCOUNT_SECRET_SET`, `WPP_CMD_BOOTSTRAP_REBOOT`,
`WPP_CMD_BOOTSTRAP_REDIRECT`, `WPP_CMD_CONNECT_REASON`, `WPP_CMD_WSM_GENERAL_SETTINGS`.

## Limits of the search

The application string inventory did not identify a scale-style body
composition pipeline. That negative result is secondary to the pressure
and sleep diagnostics. A label in shared code does not prove that the mat
has the corresponding hardware.
