# Withings Sleep mats (WSM02) {#wsm02-sleep-mats}

DexaFix takes sleep nights from a Withings Sleep Analyzer mat (model WSM02) that
runs patched firmware, as it takes weigh-ins from scales that run YOW firmware.
The mat sends its nights over HTTPS to a host name of your own.

**Still being built, and not tested on a real mat.** No mat has been set up or
has synced with DexaFix. The protocol follows the 6201 image research and
[OpenThings](https://github.com/nphil/openthings) (MIT), and is tested with a
simulated mat. Parts marked pending below do not exist yet. Nothing here is a
medical diagnosis.

## Current state {#wsm02-status}

| Part | State |
| --- | --- |
| Gateway and HTTP protocol ([`/once`, `/session`, `/maint`, `/v2/*`](#wsm02-flow)) | Built and tested with a simulated mat only |
| Login, sessions, failed-login limits, Host check and request limits | Built; SQLite tested, the PostgreSQL run is still owed |
| Storage in the body service, encrypted hour chunks and records | Built; SQLite tested, the PostgreSQL run is still owed |
| Firmware pins and server-built patched images | Built; the Firmware page has a **Sleep mats** card |
| Bridge Sleep commands, simulated mat and server enrolment | Built, with the [browser set-up](#wsm02-setup); tested with a simulated mat only |
| Sleep dashboard, night detail, shared-bed view, mat pages under Admin and the household, per-mat settings, diagnostics, sleeper mapping, unassigned nights | Built; tested with synthetic nights only, not tried on a real mat |
| Live UDP listener, decoder, arming and ephemeral forwarding | Server side built; **no live view page and no stored history** |
| Firmware updates over Wi-Fi (`/fw/<token>`, `syp.blc`, `syp.sha1`) | Built and wired (optional, off by default, selected pinned builds only); **not tried on a real mat** |
| OpenThings' behavioural extras (sleep-state push, commands, Wi-Fi change, key rotation, clips, calibration, ...) | Push state, commands, Wi-Fi offers and key rotation are stored and wired; clips and calibration are stored; **none verified on a real mat** |

The server side is served by `dexafix serve yow` (or by `dexafix serve`) as a
named site on the same gateway as YOW scales, behind the existing `yow_secret`
and mutual TLS role `yow`. It adds no process, container, secret or network. A
deployment with YOW tables registers the Sleep mat tables and the internal door
`/internal/v1/yow/wsm02/*`.

Docker-based checks are still owed: the store and body tests on PostgreSQL, a
Compose start, the proxy recipe and `tools/yowcheck`.

## Supported mats and firmware {#wsm02-firmware}

| Item | Value |
| --- | --- |
| Model | Sleep Analyzer (WSM02), model id 63, bootloader 6 |
| Stock image | 6201, 914,360 bytes, pinned size and SHA-256 |
| Patched builds | OpenThings' recipes (MIT), pinned; build 129 is the target (923,576 bytes), build 105 is the set-up build the wizard preselects |
| Firmware page | **Admin → Firmware → Sleep mats** shows the stock image and the two OpenThings builds and builds a missing one with the `yow-patch` worker; the stock image is listed under **Known firmware** and stored images can be downloaded or checked under **Images** |

The server builds the target build by itself once the stock image is stored, and
another pinned build only when you ask. The stock and patched pins live in the
server, not in the bridge.

OpenThings decided build **129** as the target on 2026-12-28. OpenThings reports
that 128 has run on a real mat, and 129 on none yet. OpenThings deliberately
sets factory-reset mats up over Bluetooth on build **105**, not on 116 or newer
whose Bluetooth Wi-Fi join is unproven. The set-up wizard therefore preselects
105 for a factory-reset mat; 129 remains the target and recommended OTA build,
and can be chosen deliberately under **Advanced**. Treat both as untested by
DexaFix.

Only a **factory-reset or new** mat can be set up. A mat still linked to a
Withings account answers the identity request with a `0x0128` challenge; DexaFix
does not support those mats yet (OpenThings can set one up with the user's
32-character `kl_secret` pasted in, which is not planned here). The stock
firmware redirect (Route A) and a WPPS/TLS Bluetooth transport are not planned
either.

## Protocol flow {#wsm02-flow}

The flow below was reverse engineered from the 6201 image analysis and
OpenThings. No hardware capture from a mat has been made by DexaFix yet.

1. **Reset.** Hold the pinhole about 5 seconds until the LED blinks. The mat then
   advertises in factory mode and returns its identity on `0x0101`.
2. **Bluetooth set-up (bridge).** Scan, connect and probe the Sleep candidate:
   WSM02, model 63, firmware 6201, bootloader 6. First install the patched image
   over Bluetooth OTA (`0x0401` start, chunks and `0x0402` acks, `0x0403` done).
   Then write the owner target (`0x0170`) with `wsm02_host` and `https`, join
   Wi-Fi, install a server-generated account secret (`0x0134`), complete set-up
   (`0x0113`), and request a restart (`0x0151`). The bridge waits 6 seconds for
   the mat to drop the Bluetooth link by itself; if it stays open, the bridge
   asks it to disconnect (`0x0110`) and closes the link.
   The [browser set-up](#wsm02-setup) runs these commands.
3. **Wi-Fi join checks the server.** From build 116 the mat saves the network
   only after it reached `/once` on the server it was given. The reverse proxy,
   its certificate and the gateway must work before a mat is set up.
4. **HTTP from the mat.** POST only. The routes are `/once` (`get`, `probe`),
   `/session` (`new`, `delete`), `/maint` (`action=store&source=1&type=1`
   summary JSON and `type=4` 19-column CSV), `/v2/measure` (`storewamhf`, model
   63), `/v2/activity` (`store`, `update`), `/v2/event` (`fire`),
   `/v2/association` and `/v2/device`. A binary `/maint` upload (type 9 and
   similar) is acknowledged and dropped.
5. **Login and replies.** The login hash is the SHA-256 hex digest of
   `<mac>:<secret>:<once>`, as on the scales; MD5 is not accepted. Replies are
   compact JSON with HTTP 200 even for a refusal: `{"status":0,...}`, or
   `{"status":2555}` to make the mat log in again. Every reply has an explicit
   `Content-Length` and `Connection: keep-alive`; unknown paths get a JSON status,
   never HTML.
6. **One person at a time per mat.** Each new person given the mat gets a new
   wire id that is never reused. An upload that arrives late still belongs to the
   person who slept there then. Sleeper ids are mapped to active members of the
   mat's household (accounts or guest/child profiles) over time ranges (see
   [The Admin page](09-the-admin-page.md#admin-sleep)).
7. **Uploads.** Minute rows arrive every few minutes. The CSV every few hours
   replaces those live minutes and carries fields the live rows lack
   (`still_awake`, `afib_proba`, `mcu_temp`, `mic_rms`, `hrrr_gain`). Summaries
   and activity are kept as records. Stage 15 means nobody on the mat; negative
   sentinels are kept as sent and shown as missing.

The server enrols a mat from the bridge's `DEXAFIX-WSM02-device-v1` record,
seals both secrets (the factory login secret and the account secret) in the main
store, and keeps the mat **pending** until its first verified login. A mat of
the same household set up again rotates its secrets; a MAC bound to another
household is refused without touching its secret. A removed mat's nights stay
with their owners.

## Setting up a mat in the browser {#wsm02-setup}

An owner adds a mat with **Add a device** (`/u/{id}/devices/add`), choosing **Sleep mat** and the
household. An administrator uses **Add a Sleep mat** on **Scales and mats**, or
`/admin/scales/setup?kind=sleep`, and chooses a household in the wizard: enrolment needs a household
the person owns, also for an administrator. The [set-up wizard](12-yow-scales.md#yow-setup) is the
one for scales, in a Sleep mat mode (`kind=sleep`), with no clock step. Under
**Advanced**, **Firmware recipe** preselects OpenThings build 105 for a
factory-reset mat; build 129, the target and recommended OTA build, stays
selectable there.

The bridge is paired and used differently from the mat's nightly traffic, so the two have
different prerequisites:

| For | What must be configured |
| --- | --- |
| Set-up through the bridge | **YOW scales** on with a **Default public origin** ([YOW scales card](12-yow-scales.md#yow-settings)), because the current bridge needs both to pair; a **Base URL** for the invitation ([the two addresses](12-yow-scales.md#yow-bridge-addresses)); **Accept Sleep mat traffic** with a **WSM02 hostname** ([below](#wsm02-hostname)); and a current DexaFix bridge, which supports Sleep mats |
| The mat's nightly traffic | **Accept Sleep mat traffic**, the **WSM02 hostname**, and the [reverse proxy](#wsm02-reverse-proxy). YOW scale traffic can be off |

The last step completes the mat and then waits about two minutes for its first
check-in (a verified login), which **Stop waiting** ends early. Only after a
check-in does the wizard say that set-up is complete. Otherwise it says that the
settings were saved on the mat and in DexaFix but that the mat has not checked in
yet; **Check again** waits once more and sends nothing to the mat. Check again is
lost when the page is reloaded: then look at **Last seen** in the list of Sleep
mats. The wait was tested with a simulated mat only.

The bridge's log tells what is stored on the mat itself, in lines that start with
**Stored on the mat** and name the stage: after the probe, the server address,
Wi-Fi and the account key. They show the server, the saved
Wi-Fi network, the firmware, bootloader and factory state. After set-up
completes, the bridge reconnects (for at most a minute), signs in with the
account key and reads them again, in lines that start with **After restart**.
These say whether the account key was accepted and whether the server and Wi-Fi
network persisted. A mat that cannot be reached then is reported as **NOT
verified**; set-up still counts as completed. The account key and user number
cannot be read back. This was tested with a simulated mat only.

**Pending setup** with **Last seen: never** means the server has registered the
mat but has not recorded a verified login. A saved Wi-Fi network does not
confirm login. If the mat does not check in, look for `POST /once` and
`POST /session` on the mat hostname in the reverse proxy's access log. If
neither arrives, check DNS and TLS from the mat's network. If `/session`
arrives, check the DexaFix audit log for a failed Sleep mat login: HTTP 200
alone does not mean login succeeded. Do not log or share request bodies; they
carry authentication material.

## Changing Wi-Fi or server later {#wsm02-change}

On a Sleep mat's page (owner or administrator) choose **Change Wi-Fi or server** and use the pairing
of the mat's household. The wizard keeps the mat's registration, sleepers and readings. Keep the
mat powered near the bridge: a registered mat answers Bluetooth with a sign-in challenge, and the
server gives the bridge the stored account key for this one action. The household check and any
second-factor code apply as for set-up. Save a Wi-Fi network, a server address, or both; nothing
left unchanged is rewritten. The mat restarts and the bridge logs what it read back afterwards, as
during set-up. An owner may set only the configured Sleep mat hostname; an administrator may use
another hostname over HTTPS. The change code is a `change=<device id>` query on the set-up wizard.
Writing to an already set-up real mat has not been verified.

## Hostname and Admin settings {#wsm02-hostname}

The mat gets a DNS name of its own, such as `wsm02.example.com`, at most 48
ASCII characters, without a scheme, port or path. It must be a DNS name (not an
IP address), and it must differ from the YOW scales' host name and public
origin. The mat's owner target has the same 48-byte limit.

With the [Compose deployment](06-split-deployment.md#the-recommended-deployment-deploy),
put the name in the `.env` file next to the Compose file:

```bash
DEXAFIX_WSM02_TLS_NAMES=wsm02.example.com
```

`init` then issues a certificate for that name from this deployment's CA to
`./secrets/proxy/wsm02/fullchain.pem` and `privkey.pem`, next to the `web` and
`yow` copies. It renews it like the others; run `docker compose up -d` and
reload the proxy. For the model's own certificates instead (Ed25519 for firmware 6201 in
`devices/wsm02`, RSA 2048 for firmware 1531 in `devices/wsm02-rsa`), put
`DEXAFIX_DEVICE_TLS_NAMES=WSM02=wsm02.example.com` in the `.env`; see
[certificates for devices](05-reverse-proxy.md#device-certificates). See [The certificates in a reverse proxy](05-reverse-proxy.md#proxy-certificates).
Whether the patched mat accepts this CA-issued leaf has not been checked on a
real mat; OpenThings reports a self-signed P-256 certificate.

On the Admin page, **Integrations → Withings Sleep mats**:

| Setting | Default | Meaning |
| --- | --- | --- |
| **Accept Sleep mat traffic** (`wsm02_enabled`) | off | Accept mat requests. While off, requests on the mat's Host get a 404 JSON answer; they do not fall through to the scale handlers. Scale traffic can stay off. |
| **WSM02 hostname** (`wsm02_host`) | empty | The only `Host` the mat site answers (port and case ignored). Stored in lower case. It is the value the set-up writes into the mat's owner target. |
| **Live stream target** (`wsm02_live_target`) | empty | IPv4 address, with an optional port (default 8446), the mat is told to send live UDP frames to. Empty turns the live stream off. |
| **Offer firmware updates over Wi-Fi** (`wsm02_offer_updates`) | off | Master switch for firmware update offers in session replies. Off by default. |
| **Offer version X** (`wsm02_update_versions`) | empty | Selected pinned patched builds (129 target, 105 set-up build). Only selected, pinned, verified, stored builds are offered, to mats on an older build; an offer installs automatically on the next empty-bed check-in. |
| `wsm02_public_origin` | empty | URL prefix for `syp.blc`, no path, same host name as `wsm02_host`; empty uses `https://` plus the host. |

The gateway pulls its settings from the api every 30 seconds, so a change takes
effect within that time. Saving the scale settings refuses a scale host or
public origin that clashes with the mat's host name. A request on the mat's
Host is not served by the scale site, and a mat host set while traffic is off
stays reserved for mats.

Set **Trusted proxies** under **Network and retention** to the proxy's address or
range, so mat logins are counted against the mat's address and the gateway does
not hold the proxy to the per-address connection limit. List only ranges that
nothing but your proxies can send from.

## Reverse proxy and TLS {#wsm02-reverse-proxy}

The mat is a TLS 1.3 client. OpenThings reports that it uses X25519 and
`TLS_CHACHA20_POLY1305_SHA256`, but this has not been checked on a real mat by
DexaFix. The gateway's own `--yow-tls-listen` is the scale profile (TLS 1.2,
ECDSA P-256); there is no WSM02 certificate or TLS profile for it yet. Terminate
TLS 1.3 at a reverse proxy and forward plain HTTP/1.1 to `--yow-listen` (port
8090 in Compose), preserving the `Host` header. The recipes and what the proxy
must keep (keep-alive, `Content-Length`, chunked CSV upload, no redirects) are
in [Withings Sleep mats](05-reverse-proxy.md#wsm02-proxy) on the reverse proxy
page.

## Live UDP stream {#wsm02-live}

The live stream is optional and separate from the nightly sync. Start the
gateway with `--yow-live-listen :8446` (`DEXAFIX_YOW_LIVE_LISTEN`) to bind the
UDP listener. The shipped Compose `yow` service does not set this variable and
does not publish a UDP port; add it in a `docker-compose.override.yaml` if you
need it.

**UDP does not pass an HTTP reverse proxy.** The mat must reach the gateway host
directly on UDP: publish `8446:8446/udp` or forward it at the firewall. The mat
is told an IPv4 address and port (never a host name): set **Live stream target**
(`wsm02_live_target`) on the Admin page to that address (for example
`192.0.2.10:8446`). An empty or invalid value keeps the live stream off.

When a TLS `/session new` reply carries the live key, target and `X-Yow-Cmd:
live`, or a later TLS reply carries the live command, the gateway remembers an
ephemeral key for that mat and forwards authenticated frames to the api over the
internal door. The mat sends 64-byte frames about 5 times a second; without UDP
`START` control packets the stream ends after 15 seconds, so the gateway keeps
it alive with control packets while the binding lasts (30 seconds). Frames are
accepted only when their SipHash tag under the live key matches, with sequence
and uptime replay checks and bounds on rate and size.

The Sleep dashboard shows a shared-bed card for a household with two mats. It shows only the viewer's own mats; another mat is not assumed occupied or empty without a mapping and consent, so there is no dual-mat fusion.

What is not built: no long-term
storage (the api publishes accepted frames to a bounded in-memory sink with 16
subscribers and drops when a consumer falls behind). The UDP frames themselves
are not encrypted, only authenticated with the SipHash tag; anyone who can
capture the UDP path can read the telemetry. OpenThings reports that a mat in
bed drops Wi-Fi after a sync unless a stream runs, so a control packet may not
reach it; that is not verified here.

A household owner of a Sleep mat or an administrator has a **Calibration**
page (`/u/{id}/households/{hid}/sleep/{device}/calibration` or
`/admin/sleep/{id}/calibration`, linked from the mat's page) that guides an empty-bed phase and a one-person
phase over the live stream, computes bounded presence thresholds and queues them
for the mat. The page is unavailable when Sleep mat support, traffic, the live
target, enrolment or firmware build 104 or newer is missing. The analysis is a
simple documented model (fixed exit ticks of 15, partner limits off) and is
**not verified on a real mat**; see
[the calibration workflow](../developer/38-wsm02-extras-protocol.md#wsm02-extras-calibration-workflow).

## Remote Wi-Fi, Bluetooth key and commands {#wsm02-remote}

A household owner of a mat or an administrator sees a **Remote Wi-Fi and
Bluetooth** section on the mat's page (the household's **Devices** tab, or
**Admin → Scales and mats**, then **Open**). It can:

- queue a new Wi-Fi network for a mat on build 119 or newer (SSID 1 to 32 bytes,
  password empty or 8 to 64 bytes), when the mat is active, enabled, has
  checked in over TLS and the bed was recently observed empty;
- queue a Bluetooth key rotation (build 114 or newer), which generates the key
  on the server and keeps the old key until the mat confirms it with a signed
  report;
- queue a `reboot` or `ble` check-in command (build 103 or newer) with the same
  empty-bed requirement.

The offer travels only on a TLS reply to a proven session, at most once every
five minutes per change, and is suppressed while another change or command is
waiting. The mat's signed report is accepted only over TLS and only for a proof
time that was sent; a moved Wi-Fi report makes the new network current, while
any other signed status rolls the pending change back to the old network. A
pending change that expires after two hours is recorded as unknown, keeping the
previous network or key. The status shown on the card is updated when the page
is opened or the mat next checks in. Owner changes need a recent second-factor
code when the account has one; the backend checks ownership and TLS state
again. The Wi-Fi password is sealed in the extras state and never shown in the
page, response or audit.

## Limits, encryption and privacy {#wsm02-limits}

Request limits, in the gateway and the backend:

- Bodies are at most 128 KiB, except `/maint` at 512 KiB; one upload carries at
  most 10,000 minutes and 200 records, and a record's raw JSON at most 64 KiB.
- The mat site allows 10 requests a second per address (burst 30), separate from
  the scale site. It shares the gateway's 256 connections, 8 per address (a
  trusted proxy is not held to that), 10 seconds for the head, 60 seconds for a
  whole request and 32 KiB of headers.
- Login codes live 120 seconds; one address holds at most 32, and the pool holds
  1024. A mat holds at most 8 sessions; a session lasts one hour and is bound to
  the address that asked for it. Failed logins use the same counters and limits
  as scales (10 failures per mat and address, 100 per mat, 30 per address).
- A user's Sleep page covers 1 to 30 days. A listing, claim or delete covers at
  most 31 days.

Encryption and privacy:

- The factory login secret and the account secret are stored sealed with the
  server key in the main store. The body service stores the minutes (in sealed
  hour chunks) and the summary and activity records sealed with the body key;
  `db rekey` and `db copy` cover them, and a user's export includes their sleep
  minutes and records.
- Sleep data is sensitive health data. A night's detail is visible only to the
  person it belongs to. A household owner sees only the metadata of unassigned
  nights (when and how many minutes, no health values) and the sleeper mappings;
  an administrator manages devices, sleeper mappings and assignment metadata,
  not another account's night detail.
- A sleeper mapping is the sleep-specific consent for that sleeper number and
  time range. Only an active member of the mat's household can be mapped;
  changing it closes the current mapping and starts the next sleeper number, and
  an older mapping is never rewritten.
- Unassigned nights are deleted after **Keep unassigned weigh-ins for (days)** on
  the Admin page (30 by default; `0` keeps them). Removing a mat keeps uploaded
  nights with their owners.
- Snoring clips are bedroom audio and can contain speech. A mat records and this
  server stores clips only after **Record snoring clips** is turned on for that
  mat (on the mat's page), its
  microphone setting is not muted, and an active sleeper mapping consents now.
  The mat is sent `clips_on` in that state and `clips_off` otherwise; a clip
  uploaded while recording is not opted in is acknowledged and dropped. A clip
  is stored encrypted in the body service as a playback WAV, kept for 7 days and
  visible only to the person whose sleeper mapping covers its start time. A clip
  outside every mapping is unassigned: an owner claims it with the same night
  range that claims unassigned nights (under the same consent check) or deletes
  it with the unassigned nights. Owners never see the audio of another member's
  clips or of unassigned clips.

**No medical diagnosis.** Everything on the Sleep pages is data the device
recorded. The sleep and recovery scores are DexaFix's own simple formulas from 0
to 100, not Withings' score and not tuned or validated on real nights. The stage
codes, ranges and timing assumptions are not verified on a mat (see
[WSM02 sleep analysis](../developer/39-wsm02-sleep-analysis.md)). Sleep data
stays out of the DEXA calibration and the Withings model.

## Firmware updates and pending extras {#wsm02-pending}

**Firmware updates over Wi-Fi are optional and off by default.** When
**Offer firmware updates over Wi-Fi** is on and a pinned build is selected, the
session reply can carry `syp.blc` and `syp.sha1`; the mat downloads `/fw/<token>`
with HEAD, GET and byte ranges and installs the update automatically on its
next empty-bed check-in. Offers are limited to three per stage, expire after
two hours, and retry after a partial transfer or bootloader rollback; no
background job installs anything. See
[Sleep mat update settings](09-the-admin-page.md#admin-wsm02-updates) and the
[wire contract](../developer/38-wsm02-extras-protocol.md#wsm02-extras-ota).
Bluetooth OTA remains available through the bridge setup flow.

OpenThings behaviour that is pinned in the recipes and now wired on the
server, but **not verified on a real mat**:

- sleep-state push (`/v2/event` types 74 to 77) stored as transitions and shown
  on the person's Sleep page to the current mapped sleeper;
- the command channel (`X-Yow-Cmd` for `reboot`, `ble` and `live`), Bluetooth
  key rotation (`X-Yow-Kl`, confirmed before use by the bridge account), and
  Wi-Fi change over the encrypted check-in (`X-Yow-Wifi`, trial, signed report
  and rollback);
- snoring clips (upload route, encrypted storage and retention; sound playback
  in the page is still being built);
- calibration and the calibrated partner rule (calibration page documented
  below; dual-mat fusion and shared-bed view are still pending);
- the remaining OpenThings builds (durable rollback, radio power save, refill,
  stay ending and the rest), with their hardware tests.

UDP Bluetooth wake (control operation 6 on the already known address) is still
pending; `ble` is queued on the next TLS check-in. Also pending: dedicated device actions to change
Wi-Fi or re-flash firmware over Bluetooth; per-mat sleep settings (microphone,
apnea, high-frequency sync, locale) as an admin form; a diagnostics summary; and
the full OpenThings-style sleep dashboard. History import from Withings is not
planned.

## Troubleshooting {#wsm02-troubleshooting}

For a read-only report from your own configured mat, run `dexafix-scale-diag settings` with a
current bridge pairing on the bridge computer. It asks the server for the challenged mat's account
key, signs in, and reports the BLE link and command metadata, identity, stored server and Wi-Fi,
and scan signal and security. `--account-key-file` reads an explicit 32-character key instead;
`--nearby-networks` adds nearby SSIDs, and `--json` or `--output` saves the full report. It changes
nothing. The key lookup uses the selected bridge pairing's household and accepts a **Pending** mat
as well as an active one; it never activates a mat. A `404` from the lookup means the server did not
find the mat in the selected pairing's household: check that this is the pairing's household and
that the device is enrolled for it. The mat does not report its current IP, DHCP lease, gateway,
DNS, TLS state, last sync error or boot log over this interface. See [the diagnostic notes](../research/firmware-analysis/wsm02/6201/11-bridge-research.md#check-what-set-up-stored).

For local boot, log and network-attempt diagnostics on a build 129 mat,
`dexafix-scale-diag serial` is an experimental opt-in UART mode. It needs
physical access and wiring (firmware-derived PTD2/PTD3/GND, 3.3V TTL only,
never 5V or RS-232; retail pinout and baud are not verified), an explicit
`--port` and `--confirm-uart`; it never opens a port automatically. Start it
before the mat boots to capture boot output. Passive capture is the default and
writes nothing; `--diagnose` waits for the local
`shell>` prompt, sends only read-only shell commands, sends `exit` (the shell
blocks startup and networking until exit), then captures passively after exit
for a bounded time. `--output` saves the raw bytes verbatim to a new
owner-only file (0600, never overwritten); raw output can contain identifiers
or secrets and is not redacted, and only a summary is printed. The shell and
its commands exist statically in build 129; this has not been tried on a real
mat. See [local serial diagnostic shell](../research/firmware-analysis/wsm02/6201/11-bridge-research.md#wsm02-serial-shell).



None of this has been tried on a real mat; check these first:

| Symptom | What to check |
| --- | --- |
| Requests on the mat host get a 404 | **Accept Sleep mat traffic** is off, **WSM02 hostname** is empty or differs, or the gateway still has the old settings (it picks up a change within 30 seconds). |
| The mat cannot join Wi-Fi or reach `/once` | Build 116 and newer check the server during the Wi-Fi join: the proxy, its TLS 1.3 handshake, the certificate and the Host forwarding must all work first. |
| A TLS handshake from the mat fails | The proxy must offer TLS 1.3; the exact accepted suites have not been checked on a real mat. |
| A `413` answer | The request body is over the cap (128 KiB, or 512 KiB on `/maint`); raise the proxy's body limit too. |
| No login from a factory-reset mat | Check that the mat is not still linked to Withings (it would answer `0x0128`), and that the mat has firmware that points at this host name. |
| No nights on the Sleep page | The mat must log in and upload; a sleeper mapping must cover the night for it to show under a person, otherwise it is an unassigned night on the mat's page. |
| No live data | Start the gateway with `--yow-live-listen`, publish UDP 8446 directly, set `wsm02_live_target` to an IPv4 address the mat can reach, and remember that there is no live view page yet. |
