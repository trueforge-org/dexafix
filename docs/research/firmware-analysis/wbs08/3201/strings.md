# Notable strings

A curated selection of strings from the application section, with their
section offsets. (The application's favored link base is `0x4000`, so a
virtual address would be `0x4000` plus the offset; the base is not
independently proven, see [CPU and boot](02-memory-and-boot.md).) This is
not the full inventory; it is the evidence cited by the other pages. The
complete offset lists are kept locally under `evidence/` (ignored by
git). Colour escape prefixes (`\x1b[3Nm`) that wrap many log strings are
omitted here.

## Identity and build

| Offset | String |
| --- | --- |
| `0xb94eb` | `%cappliver=%d&appname=WBS08&apppfm=device` |
| `0xb187d` | `wbs08-bs%s.withings.net` |
| `0xc92b4` | `2025-10-16 11:07:17+02:00 on psiclet-P15v` (application build banner) |
| `0xc8725` | `/home/mbouillot/dev/pro/cortex-toolchain/src/newlib-4.3.0.20230120/...` |
| `0xb3502` | `go in VLLS standby mode for X seconds : <nb_seconds> <button> ...` |

The bootloader section carries `[Withings] Compile info : 2023-06-05
13:20:05+02:00 on
bbrac-Precision-M4600` and `[Withings] Bootloader version : %d`.

## Cloud protocol

| Offset | String |
| --- | --- |
| `0xba0b9` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d...&hashmethod=sha256&trigger=weather,ds&withaccids=1&redir=1&feature_mask=%u` |
| `0xaf3b0` | `POST %.*s?%.*s HTTP/1.1` |
| `0xaf4d2` | `GET %.*s?%.*s HTTP/1.1` |
| `0xaf57d` | `HEAD %.*s?%.*s HTTP/1.1` |
| `0xaf50d` | `Content-Type: application/json; charset=utf-8` |
| `0xaf491` | `Content-Type: application/x-www-form-urlencoded; charset=utf-8` |
| `0xb6c5f` | `/cgi-bin/probe` |
| `0xb6cfc` | `/cgi-bin/wifi_scan` |
| `0xb6dd6` | `/cgi-bin/wifi_connect` |

## TLS (picotls, Ed25519)

| Offset | String |
| --- | --- |
| `0xac663` | `[ed25519] %s` |
| `0xac62d` | `CHACHA20_POLY1305` |
| `0xac6ad` | `ptls_init_ed25519_client_certificate_dynamic:` |
| `0xac6f5` | `Client certif available` |
| `0xac71f` | `Client certif not provisioned` |
| `0xb2e35` | `-----BEGIN CERTIFICATE REQUEST-----` |
| `0xb3233` | `[CRTVFY] Certificate verification failed` |
| `0xb325c` | `[CRTVFY] Public key does not match` |
| `0xb1923` | `[MPFM] Redirect: cur. target is BS !` |

## Bluetooth (BLE WPP, LWBT, Broadcom BT 5.2)

| Offset | String |
| --- | --- |
| `0xa92d9` | `[WPP] WPP_CMD_ACCOUNT_SECRET_SET` |
| `0xaa316` | `[BT_WPP] Open ok` |
| `0xaa3cf` | `[BT_WPP] Ready` |
| `0xa9db8` | `[LWBT] set lwbt_ble_gap_on_peer_os_identification to %s` |
| `0xa9e62` | `[LWBT] current_fw = BANK_1` |

The `bluetooth` section (container kind 14) begins `BRCMcfgS` and carries the
banner
`BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]`.

## Measurement (MAX30009 BIA / IPG / ECG / afib / PWV)

| Offset | String |
| --- | --- |
| `0xa1730` | `MAX30009 OK` |
| `0xa2bfe` | `Z = %ld dOhm P = %ld centideg. ret=0x%x` |
| `0xa14ce` | `meas.bia.mod_z[%d][%d] = %d` |
| `0xa2bd3` | `freq=%d, seg=%s, retry=%d, retry_total=%d` |
| `0xa2c27` | `[MAX30009] Noisy, retry with nearby freq` |
| `0xa8b5e` | `bia_between_legs` (first of seven `bia_` path names) |
| `0xafd76` | `[MAX30009] Error invalid stimulation freq.` |
| `0xb0a8c` | `bia_loop   : Loops over all available frequency for BIA measurements.` |
| `0xb1320` | `Stimulation at %03i Hz.` |
| `0xa1647` | `ipgbcgecg <acq_time> <stab_time> <mux_id> <mux afe> <bcg_ipg_en> <ecg_short>` |
| `0xa2b28` | `[ECG][DETECT] la=%d, ra=%d, ll=%d, duration=%d` |
| `0xa178a` | `Last ECG: %ld` |
| `0xa2a68` | `[SCREEN] res_pwv OK %d %d %ld` |
| `0xa2a87` | `[SCREEN] vascular_age something went wrong` |
| `0xa2a43` | `bia segmental metrics not computable` |

## Storage, display, power, console

| Offset | String |
| --- | --- |
| `0xa2cac` | `No users in dblib.` |
| `0xa8fb9` | `[IFLASH] Erase firmware section` |
| `0xab6df` | `[CFS][WARN] Corrupted el blk=%lu off=%lu (skipping)` |
| `0xa420b` | `[SCALE_SCREEN] Not enough memory for partner screens` |
| `0xa43da` | `rre_font font <font_idx>` |
| `0xa2a08` | `[CHGR] USB plugged during measurement` |
| `0xabfeb` | `CM_ERROR_BATTERY` |
| `0xb399d` | `Error, plugin's signature does not match its content.` |
| `0xb396a` | `Firmware version: %i. Plugin compatible with %ld.` |

The model CA certificate (`CN=WBS08`, Ed25519) is at application offset
`0xc84ba` (its file is not kept in the repository).
