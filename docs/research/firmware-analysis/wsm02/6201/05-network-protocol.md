# Wi-Fi and sleep uploads

The application contains WICED station join and scan diagnostics, DHCP
server messages and setup HTTP events. These support both station and
setup access-point modes. The cloud hostname template at `0x709cd` is
`wsm02-bs%s.withings.net`; the code chooses `ws`, `wpp` or an empty
suffix by request type, and a redirect setting can replace it with
`<ws>.<domain>` or `<wpp>.<domain>`. The redirect and request formats
are recorded below. Session templates carry the firmware version,
network and manufacturer fields. Their presence does not establish a
particular live request.

## What the store types mean in this build

**Type 1 carries a sleep summary. Type 4 carries detailed time-series
rows.** They are not evidence of separate pressure and audio channels.
The distinction comes from following the formatter callbacks, not just
from the order of the strings. All addresses below include the `0x4000`
application base.

| Destination | Formatter | Evidence from the formatter |
| --- | --- | --- |
| `maint`, source 1, type 1 | `0x47e08` | Loads the type 1 template at `0x47e42`, then formats start and end dates, awake time, light, deep and REM sleep and wake-up count. |
| `maint`, source 1, type 4 | `0x475d0` | Loads the type 4 template at `0x475fa` and CSV header fragments at `0x47618` and `0x47632`. Fields include user, time, stage before and after rewrite, heart and respiration medians, snoring, pressure and HRV. |
| `v2/measure`, `storewamhf` | `0x47208` | Loads the action at `0x4723c` and `byvasistas` format at `0x47284`. The format describes typed measurement groups with time-series rows. |

### How the callbacks were identified

`0x47894` passes the route and formatter to `0x47708`, which iterates
sleep records and calls `0x476cc`. That routine passes the formatter to
`0x31354`. The first pair, at `0x47910` and `0x47914`, selects the
measurement formatter and `v2/measure`. A conditional second pass uses
`0x47918` and `0x4791c` for type 4 and `maint`. Its checks include a
successful first pass and an elapsed-time threshold of 21,600 seconds.
This is not a guarantee of an upload every six hours.

Separately, `0x48214` passes the type 1 formatter and `maint` to
`0x31354` using pointers at `0x48384` and `0x48388`. It also has a
`v2/activity` path with a different formatter (`0x47a64`).

The formatter pointers have the Thumb bit set. The saved function list
misses these entry points. The associations above use the pointer words
and PC-relative loads in the application bytes. Searching only the saved
pseudocode for template names would miss all three. This establishes code
paths, not the contents of a captured session or which options are enabled.

## From a local record to an upload

The firmware calls a timestamped record a *vasistas*. The live path at
`0x307cc` reports stage, empty-record and queue-full conditions. `0x3064c`
references a move from a temporary bank to the main bank and a stage
rewrite during that move. This explains why the CSV distinguishes the
original stage from the rewritten one. The upload iterator at `0x47708`
distinguishes selection with and without `NINBED`. The application also
names separate last-sent timestamps for normal and debug records at
`0x7bfea` and `0x7c06e`.

The stored record layout is not necessarily the CSV layout. Neither a
fixed on-flash record size nor the clinical interpretation of all fields
was established. See [measurement and attribution](08-measurement-display-power.md).

## Service host and redirect setting

`0x23278` builds the service hostname from setting `0x141` (0x50 bytes).
If the setting cannot be read, it formats `wsm02-bs%s.withings.net`:
type 1 adds `ws`, type 2 adds `wpp`, and other types add nothing. That
gives `wsm02-bsws.withings.net` and `wsm02-bswpp.withings.net`. If the
setting is present, it formats `%s.%s` from the `ws` or `wpp` field and
the `domain` field.

The session response JSON is a root object with `status` and `body`.
The parser tables show this structure:

```text
root
├── status
└── body
    ├── domain, ws, wpp, ca, sessionid
    ├── syp: { blc, sha1, utc }
    ├── ctp: { goff, dst, ngoff }
    ├── sp: { accountids, users[]: { id, fn, ht, sx, wt } }
    ├── ind: { lg, stp, tmp, mm, ps, apnea, highfreqsync, livezcr }
    └── clu, wclu
```

The nested tables were recovered from the JSON parser dispatch
descriptors (`0x5e280` for the root, `0x5e220` for the `sp` user
fields, `0x5e268` for `syp`, and the `0x5e2xx` table pointers). The
top-level `status` handler stores the integer status at response `+4`.
`body` carries these redirect fields:

| Field in `body` | Handler | Stored as | Limit before the handler skips it |
| --- | ---: | --- | --- |
| `domain` | `0x56b51` | response `+0xc0` | 32 bytes including the terminator |
| `ws` | `0x56b3b` | response `+0xe0` | 24 bytes including the terminator |
| `wpp` | `0x56b25` | response `+0xf8` | 24 bytes including the terminator |
| `ca` | `0x31e21` | pointer at `+0x110` | decodes into 280 bytes; allocation is 282 bytes (2-byte length plus data) |
| `sessionid` | `0x31e05` | global `0x1fff5c28` | 31 characters plus terminator |

The CA handler uses the error string `"Redirect: invalid/too big
rootca"` when decoding fails. `syp.blc`, `syp.sha1` and `syp.utc` have
their own handlers (`0x31ddd`, `0x31db5`, `0x31d99`), as do the `ctp`,
`sp` and `ind` subtables. The exact value types accepted for every field
must still be confirmed from captures; the public 6251 setup JSON
confirms the Sleep `ind` keys `mm`, `ps`, `apnea`, `highfreqsync` and
`livezcr`.

`FUN_0003223c` calls `0x23328` with a target/platform state byte, the
response status value stored at `+4`, the `domain/ws/wpp` block and the
CA pointer, then clears the redirect fields.

`0x23328` contains the MPFM redirect logic. Its diagnostic strings
include `"Session redirect"`, `"Clear redirect"`, `"Env-only redirect:
domain/CA are set !"`, `"Redirect: no CA !"` and `"Redirect to ..."`.
It recognizes mode values `0x125`, `0xdf` and `0xcf` passed by the
caller; the exact server response values that produce each mode were not
captured. It checks whether the current target is the default `BS`
target before accepting a session redirect or clearing one. The redirect
paths call DBLIB helpers `0x1e338`/`0x1e434`; the environment-only path
passes setting ID `0x141` and a `0x50`-byte record to `0x1e434`.

The WPP path can also change this state; see [BLE setup](07-ble-setup.md).

### Initial-contact consequence

Redirect fields in a `/session` reply can only be received after the mat
has connected to and trusted a server. A stock mat still needs one of
these before DexaFix can serve its first session:

- a local DNS answer for the default `wsm02-bsws.withings.net` or
  `wsm02-bswpp.withings.net` name plus a certificate the mat accepts;
- a WPPS/TLS bootstrap exchange that accepts `WPP_CMD_BOOTSTRAP_REDIRECT`
  and supplies the DexaFix host and CA; or
- a firmware patch that points the mat at DexaFix directly.

The redirect code is therefore useful, but it is not by itself proof that
a retail 6201 can be moved to a local server without a patch or a
DNS/certificate bootstrap step.

## HTTP request format

`0x31354` builds the URL as `https://%s/%s` or `http://%s/%s` and can
append `?` or `&` followed by `appliver=%d&appname=WSM02&apppfm=device`.
The path and query templates are relative to that base. No port is part
of the format string; a port would have to be carried inside the host
field and accepted by the URL parser, which was not tested.

The request-header strings include `User-Agent: Mozilla/4.0`,
`Connection: Keep-Alive`, `Transfer-Encoding: chunked`,
`Content-Type: application/x-www-form-urlencoded; charset=utf-8`,
`Content-Type: application/json; charset=utf-8`, and the two `Range`
forms noted above. The binary upload path adds `Content-Type:
application/x-binary`, `Binary-Param: data` and `Session-Id: %s`.

The application contains or builds these requests:

| Request | Template or fields |
| --- | --- |
| `once` | `action=get`; `action=probe` |
| `session`, new | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=%d&wstarget=1&enrich=t&trademark=%d&network=%d` |
| `session`, extended | the same with `&httpslink=2&hashmethod=sha256&withaccids=1&redir=1`; optional `&final=true` and `&gw_mac=%02x:%02x:%02x:%02x:%02x:%02x` |
| `session`, delete | `action=delete&sessionid=%s` |
| `v2/association` | `action=create&sessionid=%s&sessionidaccount=%s` |
| `v2/event` | `action=fire&sessionid=%s&type=%u&epoch=%ld&userid=%lu&ttl_app=%ld&data=...` |
| `v2/device` | `action=getgatewayinfo&sessionid=%s&mac_addresses=["%02x:..."]` |
| `maint` raw | `action=store&source=%d&type=%d&format=%s` |
| `maint` summary | `action=store&source=1&type=1&sessionid=%s&mac=%s&data=` |
| `maint` detail | `action=store&source=1&type=4&sessionid=%s&mac=%s&data=` |
| `v2/measure` | `action=storewamhf&sessionid=%s&userid=%d&measuregrps=` |
| `v2/activity` | `action=store&model=%d&subcategory=%d`; `action=update&activityid=%s&sessionid=%s&userid=%d&completed=%d&startdate=%d&enddate=%d&inprogress=%d&snoring_enabled=%d` |

The request authentication material is formatted `%s:%s:%s`; the
extended session form declares `hashmethod=sha256` and the public
SLEEP.md analysis identifies a 64-hex-character hash. The value passed to `0x3223c` is length-checked there: an empty value
or one longer than 31 characters is rejected.

## Response status and acknowledgements

`0x31504` parses a JSON reply and checks its numeric `status`. A nonzero
status logs `"[WS] Parsed status, it's not OK: %d"` and different callers
map it to retries, keeping the local record, or dropping an activity.
The sleep upload path advances its saved cursor only after a successful
operation (`0x46f78` writes the sent timestamp after `0x47894` returns
zero). A useful DexaFix server must return the expected JSON structure
with `status:0`; returning HTTP 200 with an error body is not enough.

The upload code has distinct normal and debug cursors (`0xbe` and `0xee`
settings), separate last-sent timestamps, and a second detail pass gated
in part by elapsed time (`0x545f` = 21,600 seconds) after the first pass
succeeds. The log strings distinguish `NINBED` records included and
excluded in iteration. Activity replies have separate non-transient
rejection and deletion paths, so activity error status codes need a
capture rather than being treated as generic HTTP failures.

### A session reply without a user

`0x32060` reads the user id of the reply. When it is 0, `0x320e0` sets a
"dissociated" flag (`0x8c28`). The connectivity task then logs `User ID = 0,
not installed or dissociated?` and allows the next attempt only 86,400 seconds
later (`0x8f3c` to `0x8f60`); until then it skips every request (`0x8d90`). The
flag and the time are in RAM. A server must therefore always send `sp.users`
with a non-zero id. After a failed attempt the wait is 60 seconds times the
square of the number of failures, at most an hour (`0x8c08`).

## Summary, detail and activity payloads

### Summary (`maint`, type 1)

The JSON template includes these fields, in order:

`startdate`, `enddate`, `awake`, `sleep_light`, `sleep_deep`,
`sleep_rem`, `durationtobedout`, `completed`, `mic_muted`,
`in_progress`, `snoring_episodes`, `sdann`, `sdnn`, `sdnn_1`, `sdnn_5`,
`rmssd`, `apnea_medical_result` (floating point), `apnea_medical_status`
(long integer), `ahi_asleep_sum` and `ahi_awake_sum`.

### Detail CSV (`maint`, type 4)

The header is:

```text
userid,start_time,sleep_stage,sleep_stage_bef_rewrite,still_awake,hr_median,rr_median,snoring,hrrr_gain,press_mean,mcu_temp,mic_rms,breathing_event_probability,apnea_hypopnea_index,hrv_sdnn_1,hrv_rmssd,afib_proba,mvt_score,hrv_quality_score
```

The formatter `0x47524` emits 19 columns from a packed record. The
following details come from following that formatter; they describe
the upload CSV, not an on-flash record layout:

| Column | Source expression in `0x47524` |
| --- | --- |
| `userid` | current user ID from `0x28780` |
| `start_time` | record timestamp |
| `sleep_stage` | four bits, `(u16 at byte +6 & 0x7ff) >> 7` |
| `sleep_stage_bef_rewrite` | `(byte at +0x13 & 0x3f) >> 2` |
| `still_awake` | `(byte at +0x13 & 0x7f) >> 6` |
| `hr_median` | `u16 at byte +8`, printed as `integer.tenths` |
| `rr_median` | `u16 at byte +12`, printed as `integer.tenths` |
| `snoring` | byte at `+10` |
| `hrrr_gain` | byte at `+0xb` |
| `press_mean` | `u16 at byte +16` |
| `mcu_temp` | `u16 at byte +0x12 & 0x3ff`, printed as `integer.tenths` |
| `mic_rms` | `u16 at +0xe` |
| `breathing_event_probability` | signed 16-bit at byte `+20` |
| `apnea_hypopnea_index` | signed 16-bit at byte `+0x16` |
| `hrv_sdnn_1` | byte at `+24` |
| `hrv_rmssd` | byte at `+0x19` |
| `afib_proba` | signed 16-bit at byte `+28` |
| `mvt_score` | byte at `+0x1e` |
| `hrv_quality_score` | `byte at +0x1a & 0x7f` |

The `%d.%d` format for the three tenths fields is integer formatting of
the quotient and remainder, not a floating-point serializer. Public
SLEEP.md analysis identifies `breathing_event_probability`,
`apnea_hypopnea_index` and `afib_proba` as signed 16-bit values and
notes that negative sentinels remain unresolved. `mcu_temp` is an
internal acquisition field, not a core-body-temperature measurement.

### Typed series (`v2/measure`, `storewamhf`)

`0x47208` formats a JSON array of the form:

```text
[{"model":63,"format":"byvasistas","types":[44,11,57,66,121,129,132,153,154,206,233],"dates":[...],"vasistas":[...]}]
```

The full row has eleven integers. A second row template emits
`[%d,0,0,%d,0,0,0,0,0,0,0]`. The meanings of the type IDs and the two
row shapes are not established from this image; they must not be guessed
from their order or from another Withings model.

### Activity (`v2/activity`)

The activity formatter emits a JSON object with these keys:
`wakeupduration`, `lightsleepduration`, `remsleepduration`,
`deepsleepduration`, `wakeupcount`, `durationtowakeup`, `hr_average`,
`hr_min`, `hr_max`, `rr_average`, `rr_min`, `rr_max`, `snoring`,
`snoringepisodecount`, `durationtosleep`, `breathing_event_probability`,
`apnea_activated`, `apnea_hypopnea_index`, `mvt_score_avg`,
`mvt_active_duration`, `rmssd_start_avg` and `rmssd_end_avg`.
`apnea_hypopnea_index` uses a two-decimal format; `apnea_activated` uses
the `true`/`false` spelling in the formatter template. A separate
`{"snoringepisodecount":%d}` debug/short form and `&debug_data=` exist
in the same area of code.
