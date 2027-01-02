# YOW protocol reference {#yow-protocol}

This page is the contract of what a scale on [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware and a bridge send to DexaFix, and what they get back. It describes the code. The plan it was built from is the [design](12-yow-design.md). How the parts fit together is in [YOW internals](14-yow-internals.md).

**Not tried on real hardware.** No real scale and no Bluetooth hardware has been used. The protocol is tested with simulators that follow YOW's code, and `tools/yowcheck` runs YOW's own scale check and DexaFix's bridge on simulated scales. Where this page says what a scale does with a value, that is YOW's code, not something seen here.

The YOW sources are pinned to the commit in `pkg/yow/upstream/UPSTREAM.md`.

## Where the routes are {#yow-routes}

The **YOW listeners** (`--yow-listen`, plain HTTP, and `--yow-tls-listen`, HTTPS) serve the scale routes, and nothing else. The bridge uses three routes on the public listener instead ([Bridge API](#yow-bridge-api)).

| Method and path | Who calls | Authentication |
| --- | --- | --- |
| `POST /once`, `/session`, `/measure`, each also under `/cgi-bin/` | scale | one-time code, then a login hash, then a session id |
| `POST /v2/screen`, `/v2/summary`, `/v2/weather`, `/v2/event`, `/v2/measure`, `/v2/feature`, `/v2/signal` | scale | session id |

The browser routes (the wizard and the pages) are on the web listener. See [Browser routes](#yow-browser-routes).

## Rules of the YOW listeners {#yow-listener-rules}

- HTTP/1.1 only. TLS is 1.2 only, with ECDHE-ECDSA and AES-GCM or ChaCha20, P-256, ALPN `http/1.1`, no session tickets.
- A request body is at most 128 KiB (413). Chunked bodies, repeated headers and trailers are accepted. The head, with the trailers, is at most 32 KiB and 100 fields (400).
- 10 seconds for the headers, 60 seconds for a whole request.
- At most 256 connections, and 8 for one address. A trusted proxy is not held to the per-address count.
- 30 requests a second for one client address, burst 60 (429). The client address is taken from `X-Forwarded-For` or the PROXY protocol only behind a trusted proxy.
- If the **YOW host** setting is set, another `Host` gets 403. A port is ignored and the case does not matter.
- No redirects.

Replies that the gateway makes itself are plain text:

| Status | Body | When |
| --- | --- | --- |
| 403 | `Unrecognized Host header` | the `Host` is not the YOW host |
| 404 | `Not Found` | not a route, or YOW is off |
| 413 | `Request too large` | body over 128 KiB |
| 400, 429, 503 | empty | bad request, rate limit, or no settings from the api yet |

Every scale reply has these headers, in this order: `Date`, `Content-Type`, `Content-Length`, `Cache-Control: no-store`, `Connection`. The WS-30 and WS-50 always get `Connection: close`. The other models get `close` only when they ask for it or speak HTTP/1.0.

## Common form of a scale request {#yow-form}

Every call is a `POST` with an `application/x-www-form-urlencoded` body. The query string is merged in front of the body (the WBS13 adds `?appliver=1311&appname=WBS13&apppfm=device`). Parsing is lenient, like a browser's `URLSearchParams`.

A success is HTTP 200 with `{"status":0}` or `{"status":0,"body":…}`. A failure is `{"status":<code>,"error":"<text>"}` with the same HTTP status. Two replies have no `status` member: `{"error":"body too large"}` (413) and the rate and capacity replies (429 and 503) marked below. JSON is compact, and non-ASCII characters are written as `\uXXXX`. The models WBS13, WBS05, WBS05S, WBS04 and WBS06 get a trailing newline once the server knows the model.

## Models {#yow-protocol-models}

The model is the one stored for the scale's MAC address. It is never taken from the request.

| Model | YOW key | Login hash | `ind` in the session reply | People sent from | Accepted firmware at enrolment |
| --- | --- | --- | --- | --- | --- |
| WBS13 (Body Smart) | WBS13 | SHA-256 | `stp`, `fm`, `ws` | our members | 100 to 103 |
| WBS05 (Body+) | WBS05 | SHA-256 | full, with `imt`, `f`, `g` | our members | 1651, 100 |
| WBS05S (Body+) | WBS05S | SHA-256 | full, with `imt`, `f`, `g` | our members | 171, 100 |
| WBS04 (Body Cardio) | WBS04 | SHA-256 | full, with `imt`, `f`, `g` | captured list and members | 2231, 100 to 102 |
| WBS06 (Body) | WBS06 | SHA-256 | full | captured list and members | 1181, 123 to 127 |
| WS-30 | WBS03 | MD5 | none | no list | 921, 100 to 102 |
| WS-50 | WBS02 | MD5 | none | captured list | 1721, 1023 |
| WBS08 (Body Scan) | WBS08 | SHA-256 | `stp`, `fm`, `ws` | our members | 3201, 3202 |

WBS08 is served by the server and can be set up with the DexaFix bridge as well as enrolled from a pasted record: other models' login, upload and query rules apply to it with the additions described under [ECG results and signals](#yow-ecg) and [Features](#yow-features). Its stock image and `3201/df1` recipe report version 3201 and have no server-address command over Bluetooth (point them at DexaFix by redirecting the Withings host name); the `3201/df2` recipe reports 3202 and adds the `0x170` owner-host command, so the wizard can set HTTP or HTTPS and a host name of up to 48 bytes.

## Scale endpoints {#yow-scale-endpoints}

A call that needs a session takes `sessionid`. Without a live one it gets 403 `invalid session`.

| Path | `action` | Fields | Success reply |
| --- | --- | --- | --- |
| `/once` | `get` | none | `{"status":0,"body":{"once":"<24 hex>"}}` |
| `/once` | `probe` | none | `{"status":0}` |
| `/session` | `new` | `auth` (MAC), `hash`, `hashmethod=sha256` (SHA-256 models only), `batterylvl` (read if it is one number from 0 to 100) | [session reply](#yow-session-reply) |
| `/session` | `delete` | `sessionid` | `{"status":0}`, also when repeated |
| `/measure` | `batchstore` | [upload](#yow-upload) | `{"status":0}`; WS-30 and WS-50: `{"status":0,"body":[{"updatetime":<now>,"measuregrps":[]}]}` |
| `/v2/screen` | `getbydeviceid` | `sessionid` | screen lists, or the captured reply |
| `/v2/screen` | `getcontentbydeviceid` | `sessionid` | `{"status":0,"body":{"user_screens":[]}}` (WBS13) |
| `/v2/summary` | `getforscale` | `sessionid` | `{"status":0,"body":[]}`; WBS06: the captured reply |
| `/v2/weather` | `getforecast` | `sessionid` | WBS13 and WBS04: `{"status":0,"body":{}}`; others: `{"status":0,"body":{"series":[]}}` |
| `/v2/event` | `fire` | `sessionid`, `type`, `epoch`, `userid`, `data` | `{"status":0}`; logged at debug level, not stored |
| `/measure` | `store` (WBS08) | `sessionid`, `userid`, `meastime`, `devtype=1`, `category=1`, `attribstatus`, `measures` (JSON) | `{"status":0,"body":{"measuregrps":[{"grpid":<id>}]}}`, see [ECG results and signals](#yow-ecg) |
| `/v2/signal` | `store` (WBS08) | query fields and a raw binary body, see [ECG results and signals](#yow-ecg) | `{"status":0}` |
| `/v2/measure` | `getlastupdate` with `objects=devices` | `sessionid` | `{"status":0,"body":{"devices":[]}}` (WBS13 and WBS08) |
| `/v2/feature` | `getbydevice` | `sessionid` | `{"status":0,"body":{"device_features":[],"user_features":[]}}` (WBS13); per-person features on WBS08, see [Features](#yow-features) |

The query calls (`/v2/measure`, `/v2/feature`, `/v2/screen` `getcontentbydeviceid`) answer 403 `invalid session` to any other model than WBS13 and WBS08.

`/v2/screen` `getbydeviceid` builds the lists from the roster on the WBS13, WBS05, WBS05S and WBS04: `{"status":0,"body":{"device":[],"user":[{"userid":1,"screens":[{"id":2,"src":1,"embid":2,"rk":1}]}]}}`. The other models replay the captured reply, or get 503 `screen fixture not configured`. A missing captured summary is 503 `summary fixture not configured`.

`/v2/event` needs `type` (0 to 2^31-1), `epoch` (2000-01-01 to 2100-01-01) and, if sent, `userid` (1 to 2^31-1). `data` is valid JSON of at most 16000 bytes, `{}` if absent.

### Errors of the scale routes {#yow-scale-errors}

| Status | `error` | When |
| --- | --- | --- |
| 400 | `unsupported action` | unknown `action` |
| 400 | `invalid measurement payload` | the upload is refused |
| 400 | `invalid event payload` | bad `/v2/event` |
| 403 | `session authentication failed` | login refused, whatever the reason |
| 403 | `invalid session` | missing, expired or foreign session; MAC of an upload is not the session's |
| 404 | `Not Found` | the path is not a scale route (seen by the api) |
| 413 | `body too large` (no `status`) | body over 128 KiB |
| 429 | `too many challenges` (no `status`) | too many live one-time codes for this address |
| 429 | `too many requests` (no `status`) | over 10 requests a second (burst 60) for one scale address |
| 429 | `upload quota reached` | over 200 measure groups a day for one scale |
| 503 | `service unavailable` | the api or the body service cannot serve it; the scale should send again |
| 503 | `service unavailable` (no `status`) | the api's budget for outside traffic is full |
| 503 | `scale settings or display fixtures not configured` | a WBS04 or WBS06 without captured settings, a WBS06 without captured display replies, or a WBS13, WBS05 or WBS05S with nobody to send |
| 503 | `scale time zone not configured` | the scale's zone name cannot be loaded |

The daily quota is counted in the api's memory, per process. Only groups that are stored count.

## Login {#yow-login}

1. `POST /once` `action=get` returns a one-time code: 24 hex digits, live for 120 seconds, usable once. One address may hold 32 live codes. The server keeps at most 1024; when full, the oldest code of the busiest address is dropped.
2. The scale sends `hash = H("<auth as sent>:<secret>:<once>")` in lower-case hex. `<auth as sent>` is the text of `auth`, not the normalised MAC. `<secret>` is the scale's 16 hex digit secret. `H` is SHA-256, or MD5 on the WS-30 and WS-50.
3. A SHA-256 model must send `hashmethod=sha256`. An MD5 model must not send `hashmethod`.
4. The server compares with each live code, newest first, in constant time, and uses up the one that matches. An unknown or disabled scale is checked against a dummy secret, so it costs the same.

Worked example, with a made-up scale:

```text
auth    24:e4:2f:12:34:56
secret  0123456789abcdef
once    000102030405060708090a0b

material  24:e4:2f:12:34:56:0123456789abcdef:000102030405060708090a0b
SHA-256   484503a1a6d12c6fbc05b38d9822aa7469ec1b5223bfc1797617669c33016747
MD5       1be09b3e9a22b39b5243d1005c29ec09
```

The same material with `auth=24E42F123456` gives other hashes: `09b9a172e9f277dd408f8031bec99364b7c680067ba591aaee62e40eb6d058cc` (SHA-256) and `f9d4018a0c7667fe02c9289dcb6cd531` (MD5).

**Lockouts.** Failed logins are counted over 5 minutes. 10 for one (MAC, address) pair lock that pair out. 100 for one known scale lock it out from every address. An address with 30 failures (any MAC) no longer adds to a scale's count. IPv6 addresses count per /64.

**Sessions.** A session id is 24 hex digits and lives for 1 hour. With the setting **bind to address** on, a code and a session only work from the address that received them. It is off by default.

## Session reply {#yow-session-reply}

```json
{"status":0,"body":{
  "sessionid":"<24 hex>",
  "syp":{"utc":1766000000},
  "ctp":{"goff":3600,"dst":1774746000,"ngoff":7200},
  "ind":{"stp":0,"fm":3,"ws":0,"tmp":11,"w":1,"imt":1,"f":0,"g":98067},
  "sp":{"users":[{"id":1,"sn":"ALX","fn":"Alex","ht":1.8,"agt":40.2,"sx":0,
                  "wt":73,"cr":1765000000,"fm":3,"att":0,"cs":"2,1"}]}}}
```

| Member | Contents |
| --- | --- |
| `syp.utc` | the server clock |
| `ctp` | the [time zone](#yow-ctp); a WS-30 or WS-50 without a zone gets none |
| `ind` | none for WS-30 and WS-50. `stp` is always 0 |
| `ind.fm`, `ws`, `tmp`, `w` | captured values; without a capture, 3, 0, 11 and 1 on WBS05 and WBS05S, and 0 on the others. `ind.fm` is not the person's `fm` |
| `ind.imt`, `f`, `g` | see [setup settings](#yow-setup-settings) |
| `sp` | the people, at most 8; see below |

### People (`sp.users`)

| Field | Value |
| --- | --- |
| `id` | the number of the slot |
| `sn` | the short name, 1 to 3 letters or digits |
| `fn` | the name; on WBS13, WBS05 and WBS05S folded to printable ASCII, at most 16 bytes |
| `ht` | height in metres |
| `agt` | age in years to one decimal |
| `sx` | 1 for female, else 0 |
| `wt`, `cr` | the weight the scale recognises the person by, and its time |
| `fm` | the body-fat method: 3, or 131 on WBS04; see [body type](#yow-fm) |
| `att` | 0 |
| `ft` | `[]` on WBS04 and WBS06 |
| `cs` | the screen list. On a local-roster model the base is `2`, `2,1` (Body+) or `2,1,3` (body composition allowed); a stored choice on a model with an offer replaces the optional screens after the fixed `2`. A model with `CompositionNeedsScreen` keeps `2` for a person outside the age, height and reference-weight limits and ignores their saved choice until they qualify. The model's offer and the composition warning are described under [scale configuration](../admin/12-yow-scales.md#yow-slots) |
| `bd` | the birth date in Unix seconds, WBS04 only |

A member without a height, birth date, sex or weight is not sent, because a scale takes 0 as a real value. On a model with a captured list, a captured person is still sent, with the captured values where ours are missing, and keeps any field we do not know. The WBS04 and WBS06 also receive members who are not in the list. A WS-50 receives only the captured places. A WBS04, WBS06 or WS-50 without a captured list gets no `sp`. A WS-30 never gets one.

### Setup settings (`imt`, `f`, `g`) {#yow-setup-settings}

`imt` switches impedance measurement on, `g` is the local gravity in 1e-4 m/s2, and `f` is sent as YOW sends it. A factory reset clears them, and without them a Body+ stops measuring body composition ([YOW issue 82](https://github.com/tomanthony/YourOwnWeigh/issues/82)).

They go to the WBS04, WBS05 and WBS05S only. A scale without a capture gets `1`, `0`, `98067`. A scale with a capture gets the captured three, or none of them if one is missing or implausible (gravity must be 97600 to 98400).

An administrator or household owner can save an explicit override in `yow_scales.setup_settings` (plain JSON `{"imt","f","g"}`, migration `00010_scale_setup`). The session uses the override first, then the captured values, then the model default. The editor accepts `imt` 0 or 1, `f` from 0 to 2147483647 and `g` from 97600 to 98400; **Reset** clears the override. A scale with a capture that lacks one of the three sends none until a complete capture or override exists. A change is seen at the next `/session action=new`.

### Time zone (`ctp`) {#yow-ctp}

`goff` is the current UTC offset in seconds. `dst` is the Unix time of the next change of offset (0 if there is none within 157 weeks). `ngoff` is the offset after that change. The zone is the scale's time zone setting. A scale without one gets UTC, or the captured `ctp`; the WS-30 and WS-50 get none.

Examples from YOW's test vectors (`pkg/yow/upstream/data/contracts/time/v1/vectors.json`):

| Zone | Time | `goff` | `dst` | `ngoff` |
| --- | --- | --- | --- | --- |
| `UTC` | 1767225600 | 0 | 0 | 0 |
| `Europe/Berlin` | 1774745999 | 3600 | 1774746000 | 7200 |
| `Europe/Berlin` | 1774746000 | 7200 | 1792890000 | 3600 |
| `Asia/Kolkata` | 1782864000 | 19800 | 0 | 19800 |

## Uploading readings {#yow-upload}

`/measure` `action=batchstore` takes:

| Field | Rule |
| --- | --- |
| `sessionid` | the session |
| `macaddress` | must be the session's scale |
| `userid` | 0 to 8 values, each 1 to 2^31-1: who the scale thinks stood on it |
| `devtype`, `category` | both must be `1` |
| `attribstatus` | a 32-bit integer |
| `measuregrps` | JSON, below |

`measuregrps` holds 1 to 32 groups, nested at most 16 levels. A group has `meastime` (0 to 2^32-1), 1 to 32 `measures` (96 on WBS08, whose weigh-in is one group of up to 83), and optionally `algo` (0 to 2^32-1). A measure has `type` (1 to 65535), `value` (a 32-bit integer), `unit` (-12 to 12, a power of ten) and optionally `position` (0 to 65535). Integers may be sent as strings. A weight must be above 0. A refused upload stores nothing.

The reply is sent only after the readings are stored. When the body service is down, the scale gets 503 and keeps the reading.

### What is stored {#yow-mapping}

| Type | Measurement key | Field of the scale reading |
| --- | --- | --- |
| 1 | `weight_kg` | `WeightKg` |
| 5 | `fat_free_mass_kg` | `FatFreeMassKg` |
| 6 | `fat_ratio_pct` | `FatRatioPct` |
| 8 | `fat_mass_kg` | `FatMassKg` |
| 11 | `heart_pulse_bpm` | |
| 76 | `muscle_mass_kg` | `MuscleMassKg` |
| 77 | `hydration_kg` | `HydrationKg` |
| 88 | `bone_mass_kg` | `BoneMassKg` |
| 91 | `pulse_wave_velocity_m_s` | |
| 155 | `vascular_age` (0 means none) | |
| 170 | `visceral_fat_index` | `VisceralFatIndex` |
| 177, 178, 189 | `impedance_50k_ohm`, `impedance_250k_ohm`, `impedance_6k_ohm` | |
| 201, 202, 203 | `phase_6k_mrad`, `phase_50k_mrad`, `phase_250k_mrad` | |
| 207 | `bodycomp_status` | |
| 226, 227 | `basal_metabolic_rate`, `metabolic_age` | |
| 168, 169 | `extracellular_water_kg`, `intracellular_water_kg` | |
| 156, 157 | `pulse_wave_velocity_status`, `vascular_age_status` | |
| 158, 159, 167 | `nerve_health_score_left_foot`, `nerve_health_score_right_foot`, `nerve_health_score_feet` | |
| 196, 197, 198 | `nerve_response_score`, `nerve_response_score_left_foot`, `nerve_response_score_right_foot` | |

Another type is stored under the same key the Withings import would give it. On a WBS08 the impedance and phase types (176, 177, 178, 189 and 200 to 203) are also sent once per body segment: at a position with a name they are stored under a key naming the segment (`impedance_50k_left_arm_ohm`), at an unnamed position under the type's key with `_p<n>` appended, and with no position under the whole-body key as above. On other models those types keep the whole-body key whatever the position.

- Every group becomes a `models.Measurement` with source `yow`, the values by key, `algo` and `position` in the metadata, and the group as sent in `Raw` (left out if it is too large for the body service).
- A group with type 1 also becomes a `models.ScaleReading` with source `yow` and method `scale`.
- A value outside its allowed range, and a weight under 0.1 kg, is left out. `Raw` keeps it. A group with nothing left is skipped.
- The same group twice in one upload: the later one wins.

**External id.** `v1:<device id>:<meastime>:<kind>`. The device id is DexaFix's number for the scale, never the MAC. `<kind>` is `w` for a group with a weight, else `m` and the sorted distinct types joined by `-` (`v1:4:1766000000:m11`). Values are not part of it: a resend makes no duplicate, and a resend with other values updates the reading. It is at most 128 characters.

**Who gets it.**

- Exactly one `userid`, and it is the slot of an active member: the reading is imported for that user.
- Otherwise it waits without an owner, with the named people as candidates.
- A `meastime` before 2000-01-01 or more than a day ahead is **untrusted**: it is not refused, waits without an owner and is never the recognition weight.
- A day that already has a reading from another source keeps it, and the new reading waits without an owner.

### A worked example {#yow-upload-example}

A WBS05 whose one user is set to athlete sends:

```json
{"measuregrps":[{"meastime":1766000000,"algo":1,"measures":[
  {"type":1,"value":73250,"unit":-3},
  {"type":6,"value":1850,"unit":-2}]}]}
```

The reading has `WeightKg` 73.25 and `FatRatioPct` 18.5, external id `v1:<device id>:1766000000:w`, and `fm` 4 on the reading and on both values, so it is counted as taken in athlete mode. The `algo` and `fm` numbers in this example are illustrative.

## Features {#yow-features}

`/v2/feature` `action=getbydevice` answers WBS13 with an empty list; for WBS08 it answers one entry per person who has a slot on the scale:

```json
{"status":0,"body":{"device_features":[],"user_features":[
  {"userid":17,"featureids":[{"id":4,"active":true},{"id":67,"active":true}]}]}}
```

Only the following ids are ever sent, and only when active:

| Id | Sent when |
| --- | --- |
| 4 (ECG) | the person's screens include 20 (`models.ScreenECG`) |
| 50 (pacemaker) | the slot's pacemaker option is on |
| 67 (athlete) | the person's body type on the scale is athlete |
| 30 (EDA / nerve response) | the person's screens include 19 or 23 |

A person with none of these gets an empty `featureids`. This mapping is the best reading of the firmware research and has not been verified on hardware (see [the WBS08 ECG and signal trace](../research/firmware-analysis/wbs08/3201/17-ecg-signal-protocol.md)). The same calculation is shown read-only on the scale's owner and admin pages, beside the person's Body type and Pacemaker setting; it describes what DexaFix will send, not what the scale has confirmed.

## ECG results and signals (WBS08) {#yow-ecg}

A Body Scan sends an ECG as two requests: a classification result at `/measure action=store`, then its recording at `/v2/signal action=store`. The wire facts come from static analysis of the firmware ([ECG and signal trace](../research/firmware-analysis/wbs08/3201/17-ecg-signal-protocol.md)) and are not verified on real hardware. A stored recording appears on the Heart page as four separate channel rows, each drawn without a result, heart rate, lead label or millivolt axis.

### Result: `/measure` `action=store` {#yow-ecg-result}

| Field | Rule |
| --- | --- |
| `sessionid` | the session |
| `userid` | one value, 1 to 2^31-1: who the scale thinks the ECG belongs to |
| `meastime` | 0 to 2^32-1 |
| `devtype`, `category` | both must be `1` |
| `attribstatus` | a 32-bit integer (optional, default 0) |
| `measures` | JSON `{"measures":[...]}` with 1 to 32 entries of `{value, type, unit, algo?, algo_params?, position?}` |

Only the ECG result types `11` (heart rate), `130` (classification) and `135` to `138` (intervals) are accepted; any other type is refused. The result is kept as a `models.Measurement` (source `yow`, method `device`, external id `ecg:<device id>:<grpid>`) with the measure values and the JSON as sent in `Raw`.

The server assigns the **grpid** as a database-generated id for the tuple (device, `userid` as sent, `meastime`), stored sealed in `yow_ecg_results`. The attribution is decided once, at the first accepted request of that tuple, and frozen: a retry returns the same `grpid` and reaches the same person (or the same unassigned group) whatever the roster looks like by then. A retry writes the result again idempotently. The daily upload quota counts one group, once.

Success reply, the `measuregrps` shape the device reads (a zero or missing `grpid` is tolerated once and then the device deletes the recording):

```json
{"status":0,"body":{"measuregrps":[{"grpid":42}]}}
```

The table is capped at 64 results per scale (the oldest are removed first), and `POST /v2/signal` for a `grpid` that is not this device's result is refused.

### Signal: `/v2/signal` `action=store` {#yow-ecg-signal}

The query carries the session and metadata; the body is the recording as **raw binary**, never passed through the form decoder (the request's `Content-Type` says form-encoded but the body is not).

| Query field | Required value |
| --- | --- |
| `sessionid`, `action=store`, `grpid` | the session; `grpid` of an accepted result of this device, 1 or more |
| `signaltype` | `8` |
| `metafreq` | 1 to 10000 (the WBS08 sends `500`) |
| `metaformat` | `0` |
| `metasize` | `2` |
| `metaresolution` | `16` |
| `metachannel` | `4` |
| `metatotalsize` | if sent, must equal the body length |

The body is whole 8-byte frames of four interleaved signed 16-bit little-endian samples, at most 120000 bytes (120000 is 30 s at 500 Hz). A body that is empty, not a multiple of 8, too large, or does not match `metatotalsize` gets 400 `invalid measurement payload`.

The recording is stored as four `models.Series` rows (kind `ecg`, source `yow`, channel 1 to 4, external id `<device id>:<result id><channel>`), as **raw signed 16-bit integer sample values**; no physical unit, lead label or diagnostic interpretation is applied. The attribution reuses the frozen one from the result: to the result's user, or to its unattributed group together with the classification (because that group's document is replaced as a whole on every write). A repeat for a result whose signal was already stored answers success without writing again.

Success reply: `{"status":0}`.

**The device deletes its recording after the first `/v2/signal` attempt whatever the outcome**, including 503 and transport errors; there is no retry. The server therefore stores the series before replying, and a failure leaves the reply 503 (the scale has already removed its copy). `grpid` values the firmware sends after a failed result reply may be stale; the server checks the id belongs to a result of this device.

The server does not label or clinically interpret the ECG signal: the four channels are unlabelled (two electrode signals each sent raw and filtered; which lead, if any, each is remains open) and the gain is not converted to millivolts. Each channel is drawn on the Heart page by its own row, scaled to the recording, as described above.

## Body type and the `fm` method {#yow-fm}

`fm` is the number that chooses the body-fat calculation. The low seven bits count: 3 (also 7, 8, 127) is standard, 4 is athlete, 5 is standard plus 5 points, 0, 1, 2 and 6 calculate none. So 131 is 3. See the [Withings API notes](09-withings-api-notes.md) for what is confirmed and what is read from firmware.

- A slot may have a **body type**, `standard` (3) or `athlete` (4). Only the WBS04, WBS05 and WBS05S take one. It replaces the low seven bits of the person's `fm` and keeps the rest, so athlete on a WBS04 is 132.
- With no choice, the captured `fm` or the model's default is sent.
- An upload does not say which method the scale used. DexaFix keeps, per slot, which `fm` each session reply brought and when (`yow_slots.fm_sent`), and records the one the scale had when it weighed (the last delivered before the measurement time; none when unknown) for the owner of the reading, on the reading and on every value of the group, when the model takes a body type, the group is trusted with one known owner, and it holds fat, fat-free mass or muscle. Reading athlete mode from it is done by `ScaleReading.ApplyFatMethod`.
- A choice changed after the scale's last login is not on the scale yet, so the recorded `fm` can differ from what the scale used.

## Device settings read from Withings

Some models need what the scale had at Withings. A worker reads it once: see [YOW internals](14-yow-internals.md#yow-capture-internals).

## Bridge API {#yow-bridge-api}

The bridge is DexaFix's own program, `dexafix-bridge`. It uses three routes on the api's public listener (also through `serve web --api-upstream`, and in `dexafix serve`). The YOW listeners serve the scale routes only: the paths of YOW's own bridge (`/api/bridge/exchange`, `/api/bridge/socket`) answer 404 there, and so do the old `/internal/v1/yow/bridge/*` routes of the api.

| Method and path | Who calls | Authentication |
| --- | --- | --- |
| `POST /api/v1/bridge/exchange` | bridge | invitation token in the body |
| `GET /api/v1/bridge/socket` (WebSocket) | bridge | `Authorization: Bearer <credential>` |
| `GET /api/v1/bridge/sleep/account-key?mac=<MAC>` | scale diagnostic, with the bridge pairing | `Authorization: Bearer <credential>` |

The exchange and socket are outside the request budget and timeouts, except for the upgrade request itself, which is. The diagnostic route uses the public listener’s budget and request limits.

### Pairing

```text
browser (web)                 api                             bridge
  | POST /bridge/invitations    |                                 |
  |---------------------------->|                                 |
  | {version,type,server,token} |                                 |
  |<----------------------------|                                 |
  |        the person copies it into the bridge                   |
  |                             |  POST /api/v1/bridge/exchange   |
  |                             |<--------------------------------|
  |                             |  {credential,helperId,...}      |
  |                             |-------------------------------->|
  |                             |  GET /api/v1/bridge/socket (ws) |
  |                             |<--------------------------------|
  |  GET /bridge/ui-socket      |          commands and events    |
  |---------------------------->|                                 |
```

- An **invitation** is `{"version":1,"type":"dexafix","server":"<base URL>","token":"<64 hex>","expiresAt":<unix>}`. `server` is the **Base URL**, `https` or `http` on a loopback address. `type` is always `dexafix`. It lives 10 minutes. A new one ends the person's earlier ones for that household. One person makes at most 10 a day.
- A **pairing** lives 7 days. A person has one for each household, and a new exchange replaces it, unless it is connected.

### `POST /api/v1/bridge/exchange`

Request, at most 4096 bytes: `{"token":"<64 hex>","attemptId":"<1 to 80 of a-z A-Z 0-9 _ ->"}`. Reply: `{"credential":"<64 hex>","helperId":"<32 hex>","expiresAt":<unix>}`.

The credential is derived from the token and the attempt, so the same request may be repeated while the invitation would still have been valid. The server keeps only hashes.

| Status | `error` |
| --- | --- |
| 401 | `Invalid, expired, or already used invitation` (also a malformed request) |
| 409 | `Disconnect the current bridge before replacing it` (the invitation is used up) |
| 413 | `request too large` |
| 429 | `Too many attempts; try again later` (a wrong one, after 10 failures of one address in 10 minutes; a right one is still accepted), or the request rate of the address |
| 503 | `service unavailable` |
| 404 | `not found` (YOW is off) |

Refusals are `{"error":"…"}`.

### `GET /api/v1/bridge/socket`

A WebSocket with the headers `Authorization: Bearer <credential>` and `X-YOW-Bridge-Run: <id of this process>`. Without an upgrade the api answers 426.

| Status | Meaning |
| --- | --- |
| 400 | `invalid run id` |
| 401 | `unauthorized`: unknown, expired or revoked credential, or the person may no longer have a bridge |
| 404 | YOW is off |
| 409 | `Bridge already connected`: another run holds the bridge |
| 429 | `Too many attempts; try again later` (wrong credentials only, as for the exchange), or the request rate of the address |
| 503 | `Too many bridge connections` or `service unavailable` |

| Close code | Meaning |
| --- | --- |
| 1001 | the server is stopping |
| 1002 | unsupported protocol or version |
| 1003 | a message that is not JSON |
| 1008 | the pairing was revoked |
| 1013 | too many messages (over 100 a second, burst 400) |
| 4000 | no ping for 45 seconds, or replaced by a reconnect of the same run |

One server process serves at most 32 bridge sockets (4 kept for administrators), 2 for one pairing and 4 for one person. Each address has a request rate limit (429, `Retry-After`).

### `GET /api/v1/bridge/sleep/account-key`

The read-only route of the local scale diagnostic (`dexafix-scale-diag settings`) for an already-registered Sleep mat. With its bridge pairing's credential, the diagnostic asks for the stored account key of the mat whose `0x0128` challenge named `mac` (12 hex digits), signing in to the mat with it without another user-supplied key. The route changes no credential, enrolment or registration.

- The credential must belong to a person who is an administrator or an active owner of the pairing's household, as for `/bridge/*`. A mat of another household, an unknown MAC, a pending mat and an invalid stored key answer 404.
- The answer is `{"mac":"<12 upper-case hex>","secret":"<32 printable ASCII>"}`. It is private: the response has `Cache-Control: no-store`, and the key is never written to the logs. The same key already reaches the bridge in the server-only `sleep.sign_in` command.
- A wrong credential answers 401 as on the socket (counted per address). A missing or invalid MAC answers 400, a pairing no longer allowed 403, and storage trouble 503.

### `firmware.generate` and its errors {#yow-dexafix-door}

`firmware.generate` is never sent to the bridge: the bridge makes no image. The server answers it: `accepted`, `progress` with the stage (`Waiting for the server to download the stock firmware`, `Waiting for the server to patch the firmware`, `Sending the stored image to the bridge`), then the `result`. It sends the image with `artifact.begin`, `chunk` and `finish`. It waits at most 5 minutes for the image.

The model may also be `WSM02`, a Sleep mat, for an owner of the household only (else 403). Its image goes to the bridge with `sleep.artifact.begin`, which takes no `model`, instead of `artifact.begin`; the chunks and the finish are the same. `device.disconnect` or `sleep.disconnect` ends the wait.

| Error code | Meaning | Retryable |
| --- | --- | --- |
| `FIRMWARE_UNAVAILABLE` | no pinned image for the model | no |
| `FIRMWARE_NOT_READY` | the stock or patched image is not there | yes |
| `FIRMWARE_SEND_FAILED` | the image did not reach the bridge | yes |
| `BRIDGE_DISCONNECTED` | the bridge went away meanwhile | yes |
| `CANCELLED` | the person cancelled | yes |

### Envelopes

```json
{"protocol":"yow.bridge","version":1,"kind":"command","id":"<id>","operationId":"<id>",
 "name":"device.probe","parameters":{},"deviceId":"<id>","connectionGeneration":1,"replyTo":"<ui id>"}
```

A message is at most 64 KiB and 12 levels deep. Ids are 1 to 80 of `a-z A-Z 0-9 _ -`.

The bridge sends `ping` every 10 seconds and gets `pong`. Its other kinds are `hello`, `snapshot`, `accepted`, `candidate`, `progress`, `result` and `error` (`{code,message,retryable}`). An unknown kind is dropped.

What a browser gets is filtered by an allow-list: a member the list does not name is dropped, an error message is cut at 240 characters, and `session_secret` never passes. `device.reveal_secret` answers only `{"available":true}`.

### Commands {#yow-commands}

| Command | Parameters (a `?` marks an optional one) |
| --- | --- |
| `bridge.describe` | none |
| `device.scan.start` | `model`, `durationSeconds?` (1 to 60) |
| `device.scan.stop`, `device.connect`, `device.disconnect`, `device.probe` | none |
| `device.read_configuration`, `device.complete_setup`, `device.reveal_secret` | none |
| `device.enroll` | `approved` (must be `true`), `label?`, `timeZone?` |
| `device.set_server` | `host`, `transport` (`http` or `https`) |
| `device.connect_wifi` | `ssid`, `password` |
| `device.set_time` | `utcSeconds`, `goff`, `dst`, `ngoff` |
| `firmware.generate` | `model` (a scale or `WSM02`), `recipe?` (`<stock version>/<id>`) |
| `firmware.inspect` | `artifactId` |
| `firmware.install` | `artifactId`, `sha256`, `confirmation` (`FLASH` or `FLASH UNKNOWN`) |
| `artifact.begin` | `model`, `size` (100 to 2 MiB), `sha256`, `filename` |
| `artifact.chunk` | `transferId`, `offset`, `dataBase64` |
| `artifact.finish` | `transferId` |
| `artifact.discard` | `artifactId?` |
| `artifact.read` | `artifactId`, `offset?` |
| `operation.get`, `operation.cancel` | `operationId` |

`model` is one of `WBS06`, `WBS03`, `WBS13`, `WBS04`, `WBS02`, `WBS05`, `WBS05S`. A test keeps this list equal to YOW's `contracts/bridge/v1/commands.json`.

### The set-up wizard

The wizard of the web interface sends these, in this order for a full set-up (`tools/yowcheck/driver.py` walks the same):

```text
bridge.describe
device.scan.start
device.connect
device.probe, device.read_configuration
firmware.generate, firmware.install (FLASH), device.probe
device.set_server
device.connect_wifi
device.set_time
device.enroll
device.complete_setup, device.disconnect
```

The server adds the scale itself from the bridge's `device.enroll` result. The browser never sees the secret.

### Enrolment record {#yow-record}

The record of `device.enroll`, or one pasted from YOW's tools, is at most 4 KB:

```json
{"format":"YOW-BLE-device-v1","model":"WBS13","name":"Body Smart","mac":"24:E4:2F:12:34:56",
 "session_secret":"0123456789abcdef","hardware_version":16777215,"bootloader_version":2,
 "firmware_version":103,"rescue_version":0,"captured_at":1766000000,
 "wifi_ssid":"Home","owner_host":"yow.example.com","owner_transport":"https"}
```

The format is `YOW-Classic-device-v1` for the WS-30 and WS-50. The model, format and advertised name must agree. The bootloader and firmware must be the ones reviewed for the model, and a BLE record needs hardware version 16777215. The capture time may be at most 5 minutes ahead. The host name is at most 48 bytes (59 on classic models), and a classic scale takes `http` only. The optional `probe_identifier` is ignored.

## Browser routes {#yow-browser-routes}

These are on the web listener and use the session cookie. A visitor who is not signed in is redirected. A `POST` from another origin is refused. They are the routes of the pages: scripts may use them with a session, but they are not a versioned API like [the JSON API](02-json-api.md).

### The bridge (owners and administrators)

The user must be an administrator or an owner of a household. The household is named in the query `?household=N` (0 or absent: none, administrators only), except for the invitation, which names it in the body.

| Method and path | Body | Reply |
| --- | --- | --- |
| `POST /bridge/invitations` | `{"household_id":1}` | the invitation |
| `POST /bridge/commands?household=1` | the envelope without `protocol` and `version` | 202 `{"accepted":true,"id":…,"operationId":…}` |
| `GET /bridge/status?household=1` | | `{connected, helperId?, householdId?, run?, lastPing?, expiresAt?, enabled, origin?, paired?}` |
| `POST /bridge/revoke?household=1` | none | `{"revoked":true}` |
| `GET /bridge/ui-socket?household=1` | WebSocket, `Origin` of this site | events |

Errors are `{"error":"…","code":"…"}`. The command body is at most 72 KiB.

On the socket the first message is `{"kind":"ready","clientId":…,"connected":…}`. A command must carry that `clientId` as `replyTo`, so a script needs the socket open. Other messages are `connection`, `operation` and the bridge's filtered events. A person has at most 4 panels for one household and 8 in all; one process serves 128 (16 kept for administrators).

A browser may send `device.set_time` with only `{"timeZone":"Europe/Berlin"}` (or none, for the person's own zone); the server fills in the numbers.

| Command refusal | Status |
| --- | --- |
| `Invalid bridge command` | 400 |
| `The bridge is disconnected`, `Reconnect the browser's bridge panel`, `Command ID was reused`, `The server is moving a firmware image; wait until it is done` | 409 |
| `Too many pending commands` (128), `Too many commands; slow down` (20 a second), `The bridge is not keeping up; try again` | 429 |

**Risky commands** (`firmware.install`, `device.set_server`, `device.enroll`, `device.reveal_secret` and every `artifact.*` command) and the invitation need a recent code from a person with two-step verification (403, code `step_up_required`). No password is sent.

**Owners who are not administrators** get 403 for `device.reveal_secret` and `artifact.*`, for `FLASH UNKNOWN`, for an image that is not one of the pinned patched ones, and for a `device.set_server` that is not the public origin.

### Admin pages

Administrators only, with a second-factor code when the account has two-step verification. These are HTML forms, not JSON.

| Route | Form fields |
| --- | --- |
| `GET /admin/scales`, `GET /admin/scales/setup` | |
| `POST /admin/scales/enroll` | `record`, `label`, `time_zone` |
| `POST /admin/scales/{id}` | `label`, `time_zone`, `enabled` |
| `POST /admin/scales/{id}/delete` | none |
| `POST /admin/scales/{id}/slots` | rows `slot_user`, `slot_id`, `slot_short`, `slot_screens`, `slot_body_type`, `slot_weight` |
| `POST /admin/scales/{id}/capture` | |
| `POST /admin/scales/{id}/household` | `household` |
| `POST /admin/scales/bridges/{helper}/revoke` | |
| `POST /admin/yow` | `yow_enabled`, `yow_host`, `yow_bind_address`, `yow_public_origin`, `yow_default_cert`, `yow_tls_cert`, `yow_tls_key`, `yow_clear_cert` |
| `GET /admin/firmware`, `GET /admin/firmware/{sha256}` (download) | |
| `POST /admin/firmware/settings` | `store`, `days` |
| `POST /admin/firmware/fetch` | `mode`, `model`, `url`, `scale` or `mac`, `secret`, `model_code`, `version`, `manufacturer` |
| `POST /admin/firmware/{sha256}/delete` | none |
| `POST /admin/firmware/patch` | `mode` (`one` or `all`), `model`, `recipe` |
| `POST /admin/firmware/{sha256}/verify` | none |

A `recipe` names one recipe of a model: `<stock version>/<id>` (for example `1651/yow100`). An empty `recipe` means the model's default, the recipe whose output is the pinned release. Each complete recipe starts from one stock image; a derived recipe (`base` set to `stock` or another recipe's id) builds on the stock image or on a complete recipe of the same folder. The page lists recipes grouped by model and stock image, with the default marked.

The settings and what they mean are in [the admin guide](../admin/12-yow-scales.md).

### Household and Scales pages

All under `/u/{id}`, which must be the signed-in user. What a person may do is decided by the api on every call.

| Routes | Who |
| --- | --- |
| `GET /households`, `POST /households` | anyone; creating depends on a setting |
| `GET /households/{hid}`, `POST …/answer`, `POST …/leave` | member or invited person |
| `POST /households/{hid}` (rename), `…/delete`, `…/members` | owner |
| `POST /households/{hid}/devices/{device}`, `…/delete`, `…/capture` | owner |
| `POST /households/{hid}/devices/{device}/assign/{item}`, `…/unassigned/{item}/delete` | owner |
| `GET`, `POST /households/{hid}/profiles…` (guest and child profiles) | owner |
| `GET /households/{hid}/setup` | owner: the wizard |
| `GET`, `POST /households/{hid}/import`, `POST …/import/confirm` | owner: a `YOW-backup-v1` file, at most 10 MiB |
| `GET /scales`, `POST /scale-notices/read`, `POST /scale-weighins/{item}` | own weigh-ins: claim or reject |
| `GET /scales/{scale}`, `POST …/move`, `…/assign/{item}`, `…/unassigned/{item}/delete`, `…/slots` | owner of the scale's household |
| `POST /scales/{scale}/readings/{item}/reject` | the person a reading was moved to |

Moving readings: 1 to 50 per request and 200 a day, with a recent code from a person with two-step verification. Owners see the last 90 days.
