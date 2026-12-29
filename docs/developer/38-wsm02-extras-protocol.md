# WSM02 extras: live stream and command channel

Status: **reference; the protocol code and HTTP firmware update delivery are built**.

This page is the wire contract of the extras that a patched Withings Sleep mat (WSM02) adds to its normal sync. The [plan](37-wsm02-sleep-plan.md) says which stage builds which extra. The Go package `pkg/withings/wsm02/live` (`matlive`) decodes the live frames and builds the live command headers. The package `pkg/withings/wsm02/extras` (`matextras`) has the rest of the protocol code: the offers and signed reports of the key and Wi-Fi changes, the control packets, the clips, the firmware download and the push evidence. It does no I/O. The server stages and serves firmware updates over HTTP (`pkg/withings/wsm02/ota`, wired in the main backend and gateway). The main backend and gateway also wire the command headers, sleep-state push, Wi-Fi offers/reports and Bluetooth key rotation through `extrasbackend`/`extrasstore` (see the admin Sleep mat page); none of this has been tried on a real mat.

**Not verified on hardware by us.** Every fact was read from the code and documents of [OpenThings](https://github.com/nphil/openthings) (MIT) at commit `8ddcf6dd6e77a27c38534e4b2f2e4b231ff84114`. Where a line says that something worked on a real mat, that is what OpenThings reports. DexaFix has not set up a mat.

File names below are in that repository. `hub.py` and the other `.py` files are in `custom_components/openthings/`. `v101_features.c`, `tls_http_read.c`, `admin_v112.h`, `clip.c` and `presence_v111.h` are in `firmware/wsm02_v107/`, which also builds 108 to 129. The stage-105 copies are in `firmware/wsm02_v105/`.

A "build" is the firmware version number that the mat reports as `currentfw`. The stock image is 6201. Patched builds are 100 to 999, so "build 105 or newer" never includes the stock image.

## Builds at a glance {#wsm02-extras-builds}

| Extra | Lowest build | What OpenThings reports from real mats |
| --- | --- | --- |
| `reboot` and `ble` commands | 103 | in daily use |
| Live stream | 104 | streamed from two mats, 10 frames a second on 125 |
| Sleep-state push 76/77 | 105 | proven, two reviewed nights |
| Push evidence | 106 (more keys in 108 and 109) | captured |
| Snoring clips | 109 | uploads work; 16 second clips (129) on no mat yet |
| Bluetooth wake by UDP | 112 | 8 seconds, on one mat |
| Key change | 114 (112 and 113 do not work) | worked on one mat with 114 |
| Wi-Fi change | 115 in code, 119 to use | worked on 116 and 119; a failed move never seen |
| Check-in request (op 7) | 116 | nothing reported |
| Calibration limits | 104; partner rule 125 | no calibration has been run |
| Firmware update over Wi-Fi | 103 | used many times |

Sources: `docs/ONBOARDING.md`, `docs/ROADMAP.md`, `docs/FIRMWARE_RESEARCH.md`.

## Command headers {#wsm02-extras-headers}

Sources: `hub.py` (`_cmd_headers`), `tls_http_read.c`. The builds are in the table.

The server steers the mat with `X-Yow-*` response headers. Names and command values ignore case.

| Header | Value | Build |
| --- | --- | --- |
| `X-Yow-Cmd` | `reboot` or `ble` | 103 |
| `X-Yow-Cmd` | `live` | 104 |
| `X-Yow-Cmd` | `clips_on` or `clips_off` | 109 |
| `X-Yow-Live-Key` | exactly 32 hex digits, the live key | 104 |
| `X-Yow-Live-Target` | `a.b.c.d:port`, or `a.b.c.d` for port 8446 | 104 |
| `X-Yow-Kl` | 56 hex digits, a signed Bluetooth key | 112 |
| `X-Yow-Wifi` | hex, a signed and encrypted network | 115 |

**TLS only.** The patched header scanner runs on TLS reads, so the mat ignores these headers on plain HTTP. The OpenThings hub does send `reboot`, `ble` and the clip commands on plain HTTP and counts them as delivered. DexaFix must not. `matlive.CommandHeaders` returns nothing without TLS.

**Which replies.** Only answers to a request with a session that the server issued: `/session` (`new` and `delete`), `/v2/event`, `/maint` (form and binary), `/v2/activity` and `/v2/measure`. Never `/once`, `/v2/device`, `/v2/association`, `/fw/<token>` or a refusal of an unknown session.

**Which of them OpenThings sends.** One `X-Yow-Cmd` per reply. A queued `reboot`, `ble` or `live` goes first, then a clip command. The live key and target go on every `/session new` reply and with `live`.

**Before build 119** the mat looks only at the first TLS read of a response. A header block that is cut between two reads loses its later lines. From 119 an unfinished line of at most 255 bytes is carried over.

The reply itself stays as for any sync: compact JSON, `Content-Length` and `Connection: keep-alive`.

## Live stream {#wsm02-extras-live}

Sources: `firmware/wsm02_v104/v104_live.h` and `firmware/wsm02_v107/v104_live.h`, `v101_features.c`, `calibration.py`, `hub.py` (the UDP receiver), `tests/test_calibration.py`. Build 104 or newer.

### The live key {#wsm02-extras-live-key}

The key is 16 bytes: the start of `SHA-256("ot-live:<mac>:<secret>")`. The MAC is lower case with colons. The secret is the device secret of the mat, trimmed.

The mat does not derive this key. It takes whatever `X-Yow-Live-Key` carries, so TLS is what protects it. It applies the key at the end of the sync and stores it in flash.

### Start, refresh and end {#wsm02-extras-live-start}

1. A TLS reply carries the key, the target and `X-Yow-Cmd: live`.
2. When the sync ends, the mat keeps Wi-Fi and sends frames to the target: 5 a second, for 15 seconds.
3. The server keeps the stream alive with a UDP `START` control packet. OpenThings sends one every 4 seconds with a lifetime of 12 seconds.
4. The stream ends on `STOP`, when the lifetime runs out, when Wi-Fi drops, or 15 minutes after it started. A `START` with flag bit 0 restarts the 15 minutes.

Without step 3 the stream lasts 15 seconds. `matextras` builds the control packets; `matlive` does not.

The mat listens on UDP port 8446 while it has Wi-Fi. It keeps Wi-Fi on an empty bed. With someone in bed it drops Wi-Fi after a sync unless a stream runs, so a control packet may not reach it. OpenThings has an open bug about an empty live view with someone in bed (`docs/ROADMAP.md`, B26).

The rate is 1 to 10 frames a second. The target is IPv4 only, with no host name. A UDP port must be reachable from the mat: an HTTP reverse proxy does not pass it.

### Telemetry frame {#wsm02-extras-live-frame}

64 bytes, mat to server, all numbers little-endian. Pressures are in 0.01 mmHg.

| Offset | Type | Field |
| --- | --- | --- |
| 0 | 4 bytes | `OTT1` |
| 4 | u8 | version: 1, or 2 from build 125 |
| 5 | u8 | flags |
| 6 | u8 | calibration revision |
| 7 | u8 | exit ticks limit |
| 8 | u32 | `tx_seq`, one higher for each frame, 1 first after boot |
| 12 | u32 | uptime in milliseconds |
| 16 | i32 | pressure |
| 20 | i32 | `p_dc`, pressure without slow drift |
| 24 | i32 | empty-bed level |
| 28 | i32 | weight difference; version 2: movement signal |
| 32 | i32 | `bcg_amp` |
| 36 | i32 | `hr2` |
| 40 | i32 | `dp_norm` |
| 44 | i16 | presence score, 0 to 1024 |
| 46 | u16 | microphone level; version 2: heartbeat peak |
| 48 | u16 | entry limit |
| 50 | u16 | presence score limit |
| 52 | u32 | `seq` of the last accepted control packet, 0 if none |
| 56 | u64 | tag |

Flag bits from 0: in bed, stock in bed, baseline ready, calibration on, settings not yet saved, empty baseline captured, stream active, Bluetooth window queued (build 112).

In version 2 the field at offset 24 is packed. Bytes 24 and 25 are the empty level. Byte 26 is the partner ratio and byte 27 the partner weight. The weight difference is then `p_dc` minus the empty level, when that level is above 0.

The tag is SipHash-2-4 under the live key over bytes 0 to 55. Compare it in constant time. The frame names no mat, so the server tries the keys of its mats, starting with the one last seen at the source address.

### Replay rules {#wsm02-extras-live-replay}

OpenThings keeps the last `tx_seq` and uptime of each mat:

- Same or lower `tx_seq` with uptime not lower: a repeat.
- At most 64 frames and 5 seconds behind: a late packet.
- Further behind in both: the mat restarted.

A frame has no time of day and no boot number. So in that scheme any older captured frame passes as a restart.

`matlive.ReplayTracker` adds one rule. The uptime may not advance by more than the time that passed since the last accepted frame. After a restart the uptime may not exceed that time. Both get 5 seconds and 1 % of slack. The first frame after the tracker starts still cannot be checked.

### Control packet {#wsm02-extras-live-control}

36 bytes, server to mat.

| Offset | Type | Field |
| --- | --- | --- |
| 0 | 4 bytes | `OTL1` |
| 4 | u8 | operation |
| 5 | u8 | frames a second, 1 to 10 |
| 6 | u8 | lifetime in seconds, 1 to 30 |
| 7 | u8 | flags, bit 0 restarts the 15 minutes |
| 8 | u32 | `seq` |
| 12 | u16 | entry limit |
| 14 | u16 | presence score limit |
| 16 | u8 | exit ticks limit |
| 17 | u8 | calibration flags, bit 0 on |
| 18 | u16 | reply port, 0 for the source port |
| 20 | u8 | partner ratio (build 125) |
| 21 | u8 | partner weight (build 125) |
| 22 | 6 bytes | zero |
| 28 | u64 | SipHash-2-4 tag over bytes 0 to 27, live key |

Operations: 1 start, 2 stop, 3 capture empty baseline, 4 set calibration, 5 reset calibration, 6 Bluetooth wake (112), 7 check in (116).

The mat takes a packet only if `seq` is not 0 and is newer than the last one since boot. OpenThings starts at `(unix time - 1700000000) * 8`. The mat answers to the source address of the packet. Each accepted operation gets one frame back, except that nothing is reported for operation 7.

## Sleep-state push {#wsm02-extras-push}

Sources: `firmware/wsm02_v105/v101_features.c` (`yow_sleep_flag_hook`), `v101_features.c` (`yow_event_body`), `hub.py` (`parse_sleep_push_evidence`), `docs/FIRMWARE_RESEARCH.md` section 7. Build 105 or newer.

The mat posts `/v2/event` with `action=fire`, `sessionid`, `type`, `epoch`, `userid` and `data`, then asks for a sync.

- Type **76**: asleep. Type **77**: awake again.
- It is sent when the real-time asleep flag of a minute changes while the mat says in bed. `epoch` is that minute.
- Leaving the bed sends no 77. The out-of-bed event (type 75) covers it.
- The mat may send 76 right after someone gets in and take it back 1 to 2 minutes later. OpenThings ignores a 76 within 120 seconds of getting in.
- A push can get lost. The minute rows that arrive later are the check.

`data` carries nothing useful in build 105. From 106 it is JSON:

| Key | Meaning | Build |
| --- | --- | --- |
| `a`, `w` | still-awake and woke-up probability, 0 to 1024 | 106 |
| `hf`, `hm` | free memory now and lowest | 106 |
| `mp` | microphone peak | 106 |
| `fi` | free memory while Wi-Fi is off, 0 not yet measured | 108 |
| `mi` | lowest of `fi`, build 108 only | 108 |
| `sc` | largest memory cost of a sync, 0 not yet measured | 109 |

## Bluetooth wake {#wsm02-extras-wake}

Sources: `admin_v112.h` (`yow_v112_wake`), `v104_live.h`, `const.py`, `wifi_change.py`, `tests/test_rekey.py`. Build 112 or newer.

A set-up mat advertises over Bluetooth only for about 65 seconds after power-on or after `X-Yow-Cmd: ble`. The command waits for the next check-in, which can take 30 minutes while the sleeper is asleep.

Control operation 6 starts the window at once. It has no payload. The mat refuses it in bed, or while a reboot or live command waits. The reply frame has flag bit 7 set when the window is queued. OpenThings queues `ble` as well, in case the packet is lost.

Operation 7 (build 116) only asks for a sync. It is refused in bed or while a command waits.

## Key change {#wsm02-extras-rekey}

Sources: `admin_v112.h`, `clip.c` (the report), `rekey.py`, `calibration.py` (`rekey_proof`, `admin_key`), `tests/test_rekey.py`. Use build 114 or newer.

This changes the key that Bluetooth login uses. Build 112 writes only the discovery key, so login still fails. Build 113 needs exactly one account on the mat. Build 114 writes the account of the current user and creates it if it is missing.

`X-Yow-Kl` is the hex of `ts` (u32), the new key (16 bytes) and a tag (u64). The tag is SipHash-2-4 over `"RKY1"`, `ts` and the key.

The signing key depends on the build:

- 112 to 114: the live key. It travels over the same check-in, so it proves little more than TLS does.
- 115 or newer: the **admin key**, the start of `SHA-256("ot-adm1:<mac>:<secret>")`, 16 bytes. The mat derives it itself.

`ts` must be within 900 seconds of the mat's clock and newer than the last one taken. Before build 119 the mat forgets that at a restart. The mat stores the key at the end of the sync.

At a later sync the mat posts a 20-byte report to `/maint?action=store&source=1&type=9&format=bin`: `YRKS`, version 1, status, two zero bytes, `ts`, and a SipHash tag over the first 12 bytes under the same signing key. Status: 1 applied, 2 proof rejected, 3 write failed, 4 clock wrong, 5 bad format, 6 no account, 7 several accounts, 8 read-back differs, 9 no user. The mat tries three times. Keep the old key until a signed status 1 arrives over TLS, with the `ts` of an offer that was sent. OpenThings also takes a report signed with the admin key from any build, and one signed with the live key only from a build below 115.

**DexaFix.** `StartKeyRotation` generates the 16-byte key on the server, queues it
for the next TLS reply (`X-Yow-Kl`) and uses the confirmed key for the bridge's
`sleep.set_account` command through `BluetoothAccountKey`; until a signed status
1 arrives the setup account secret stays in use. Statuses 2 to 5 stay pending for
a retry with a new proof time, terminal statuses clear the offer and the last
status code is shown in the Sleep devices card. A mat set up again over
Bluetooth clears pending changes and uses its newly installed account secret.

## Wi-Fi change {#wsm02-extras-wifi}

Sources: `wifi_remote.py`, `admin_v112.h`, `wifi_v119.h`, `tests/test_wifi_remote.py`. Build 115 in code. OpenThings recommends 119; 115 and 116 have faults that 119 fixes.

`X-Yow-Wifi` is the hex of:

| Part | Size |
| --- | --- |
| `ts` | u32 |
| version, always 1 | u8 |
| `n` | u8 |
| cipher | `n` bytes |
| tag | u64 |

All signing uses the admin key.

- Plain text: SSID length, SSID (1 to 32 bytes), password length, password (empty, or 8 to 64 bytes).
- Cipher: plain text XOR a key stream. Block `b` of 8 bytes is SipHash-2-4 over `"YWK1"`, `ts` (u32) and `b` (u32).
- Tag: SipHash-2-4 over `"YWF1"`, `ts`, the version byte, `n` and the cipher.
- The clock and newness rules are those of the key change.

The mat acts when the sync is over, and only with the bed empty and no command waiting. From build 116 it otherwise drops the change (status 10). It tests the new network, saves it beside the old one and syncs from there. After three failed syncs it goes back.

The report is 20 bytes on the same upload route: `YWFS`, version 1, status, Wi-Fi code, DHCP code, `ts`, tag over the first 12 bytes. Status: 1 moved, 2 proof rejected, 3 write failed, 4 clock wrong, 5 bad format, 6 join failed, 7 no address, 8 server unreachable, 9 lost, 10 interrupted, 11 radio busy. A check-in alone does not mean the move worked. With no report the result is unknown. A report counts only over TLS and with the `ts` of an offer that was sent.

**DexaFix.** An owner or administrator queues an offer from the Sleep devices card
(`POST /internal/v1/users/{id}/households/{hid}/sleep/{device}/maintenance` or
`POST /internal/v1/admin/sleep/{id}/maintenance`, actions `wifi`, `rekey`,
`ble`, `reboot`). Wi-Fi needs build 119, an active mat that checked in over TLS
and a recent empty-bed observation; the owner route needs a recent
second-factor code when the account has one. Offers are only sent on TLS replies
to a proven session, throttled to one proof time per five minutes, and held
while another change or command is pending. The password is sealed in
`wsm02_wifi_state`; pending changes expire after two hours and are settled as
unknown when the page is opened or the mat checks in. Responses and audit show
status codes only, never the SSID or password.

The password is a secret. Do not log it or write it to a file.

## Snoring clips {#wsm02-extras-clips}

Sources: `clip.c`, `snore_clips.py`, `hub.py`, `tests/test_snore_clips.py`, `docs/FIRMWARE_DEBUG_STREAMS.md` section 4. Build 109 or newer.

This is bedroom audio and can contain speech. It is off until `X-Yow-Cmd: clips_on`. The mat keeps that setting. The stock microphone mute also stops it.

The mat posts to `/maint?action=store&source=1&type=9&format=bin` with `Content-Type: application/x-binary`. The session id is only in a `Session-Id` header. The body is sent chunked. The body is one clip:

| Offset | Field |
| --- | --- |
| 0 | `YSNC` |
| 4 | version, 1 |
| 5 | codec, 1: IMA ADPCM, 4 bit, mono |
| 6 | right shift of the samples |
| 7 | flags, bit 0 cut short |
| 8 | u16 sample rate: 4076, or 1019 from build 129 |
| 10 | u16 samples per block, 1200 |
| 12 | u32 start time, Unix seconds |

Blocks follow: `int16` predictor, `u8` step index, `u8` zero, then 600 bytes, low nibble first. A clip has 8 to 56 blocks, so at most 33,840 bytes. A block is 604 bytes. The mat sizes a clip to its free memory: about 4 seconds, or 16 seconds from 129.

The mat makes at most 6 clips a night, at least 10 minutes apart. It records only in bed with Wi-Fi off.

Answer `{"status":0,"body":{}}` to every upload, also to a clip you drop. Any other answer makes the mat send it once more. The mat reads at most 256 bytes of reply. Check magic, version, codec, rate, block size, step index and size before decoding. The OpenThings bounds are wider than what the mat sends: shift up to 24, rate 1000 to 16000, an even block size up to 4096 samples, 1 to 64 whole blocks (a partial last block is dropped) and a step index up to 88. OpenThings caps the body at 64 KiB and keeps clips for 7 days.

Upload type 9 also carries the `YRKS` and `YWFS` reports. Tell them apart by the first four bytes.

## Calibration limits {#wsm02-extras-calibration}

Sources: `v104_live.h`, `calib_nv.h`, `presence_v111.h`, `calibration.py`, `calibration_session.py`, `const.py`. The partner rule needs build 125.

Limits are written with control operation 4. There is no other way. The mat clamps each value. 0 means its own default.

| Value | Range |
| --- | --- |
| entry limit, 0.01 mmHg | 120 to 800; up to 3000 from 125 |
| presence score limit | 450 to 800 |
| exit ticks | 8 to 30, one tick is 1 second |
| partner ratio, 1/16 | 0 to 255, 0 off (125) |
| partner weight, 0.25 mmHg | 0 to 255, 0 off (125) |

The mat echoes the limits in its frames and then saves them to flash. Repeat the packet until the echo is right and flag bit 4 is clear. Operation 3 captures the empty-bed baseline and operation 5 resets all.

An entry limit above 800 only serves the partner rule. An older build reads it as 800. So reset the limits before you install a build below 125.

Pairing two mats on one bed (dual-mat fusion) is work of the server. It adds nothing to the wire.

### DexaFix calibration workflow {#wsm02-extras-calibration-workflow}

A household owner of the mat or an administrator guides a session from the mat's
calibration page (`GET /u/{id}/households/{hid}/sleep/{device}/calibration` or
`GET /admin/sleep/{id}/calibration`; the same paths take `POST` with an
`action`). The backend authorises the household on every call, and a mat outside
the owner's household answers 404. Other household members and strangers are
refused. The page shows device thresholds and progress only, and says it is
device configuration, not a medical diagnosis.

The workflow is:

1. **Start** checks the mat is enrolled, active and enabled, its firmware is
   build 104 or newer, Sleep mat traffic is on and `wsm02_live_target` is set.
   It refuses while another session of the same mat is active, queues
   `X-Yow-Cmd: live` in the extras command table (`wsm02_commands`) and starts
   with the empty-bed phase.
2. The queued `live` command goes out on the mat's next authenticated TLS
   reply with the live key and target. That reply also asks the gateway to hold
   the live binding for up to 600 seconds (clamped to 10 minutes), so there is
   time to get onto the mat between the phases. A session is still bounded by
   the mat's 15-minute stream limit and the mat's own check-in timing.
3. Accepted live frames are collected in two guided phases: **empty bed**, then
   **one person on the mat**. Each phase needs **50 frames spanning at least
   10 seconds**; a phase that has that many ignores further frames, so getting
   into bed after the empty phase cannot change it. The first step's button only
   advances when the empty phase is ready; there is no automatic step on bed
   presence.
4. **Compute and queue limits** runs the minimal analysis model below, validates
   and clamps the limits with the `Calibration.Clamp` helpers, queues another
   `live` command and attaches control operation 4 (`OpSetCalibration`) to the
   mat's next authenticated TLS reply. The gateway sends it as a
   SipHash-authenticated UDP control packet when it knows the mat's live address,
   and repeats it with every `START` until a live frame echoes the clamped
   limits with calibration on and flag bit 4 clear, the mat is armed again or
   the arming ends.
5. Limits are stored in `wsm02_calibration` only after that echo
   (`Calibration.Echoed`). Stored limits are not changed by a stop, a failed
   separation or a timeout. Stop is available in every active phase; applying
   may already have written the mat, which the page says.

The analysis model is deliberately small and **not verified on hardware**:

- The entry limit is the midpoint between the largest empty-bed `weight_delta`
  (negative values treated as 0) and the smallest occupied-bed `weight_delta`,
  in 0.01 mmHg. The presence-score limit is the midpoint between the largest
  empty-bed `p_forest` and the smallest occupied-bed `p_forest`. Scores must be
  0 to 1024; weight deltas must be -100000 to 100000 and timestamps must not go
  backwards; other frames are ignored.
- After clamping to the protocol's ranges for the build, each limit must still
  be strictly between the two observed ranges. If the ranges overlap, or the
  lowest protocol limit falls inside one, the session fails with a message and
  no limits are written.
- Exit ticks is fixed at **15** (8 to 30 allowed): two static phases do not
  observe how long it takes someone to leave. Partner ratio and partner weight
  stay **0 (off)** in this two-phase model; the partner rule still needs a
  hardware calibration of its own. Fields above 800 are not generated.
- A session lives in one api process's memory (like the live frame sink): a
  restart drops it without touching stored limits, and multiple api processes
  do not share it. Collecting times out after 40 minutes without progress;
  applying times out after 90 minutes. Removing the mat drops its session.

## Firmware update over Wi-Fi {#wsm02-extras-ota}

Sources: `hub.py` (`stage_wifi_ota`, `_handle_session`, `_handle_firmware_download`), the `constants.py` of the builds (patches at `0x3218C` and `0x1A976`), `tests/test_wifi_ota.py`, `tests/test_firmware_staging.py`, `docs/ONBOARDING.md`. Build 103 or newer.

The `syp` object of the `/session new` reply carries two keys beside `utc`:

- `blc`: the image address, `https://host:port/fw/<token>?v=1`. The token is 16 hex digits. `http` is possible.
- `sha1`: the SHA-1 of the image, in hex.

What OpenThings serves on that route:

| Request | Answer |
| --- | --- |
| `HEAD` | 200 with `Content-Length` and `Accept-Ranges: bytes` |
| `GET` with `Range: bytes=a-b` or `bytes=a-` | 206 with `Content-Range` and `Content-Length` |
| `GET` without `Range` | 200 with the whole image |
| bad or suffix range | 416 with `Content-Range: bytes */size` |
| unknown or expired token | 404 |
| someone in bed, nothing sent yet | 503 with `Retry-After` |

All replies are `Connection: keep-alive`.

**Not known:** which of these requests the mat really makes, and in what range sizes. OpenThings does not record it. Its tests use made-up ranges. The plan says to capture it from a real mat. It reports that real mats download an image in about 8 to 10 seconds.

The mat verifies the image and reboots. The bootloader takes an image only if its checksums are right. There is no signature check, so whoever controls the check-in can install firmware. Offer an update only with both sides of the bed empty. OpenThings offers it three times, drops it after 2 hours (unless a part was served in the last 10 minutes) and answers `status 2555` once to make the mat open a new session. The next `currentfw` shows whether it worked.

**DexaFix.** Updates are optional and off by default. `wsm02_offer_updates` is a master switch,
`wsm02_update_versions` names the selected pinned patched builds (each is a separate toggle on the
Admin Integrations card; a build that is not pinned for WSM02 is refused), and
`wsm02_public_origin` is the URL prefix in `syp.blc` (empty uses `https://` and `wsm02_host`). On a
mat's login the backend offers the first selected build that is older than its `currentfw`, whose
image is stored and verified pinned, and whose bed is observed empty from its recent uploads,
events or live frames; the stage lasts 2 hours (with the 10 minute grace), is offered at most three
times, is retried after a partial transfer or bootloader rollback, and is cleared when the mat
reports the target build, a newer patched build, expiry or the last offer. The image is served on
the mat host at `/fw/<token>` through the gateway and the yow-secret internal door, with HEAD, GET
and byte ranges; the gateway checks the site Host again in the api, and the route never answers on
the scale host. An enabled offer installs automatically on the mat's next empty-bed check-in; no
background job stages or flashes anything. The staging and settled state live in the api process
memory, so a restart may offer once more. None of this has been checked on a real mat yet.

## Risks {#wsm02-extras-risks}

- **A failed Wi-Fi change** can strand a mat. A fallback after a failed move has not been seen on a real mat. Recovery is Bluetooth setup after a pinhole reset.
- **Key change** writes flash in two steps that are not atomic. It failed on a real mat with 112 and 113.
- **Live stream in bed** has an open bug, and needs a UDP path past the reverse proxy.
- **Clips** take most of the free memory. The effect on a long run is unproven.
- **Calibration** has never been run on a mat.
- **Late builds** change presence rules. OpenThings marks most of them as tests, and sets up new mats with 105.
- **Firmware updates** have the risk of any flash write, and the download framing is not recorded.
