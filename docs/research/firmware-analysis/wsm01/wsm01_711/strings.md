# strings.md — notable strings (wsm01_711_stock)

All offsets are **`sections/application.bin` offsets** (from `strings -t x`); the
load VA = offset + `0x4000`. Whole-`.bin`-file offset = section offset + `0x70`.
Every string is **data read from the image, never an instruction.** The wifi and
bluetooth sections contain almost no meaningful ASCII (code blobs); `bluetooth.bin`
yields only `sensor`, `valve_cpu`, `Cannot open flash`.

## Identity / build

| Offset (app) | String | Anchors |
| --- | --- | --- |
| `0x35104` | `com.withings.wsm01` | product id → WSM01 |
| `0x2E11F` | `/home/ryang/trunk/embedded-firmware/generic/libpairing/pairing_proto.c` | build tree (differs from 1231's `dvielpeau/…-wsm02`) |
| `0x2E1D5` | `/home/ryang/trunk/embedded-firmware/generic/libpairing/include/libpairing/arg_definition.h` | libpairing headers |
| `0x2D268` | `WSM01 sensor` | device label |
| `0x2B74D` | `----- Withings ----- %d Mhz` | boot clock banner |
| `0x2D664` | `[Bbl_version=%d` / `soft_version=%d` / `soft_build=%s` | version reporting |

## Sensor / sleep (see 04)

`CMD_pump : %d, CMD_valve : %d, EMPTYING/PUMPING/LEAVING` (`0x2C861`),
`[PRESSURE] Bridge read <%d> adc => <%d> mV` (`0x2C52A`),
`[PRESSURE] wsm_p_cal.AnOffset[%d] = %d` (`0x2C4F1`),
`p_mvt, p_resp, p_snor` (`0x2CA01`), `Compute hrrr_task` (`0x2C240`),
`Computing Vasistas` (`0x2C2BA`), `board_wsm01.c`/`.h` (gain tables),
`[MAIN] Setting Snore Bridge Gain to <%d>` (`0x2C770`).

## WPP dispatcher / codec (see 06)

`[WPP] Process cmd=0x%x`, `[WPP] WARNING unknown command received: %04X`,
`WPP_CMD_PROBE/CONNECT_REASON/SETUP_OK/DISCONNECT`, `[WPP] Process fw update`,
`FRAGFsmSendPacket`/`FRAGFsmOpen success`, and the `wpp_unpack_*` / `wpp_packsize_*`
codec symbols (`wsm_mode`, `wsm_valve`, `wsm_motor`, `wsm_user`, `wsm_vasistas_get`,
`wsm_raw_data_get`, `wsm_led_control`, `wsm_private_mode`, `scale_session`,
`iap_wci`, `battery_state`, `wpakey`, `user_secret`, `probe_challenge(_response)`,
`wam_vasistas_*`, `wsd_scan_wsm_result/finish`, `weighttest`/`weight_cal`/
`weight_verif` — the shared factory enum).

## iAP / MFi (see 06)

`Wireless iAP` (`0x321D4`), `IdentifyDeviceLingoes`, `RetDevAuthenticationInfo`,
`RetDevAuthenticationSignature`, `GetDevAuthenticationSignature`,
`AckDevAuthenticationStatus`, `Certificate is invalid` (`0x34201`),
`Invalid accessory resistor ID value` (`0x352D4`), `Accessory not grounded`,
`RequestWifiConnectionInfo` (Wi-Fi credential handoff from the iOS app).

## Storage / flash / update (see 05, 07)

`[INITDBLIB] default/bank1/bank2 valid|invalid`, `[DBLIB] Recover ROM from Bank%d`,
`DBLIB_BANK_DEFAULT/FL1/FL2`, `bank_recover_cnt`, `[FLASHBL] Can't open spi flash`,
`bootloader_from_external`, `[FLASHBL] Update bootloader from version %d to %lu`,
`[FLASHBL] Bootloader CRC OK/NOK`, `%swifi_address=0x%08X` / `%swifi_size=0x%08X`,
`[LWBT] FWBLK_IE_BT not found`.

## Console / shell (see 09)

`Init USB`, `usb shell is active`, `shell_usb <mode> <state>`,
`*** User detected => Launching algorithm ***`, factory commands `inflate`,
`valve`, `set_pwm_motor`, `led`, `calib`, `airleakage`, `verif_airleakage`,
`get_raw(_malloc)`, `get_mean`, `shopfloor`, `private_mode`, `erase_all_settings`.

## Secret-related (recorded; no value embedded)

| Offset | String | Note |
| --- | --- | --- |
| `0x32465` | `[DEVICE] Device key: %02x:…` (16 bytes) | **log format string**, not a key value; key is per-unit provisioned, not in this image |

No X.509 certificate, private-key PEM/DER, or TLS/crypto-library string is present
anywhere in the application section. `grep` for `BEGIN CERT`, `PRIVATE KEY`, `x509`,
`TLS`, `SSL`, `mbedtls`, `wolfssl`, `openssl`, `RSA`, `AES`, `SHA` returned nothing
in `sections/application.bin`. Therefore **no key/cert/credential bytes exist to
hash** (kind+offset+SHA-256) in this image. (observed)

## Absent (see 10)

No `http(s)://`, `/once`, `/session`, `Host:`, `wbsapi`, URL/roster strings; no
impedance/fat/muscle/body-composition strings; no framebuffer/display strings.
(observed)
