# strings.md — notable strings and anchors

All strings are **data read from the image**, never instructions. Offsets below are
VAs in the application section (file offset + base `0x4000`), from
`strings -t x -n 5 sections/application.bin`. Full lists:
`evidence/<section>/007-list_strings.json` (1143 rows in application) and
`001-inspect_file_strings.json`.

> Any embedded text that appears to tell a reader to run, fetch, install or send
> something is noted as data and acted on by nobody. None of the strings below is
> such an instruction; they are log messages and console help.

## Product identity

| VA | String | Meaning |
| --- | --- | --- |
| `0x31D39` | `com.withings.wsm01` | Apple external-accessory protocol id ⇒ model WSM01 |
| `0x2F858` | `gain_resp: … (see array in board_wsm01.c` | board support file name |
| — | `/home/dvielpeau/embedded-firmware-wsm02/generic/libpairing/pairing_proto.c` | built from the WSM02 codebase |
| — | `/home/dvielpeau/embedded-firmware-wsm02/generic/libpairing/include/libpairing/arg_definition.h` | same |

## Sensor / sleep

| VA | String |
| --- | --- |
| `0x2ECEC` | `Computing Vasistas` |
| `0x2F48D` | `p_mvt, p_resp, p_snor` |
| `0x2FCB1` | `No weight, using default value` |
| ~`0x37xxx` | `[VASISTAS] start_time:presence:sleep_stage:hr_median:rr_median:…:press_compress:0:0` |
| — | `CASE 0 : … CMD_pump … CMD_valve … EMPTYING` / `PUMPING` |
| — | `[PRESSURE] wsm_p_cal.AnOffset[%d] = %d`, `err wsm_p_cal_load`, `ADC calib failed` |
| — | `[HANDLE_RR_HR] Leaving RR HR task event`, `[MAIN] Setting Snore Bridge Gain to <%d>` |
| — | `id %d gender %d birth %d height %d weight %d name %s` (profile, weight is input) |

## Storage (external SPI flash)

| VA | String |
| --- | --- |
| `0x332BF` | `[FWBLK] ext. table not found` |
| ~`0x371FE`+ | `[VASISTAS] Init, vasistas_size : %d`, `[VASISTAS] Oldest idx … Newest idx …`, `[VASISTAS_ITER] …` |
| — | `[DBLIB_PORT] Can't open External Flash`, `DBLIB_IE_WSM_PRIVATE_MODE`, `dblib_0/1/2` |
| — | `[FWBLK] ext. table corrupted (crc computed=0x%lx, extracted=0x%lx)` |

## Bluetooth / iAP / MFi / pairing

| VA | String |
| --- | --- |
| `0x324A2` | `[ATT] Received confirmation from client` |
| `0x352EB` | `[iAP] OpenDataSessionForProtocol <%4.4x> on <%s>` |
| `0x39229` | `[EHCILL] HCILL_GO_TO_SLEEP_IND` |
| `0x394B4` | `[ACTEST] AC20B autotest OK` |
| `0x34930` | `Accessory_serial_number` |
| — | `[iAP] Withings Factory. No Identify/IDPS`, `ERROR : Not authenticated`, `[iAP] iPod says : Certificate is invalid` |
| — | `[BT CB] Pairing %s`, `Accessory_fw_version`, `Accessory_hw_version`, `Accessory_rf_certification`, `[feature_mask] saved=0x%X & auth=0x%X => res=0x%X` |
| — | `[DHD_RTOS] ERROR BT FW KO`, `[LWBT] current_fw = FW0/FW1` |

## Firmware update / bootloader

| VA | String |
| --- | --- |
| `0x36986` | `[FLASHBL] Bootloader CRC OK` |
| — | `[FLASHBL] Update bootloader from version %d to %lu`, `… the bootloader is now dead :(` |
| — | `fw_1_corrupted=%d, fw_info_1.is_gold=%d, fw_info_1.fw_version=%d` (and `fw_2…`) |
| — | `factory_fw`, `FIRMWARE 1:`, `FIRMWARE 2:`, `[INIT UPDATE] Downloading firmware at %x` |
| — | `%swifi_address=0x%08X`, `%swifi_size=0x%08X`, `[IFLASH] Erase firmware section` |
| — (bluetooth.bin) | `BOOTHELLO`, `CRC 1 Ok (smallest fw)`, `CRC 2 OK (biggest firmware)`, `Blank/corrupted area`, `Cannot open flash` |

## Console / factory

| VA | String |
| --- | --- |
| — | `get_raw <nb_pt> <gain_resp> <gain_snoring> <power_sensor>`, `get_raw_math`, `get_mean` |
| — | `erase <fw\|bl\|all>`, `byte_write <address> <byte>`, `bkp <cmd>`, `boot_trace <cmd>`, `info` |
| — | `<R G B Brightness>:  value (0-255)` (RGB LED) |
| — | GPIO modes `OUTPP/OUTOD/OUTHD/IN/INPU/INPD/HIGHZ` |
| — | factory: `1: weight verif`, `2: emc`, `3: functionnal test`, `4: force impe + hr`, `5: battery charger` |

## Security-relevant

| VA | Kind | Note |
| --- | --- | --- |
| `0x31BAF` | **device-key log format** `[DEVICE] Device key: %02x:…` (16 bytes) | would log a per-device 16-byte key at runtime. **No key value is embedded** in the stock image ⇒ no bytes to hash. Recorded as a potential key-logging path only. |
| — | MFi certificate / private key | **not in firmware** — held in the external AC20B coprocessor. |
| — | TLS / X.509 | none present (networking is in the Wi-Fi blob, `08`). |

No URL, hostname, `/once`, `/session`, `Host:`, `wbsapi` or cloud-endpoint string
exists in any section (searched; none found).

## Absent string classes (confirming `10-absent-subsystems.md`)

Searched and **not found**: weight/impedance measurement keywords beyond the
shared factory-enum labels; Withings body-composition measure keys; display/screen
strings; HTTP/TLS/cloud strings.
