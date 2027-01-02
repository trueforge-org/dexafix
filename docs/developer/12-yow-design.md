# YourOwnWeigh scales and bridge: design

Status: **implemented, not tested on real hardware**. This page is the design for supporting scales that run [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware. What is planned is built and the final test run has passed (see [Progress](#progress)).

## Current goals (2026-12-23)

These goals were added while the work was under way. **Where an older section below says otherwise, these apply.** Goals 7 to 11, and then 12 to 14, were added later the same day.

1. **Households.** A household, kept in its own table, is a group of users with one or more household owners and household members, who share one or more devices.
2. Every device can be bound to one household.
3. Every household owner can register their own devices with a bridge.
4. Several household owners can register devices with a bridge **at the same time**: each owner pairs their own bridge. YOW's Python bridge needs no change.
5. **Firmware through the server (optional).** Images can go through DexaFix and be kept for a time the administrator sets, where 0 keeps them indefinitely.
6. Administrators can download any stored image, and can try by hand to fetch firmware for new device types from Withings.
7. **One bridge per person and household.** A person who owns several households keeps a paired bridge for each.
8. **Unassigned weigh-ins can be deleted**, so that a guest's weigh-in does not wait until it expires.
9. **An importer for a YOW export**, so that people who already run YOW keep their history.
10. **Pounds and stone** as units, besides kilograms. Built as the [languages and units plan](19-languages-and-units-plan.md) says: values stay stored in kg, cm, °C and mg/dL and are converted only where a person reads or types them.
11. **Guest and child profiles** per household: people who cannot sign in but can be on a scale and have readings assigned to them.
12. **Follow the newer YOW.** The pin moved to `ae2e533867b6`, and Body+ and Body Cardio scales get the setup settings `imt`, `f` and `g`, without which a factory-reset scale measures weight only.
13. **The fat method (`fm`) is the body type.** It can be chosen for each person on a scale, is recorded for every imported reading (from Withings and from YOW), and sets the athlete mode of an imported reading.
14. **Parity with YOW is checked** against its commits and open pull requests; the findings are on the [feature parity page](17-yow-feature-parity.md#upstream-review-of-2026-12-23).
15. **The server patches stored firmware** with a Go port of YOW's patcher in a worker of its own, `yow-patch`, on buttons and by itself for YOW's releases ([plan](24-yow-server-patching-plan.md), section 24.7).
16. **DexaFix has a bridge program of its own**, `dexafix-bridge`, next to YOW's, which keeps working unchanged (added on 2026-12-24, section 25). With it the firmware store is **on by default**.
17. **No password again after sign-in** (2026-12-27). No scale, bridge, firmware, household, profile, import or move action asks for the password, or for a recent sign-in. A recent second-factor code is still asked from an account that has two-step verification. Only the account-security actions (password, e-mail, two-step verification, passkeys, access tokens, provider links) still ask. It replaces the password step-up in sections 6.5, 21.3 and 24.
18. **Only DexaFix's own bridge** (2026-12-28). Support for YOW's Python bridge is removed; `dexafix-bridge` is the only setup bridge. Gone with it: the bridge routes on the YOW gateway (`/api/bridge/exchange`, `/api/bridge/socket`, and the api's `/internal/v1/yow/bridge/*`) and the gateway's WebSocket upgrade; the `kind` of a bridge (`yow` or `dexafix`; migration `00007` deletes YOW's pairings and invitations and drops the column); and the path where a bridge builds firmware and the server reads it back (`artifact.read`). The server always downloads, patches, stores and sends the firmware: the `yow_firmware_store` switch is removed and its retention setting (`yow_firmware_days`) stays. Every invitation carries `"type":"dexafix"` and the Base URL. The `yow.bridge` v1 messages, the `bridge/` program and its door `/api/v1/bridge/*` are unchanged.
19. **Several firmware recipes per model and per stock firmware** (2026-12-29). Any number of recipes live at `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<release>.json` for YOW's own), each giving its own patched image. A recipe reference is `<stock version>/<id>`; one default per model, the one matching the pin. Administrators and household owners pick a recipe in the set-up wizard, default preselected; anything an image from a shipped recipe classifies as `known_release` may be installed with `FLASH`, including DexaFix recipes and non-default YOW releases; a recipe marked custom or candidate shows the warning. Uploaded own images still need `FLASH UNKNOWN` (administrators only). Automatic building on stock arrival still builds only the default; others are built when chosen or with **Patch** / **Patch all**.
20. **A host name per device type** (2026-12-30). An administrator sets one host name per device model (for example `WBS13=wbs13.example.com`, `WBS08=wbs08.example.com`) on the Admin page. Each model's certificate, which `dexafix secrets init --device-name MODEL=HOST` makes in `secrets/devices/<model>/`, carries that model's name and follows the model's own specifications in `pkg/withings/model/certificates.go`: the compact Ed25519 CA of the scales, RSA for the older firmware of the WBS04 (1751) and the Sleep mat (1531), the deployment's CA for WSD01 and SCT01, and the pinned `xmpp.withings.net` certificate for WBP01, WBP02 and the clock's XMPP entry. A reverse proxy (nginx, Nginx Proxy Manager, Caddy, Traefik) presents these certificates and forwards plain HTTP to the gateway; DexaFix's own HTTPS listener keeps one certificate. A model without a host of its own uses the default host (`yow_host`, named by `--yow-name`), as does WS-30 and WS-50 (plain HTTP only). The gateway accepts the default host and every device host in the `Host` header. A host name is an address, not an identity: the scale is still recognised by its MAC and secret, whoever the host names.
21. **The Body Scan (WBS08) is set up from the bridge, and an administrator can upload firmware** (2026-12-31). The WBS08 profile is no longer detection-only: the bridge probes it, reports it supported and installs one of its two DexaFix recipes. `3201/df1` clears the stock server-certificate verifier and reports 3201; `3201/df2` also adds the owner-host WPP command, the host-builder and URL-scheme hooks, expands the application by 4096 bytes and reports 3202. With df2 the wizard sets the server like the other models (HTTP or HTTPS, host name up to 48 bytes); stock and df1 have no server-address command and rely on DNS/name redirection. The wizard preselects df2 (the newest version) and shows both recipes. The Firmware page lists models that have a recipe but no pin (the WBS08) so their lookup settings can be saved, and has an **Upload firmware** form (scale, stock version, file) that stores a stock image with origin `upload`, verified `none`. None of this is verified on real hardware.

22. **Model-specific scale configuration in the web interface.** Household owners and administrators choose and order named screens on supported scales and manage their available settings. The Body Scan (WBS08) also shows the features DexaFix will send, including those derived from screen choices. The member's My devices page shows their own configuration without edit controls. The web interface reports the saved configuration, not confirmation from the scale. Do not infer settings for one model from a different model's menu.

Decisions that go with them:

- **Who may create a household** is an administrator setting: administrators only by default, or any user.
- **Risky owner actions** (pairing a bridge, flashing, setting the server, enrolling) need the second factor if the account has one (changed by goal 17: no password again). Two-factor sign-in is not required.
- **What is stored:** both the stock and the patched images. A worker downloads the stock image from Withings with the address and hash pinned by YOW's recipe. The patched image is read from the bridge (`artifact.read`) and can be sent back to a bridge (`artifact.begin`, `chunk`, `finish`; at most 2 MiB, and only for models that have a recipe). The server can also build the patched image itself, in the `yow-patch` worker (goal 15). The backend still makes no outgoing connection.

What this replaces:

| Older design | Now |
| --- | --- |
| YOW's bridge supported next to ours (sections 7, 22, 24.7) | only `dexafix-bridge` (goal 18); `/api/bridge/*`, the kind of a bridge and the server's read-back of a bridge's image are gone |
| Owners and members per device (section 6.5) | owners and members per household; devices are bound to a household |
| Only an administrator registers scales (sections 7 and 11) | household owners register their own devices too |
| One bridge paired at a time (section 7) | one bridge per person and household, several at once |
| Firmware is never stored by the server; `yow-firmware` not built (sections 9 and 17) | an optional firmware store with its own workers |

The detailed design of households and the firmware store is [section 24](#24-households-and-the-firmware-store).

## Progress

| Step | Contents | State |
| --- | --- | --- |
| 1 | the `yow` source and impedance measure types | done |
| 2 | stores, body attribution, device tables | done |
| 3 | scale protocol, `serve yow` gateway, enrolment, `tls-check` | done |
| 3b | device owners, members, moving readings | done, then reworked into households (section 24) |
| 4 | device pages | done, then reworked for households |
| 5 | the `yow-capture` worker and captured rosters | done |
| 6 | bridge protocol, broker, setup wizard | done; tried with the simulated bridge only |
| new | households, a bridge per owner and household, the household and admin pages | done |
| new | the firmware store, its page and the `yow-firmware` worker | done |
| new | deleting unassigned weigh-ins, and guest and child profiles (section 24.13) | done |
| new | the Withings protocol moved out of `pkg/yow` to `pkg/withings` (section 16) | done |
| new | one bridge per person and household (section 24.4) | done |
| new | import of a YOW backup into a household | done |
| new | pounds, stone and feet ([units plan](19-languages-and-units-plan.md), phase 1) | done |
| new | YOW `ae2e533867b6`, the setup settings `imt`, `f`, `g`, body type and fat method | done |
| new | CI job `yow`: DexaFix against YOW's own tools (section 14) | done |
| new | server-side patching: recipes, `pkg/yow/patch`, the `yow-patch` worker (goal 15) | done |
| new | several recipes per model and stock version at `pkg/recipes`, recipe choice in the set-up wizard (goal 19) | done |
| 7 | final documentation and reverse-proxy recipes | done |
| new | DexaFix's own bridge program, its door, and the firmware store on by default (section 25) | done; simulated scales only |
| new | Bluetooth Classic in the DexaFix bridge: WS-30, WS-50 and a Body on 551 ([plan](29-bridge-classic-plan.md)) | done; simulator and `tools/yowcheck` only, no radio tested |
| new | simpler household, device and Admin pages; one **Add a device** flow and a five-step wizard, also for Sleep mats ([UI structure plan](15-ui-structure-plan.md)) | done; simulators only |
| new | only DexaFix's bridge: YOW's Python bridge, its gateway routes, the bridge kind and the firmware store switch removed (goal 18) | done |
| new | Body Scan (WBS08) set-up from the bridge, WBS08 lookup settings, firmware upload by an administrator (goal 21) | done; simulator and tests only, no hardware |
| new | Body Scan (WBS08) BLE owner-host recipe `df2` (version 3202), WBS08 capabilities and wizard step updates | done; simulator and tests only, no hardware |
| final | one test run of everything: all test modes, 100 % coverage, the YOW tools, Compose, code and security review | done |

No real scale or Bluetooth hardware has been tested. Firmware image bytes currently pass through the message relay between the browser and the bridge, which differs from finding S7 in section 17.

## 1. Context

[YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (MIT, researched at `main`, last push 2026-12-15) patches the firmware of Withings scales. A patched scale syncs over Wi-Fi to a host the owner chooses instead of Withings. We want DexaFix to be that host, so that a scale uploads straight to us with no Withings account and no cloud round trip.

| Part | What it is | In scope |
| --- | --- | --- |
| Scale protocol | The Withings scale protocol (`/once`, `/session`, `/measure`, `/v2/*`) that the patched scale speaks to its host | **yes** |
| Python bridge | A Bluetooth helper (`bridge/`, contract `contracts/bridge/v1`). It flashes the firmware, reads the MAC and secret, and sets the host, Wi-Fi and clock. A web page drives it through a WebSocket broker. **It carries no readings** | **no** (removed, goal 18; our own `dexafix-bridge` takes its place) |
| GUI | Scale management, a bridge setup wizard, and weigh-ins for the user to claim | **yes** |
| Apple Health sync | `GET /api/users/{id}/health-sync/next` and `…/ack`, and the iOS Shortcut | **no** |
| YOW reader API | `GET /api/users`, `…/readings`, `…/weights` (Basic `reader:<password>`) | **no** (our `/api/v1` already covers it) |

### 1.1 YOW sources consulted

The wire formats were checked against YOW's own code, not guessed. The links are pinned to commit [`d5dcefd`](https://github.com/tomanthony/YourOwnWeigh/tree/d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5) (`main`, 2026-12-15). Short form below: **`YOW:<path>`** means `https://github.com/tomanthony/YourOwnWeigh/blob/d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5/<path>`. These research links stay at that commit; the code now follows the commit named in [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md) (`ae2e533867b6`).

**The table is a list of research references, not of derived code.** What Withings' protocol dictates, and our own designs, are not credited to YOW. Only what is copied from YOW or directly translated from its code is: each such Go symbol carries a `// yow:mirror` comment, [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md) lists the files, and `THIRD_PARTY_NOTICES` ships YOW's licence (section 16).

| Topic | YOW source | What it is the reference for |
| --- | --- | --- |
| Licence | `YOW:LICENSE`, `YOW:bridge/LICENSE` (MIT) | the notice for embedded schemas and vectors |
| Architecture | `YOW:docs/architecture.md`, `YOW:server/README.md`, `YOW:server/ts/README.md` | the split between scale, bridge and dashboard |
| Scale protocol, all endpoints | `YOW:server/ts/scale_api.ts`: `handleScaleRequest` (l.1239), `parameters` (l.116), `once` (l.180), `newSession` (l.495), `deleteSession` (l.712), `requireDeviceSession` (l.748), `fixture` (l.764), `event` (l.853), `parseGroups` (l.931), `invalidMeasure` (l.1020), `measure` (l.1043), `authenticationFailure` (l.472), `canonicalMac` (l.79), `sameHex` (l.94), `APPENDS_LOCAL_USERS` (l.47), `batteryLevel` (l.66) | sections 6.1–6.4 |
| Time-zone triplet `ctp` | `YOW:server/ts/scale_api.ts` `zoneTriplet` (l.241), `offsetAt` (l.227), `timeSettings` (l.270); `YOW:contracts/time/v1/README.md`, `YOW:contracts/time/v1/vectors.json` | `scaleproto.ZoneTriplet` and its test vectors |
| User list `sp.users` | `YOW:server/ts/scale_api.ts` `rosterEntries` (l.309), `roster` (l.431), `ageFromDOB` (l.286), `birthTime` (l.280); `YOW:server/ts/recognition.ts` `refreshRecognitionWeight`, `readingCandidateIds`; `YOW:server/migrations/0009_recognition_weight.sql`, `0012_wbs04_birth_date_roster.sql` | section 6.3 |
| Screens (`cs`, `/v2/screen`) | `YOW:server/ts/screens.ts` `screenIds`, `screenChoice`, `shownScreens`, `chosenScreens`; `YOW:server/ts/scale_api.ts` `screenChoices` (l.445); `YOW:server/migrations/0013_screen_order.sql` | the slot screen editor and the `/v2/screen` reply |
| Model registry | `YOW:server/ts/models.ts` `SCALE_MODELS` (l.46), `ScaleModel`, `SessionHash`, `scaleModel`, `isBodyPlus`; `YOW:bridge/src/yow_bridge/models/registry.py` | section 2, `devicemodel.Models` |
| MD5 for WS‑30 and WS‑50 | `YOW:server/ts/ws30_md5.ts` `ws30MD5` | the MD5 branch of the login |
| Measure types and units | `YOW:server/ts/metrics.ts` `METRICS`, `metricValue`, `validateMetricJson`, `namedMetrics` | section 4 (the reading identity is our own readable composite, section 18; YOW's `canonical` is not used) |
| Impedance and body composition | `YOW:firmware/wbs13/v1311/BODY_COMPOSITION.md`, `YOW:firmware/wbs13/v1311/body_composition.py`, `YOW:firmware/wbs13/v1311/verify_body_composition.py`, `YOW:firmware/wbs13/v1311/README.md` | section 4 (types 177/178/189/201–203/207) and `docs/developer/09-withings-api-notes.md` |
| Host and transport on the scale | `YOW:firmware/wbs13/v1311/OWNER_PROTOCOL.md`, `YOW:firmware/ws30/v921/Owner-Protocol.md`, `YOW:firmware/Hostname-DNS-limits.md` | section 2 (host limits, ports 80/443) |
| TLS limits | `YOW:docker/README.md`, `YOW:firmware/wbs13/v1311/patch_tls.py`, `YOW:firmware/wbs06/v1181/patch_tls_fragments.py` | the ECDSA P‑256 rule and the 4096-byte check |
| Scale-only listener | `YOW:server/ts/local.ts` `localListener(env, secure, allowedHosts, scaleOnly, trustProxy)` (l.98), `SCALE_PATHS` (l.23), `peerAddress` (l.84); `YOW:server/ts/proxy.ts` `isTrustedProxyPeer`, `forwardedScheme`; `YOW:server/ts/tests/local_listener.test.ts`, `trust_proxy.test.ts` | section 5: YOW itself runs a scale-only listener with a Host allow-list, which is our separate-port design |
| Copying settings from Withings | `YOW:server/ts/withings_capture.ts` `WITHINGS_ORIGIN`, `withingsPost`, `captureWithings`; `YOW:server/ts/withings_protocol.ts` `captureWithingsSession` (l.101), `lookupWithingsFirmware` (l.28); `YOW:contracts/withings/README.md`, `YOW:contracts/withings/ws30-baseline.sanitized.json` | the `yow-capture` worker (section 9) |
| Validating captured data and enrolment | `YOW:server/ts/app.ts` `parseDeviceRecord` (l.472), `parseCapture` (l.556), `validatedFixture` (l.400), `validatedRoster` (l.432), `importCaptureUsers` (l.628), `captureSettings` (l.716), `safeRoster` (l.387), `assertShortNameFree` (l.934) | sections 7.3 and 10 |
| WBS06 specifics | `YOW:docs/wbs06-v551.md`, `YOW:firmware/wbs06/v1181/README.md` | the 503 rule and replaying the captured replies |
| Bridge contract | `YOW:contracts/bridge/v1/README.md`, `YOW:contracts/bridge/v1/command.schema.json`, `YOW:contracts/bridge/v1/commands.json` | section 7 |
| Bridge broker (server side) | `YOW:server/ts/bridge.ts` `BRIDGE_PROTOCOL`, `bridgeHash`, `BRIDGE_LEASE_MS` (45 s), `bridgeRunId`, `BRIDGE_COMMANDS`, `class BridgeBroker` (routes at l.387–406); `YOW:server/ts/bridge_node.ts`; `YOW:server/cloudflare/bridge_do.ts` (a broker across instances, as a Durable Object) | sections 7.1, 7.2 and 7.4 |
| Bridge client | `YOW:bridge/README.md`, `YOW:bridge/src/yow_bridge/application.py`, `YOW:bridge/src/yow_bridge/models/protocol.py`, `YOW:bridge/src/yow_bridge/models/session.py`, `YOW:bridge/src/yow_bridge/simulation.py` (`--simulate`), `YOW:bridge/tests/test_pairing.py` | conformance; the simulator is our end-to-end test client |
| Firmware recipes (pinned hashes) | `YOW:bridge/src/yow_bridge/firmware/recipes/WBS02.json` … `WBS13.json`, `YOW:bridge/src/yow_bridge/firmware/__init__.py`, `YOW:firmware/README.md` | the `yow-firmware` and `yow-patch` workers (section 9) |
| Dashboard pages | `YOW:server/ts/ui.ts`, `YOW:server/ts/integrated_ui.ts`, `YOW:server/static/firmware.js`, `YOW:server/static/app.js`, `YOW:docs/screenshot.png` | the flow and wording of our pages (section 11), rewritten in our style |
| Server tests to port as Go cases | `YOW:server/ts/tests/scale_security.test.ts`, `ws30.test.ts`, `ws50_roster.test.ts`, `time_roster.test.ts`, `single_scale.test.ts`, `scale_user_names.test.ts`, `wbs04_screens.test.ts`, `model_enrollment.test.ts`, `integrated_setup.test.ts`, `withings_protocol.test.ts`, `ws30_withings_import.test.ts`, `bridge.test.ts`, `bridge_hibernation.test.ts`, `wifi_provisioning.test.ts`, `metrics.test.ts`, `battery.test.ts` | section 14 |
| Conformance tools | `YOW:tools/check_worker_scale_api.py` (plays a scale session against a server), `YOW:tools/check_bridge_integration.mjs` (pairs `--simulate` against a server) | the manual run (section 14) |
| Left out | `YOW:connectors/Apple Health/*`, `YOW:server/migrations/0004_health_sync.sql`, `YOW:contracts/readings/v1/README.md`, `YOW:contracts/backup/v1/*` | — |
| Schema reference | `YOW:server/migrations/0002_scale_core.sql`, `0005_integrated_setup.sql`, `0008_measurement_groups.sql`, `0011_battery_level.sql` | section 10 (what YOW keeps per scale, user and reading) |

**To verify while implementing (not yet confirmed from YOW's code):**

- the contents of `ind` (`tmp`, `w`, `beta_ws`) per model, and the `bd` and `fm=131` details for WBS04;
- the units, signs and meaning of types 201–203 and 207, and of `position:6`;
- whether WS‑50 is in `APPENDS_LOCAL_USERS` (the file says `{WBS06, WBS04}`; `YOW:server/ts/tests/ws50_roster.test.ts` suggests WS‑50 also has a roster);
- the TLS versions, ciphers and curves the patched TLS accepts, per proxy recipe;
- the loopback hand-over of firmware to the bridge.

Decisions taken with the user:

- **Bridge.** Full bridge support.
- **Models.** All models: WBS13, WBS05, WBS05S, WBS04, WBS06, WS‑30 and WS‑50.
- **Impedance.** Stored and documented, but not yet used in any maths.
- **Source.** Readings use their **own source, `yow`**, and **inherit the Withings DEXA calibration**.
- **Workers.** The YOW parts that make outgoing calls are **separate worker providers**, so they can run in dedicated workers.
- **Ports.** The YOW endpoints are served **only on their own listeners (ports)**, never on our own, so they cannot overlap with our pages or `/api/v1`. A new **gateway process, `dexafix serve yow`**, accepts them. It has no database and no encryption key (it holds only the YOW TLS key that it pulls from the api), and its own `yow_secret` and mutual TLS certificate open only `/internal/v1/yow/*`. It forwards to the api process, which makes every decision. This was chosen in the security review (section 15). The single-process `serve` takes the same YOW listener flags.
- **Unassigned weigh-ins in the body service.** Weigh-ins the scale cannot attribute, and readings with an untrusted clock, live in the **body service**, under a token scoped to the scale, never in the main database (section 15).
- **Docs first.** This plan goes into the docs first, and is committed and pushed before any code.

## 2. Supported models

From `YOW:server/ts/models.ts` (`SCALE_MODELS`) and the per-model READMEs: `YOW:firmware/wbs13/v1311/README.md`, `wbs06/v1181/README.md`, `wbs05/v1651/README.md`, `wbs05s/v171/README.md`, `wbs04/v2231/README.md`, `ws30/v921/README.md` and `ws50/v1721/README.md`:

| Model | Stock firmware → YOW | Transport | Login hash | `/session` reply | User list | Must be copied from Withings first |
| --- | --- | --- | --- | --- | --- | --- |
| WBS13 Body Smart | 1311 → 103 | HTTP or HTTPS | SHA‑256 | `sessionid`, `syp`, `ctp`, `ind{stp,fm,ws}`, `sp` | users from our server | no (it would need its factory TLS client certificate) |
| WBS06 Body | 1181 → 127 | HTTP or HTTPS | SHA‑256 | full | Withings list plus local edits | **yes**: settings, screen and summary replies |
| WBS05 Body+ | 1651 → 100 | HTTP or HTTPS | SHA‑256 | full | users from our server | no |
| WBS05S Body+ | 171 → 100 | HTTP or HTTPS | SHA‑256 | full | users from our server | no |
| WBS04 Body Cardio | 2231 → 100–102 | HTTP or HTTPS | SHA‑256 | full, users carry `bd` | Withings list plus local edits | optional (the user list) |
| WBS03 / WS‑30 | 921 → 102 | **HTTP only** | **MD5** | `sessionid`, `syp`, plus `ctp` when a time zone is set | the list on the scale is kept unless `sp` is sent | no |
| WBS02 / WS‑50 | 1721 → 1023 | **HTTP only** | **MD5** | as WS‑30 | Withings list plus local edits | optional (the user list) |

**Limits of the scale itself:**

- **Host name.** It is a DNS name or dotted IPv4 address only: no scheme, port or path. At most 48 bytes, or 59 on WS‑30 and WS‑50 (`YOW:firmware/Hostname-DNS-limits.md`; Bluetooth command `0x170` in `YOW:firmware/wbs13/v1311/OWNER_PROTOCOL.md`).
- **Ports.** They are **fixed: 80 for HTTP, 443 for HTTPS.**
- **Certificates.** The patched TLS **does not verify the server certificate**. The handshake records must stay at or under 4096 bytes, so the certificate must be ECDSA P‑256 with a short chain (`YOW:docker/README.md`).
- **Firmware updates.** The firmware clears any update offered (`syp.blc`/`syp.sha1`), and we never send one.

**Detection only.** The DexaFix bridge also recognises the **WBS12 (Body Comp)** by its Body Comp identity on the shared WPP pair (service `00000000-0000-5749-5448-494e47530000`, characteristic `00000004-0000-5749-5448-494e47530000`, from [YOW issue #39](https://github.com/yourownweigh/YourOwnWeigh/issues/39)): probe reports its identity, but it stays unsupported until firmware exists for it and has no recipe.

The **WBS08 (Body Scan)** is supported: the server serves its protocol (section 6.6), the profile is not detection-only and the bridge probes it as supported with its own capabilities. It has two DexaFix recipes and no pin, so the Firmware page lists it for lookup settings and manual stock-image upload: [`WBS08/3201/df1`](../research/firmware-analysis/wbs08/3201/09-tls.md) clears only the server-certificate verifier and still reports 3201; [`WBS08/3201/df2`](31-stock-tls-verification.md) adds the owner-host command over Bluetooth, an expanded application and version 3202 (section 22). Stock and df1 both report 3201 and have no server-address command, so their setup uses DNS/name redirection; df2 reports 3202 and lets the wizard set the server over Bluetooth. The wizard preselects df2 and shows both recipes. Not tested on real hardware.

## 3. Architecture

```text
  network: yow-public                 network: public
scale ─HTTP:80/HTTPS:443─┐            browser (admin, user)
bridge ─wss──────────────┤                   │
                         v                   v
        yow gateway (serve yow)        web (serve web)
        no DB, no keys                 no DB, no keys
        yow_secret + mTLS              service_secret + mTLS
        → /internal/v1/yow/* only      → /internal/v1/* (not /yow/*)
                         │                   │
  network: yowlink (yow → api) and link (web → api) ─┴─┬─┘
                                   v
                  api (serve api): every decision, sealed device secrets,
                  sessions and one-time codes (DB or Valkey), the bridge relay
                     │ bodylink, signed token per user or per scale
                     v
                  body (serve body): YOW readings, measurements, unassigned weigh-ins (body key)
                     │ data
                     v
                  PostgreSQL (roles dexafix / dexafix_body)

  network: workerlink + egress
  worker-yow-capture  (worker_secret_yow-capture)  ──> https://scalews.withings.net only
  worker-yow-firmware (worker_secret_yow-firmware) ──> the Withings firmware hosts only
  network: workerlink only
  worker-yow-patch    (worker_secret_yow-patch)    ──> the api only
```

These rules (golden rules 2–6) hold for every part:

- **The gateway and the web process** decide nothing and have no database or keys.
- **The api process** makes no outgoing calls: copying settings from Withings and downloading firmware are worker jobs.
- **State shared across processes** (one-time codes, sessions, failure counters, bridge messages) is in the database or Valkey.
- **Secrets** (the device secret, bridge credentials and invitation tokens) are sealed or stored only as hashes, and never logged.

## 4. Source and calibration

| Item | Change |
| --- | --- |
| `pkg/models/models.go` | Add `SourceYOW = "yow"` and `func WithingsFamily(source string) bool`, true for `withings` and `yow` |
| `pkg/backend/body/withingsmodel.go:77` | `m.Source != withingsSource` becomes `!models.WithingsFamily(m.Source)`, so YOW readings feed the per-user Withings model (still fitted per user) |
| `pkg/backend/body/versions.go:42` | Same change, so the algorithm version and firmware guess use YOW readings too |
| `pkg/estimate/*` | **No change.** The estimates group readings by `Method` and athlete mode (`estimate.go:411`), not by source. YOW readings are saved with `Method: scale`, so they get the same DEXA calibration as Withings readings: the Kalman smoother, the Forbes prior, the covariates and the bone mass from scans. A test pins this: identical data saved under `withings` and under `yow` gives identical estimates |
| `pkg/backend/main` `refuseConnectedProviderName` | `yow` is a reserved source name in `POST /api/v1/users/{id}/scale-readings` **always**, whether or not the user has a slot (otherwise a user could post readings whose `ExternalID`s collide with real scale readings). It is a new branch, because `refuseConnectedProviderName` only knows worker providers today |

### Measure types

Added to `pkg/models/measuretypes.go`. The keys are new where marked; the other types already exist.

| Type | Key | Meaning | Unit sent | Models |
| --- | --- | --- | --- | --- |
| 1 | `weight_kg` | weight | −3 (g) | all |
| 5 | `fat_free_mass_kg` | fat-free mass | | all with impedance |
| 6 | `fat_ratio_pct` | fat % | | |
| 8 | `fat_mass_kg` | fat mass (may carry `position:6`) | −2 | |
| 11 | `heart_pulse_bpm` | heart rate (a separate group on the WBS13) | 0 | WBS13, WBS04, WS‑50 |
| 76 | `muscle_mass_kg` | muscle | | |
| 77 | `hydration_kg` | total body water | | |
| 88 | `bone_mass_kg` | bone | | |
| 91 | `pulse_wave_velocity_m_s` | pulse wave velocity | | WBS04 |
| 155 | `vascular_age` | vascular age (0 means none) | | WBS04 |
| 170 | `visceral_fat_index` | visceral fat | | |
| 226, 227 | `basal_metabolic_rate`, `metabolic_age` | BMR, metabolic age | | |
| **189** | `impedance_6k_ohm` (new; stored as-is, never hashed) | \|Z\| at 6.25 kHz, whole ohms | 0 | WBS13 |
| **177** | `impedance_50k_ohm` (new) | \|Z\| at 50 kHz | 0 | WBS13 |
| **178** | `impedance_250k_ohm` (new) | \|Z\| at 250 kHz | 0 | WBS13 |
| **201–203** | `phase_6k_mrad`, `phase_50k_mrad`, `phase_250k_mrad` (new) | measured phase, in milliradians | −3 | WBS13 |
| **207** | `bodycomp_status` (new) | status flags. With bits `0x11` set, the composition values are suppressed | — | WBS13 |
| other | `UnknownTypeKey` | stored as sent | | |

**Where the impedance goes.** All of it is stored in `Measurement.Values`, encrypted with the body key. Nothing in `pkg/estimate` reads it yet.

**Doc updates.** AGENTS.md ("The API never gives the impedance") and `docs/developer/09-withings-api-notes.md` are reworded: the cloud API never gives the impedance, but a WBS13 on YOW firmware does. Neither the meaning of `position:6` nor athlete mode is in the upload. For a Body+ or Body Cardio, a weigh-in with body composition of a known person records the fat method (`fm`) of their roster entry.

## 5. Listeners and routing

**The `serve yow` gateway.** This is a new process mode, `cmd/serve_yow.go`, with its code in a new package, `pkg/gateway`. Like `serve web`, it has no database and no encryption key. Its flags:

- `--backend-url`;
- `--yow-secret-file`;
- the mutual TLS client files `--backend-ca-file`, `--backend-client-cert-file`, `--backend-client-key-file` and `--backend-server-name`, as on `serve web` (`cmd/mtls.go`);
- `--health-listen`;
- the two listener flags below.

A boundary test (`go list -deps`, as for the frontend and the workers) keeps the backend, the store, database libraries, `pkg/frontend` and the workers out of `pkg/gateway`. It may import only `pkg/shared/...` (for example `edge`) and the gateway-layer and pure packages of `pkg/yow` and `pkg/withings` (section 16).

**Secrets.** `serve api` gets `--yow-secret-file`, and refuses to start if `yow_secret` equals the service secret, any worker secret or the body secret (the same check as today). `dexafix secrets init` (`cmd/secrets_init.go`) creates `yow_secret` and a mutual TLS client certificate for the gateway. They go only into a new volume, `secrets-yow`.

| Flag (on `serve yow` and the single-process `serve`) | Env | Default | Purpose |
| --- | --- | --- | --- |
| `--yow-listen` | `DEXAFIX_YOW_LISTEN` | empty (off) | plain HTTP YOW listener, e.g. `:8090`; mapped to port 80 on the YOW address |
| `--yow-tls-listen` | `DEXAFIX_YOW_TLS_LISTEN` | empty (off) | HTTPS YOW listener, e.g. `:8443`; mapped to port 443 |

These are flags because listen addresses must be known at boot (golden rule 5). Everything else is set in the admin page (section 10).

YOW does the same: `YOW:server/ts/local.ts` `localListener(..., scaleOnly)` (l.98–135) answers 404 to anything but `POST` on `SCALE_PATHS` (l.23), and 403 to a `Host` not in `allowedHosts`.

**Which routes are served where.** The YOW listener serves only the YOW routes. The main listeners and the api's public listener return **404** for all of them.

| Route | YOW listener (`serve yow`) | Main web listener | api public listener |
| --- | --- | --- | --- |
| `POST /once`, `/session`, `/measure`, `/v2/{screen,summary,weather,event,measure,feature}`, `/cgi-bin/{once,session,measure}` | ✔ (scale) | 404 | 404 |
| `POST /api/bridge/exchange`, `GET /api/bridge/socket` | ✔ (bridge) | 404 | 404 |
| `/admin/scales/...`, `/u/{id}/scales` | 404 | ✔ (browser) | — |
| everything else (`/api/v1`, pages, `/docs`) | 404 | ✔ | ✔ |

- **Mux:** `pkg/gateway`, with its own `http.Server`. In single-process `serve` mode it runs in the same process. Plain requests use the in-process transport (`pkg/shared/inproc`), which still applies the `yow_secret` guard. **The bridge socket cannot use it**, because the in-process response writer has no `Hijack`; in that mode the gateway calls the api's bridge handler directly (a function call with the same checks).
- **Limits:**
  - body cap 128 KiB (scale) and 4 KiB (the bridge exchange);
  - its own rate limiter per client address and its own connection cap, so a scale or bridge flood cannot starve the pages;
  - no HTTP/3.
- **Proxy headers.** The trusted-proxy and PROXY protocol settings apply as on the main listener (`pkg/shared/edge`).
- **No redirect.** HTTP is never redirected to HTTPS; WS‑30 and WS‑50 need plain HTTP.
- **Host header.** It is checked against the **Default host** setting (`yow_host`) when that is set; the host names of **Device host names** (`device_hosts`) are accepted too.
- **Certificate.** TLS uses the **YOW certificate** setting, an ECDSA P‑256 certificate and key kept separately from the main certificate. A certificate that would push a handshake record over 4096 bytes is refused when the setting is saved.

## 6. Scale protocol: wire format

This is Withings' scale protocol; `YOW:server/ts/scale_api.ts` is our main reference for it. Only functions that are a direct translation of YOW code carry a `// yow:mirror` comment (section 16). `pkg/withings/proto` is a pure package with no I/O. It handles parsing, validation, hashing, building replies and the `ctp` time-zone maths. The gateway and the backend use it. The frontend and the web process never import it.

### 6.1 Common rules

- **Requests** (`parameters`, l.116). Every call is a `POST` with an `application/x-www-form-urlencoded` body of at most 128 KiB. The query string is merged into the form, because the WBS13 adds `?appliver=1311&appname=WBS13&apppfm=device`.
- **Replies.** Success is `{"status":0,"body":…}` (or `{"status":0}`) with HTTP 200. Failure is `{"status":<code>,"error":"<text>"}` with the same HTTP status: 400, 403, 404, 413, 429 or 503.
- **Call order (WBS13).**
  1. `/once`
  2. `/session action=new`
  3. `/v2/event` (type 116)
  4. `/v2/summary`
  5. `/measure`
  6. `/v2/measure`
  7. `/v2/screen`
  8. `/v2/feature`
  9. `/session action=delete`
- **Lifetimes** (`once`, l.180; `authenticationFailure`, l.472).
  - One-time codes: 24 hex, 120 s, single use. **Issuing** is limited to 32 per client address per 120 s (IPv6 per /64), as in YOW. The pool of live codes is capped at **1024**, like YOW's newest 1024. A login compares against the live codes newest first and stops at the first match; when the pool is full, the oldest code of the busiest address is dropped first, so one address cannot lock the others out. Codes and sessions are **not bound to the client address**, as in YOW: one scale may reach us from several addresses (more than one egress address, a proxy). The setting `yow_bind_address` (default **off**) binds a code and a session to the address that received it, for a fixed network. Behind a reverse proxy the per-address issuing limit needs the real client address (trusted proxies or the PROXY protocol, section 5), otherwise all scales share one limit.
  - Sessions: 24 hex, 3600 s.
  - Failed logins: 10 in 5 minutes lock out that (MAC, client address) pair; the attempt is counted before it is checked. A much higher count for one MAC alone (100 in 5 minutes) locks that scale out of every address until the window passes. Failures of a locked pair, and of an address that already failed 30 times (any MAC), do not count for the MAC. Unknown MACs never lock a known scale.

### 6.2 Endpoints

Dispatch follows `handleScaleRequest` (`YOW:server/ts/scale_api.ts` l.1239). The canned `/v2/*` replies come from `fixture` (l.764) and `event` (l.853).

| Path | `action` | Request fields | Success reply |
| --- | --- | --- | --- |
| `/once`, `/cgi-bin/once` | `get` | — | `{"status":0,"body":{"once":"<24 hex>"}}` |
| `/once` | `probe` | — | `{"status":0}` (the scale checks reachability during Wi-Fi setup) |
| `/session`, `/cgi-bin/session` | `new` | `auth` (MAC), `hash`, `hashmethod=sha256` (SHA‑256 models only), `mfgid`, `currentfw`, `batterylvl`, `duration`, `wstarget`, `enrich`, `trademark`, `network`, `httpslink`, `trigger`, `withaccids`, `feature_mask`, `zreboot` | see 6.3 |
| `/session` | `delete` | `sessionid` | `{"status":0}` |
| `/measure`, `/cgi-bin/measure` | `batchstore` | `sessionid`, `macaddress`, `userid` (0–8 times), `devtype=1`, `category=1`, `attribstatus`, `measuregrps` (JSON, see 6.4) | `{"status":0}`; WS‑30 and WS‑50: `{"status":0,"body":[{"updatetime":<now>,"measuregrps":[]}]}` |
| `/v2/summary` | `getforscale` | `sessionid`, `userid` | `{"status":0,"body":[]}`; WBS06: the captured reply replayed |
| `/v2/screen` | `getbydeviceid` | `sessionid` | `{"status":0,"body":{"device":[],"user":[{"userid":<id>,"screens":[{"id":2,"src":1,"embid":2,"rk":1}]}]}}`; WBS06: captured |
| `/v2/screen` | `getcontentbydeviceid` (WBS13) | `sessionid` | `{"status":0,"body":{"user_screens":[]}}` |
| `/v2/weather` | `getforecast` | `sessionid` | `{"status":0,"body":{"series":[]}}`; WBS13 and WBS04: `{"status":0,"body":{}}` |
| `/v2/event` | `fire` | `sessionid`, `type`, `epoch`, `userid`, `data` (JSON of at most 16,000 bytes) | `{"status":0}`. The event is logged at debug level and not stored |
| `/v2/measure` | `getlastupdate`, `objects=devices` | `sessionid` | `{"status":0,"body":{"devices":[]}}` |
| `/v2/feature` | `getbydevice` | `sessionid` | `{"status":0,"body":{"device_features":[],"user_features":[]}}` |
| `/measure` | `store` (WBS08) | `sessionid`, `userid`, `meastime`, `devtype=1`, `category=1`, `attribstatus`, `measures` (JSON) | `{"status":0,"body":{"measuregrps":[{"grpid":<id>}]}}` (6.6) |
| `/v2/signal` | `store` (WBS08) | query fields plus a raw binary body (6.6) | `{"status":0}` |
| `/maint` and anything else | — | — | 404 |

### 6.3 Login (`/session action=new`)

Mirrors `newSession` (`YOW:server/ts/scale_api.ts` l.495–711), `canonicalMac` (l.79), `sameHex` (l.94) and `ws30MD5` (`YOW:server/ts/ws30_md5.ts`).

1. **Find the scale.** Normalise `auth`: strip `:` and `-`, then uppercase. Look up the scale in `yow_scales`. Disabled or unknown scales get 403 with the same text as a wrong hash, and a failed login makes the same database and Valkey calls for them (below).
2. **Check the hash.** `material = "<auth as sent>:<secret>:<once>"`. The hash function comes from the **model stored for that MAC**, never from the request:
   - SHA‑256 models: `hash` is 64 hex, and the form must carry `hashmethod=sha256`;
   - WS‑30 and WS‑50: `hash` is 32 hex MD5, and the form must not carry `hashmethod`.

   The hash is compared in constant time against the live one-time codes, newest first (at most 1024). The code that matches is used up. For an **unknown or disabled MAC** the server still computes the same number of hashes against a random dummy secret, and never accepts the result.

   **What a failed login costs** is the same for a known, an unknown and a disabled MAC: the scale and device reads (an unknown MAC reads device 0, which does not exist), the lockout reads and writes under the MAC's own keys (so a made-up MAC locks out no real scale), and the audit entry (`device=0` for an unknown MAC; one per client address, IPv6 per /64, per minute, whichever MAC it tried, so the entry kept may name no scale although a later try did). The price is that made-up MACs add rows: up to three keyed hashes per failed login (pair, MAC, address) instead of one, two once the address has failed 30 times. The request limit per address bounds the rate and the rows expire.

   **What is still unequal:** for a MAC that has a scale the api also opens its two sealed columns, and reading a row that exists (the scale, its device) costs the database slightly more than finding none; this is small against the network but not zero. So the timing is close, not proven identical. A MAC is not a secret (it is on the scale and on the LAN); what protects a scale is its secret.
3. **Refuse to start a session (503)** when:
   - a WBS04 has no captured settings;
   - a WBS06 has no captured settings ("WBS06 settings and display responses are required before its sync session can complete");
   - a WBS13, WBS05 or WBS05S has no users assigned, or none with a complete profile (below).
4. **Reply:**

```json
{"status":0,"body":{
  "sessionid":"<24 hex>",
  "syp":{"utc":1766000000},
  "ctp":{"goff":3600,"dst":1774746000,"ngoff":7200},
  "ind":{"stp":0,"fm":<feature_mask>,"ws":<beta_ws>,"tmp":<temp_code>,"w":<weight_code>},
  "sp":{"users":[{"id":17,"sn":"ALX","fn":"Alex","ht":1.80,"agt":40.2,"sx":0,"wt":73.0,
                   "fm":3,"cr":1765000000,"att":0,"cs":"2,1,3"}]}}}
```

**Incomplete profiles.** A person without a height, birth date, sex or weight is not sent (`RosterUser.Missing`): the scale would take `ht`, `agt`, `sx` or `wt` 0 as real values (`sx` 0 is male; a profile that says intersex is complete and is sent as 0), and the WBS13 notes say nothing about what it does with them. YOW has no such case, because its profile form requires all of them. A person of a captured roster is still sent, with the captured values where ours are missing. The household page, the scale's page and the admin page say who is left out and why (`Service.LeftOut`). A new person therefore needs one reading (added by hand or imported) or a typed reference weight before a scale knows them.

**How each part of the reply is built** (from `rosterEntries` l.309, `roster` l.431, `zoneTriplet` l.241 and `timeSettings` l.270):

| Field | Source |
| --- | --- |
| `syp.utc` | the server clock |
| `ctp.goff` / `ctp.dst` / `ctp.ngoff` | the scale's time zone (`shared_devices.time_zone`): the current UTC offset in seconds, the next DST change time and the offset after it. Checked against YOW's `contracts/time/v1/vectors.json`, copied with its MIT notice. Leave it out on WS‑30 when there is no time zone |
| `ind` | WBS13: `{stp,fm,ws}` only. WBS06 and WBS04: captured. Others: defaults from YOW. For `imt`, `f` and `g` see the next row |
| `imt`, `f`, `g` in `ind` | WBS04, WBS05 and WBS05S only: the captured values when the scale has a capture (none when it lacks one of the three), else `1`, `0`, `98067`. A factory reset clears them, and without them a Body+ stops measuring body composition (YOW issue 82) |
| `sp.users[].id` | `yow_slots.yow_user_id` (a stable number per slot) |
| `sn`, `fn`, `cs` | the slot's short name (1 to 3 letters or digits, as YOW's `SHORT` rule allows; not padded), the user's display name, the slot's screens |
| `ht`, `agt`, `sx` | the user's height, age from the birth date, sex (main store, opened in the backend) |
| `wt`, `cr` | the latest weight with a trusted time, and that time, **from the sealed `yow_slots.reference`** (no body-service call at login; sections 17 and 18), so the scale can recognise the person. `cr` is the measurement time, not the time the profile was edited, as in `YOW:server/ts/recognition.ts` `refreshRecognitionWeight` |
| `fm` | the fat method: 3, or 131 on WBS04; a chosen body type replaces the low seven bits (standard 3, athlete 4) on WBS04, WBS05 and WBS05S |
| `att`, `ft` | 0 and `[]`. `ptf` is never sent (a WBS06 rejects it) |
| `bd` | WBS04 only: the birth date in Unix seconds |

On WBS06, WBS04 and WS‑50, local slots are laid over the captured Withings list (`APPENDS_LOCAL_USERS`, l.47; `YOW:server/ts/tests/ws50_roster.test.ts`). A WS‑30 is never sent `sp`.

### 6.4 Readings (`/measure action=batchstore`)

Mirrors `parseGroups` (`YOW:server/ts/scale_api.ts` l.931), `invalidMeasure` (l.1020) and `measure` (l.1043–1238), plus `canonical`/`validateMetricJson` in `YOW:server/ts/metrics.ts`. The table layout YOW uses is `YOW:server/migrations/0008_measurement_groups.sql`.

```json
{"measuregrps":[
  {"meastime":1766000000,"algo":218300672,"measures":[
    {"type":1,"value":73250,"unit":-3},
    {"type":8,"value":1850,"unit":-2,"position":6},
    {"type":189,"value":500,"unit":0,"position":6}]},
  {"meastime":1766000000,"measures":[{"type":11,"value":72,"unit":0}]}]}
```

**Validation:**

- 1–32 groups, each with 1–32 measures;
- `unit` from −12 to 12, `value` a 32-bit integer, `type` from 1 to 65535, `position` optional;
- `meastime` checked as YOW does (`measure`, l.1146): between 946684800 (2000‑01‑01) and now + 1 day is **trusted**; anything else is **untrusted**. Untrusted groups are not rejected (the scale would resend them forever). They go to `unattributed_readings` marked `untrusted_time` for a user to look at, and are never used as the recognition weight;
- `category` must be 1, and `macaddress` must match the session's scale.

Anything else gets 400 and nothing is stored.

**Mapping each group:**

| Target | Field | Value |
| --- | --- | --- |
| `models.ScaleReading` (only when the group has type 1) | `Source` | `yow` |
| | `Method` | `scale` |
| | `ExternalID` | a **readable composite, not a hash**: `v1:<device id>:<meastime>:<kind>`. `<device id>` is our `shared_devices.id`, **not the MAC**: `external_id` is a plain column in the body database, and the MAC must stay inside the sealed `data`. `<kind>` is `w` for a group with a weight (type 1) and `m<types>` (the sorted measure types joined with `-`, e.g. `m11`) otherwise. Values are not part of it, so a resend with the same identity makes no duplicate, and a resend with corrected values updates the reading. At most 128 characters. See section 18 |
| | `MeasuredAt` | `meastime` |
| | weight and composition fields | from types 1, 5, 6, 8, 76, 77, 88 (`value×10^unit`) |
| | `Device` | `models.DeviceRef{ID: <MAC>, Model: <model name>}` |
| | `Meta` | `{algo}` of the weight |
| `models.Measurement` (every group) | `Values` | every type by key (6.4 table in section 4) |
| | `Meta` | per value `{algo, position}` |
| | `Raw` | the group as sent |
| | `Kind` | `models.MeasurementKind(values)` |
| `models.Device` (upserted once per session) | | `{Source: yow, ExternalID: MAC, Type: "scale", Model, Firmware}` |

**Who stood on the scale:**

- **Exactly one `userid`** that maps to an active slot: the readings go to that DexaFix user through `s.body.Reconcile(ctx, u, bodyapi.ReconcileRequest{Source: "yow", DeviceRef, Fetched, Measurements, Devices})`, the same path as `applyWithingsImport` in `pkg/backend/main/workerprovider_withings.go`. `plan()` in `pkg/backend/body/reconcile.go` applies unchanged: it fills empty days, updates readings that changed, and **skips new readings on any day that already has a reading from another source** (a manual or a Withings reading, not only a manual one). A group that `plan()` skips goes to the unattributed table with the reason `day_taken`, so it is never lost. An owner or the user can claim it, and the claim does not go through `plan()` (6.5).
- **No `userid`, several, or an unknown one:** the group goes to the **body service**'s `unattributed_readings`, under a token scoped to this scale, with a `unattributed_refs` row in the main store holding its candidate user ids (`readingCandidateIds` in `YOW:server/ts/recognition.ts`), for someone to claim.

The reply is sent only after the readings are stored.

### 6.5 Scale owners and members

Section 24 moved the roles from the scale to the **household** the scale is bound to; the table below is as built.

A scale is shared by a household, and the scale itself sometimes picks the wrong person. So a household has **owners**: users who can look after the readings taken on its scales for everyone in it. YOW has a similar household view: its readings page lets the admin assign readings between users (`YOW:server/ts/app.ts` `updateMemberships` l.777, `activeMembers` l.380; `YOW:server/ts/recognition.ts` `readingCandidateIds`). We make that a household role instead of admin-only.

| Role | Who sets it | Can |
| --- | --- | --- |
| **Admin** | — | manage every scale and household (Admin → Scales, Admin → Households), including setting and removing owners |
| **Owner** of household H | an admin, or another owner of H | see the members of H and **the readings taken on the scales of H** (not their other readings, estimates or DEXA scans); **move a reading taken on a scale from one member to another**; assign unassigned weigh-ins to any member; invite and remove members; edit slots (short name, screens); make another member an owner. **Cannot** see or touch readings from other sources, other households' scales, or users who are not members |
| **Member** of H | invited by an owner or admin, **accepted by the member** | see their own slots; claim or reject unassigned weigh-ins; leave H (the last owner cannot leave until another owner is set) |

**Rules, all checked in the api process** (golden rule 3):

- **Consent first.** A person is only an active member, with a slot, after they accept. The invitation says plainly that the owners can see and move readings taken on the household's scales. Pending members are not sent to a scale. An admin can add a member directly, for example for a household account managed by one person; this is audited and shown to the user.
- **Invitations.** An owner can withdraw a pending invitation by the username or address they type; the reply is the same whether or not there was one. Pending invitations of an owner who leaves, is removed, demoted or deleted are dropped. A declined user cannot be invited again for 30 days (same neutral reply). All owners are told of an acceptance. The 8-member limit is enforced by the store for accepted and administrator-added members alike.
- **What a move does.** It moves only readings with `Source: yow` and `Device.ExternalID` = the MAC of S. The reading and its `Measurement` group go together. Both the source and the target user must be **active members of S at the time of the move**.
- **How a move is done in the body service.** A new body store method, `MoveScaleReading`, runs in **one transaction** and **never goes through `plan()`**: `plan()` would drop the reading when the target already has a reading of another source that day, and `Reconcile` is several separate writes. The method re-seals the row for the target user (the sealing context contains the user id and the row uid), inserts it with the same `ExternalID` (a conflict means the target already has it, and the move is refused), records `moved_from`, deletes the original and bumps both users' `data_version`. `ClaimUnattributed` works the same way. The caller presents **two** signed tokens (source and target user), both **device-bound** (below). The body service checks `device_ref` in SQL, and the device in the opened data. Both users' estimate caches are invalidated.
- **A move that did not happen** (the target has the reading, or it is gone) is taken out of the audit log again and does not count against the daily limit; the members are checked before each reading of a batch. A failure without an answer keeps the record.
- **Lost pointers.** The owner page recreates the pointer of an unassigned weigh-in that has none, and assigning asks the body service, not the pointer. Both apply the 90-day window.
- **Step-up.** Moving a reading needs a recent second-factor code from an owner who has two-step verification.
- **Audit.** Every move, assignment, invite, acceptance, role change and removal is written to the audit log for the owner and both affected users. The affected user sees a notice on their Scales page ("Alex moved a reading of 18 Dec, 07:12 to you").
- **Undo.** The previous owner of a moved reading is stored with it (`moved_from`, in the body service), so an owner can move it back. The affected user can always **reject** a reading that was moved to them, which sends it back to the scale's unassigned list.
- **Recognition.** After a move, the reference weight `wt` of both users is recomputed for the next session, as in `refreshRecognitionWeight` (`YOW:server/ts/recognition.ts`).

### 6.6 Body Scan (WBS08): ECG results and signals, features, segmental values

WBS08 is served by the server and can be set up from the DexaFix bridge (goal 21). The wire facts below are traced statically in [17-ecg-signal-protocol.md](../research/firmware-analysis/wbs08/3201/17-ecg-signal-protocol.md) and have not been verified on real hardware. Full request rules are in [the protocol reference](13-yow-protocol.md#yow-ecg).

- **Weigh-in.** A group may carry up to 96 measures (32 on other models). The impedance and phase types 176, 177, 178, 189 and 200 to 203 are stored per body segment when a `position` is sent (`models.SegmentMeasureKey`): a named position gives a key that names it (`impedance_50k_left_arm_ohm`), an unnamed one appends `_p<n>`; no position keeps the whole-body key. Types 156, 157, 168, 169, 196 to 198 are named in `pkg/models/measuretypes.go`.
- **ECG result** (`/measure action=store`). Classes 130, heart rate 11 and intervals 135 to 138 only. The server stores the result in a new sealed table, `yow_ecg_results` (YOW migration `00009`), keyed on (device, claimed `userid` as sent, `meastime`): its database id is the `grpid` returned in `{"body":{"measuregrps":[{"grpid":<id>}]}}`, the shape the firmware reads. Attribution is decided once, the first time a tuple is accepted, is frozen in the row and never recomputed; a retry returns the same id, reaches the same person or unassigned group, and is idempotent. At most 64 results are kept per scale (oldest first out), a result counts one group against the daily quota once, and deleting a scale deletes its rows.
- **ECG signal** (`/v2/signal action=store`). The body is raw binary (never form-decoded) of at most 120000 bytes: 8-byte frames of four signed 16-bit little-endian samples. The metadata must be `signaltype=8`, `metaformat=0`, `metasize=2`, `metaresolution=16`, `metachannel=4`, `metafreq` 1 to 10000 (the device sends 500), and `metatotalsize` must match the body when sent. The recording becomes four `models.Series` rows (kind `ecg`, channel 1 to 4, raw integer counts, no unit, lead or diagnosis), attributed from the frozen result row and never from the current roster. The reply is `{"status":0}` after storage, because the firmware deletes its recording after the first attempt whatever the reply's HTTP status.
- **Features** (`/v2/feature`). For WBS08 the reply lists, per slot with a person, the active feature ids derived from their choices: 4 when screen 20 is on, 50 when the slot's pacemaker option is on, 67 when the body type is athlete, and 30 when screen 19 or 23 is on. This mapping is a best reading of the research, unverified on hardware.
- **Enrolment and capture.** WBS08 has no captured settings and needs none (local roster, like the WBS13). Its profile carries bootloader 12 and enrolment/owner firmware 3201 and 3202; it is not detection-only. Its capabilities report OTA known, Wi-Fi write, ssid-only read, complete-setup and set-time; stock 3201 and df1 3201 have no server-address command (`ServerRead`/`ServerWrite` false, host-name limit 0), while df2 3202 reports server read and write, HTTP and HTTPS transports and a 48-byte host-name limit. The bridge's WBS08 probe and capabilities are implemented from the static research and not tried on hardware.

What remains: no decoding, unit conversion, lead labelling or diagnosis of the signal; the Heart page shows each stored channel as its own recording. Real hardware has not been tried. The Cloud-with-Withings import of segmental impedance now uses the same segment keys (`pkg/workers/withings/map.go`), fixing a pre-existing collapse of segments onto one key.

## 7. Bridge contract (YOW `contracts/bridge/v1`)

Goal 18 removed YOW's bridge and its routes; the contract's messages and our door stay. Sections 7.1 to 7.5 describe it as first built.

Sources:

- the contract: `YOW:contracts/bridge/v1/README.md`, `command.schema.json` and `commands.json`;
- the server side: `YOW:server/ts/bridge.ts` (`BridgeBroker`, routes at l.387–406), `YOW:server/ts/bridge_node.ts`, and `YOW:server/cloudflare/bridge_do.ts` (the broker across instances);
- the client side: `YOW:bridge/src/yow_bridge/application.py` and `YOW:bridge/src/yow_bridge/models/protocol.py`;
- the tests: `YOW:server/ts/tests/bridge.test.ts`, `bridge_hibernation.test.ts` and `YOW:bridge/tests/test_pairing.py`.

### 7.1 Pairing

| Step | Who | Route (listener) | Request | Reply |
| --- | --- | --- | --- | --- |
| 1 | owner or admin in the browser | `POST /bridge/invitations` (main; cookie, second factor, CSRF) | `{household_id}` | `{"version":1,"server":"<YOW origin>","token":"<64 hex>","expiresAt":<unix>}`, valid 10 minutes, shown once with a copy button. The token is stored hashed |
| 2 | bridge | `POST /api/bridge/exchange` (YOW) | `{"token":"<64 hex>","attemptId":"<id>"}` | `{"credential":"<secret>","helperId":"<id>","expiresAt":<unix>}`, valid 7 days. The credential is stored hashed. The invitation is used up, and a second exchange gets 401 |
| 3 | bridge | `GET /api/bridge/socket` (YOW, WebSocket) | headers `Authorization: Bearer <credential>`, `X-YOW-Bridge-Run: <random per process>` | upgrade. **401** if the credential is expired or revoked; **409** if another run of the same bridge is still connected |
| — | owner or admin | `POST /bridge/revoke` (main) | — | one's own bridge is revoked and its socket closed; an admin ends any pairing from Admin → Scales |
| — | owner or admin | `GET /bridge/status` (main) | — | `{connected, helperId, run, lastPing, expiresAt}` of one's own bridge |

The bridge requires `wss` except on loopback, and refuses server URLs with a path or credentials. So `server` is the YOW origin (`https://yow.example:8443`) from the **YOW public origin** setting.

### 7.2 Messages

**Envelope** (from browser to bridge):

```json
{"protocol":"yow.bridge","version":1,"kind":"command","id":"<uuid>","operationId":"<uuid>",
 "name":"device.probe","parameters":{},"deviceId":"<id>","connectionGeneration":1,"replyTo":"<ui id>"}
```

**Events** (from bridge to browser): `hello`, `snapshot`, `accepted`, `candidate`, `progress`, `result`, and `error` `{code,message,retryable}`.

**Liveness:** the bridge sends `{"protocol":"yow.bridge","version":1,"kind":"ping"}` every 10 s and the server answers `pong`. A bridge silent for 45 s counts as gone (`BRIDGE_LEASE_MS` and `bridgeRunId` in `YOW:server/ts/bridge.ts`).

**Command names:** the allowed names are `BRIDGE_COMMANDS` in `YOW:server/ts/bridge.ts` (l.45), cross-checked against `YOW:contracts/bridge/v1/commands.json`.

**Commands.** These are checked against YOW's `command.schema.json`, embedded with its MIT notice.

| Command | Parameters | Used in wizard step |
| --- | --- | --- |
| `bridge.describe` | — | pair |
| `device.scan.start` / `device.scan.stop` | `{model, durationSeconds}` / — | scan |
| `device.connect` / `device.disconnect` | — | connect |
| `device.probe` | — | probe |
| `device.read_configuration` | — | probe |
| `firmware.generate` | `{model}` | firmware |
| `firmware.inspect` | `{artifactId}` | firmware |
| `firmware.install` | `{artifactId, sha256, confirmation:"FLASH"\|"FLASH UNKNOWN"}` | firmware (the user must type the confirmation) |
| `artifact.begin` / `chunk` / `finish` / `discard` / `read` | as in the schema | firmware (also used for images from `yow-firmware`) |
| `device.set_server` | `{host, transport:"http"\|"https"}` | server |
| `device.connect_wifi` | `{ssid, password}` | Wi-Fi (the password is never stored or logged) |
| `device.set_time` | `{utcSeconds, goff, dst, ngoff}` (computed by `scaleproto`) | time |
| `device.reveal_secret` | — | enroll |
| `device.enroll` | `{approved:true, label, timeZone}` | enroll |
| `device.complete_setup` | — | finish |
| `operation.get` / `operation.cancel` | — | any |

**Browser routes** (main listener, owner or admin, CSRF):

- `POST /bridge/commands` (body: an envelope without `protocol` and `version`, which the server adds) returns 202 with `{"accepted":true,"id":…,"operationId":…}`.
- `GET /bridge/ui-socket` is a WebSocket with cookie and Origin check. It streams the events.

### 7.3 Enrolment

In the wizard the api takes the record straight from the bridge's `device.enroll` result in the relay. The browser only confirms the label and time zone, and never sees the secret. The paste form below is the only way a browser sends a record. Checking it mirrors `parseDeviceRecord` (`YOW:server/ts/app.ts` l.472); see also `YOW:server/ts/tests/model_enrollment.test.ts`.

- **Route:** `POST /admin/scales/enroll` (main, admin, CSRF).
- **Form fields:** `record` (the enrolment record, at most 4 KB), `label` and `time_zone`.
- **Format:** `YOW-BLE-device-v1`, or `YOW-Classic-device-v1` for classic models.

```json
{"format":"YOW-BLE-device-v1","model":"WBS13","name":"Body Smart","mac":"…","session_secret":"<16 hex>",
 "hardware_version":16777215,"bootloader_version":2,"firmware_version":103,"rescue_version":0,
 "captured_at":1766000000,"wifi_ssid":"…","owner_host":"…","owner_transport":"https","probe_identifier":"…"}
```

The backend:

1. checks the record;
2. seals `session_secret`;
3. upserts `yow_scales` by MAC;
4. queues `yow.capture` when the model needs it (WBS06, WBS04); an owner or admin can ask for it on the other models without their own list (WS‑30, WS‑50).

The same form also takes a **pasted** record, for scales set up with YOW's own tools.

### 7.4 Relay across processes

- **Path of a socket.**
  - The bridge socket arrives at the **gateway** (`serve yow`). It is proxied with WebSocket upgrade to `/internal/v1/yow/bridge/socket` on an api instance, using `yow_secret` and mutual TLS.
  - A panel's UI socket arrives at **`serve web`** and is proxied to `/internal/v1/bridge/ui-socket`, using the service secret.
  - Neither secret opens the other socket.
- **Secrets stay out of the browser.** The api intercepts the events of `device.reveal_secret` and `device.enroll`, and enrols the scale itself from the bridge's own record (7.3). Before an event is relayed to the browser, `session_secret` is removed from it. The Wi-Fi password in `device.connect_wifi` goes from the browser to the bridge only, sealed in the relay row and deleted once delivered.
- **Relay.** Commands and events go through our generic `relay_messages` table (section 16.2), so the socket of the bridge and the socket of the browser can sit on different api replicas.
  - **Fast path.** When the bridge socket and the UI socket are on the same api instance (the normal case, and always in single-process mode), the messages go through memory and the table is used only for the sealed Wi-Fi password and as a fallback. This costs the database nothing.
  - **Across instances**, each instance polls only while one of its sockets is open: every 250 ms for the first 30 s after a message, then every 1 s, then every 5 s when idle. The query is on the index `(channel, id)` with `id > last_seen`, so it is an index probe.
  - The limits of sockets, panels and commands are in section 24.4; a message is at most 64 KiB.
  - With Valkey configured, a notify channel (`yow:bridge:<helperId>`) wakes it at once.
  - Rows older than 1 hour are deleted by maintenance.
- **Run lock.** Only one run per bridge is allowed: `yow_bridges.run_id`, with a lease renewed by the pings. A second run gets 409 while the lease is live.
- **Library.** WebSockets use `github.com/coder/websocket`, the one new dependency. A boundary test allows it only in `pkg/yow/bridge/backend`. The gateway and web proxy sockets with `httputil.ReverseProxy`, which needs no WebSocket library.

### 7.5 The broker as built

Where it differs from 7.1 to 7.4:

- **One bridge per person and household**, several at once (section 24.4). Each person who is an owner of a household, or an administrator, pairs their own for each household. A new exchange revokes that user's earlier pairing for that household only, a new invitation ends that user's earlier ones for it, and the relay has one channel per bridge, `yow-bridge:<helper_id>`. The api and the web process serve the routes under `/bridge/`, which the set-up wizard of the household and admin pages uses; all but the invitation name the household in the query (`?household=N`, 0 for none). Admin → Scales lists all pairings and can end them.
- **A changed or reset password ends the pairings** of that person, of both kinds of bridge and in every household, and their open invitations, as it ends their sessions. So does an administrator setting a password. Removing the second step does not. The request fails, and the password stays, when this cannot be done. An exchange that is under way at that very moment may still finish.
- **Wrong invitations and credentials** of an address (an IPv6 one by its /64), 10 in 10 minutes, are answered 429 from then on. The invitation or credential is looked at first, so a right one gets in from the same address: others may share it. Each attempt therefore costs a lookup, bounded by the rates in front of these routes; a token or credential has 256 bits and is not guessable at any rate.
- **Turning YOW off ends the pairings** at the next ping or panel recheck, like any other loss of the right.
- **The other owners are told** (24.6, H3) of a pairing, of an accepted `firmware.install` or `device.set_server` (the same one at most once in 10 minutes) and of an enrolment.
- **A bridge that reads slowly** has a queue of 32 messages and one writer; a full queue refuses the command (429), and a command already queued on that socket is not queued again.
- **4 of the 32 bridge sockets and 16 of the 128 panels** of an instance are kept for administrators. One person has at most 4 bridge sockets and 8 panels on an instance, over all households (section 24.4).
- **An owner's `device.set_server`** takes the transport of the public origin too, and an ASCII host only. The host is the name of the origin without its port: the scale uses 80 or 443, and YOW's bridge refuses a name with a port. So with an `https` origin, a model that only speaks `http` is set up by an administrator.
- **The rest of a transfer** (`artifact.chunk`, `finish`, `read`, `discard`) asks for the second factor's code, as its start does.
- **Uploading an image** (`artifact.begin`) asks for the second factor's code.
- **A repeated exchange** (same token and attempt) is recognised by the bridge row it made, for as long as the invitation lived. The invitation is used before the check for a connected bridge, so a 409 costs the invitation; YOW keeps it.
- **No Valkey notify** yet: across instances a message waits for the next poll (250 ms, 1 s or 5 s).
- **A command that reaches the bridge's instance over the relay** and cannot be sent there comes back as an `error` event with code `refused`, not as an HTTP status.
- **The audit log** has every command except `artifact.chunk` and `artifact.read`; the begin and the finish of a transfer are in it.
- **A panel's socket** is checked again every 30 s: it closes (1008) when the session ends, or the user is neither an administrator nor an owner of the panel's household.

## 8. Internal API (`/internal/v1`)

Since goal 18 the gateway serves scale routes only: the bridge is on the api's public listener (section 25), and `pkg/yow/bridge/api` holds only the worker contracts.

Each route follows the usual chain: a DTO and client method, then a guarded backend handler, then the caller, then a split test.

There are **two client packages, one per secret:**

- `pkg/withings/api` and `pkg/yow/bridge/api` are used by the gateway, with `yow_secret`, for the `/internal/v1/yow/*` routes only.
- `pkg/shared/apiclient` is used by `serve web`, with the service secret, for the admin and user routes.

The api process checks which secret was presented on every route. The service secret gets **401** (`CodeUnauthorized`, as a wrong secret gets today) on `/internal/v1/yow/*`, and `yow_secret` gets **401 on everything else**. The mutual TLS **roles are matched exactly at each door**: today `serviceAuth` only rejects the worker role and `workerAuth` only the web role, so a new `yow` role would slip through both. Each door becomes exact-match, `yow` is added to `GenerateRoles` and to `dexafix secrets mtls --link yow`, and a test presents each role at each door. The gateway's `X-Dexafix-*` headers (client address, TLS) are believed only after `yow_secret` checks out.

| Method and route | Caller | Request DTO | Response DTO | Guard |
| --- | --- | --- | --- | --- |
| `POST /internal/v1/yow/scale` | gateway | `ScaleCallRequest{Path, Query, Form []byte, ClientAddr, Host, TLS bool}` | `ScaleCallResponse{Status int, Body []byte, Close bool, Model string, UnsupportedReason string}` | `yow_secret`; the YOW scales setting is on |
| `POST /internal/v1/yow/unsupported-calls` | gateway's background observer | `UnsupportedCallsReport{Calls []{Detail []byte, SessionID, ClientAddr}}` | `{"ok":true}` | `yow_secret`; the observation setting is on |
| `POST /internal/v1/bridge/invitations` | set-up page | `{HouseholdID, Current}` | `{Invitation json}` | owner of that household, or admin; password and second factor |
| `POST /internal/v1/bridge/commands` | set-up page | `BridgeCommand{Name, Parameters, DeviceID, OperationID, ConnectionGeneration}` | `{ID}` | one's own bridge; section 24.3 |
| `GET /internal/v1/bridge/ui-socket` | set-up page (WebSocket proxy) | — | upgrade | owner or admin |
| `POST /internal/v1/bridge/revoke`, `GET …/status` | set-up page | — | `BridgeStatus` | one's own bridge |
| `GET /internal/v1/admin/yow/bridges`, `POST …/{helper}/revoke` | admin page | — | `AdminYOWBridges` | admin |
| `GET /internal/v1/admin/yow/scales` | admin page | — | `[]YOWScale{ID, MAC, Model, Label, Firmware, Transport, TimeZone, LastSeen, Capture{State, At, Error}, Enabled, Slots []YOWSlot}` | admin |
| `POST /internal/v1/admin/yow/scales/enroll` | admin page | `{Device json, Label, TimeZone}` | `YOWScale` | admin |
| `POST /internal/v1/admin/yow/scales/{id}` | admin page | `{Label, TimeZone, Enabled}` | `YOWScale` | admin |
| `DELETE /internal/v1/admin/yow/scales/{id}` | admin page | — | — | admin with step-up |
| `POST /internal/v1/admin/yow/scales/{id}/slots` | admin page | `[]YOWSlot{YOWUserID, UserID, ShortName, Screens}` (≤8) | `YOWScale` | admin |
| `POST /internal/v1/admin/yow/scales/{id}/capture` | admin page | — | — (queues `yow.capture`) | admin |
| `GET /internal/v1/admin/yow/unsupported-calls`, `POST …/settings`, `POST …/clear` | admin page | `{ObserveCalls, ObserveUnverified bool}` (settings only) | `YOWScaleUnsupportedCallsPage`, `AdminResult` | admin |
| `GET /internal/v1/users/{id}/devices` | user page | — | `{Slots []{Scale, ShortName, Owner bool, State}, Invites []{Scale, InvitedBy}, Unassigned []{ID, MeasuredAt, WeightKg, Scale}}` (only weigh-ins where the user is one of the candidates the scale named; **only an owner sees another person's weight**, and the api cannot filter by weight without reading the body) | own data |
| `POST /internal/v1/users/{id}/devices/unassigned/{uid}` | user page | `{Action: "claim"\|"reject"}` | — | own data, and a member of that scale. A claim moves the group in the body service to that user |
| `…/internal/v1/users/{id}/households…`, `…/internal/v1/admin/households…` | household and admin pages | section 24.9 | — | section 24.3 |
| `GET /internal/v1/users/{id}/devices/scales/{scale}` | owner page | — | `OwnerDeviceView{Scale, Members []{UserID, Name, ShortName, Owner, State}, Readings []{ID, UserID, MeasuredAt, WeightKg, FatRatioPct}, Unassigned []…}` (only readings **taken on this scale**, last 90 days, paged) | **owner of that scale** (section 6.5) |
| `POST /internal/v1/users/{id}/devices/scales/{scale}/move` | owner page | `{ReadingIDs, ToUserID}` (1 to 50) | — | owner; both users are active members; the reading was taken on this scale; step-up |
| `POST /internal/v1/users/{id}/devices/scales/{scale}/readings/{rid}/reject` | user page | — | — | own data; the reading was moved or assigned to them |
| `POST /internal/v1/users/{id}/devices/notices/read` | user page | `{IDs}` | — | own data |
| `POST /internal/v1/users/{id}/devices/scales/{scale}/unassigned/{uid}/assign` | owner page | `{ToUserID}` | — | owner; the target is an active member |
| `POST /internal/v1/users/{id}/devices/scales/{scale}/slots` | owner page | `{UserID, ShortName, Screens}` | `OwnerDeviceView` | owner; an active member of the household |

## 9. Workers

Each YOW part that calls out or parses firmware is its **own provider**, chosen with `serve worker --providers` (`cmd/worker.go:133`) and registered in `pkg/workers/builtin/builtin.go`. The capture descriptor lives in `pkg/backend/main/yow_capture_mount.go` (a firmware one would live beside it), in the same pattern as `pkg/backend/main/workerprovider_withings.go`. They are registered through the mount file `pkg/backend/main/yow_mount.go`. The job kinds and payloads are in the **contract packages** `pkg/withings/api` and `pkg/yow/bridge/api`, never in a worker package (the backend must not import workers; the boundary test in `pkg/yow` forbids `*/capture`, `*/firmware` and `*/gateway` in the backend's dependencies), built on the generic `pkg/shared/workerapi` types. `pkg/workers/builtin/yow_mount.go` adds these providers to the built-in list.

| Provider / kind | Package | Lease payload (to worker) | Result (to backend) | Talks to |
| --- | --- | --- | --- | --- |
| `yow-capture` / `yow.capture` (reference: `YOW:server/ts/withings_protocol.ts` `captureWithingsSession` l.101, which the worker's exchange translates; the checks of the result translate `parseCapture`, `validatedFixture` and `validatedRoster` of `YOW:server/ts/app.ts` l.400–600) | `pkg/withings/capture` | `{ScaleID, MAC, Secret, Model, CurrentFW (1181; 2231 for WBS04)}`, the secret only inside the lease | `{Ctp, Ind, Users json, Screen json, Summary json, CapturedAt}` | `https://scalews.withings.net`: `/once`, then `/session` (SHA‑256), then `v2/screen`, then `v2/summary`, with certificate verification |
| `yow-firmware` / `yow.firmware` | `pkg/yow/bridge/firmware` | the model and the mode `pinned`, `lookup` or `url` (section 24.7); the pins are in `pkg/yow/profile/firmware.go` | the image as base64 in the job result, which the api checks and writes to `yow_firmware` | the Withings firmware hosts |
| `yow-patch` / `yow.patch` (translates `apply` and `inspect` of `YOW:bridge/src/yow_bridge/firmware/__init__.py`) | `pkg/yow/patchworker` | `{Mode: patch or inspect, Model, Recipe, Stock or Image}` | `{Image}`, or `{Report}` of a check | nobody but the api |

**`yow-firmware` serves the optional firmware store** (section 24.7). With the store off, YOW's bridge downloads images itself with its own `firmware.generate`; the DexaFix bridge gets none (section 25).

**What the backend does with the result:** it checks `yow-capture` results and seals them into `yow_scales.captured`, and checks firmware results before it stores them. It never makes these calls itself.

**Deployment:** `deploy/` has the services `worker-yow-capture` (`--providers yow-capture`) `worker-yow-firmware` (`--providers yow-firmware`) and `worker-yow-patch` (`--providers yow-patch`, on `workerlink` only, no way out), in the `yow` profile like the gateway.

## 10. Store

**Two migration sets, each with its own version table.** This is the same pattern the body domain already uses (`goose.WithTableName(bodyMigrationTable)` in `pkg/store/sqlstore/bodystore.go:123`).

| Set | Folder | goose version table | Tables | Owner |
| --- | --- | --- | --- | --- |
| Main (ours) | `pkg/store/sqlstore/migrations/{sqlite,postgres}/00014_shared_devices.sql` | `goose_db_version` (existing) | `households`, `household_members`, `shared_devices`, `unattributed_refs`, `relay_messages`, `device_notices`, `device_moves` | our code |
| **YOW (its own)** | `pkg/withings/store/migrations/{sqlite,postgres}/00001_init.sql`, then `00002_…` as YOW changes | **`goose_yow_version`** | `yow_scales`, `yow_slots`, `yow_bridges`, `yow_bridge_invitations` (all prefixed `yow_`) | `pkg/withings/store` |
| Body (ours) | `pkg/store/sqlstore/migrations/body/{sqlite,postgres}/00005_device_attribution.sql` | `goose_body_version` (existing) | `body.unattributed_readings`, and the `device_ref` column and indexes | our code |

**Why YOW gets its own set:**

- A YOW upstream sync can add, change or drop YOW tables with its own numbered migration, without taking a number in our main sequence or touching our folder.
- `00001_init.sql` of the YOW set is frozen once released, the same rule as ours (golden rule 7).

**How the set is applied.** Our store gets a **generic** hook: `sqlstore.WithMigrationDomain(name, fs, versionTable)`. `Migrate`, `MigrateDown`, `MigrationStatus`, `HasPending` and `checkVersion` run every registered domain after the main one (and before the body, as today). `dexafix db status` and `dexafix db migrate` show each domain. The hook knows nothing about YOW. Only the mount files in `cmd` and `pkg/app` pass YOW's embedded FS to it.

**Constraints:**

- The YOW tables may reference our tables (`shared_devices.id`, `users.id`) with foreign keys. Our tables never reference YOW tables.
- Turning YOW off leaves its tables in place.
- `dexafix db migrate --down` on the YOW domain removes only YOW tables.

**Tests:**

- `TestMigrationParity` is extended to every domain, so the SQLite and PostgreSQL sets agree.
- Each domain's Up/Down round trip runs on both databases.

The tables are modelled on what YOW keeps: `YOW:server/migrations/0002_scale_core.sql` (scales, users and memberships), `0005_integrated_setup.sql` (the captured settings), `0009_recognition_weight.sql`, `0011_battery_level.sql`, `0012_wbs04_birth_date_roster.sql` and `0013_screen_order.sql`. Users, readings and sessions live in our own tables.

The tables are split the same way as the code (section 16).

- **Generic tables (ours)** describe households with their members and owners, the shared devices, and readings to attribute. They know nothing about YOW and can serve any future shared device.
- **`yow_*` tables** hold only YOW protocol state, keyed by the generic device id.

| Table | Owner | Column | Type | Notes |
| --- | --- | --- | --- | --- |
| `shared_devices` | ours | `id` | integer pk | |
| | | `kind` | text | `yow-scale` for now |
| | | `label`, `time_zone` | text | the time zone is IANA |
| | | `enabled` | bool | |
| | | `battery_level` | integer | last reported |
| | | `last_seen_at`, `created_at`, `updated_at` | timestamp | |
| `households`, `household_members` | ours | see section 24.2 | | the members and owners of the household a device is bound to |
| `unattributed_refs` | ours | `id` (= the body service's id), `device_id`, `measured_at`, `created_at` | | **no body data**: only the pointer, the device and the candidate user ids (`candidates`, sealed), so the api can tell whom to show it to. Expires under the retention setting |
| `yow_scales` | YOW | `device_id` | pk, foreign key to `shared_devices` | |
| | | `mac` | text unique | normalised (12 hex, uppercase) |
| | | `model` | text | `WBS13` … `WS50` |
| | | `secret` | text | **sealed** |
| | | `hardware_version`, `bootloader_version`, `firmware_version` | integer | |
| | | `owner_host`, `owner_transport` | text | as set on the scale |
| | | `captured` | text | **sealed** JSON `{ctp, ind, users, screen, summary}` |
| | | `captured_at`, `capture_state`, `capture_error` | | |
| `yow_slots` | YOW | `device_id`, `yow_user_id` | pk | `yow_user_id` is a stable number the scale echoes back; at most 8 per scale; a slot exists only for an **active** member of the household |
| | | `user_id` | the member's user id (a plain number) | |
| | | `short_name` | text | 1 to 3 letters or digits |
| | | `screens` | text | e.g. `2,1,3` |
| | | `body_type` | text | `standard`, `athlete` or empty (migration `00002_body_type`) |
| | | `fm_sent` | text | JSON list of `{fm, at}`, at most 16: which `fm` each session reply brought and when, to label a weigh-in with the one the scale had (migration `00002_body_type`) |
| | | `reference` | text | **sealed** (main key) JSON `{kg, at}`: the recognition weight `wt`/`cr` sent at login, kept here so a login needs **no body-service call**. It is a derived copy of one value and the body service stays the source of truth: it is recomputed after each reconcile, claim or move that adds or removes a trusted reading for that member, and dropped when the member leaves. It is sealed, not plain, because it is health data held outside the body layer, and not hashed, because it must be read at every login (section 18) |

The battery level comes from `batterylvl` at login; the YOW code reports it through the generic device update.

| Table | Owner | Column | Type | Notes |
| --- | --- | --- | --- | --- |
| `yow_bridges` | YOW | `helper_id` | text pk | |
| | | `credential_hash` | text | |
| | | `expires_at`, `revoked` | | |
| | | `run_id`, `run_lease_until` | | |
| `yow_bridge_invitations` | YOW | `token_hash` | text pk | |
| | | `expires_at`, `used_at` | | |
| `relay_messages` | ours | `id`, `channel`, `direction`, `created_at` | | `channel` is an opaque id; the YOW bridge uses its `helper_id` |
| | | `payload` | text | **sealed** (envelopes can carry a device secret or a Wi-Fi password). Deleted on delivery, and by maintenance after 1 hour |

**Body service:** migration `00005_device_attribution.sql` (the body folder already has 00001–00004), in `pkg/store/sqlstore/migrations/body/{sqlite,postgres}/`. It does two things.

**1. A plain device reference for "readings taken on this device".** Today a reading's device is only inside its encrypted `data`, so the owner page and the move check could not select by device without decrypting every row. The migration adds a plain, indexed column to `scale_readings` and `measurements`:

- `device_ref TEXT NULL` is `device:<shared_devices.id>`: **our own numeric device id**, not the MAC and not a hash. It is not secret, so it needs no key, no keyed hash and no recompute in a rekey (section 18).
- Index `idx_scale_device_time ON scale_readings(device_ref, measured_at)`, and the same on `measurements`.
- `Reconcile` writes it from a new field `ReconcileRequest.DeviceRef`, which only the api sets. Old rows stay `NULL`; no backfill is needed (no YOW rows exist yet), and Withings rows are unaffected.
- The owner page lists with `WHERE device_ref = ? AND measured_at >= ? ORDER BY measured_at DESC LIMIT ?` (keyset paging): one query for all members instead of one per member.
- The move check compares `device_ref` in SQL, as well as the device in the opened data.
- This is generic (it is about devices, not YOW) and lives in our body code.

**Device-bound tokens.** `bodyapi.Scope` is a ranked list (read < write < admin, `rank()` and `Allows`), and `Claims` has no device field. So the plan adds `Claims.Device string` and **non-ranked scopes** `device-unattributed` and `device-move`, which `Allows` accepts only for their own operations and only when `Claims.Device` matches the request. `Sign(subject, scope, params, now)` gains a device argument, and `Verify` checks it. A body service that predates this rejects the new scopes (rank 0), so the api and body must be upgraded together, as the "same version" rule already requires.

**2. The unattributed table:**

| Table (schema `body`) | Columns | Notes |
| --- | --- | --- |
| `unattributed_readings` | `id`, `scale_ref` (an opaque scale id, never a person), `measured_at`, `untrusted_time`, `data` (the group, readings and measurements; **encrypted with the body key**), `created_at`; index `(scale_ref, measured_at)` | Reached only with a new bodyapi token scope, `device-unattributed`, signed by the api for **one scale**. Routes are list, get, delete and **claim** (`ClaimUnattributed`, which needs a second token for the target user and moves the group into that user's readings in one transaction, not through `plan()`). The body service has no maintenance loop of its own, so the **main backend's maintenance** calls a new bodyapi purge operation (subject 0, admin scope) under the main setting `unattributed_days` |

**Other state:**

- **One-time codes and scale sessions have their own tables in the YOW set:** `yow_login_codes(addr_key, code, issued_at)` and `yow_sessions(token_hash, device_id, addr_key, expires_at)`. The existing nonce and session state cannot hold them: `UseNonce` only records that a nonce was used (it cannot list or consume a live code value), `sessions.user_id` is `NOT NULL REFERENCES users`, and `valkeystate` has no such methods. With `--valkey-url`, `pkg/withings/store` has a Valkey implementation of the same interface (keys with a TTL, prefix `yow:`), using a client that `valkeystate` exposes through a small generic accessor (our change). They fail closed in both.
- **Failed logins.** Scale logins and bridge exchanges use `auth_failures` with fixed-size keys (`yow-mac:<hash>`, client address).
- **Interface.** The YOW tables are used through the `YOWStore` interface in `pkg/withings/store` (section 16), not through our `Store` interface. They are tested on SQLite and on PostgreSQL. Only the migration SQL is in our migrations folders.

### Admin settings

Stored in the database and applied without a restart.

| Setting | Default | Meaning |
| --- | --- | --- |
| `yow_enabled` | off | accept scale and bridge traffic on the YOW listeners |
| `yow_host` | empty | the default host: if set, the `Host` header must match it or one of the device hosts of `device_hosts` |
| `device_hosts` | empty | JSON of the host name per device model (from `devicemodel.HostModels()`); each is accepted in the `Host` header next to `yow_host` and is meant for its model's certificate at the reverse proxy |
| `yow_bind_address` | off | bind one-time codes and scale sessions to the client address that received them (YOW does not; turn on only on a fixed network, section 22) |
| `yow_public_origin` | empty | the origin put in bridge invitations (e.g. `https://yow.example`) |
| `yow_tls_default` | unset | present the certificate `secrets init` issued; unset means only while no own one is stored |
| `yow_tls_cert`, `yow_tls_key` | empty | your own certificate, ECDSA P‑256 PEM; the key is sealed. `--yow-tls-listen` needs this or the default one |
| `unattributed_days` | 30 | how long unassigned weigh-ins are kept |
| `yow_unsupported_calls` | off | observe unsupported scale calls asynchronously for the admin page |
| `yow_unsupported_unverified` | off | also record scale-shaped calls without a valid session; effective only with `yow_unsupported_calls` |

## 11. GUI

The flow and wording follow YOW's dashboard, rewritten in our style: `YOW:server/ts/ui.ts`, `YOW:server/ts/integrated_ui.ts`, and `YOW:server/static/firmware.js` for the wizard steps and the `FLASH` confirmation. The pages are Go templates with htmx and no inline scripts (`frontend-templates.instructions.md`). Each page is listed in `pages` in `server.go` and has a `pageData` field. The live parts of the wizard use one static file, `pkg/frontend/static/device-setup.js`, which handles the UI WebSocket and the step state.

| Page | Route | Contents |
| --- | --- | --- |
| Admin → Scales and mats | `GET /admin/scales`, `GET /admin/scales/{id}` | a list of scales and Sleep mats, and a page per scale: edit the label and time zone, enable or disable, **Recapture**, delete (with step-up); the slot editor (≤8 rows: user, short name, screens); the settings card (section 10) with help on the certificate, ports 80/443 and plain HTTP on the LAN for WS‑30 and WS‑50; **Paste enrolment record** |
| Admin → Scale unsupported calls | `GET /admin/scale-unsupported-calls` | two observation switches (off by default; the second disabled while the first is off), verified and unverified aggregated patterns with claimed-versus-confirmed model and firmware, bounded request detail and **Clear observations** |
| Admin → Set-up | `GET /admin/scales/setup` (`?kind=sleep` for a Sleep mat) | the bridge wizard, one step at a time: (1) Bridge (invitation JSON with a copy button; status from the pings), (2) Find (scan, connect, probe), (3) Firmware (**Install firmware**, the user types `FLASH`, **Confirm and install**; progress bar; then scan, connect and probe again by itself), (4) Wi-Fi (set the server from `yow_public_origin`, then join), (5) Name (set the clock, enroll, which queues the capture, and complete setup). A failed part is named and **Try again** resumes there; single commands are under **Advanced**; **Cancel** stops a running one |
| User → My devices | `GET /u/{id}/scales` | the scales and slots the user is on, with an **Owner** badge; unassigned weigh-ins with **This was me** and **Not me**; readings moved to them, with **Not me**. Households, invitations and leaving are on the Households pages (section 24.9) |
| Owner → Scale | `GET /u/{id}/scales/{scale}` (only for owners of that scale's household) | the scale's only page: name, sync, recapture and remove; the members (name, short name, owner, edit slot); the scale's readings for all members over the last 90 days in one list, each row with a **Move to** member dropdown (step-up when needed); the unassigned list with **Assign to**; the recent moves, with **Undo** |
| Estimates and readings | existing | YOW readings show source `YOW scale (label)` |

The frontend handlers follow `pkg/frontend/handlers_withings_details.go`: a route, then the apiclient, then a flash message and redirect. The pages are **our frontend code**, in `pkg/frontend`, not in the YOW tree (section 16):

- `handlers_yow_scales.go`, `handlers_devices_user.go`, `handlers_devices_owner.go`, `handlers_households.go`, `handlers_admin_households.go` and `handlers_admin_firmware.go`, for scales, households, readings to attribute and firmware;
- `handlers_devices_add.go`, `handlers_household_setup.go`, `handlers_device_setup.go` and `handlers_yow_bridge.go`, for adding a device and the setup wizard;
- templates `devices*.html` and `device_setup.html`, and `static/device-setup.js`.

They talk only to our internal API. The YOW bridge vocabulary (command names, parameters) stays behind the API.

## 12. Documentation

Documentation is a deliverable in its own right, not an afterthought. Every step updates the docs it touches **in the same commit**, so the docs on the draft PR are never behind the code. Step 7 is the final pass for completeness and accuracy.

**Rules (`docs.instructions.md` and golden rule 9):**

- Each page is written for one reader: user, admin or developer.
- Only what was actually run is documented. Commands and examples are copied from real runs on this branch.
- Every flag, setting, route, header, status code and error message in the docs matches the code. A test (`yow_docs_test.go`) checks that each YOW flag and environment variable of the commands appears in the admin docs; settings and routes are checked by review.
- Each page links the YOW sources it relates to (section 1.1), pinned to the commit.
- The in-app copy is regenerated with `go generate ./pkg/frontend`, and `markdownlint` runs over `docs/` through `haiku-triage`.
- The writing is mine, not `haiku-docs`, because it depends on how the code behaves (`.claude/rules/dexafix.md`).

### 12.1 User documentation: `docs/user/07-yow-scales.md` (new)

| Section | Contents |
| --- | --- |
| What a YOW scale is | In plain words: your Withings scale sends readings straight to this DexaFix, not to Withings. What changes for you, and what stays the same: the DEXA correction works exactly as for Withings readings. |
| Before you start | Your administrator sets up the scale. You only need a slot on it. |
| Your slot on the scale | The short name (up to 3 letters or digits), the screens shown, and why your height, age and sex are sent to the scale (it needs them to compute body composition). |
| How the scale recognises you | Reference weight, and what happens when two people weigh about the same. |
| Invitations and consent | What accepting means: the owners of the scale can see and move readings taken on it, and add readings to the member's account by assignment and import. How to leave. |
| Scale owners | What an owner can and cannot do (the table in 6.5). Moving a reading to the right person step by step; undo; what the other person sees. |
| Weigh-ins to claim | Screenshots of `/u/{id}/scales`; **This was me** and **Not me**; why a weigh-in can show up here (no match, several matches, a wrong scale clock); how long they are kept. |
| Where your readings show up | Readings, Estimates, the source label `YOW scale (label)`. The extra values a WBS13 records (impedance and phase) are stored but not yet used. |
| Privacy | What is stored and encrypted: readings with the body key; the scale secret sealed. What the scale receives. That nothing goes to Withings, except a one-time copy for some models, and only if the admin asks for it. Links to `05-privacy-and-encryption.md`. |
| Troubleshooting | The scale shows no name; readings don't appear; the wrong person was picked. |

Also updated:

- `docs/user/01-using-the-app.md`: the new menu item.
- `docs/user/04-withings-and-strength-level.md`: a short "Withings cloud or YOW scale?" comparison, and the note that you can't use both for the same scale.
- `docs/user/06-scans-and-readings.md`: the new source.

### 12.2 Admin documentation: `docs/admin/12-yow-scales.md` (new)

| Section | Contents |
| --- | --- |
| Overview | The architecture diagram of section 3; the supported models table of section 2 (firmware versions, HTTP/HTTPS, which need a copy from Withings); the risks (flashing firmware can brick a scale; YOW is a third-party MIT project; link to `YOW:README.md`). |
| Network and listeners | `--yow-listen` and `--yow-tls-listen` with their env variables; why the scale needs ports 80/443 and how to give it them: a second IP address, a Docker port map, or a reverse-proxy rule for a dedicated hostname (worked examples for Caddy, Traefik and nginx with a stream or `proxy_pass` for WebSocket); that nothing else is served there; the PROXY protocol and trusted proxies. |
| TLS certificate | Why ECDSA P‑256 with a short chain (the scale aborts with `record_overflow` above 4096 bytes per handshake record, `YOW:docker/README.md`); the `openssl` commands to make a self-signed one (the scale does not verify it); how to upload it in the settings; the save-time 4096-byte check and its error message; how to check any endpoint with `dexafix tls-check` (below). |
| TLS at a reverse proxy | See the separate subsection below. |
| HTTP-only models (WS‑30, WS‑50) | A LAN-only plain listener, no redirect, and that the login hash and readings travel in clear text. A firewall example. |
| Settings | One row per setting of section 10: name in the UI, default, effect, when it takes effect. |
| Setting up a scale with the bridge | Step by step, matching the wizard: install the bridge (`YOW:bridge/README.md`), pair it with the invitation, scan, probe, flash (what `FLASH` and `FLASH UNKNOWN` mean), server, Wi-Fi, time, enroll, complete. A screenshot per step, what each error means, and how to retry. |
| Enrolling without the bridge | Paste a `YOW-BLE-device-v1` or `YOW-Classic-device-v1` record from YOW's own tools. |
| Assigning people | The slot editor, at most 8 people, short names, screens. Overlaying Withings lists for WBS06, WBS04 and WS‑50. |
| Copying from Withings | When it's needed (WBS06 always; WBS04 and WS‑50 for their user lists); the **Recapture** button; capture states and errors; that it runs in the `yow-capture` worker, the only YOW part that talks to Withings. |
| Workers | `serve worker --providers yow-capture,yow-firmware`; running them in a dedicated worker; the Compose service `worker-yow-capture`. |
| Security | The secret is sealed; bridge credentials and invitations are stored hashed; lockouts and rate limits; revoking a bridge; disabling or deleting a scale; what an attacker on the LAN can see for HTTP-only models. |
| Monitoring and troubleshooting | Last seen, battery level, audit-log entries, the meaning of 403/429/503 for a scale, and the bridge status light. |
| Upgrading and removing | Turning YOW off keeps all data. Deleting a scale keeps the readings. Returning the scale to Withings firmware (link to YOW). |

#### 12.2.1 Reverse proxy recipes: ECDSA P‑256 with a short chain

When a reverse proxy terminates TLS for the YOW hostname, **the proxy's certificate is the one the scale sees**, so the size limit applies to the proxy, not to DexaFix. The admin docs get one worked, tested recipe per proxy. Each one:

- serves the dedicated YOW hostname on 443 (and 80 for HTTP-only scales) and forwards it to `--yow-listen`;
- uses an **ECDSA P‑256 key**;
- uses the **shortest chain**: leaf plus one intermediate. With Let's Encrypt this means preferring the ECDSA chain to **ISRG Root X2**, without the cross-signed ISRG Root X1 certificate;
- **does not redirect** HTTP to HTTPS on that hostname (WS‑30 and WS‑50 need plain HTTP);
- passes `Host` and the client address (`X-Forwarded-For` from a trusted proxy, or the PROXY protocol);
- allows the WebSocket upgrade on `/api/bridge/socket`, with a read timeout well above the 10 s ping;
- uses only what the scale's patched TLS accepts (protocol versions and ciphers from `YOW:docker/README.md` and `YOW:docker/docker-compose.yml`, plus the `patch_tls*.py` files under `YOW:firmware/`). These are checked during implementation and stated per recipe.

| Proxy | Recipe contents |
| --- | --- |
| **Caddy** | A Caddyfile site block for `yow.example.com` and `http://yow.example.com` (no `auto_https` redirect for this host; `auto_https disable_redirects`), the global `key_type p256` (Caddy's default, stated explicitly), the issuer option `preferred_chains { root_common_name "ISRG Root X2" }` for the short chain, `reverse_proxy 127.0.0.1:8090` (WebSocket works without extra options), and `trusted_proxies` on the DexaFix side. Includes how to load a self-signed P‑256 certificate with `tls cert.pem key.pem` instead of ACME. |
| **Traefik** (v3) | Static config: a certificate resolver with `acme.keyType: EC256` and `acme.preferredChain: "ISRG Root X2"`, and entry points `web` (80) and `websecure` (443). Dynamic config (file provider and Docker labels): routers with the rule ``Host(`yow.example.com`)`` on both entry points **without** the redirect middleware, a service to `http://yow:8090` (the gateway container), and `tls.options` with `minVersion` and `curvePreferences: [CurveP256]` as the scale requires. Also the option to serve a self-signed P‑256 certificate from `tls.certificates` instead of ACME. |
| **Nginx Proxy Manager** | Step by step in the UI, with screenshots: a **Proxy Host** for `yow.example.com` to `yow:8090` (the gateway container), **Websockets Support** on, **Force SSL** and **HSTS** **off** (no redirect). The certificate: if the installed NPM version offers an ECDSA key type for Let's Encrypt, use it; otherwise **Custom SSL certificate** with a P‑256 key and a leaf-plus-intermediate chain made with `certbot --key-type ecdsa --elliptic-curve secp256r1 --preferred-chain "ISRG Root X2"`, or a self-signed one from `openssl`. The **Advanced** tab adds `ssl_ecdh_curve prime256v1;` and the protocol lines. Plus the alternative of a **Stream** (TCP passthrough on 443) straight to `--yow-tls-listen`, so DexaFix serves its own certificate. |
| **Passthrough (any proxy)** | When the proxy only forwards TCP (SNI routing in Traefik's `HostSNI`, Caddy's layer‑4 plugin, NPM Stream), DexaFix's own YOW certificate setting applies and the proxy needs no certificate. This is the simplest option and is recommended for HTTPS scales. |

**Each recipe ends with a check.** A new generic command, `dexafix tls-check <host[:port]> [--max-record 4096] [--key p256] [--max-chain 2]`, implemented in our `pkg/shared/tlsutil` and exposed by `cmd/tls_check.go`. It is ours, not YOW code, and its defaults are the YOW scale limits:

- it connects like a scale, offering the curves the scale offers;
- it prints the key type, the chain length and the largest handshake record size;
- it fails when the key is not P‑256, the chain is longer than leaf plus one intermediate, or a record exceeds 4096 bytes;
- it is unit-tested against `httptest` TLS servers with an RSA‑4096 chain (fail) and a P‑256 chain (pass).

The docs also show the equivalent `openssl s_client -connect yow.example.com:443 -servername yow.example.com -showcerts -msg` reading.

**How the recipes are tested** (golden rule 9: document only what was run). During step 7 each recipe runs in Docker against a dev DexaFix:

- Caddy and Traefik use their official images with an internal ACME test server (`pebble`), configured for an ECDSA chain;
- NPM uses its official image with a custom certificate, plus Let's Encrypt staging when a public name is available;
- each result is checked with `dexafix tls-check` and the WBS13 call sequence played through the proxy with `curl`.

The PR states which recipes were checked against which proxy versions, and anything that could not be run, such as a real Let's Encrypt production chain.

Also updated:

- `02-configuration.md`: the flags and settings.
- `03-commands.md`: the new `serve yow` command and its flags, the YOW flags on `serve`, `--yow-secret-file` on `serve api`, and `dexafix tls-check`.
- `05-reverse-proxy.md`: the YOW hostname and WebSocket, with a link to the recipes in 12.2.1.
- `06-split-deployment.md`: where the YOW listener runs.
- `07-workers.md`: the two providers.
- `08-body-service.md`: the new source and the measure keys.
- `09-the-admin-page.md`: the Scales and Scale setup pages.
- `11-limitations-and-security.md`: YOW limits and the threat model.
- `deploy/` README and Compose file: the YOW ports and `worker-yow`.

### 12.3 Developer documentation

| File | Contents |
| --- | --- |
| `docs/developer/12-yow-design.md` (step 0) | this document; its status moves to "implemented" per step. |
| `docs/developer/13-yow-protocol.md` (new) | The reference for the wire format, sections 6 and 7 in full: every endpoint with request fields, reply JSON per model, status codes, error texts, limits and lifetimes; the login hash with a worked example (MAC, secret, code, then the hash, for both SHA‑256 and MD5); the `ctp` maths with examples from the vectors; the `measuregrps` mapping to `ScaleReading` and `Measurement`, with a worked example; `ExternalID` canonicalisation; the bridge envelope, events, every command and a sequence diagram of pairing and the wizard. Each part names its `YOW:` source and our Go function. |
| `docs/developer/14-yow-internals.md` (new) | How the pieces fit: the `serve yow` gateway and its secret, `ScaleCall`, the owner checks and the two-token move, the backend handlers, `scaleproto`, the relay through `relay_messages` across replicas (with a diagram), the worker providers, the store tables, and what is sealed; how to run the YOW conformance tools and the bridge `--simulate` against a dev server; how to refresh the firmware recipes, schemas and time vectors from a newer YOW commit (and the test that pins the commit). |
| `docs/developer/09-withings-api-notes.md` | the impedance and phase types from WBS13 on YOW; `position:6` not understood; the fat method (`fm`) and the athlete mode that follows from it. |
| `docs/developer/04-body-service-internals.md` | the `yow` source and `models.WithingsFamily`. |
| `docs/developer/07-withings-model-design.md`, `10-withings-algorithm.md` | only the fact that YOW readings feed the per-user fit; the impedance is not yet used (idea for later). |
| `docs/developer/01-development.md` | how to run the YOW listeners locally and the new test commands. |

### 12.4 API documentation

| File | Contents |
| --- | --- |
| `docs/developer/02-json-api.md` | `yow` is a reserved source name in `POST /api/v1/users/{id}/scale-readings` (the exact error); the new measurement keys in `GET …/measurements`; the source value in `GET …/scale-readings`. |
| `docs/developer/13-yow-protocol.md` | the **device API** (scale endpoints) and **bridge API** (exchange, socket, envelopes) as public contracts, each with a table of method, path, listener, auth, request, reply and errors, plus `curl` examples taken from the manual run. |
| `docs/developer/14-yow-internals.md` | how the internal routes of section 8 are guarded and which process calls them, described as internals and not as an interface (`docs.instructions.md`: the internal API is not documented as an interface). |
| Admin browser routes | `/bridge/*` (JSON) and the `/admin/scales` and `/admin/firmware` forms, in `13-yow-protocol.md` (the wizard uses them; scripts may too, with a session). |

### 12.5 Agent instructions

- `AGENTS.md`: the repository table (a `pkg/yow/` and a `pkg/withings/` row, the rule that only the mount files of section 16.3 import them, and how to sync with YOW); the dependency rules paragraph (the `pkg/yow` and `pkg/withings` boundaries); the body-composition section (source `yow`, which inherits the Withings calibration; the impedance sentence); the architecture diagram (the YOW listener).
- `.github/copilot-instructions.md` kept in sync.
- Scoped instructions:
  - a new `yow.instructions.md` for `pkg/gateway/**` and `cmd/serve_yow.go`, with its symlink in `.claude/rules/` (checked by `guidance_test.go`);
  - `process-wiring.instructions.md` (`serve yow`, `yow_secret`);
  - `deploy.instructions.md` (the gateway container and its network);
  - `body.instructions.md` (unassigned weigh-ins and moves); `workers.instructions.md` (the two providers), `shared.instructions.md` (`scaleproto` is pure), `docs.instructions.md` (the new pages).

### 12.6 Index and in-app docs

- `docs/index.md` links every new page, under each reader's section.
- `go generate ./pkg/frontend` updates `pkg/frontend/docsite/`, and the in-app docs are checked on the running server during the manual run.

## 13. Order of work

The process:

1. **Step 0 goes on `main`.** The design document is committed on `main` and pushed.
2. **Right after it, open the draft PR.** Create branch `feat/yow` from that commit, push it with an empty commit (`chore: start YourOwnWeigh support`), and open a **draft PR** to `main` with `gh pr create --draft`. The PR description links the design document and lists steps 1–7 as a checklist.
3. **Every step must be complete before the next.** Each step's commits keep `gofmt`, build, vet and all tests green, and keep **100 % unit test coverage** for every new or changed package plus 100 % merged coverage (section 14).
4. **The rest goes on `feat/yow`.** Commit and push often, at least once per step and at every green point within a step, so the draft PR shows progress. The checklist in the PR is updated as steps land.

| Step | Commit | Contents |
| --- | --- | --- |
| 0 (on `main`) | `docs: plan YourOwnWeigh scale and bridge support` | this document as `docs/developer/12-yow-design.md`, `docs/index.md`, `go generate ./pkg/frontend`, `markdownlint`; **commit, push, then open the draft PR**, before any code |
| 1 | `feat: add the yow source and impedance measure types` | section 4 |
| 2 | `feat: add the device and YOW stores` | section 10: the migration-domain hook and the YOW set (`goose_yow_version`), our device tables, `yow_*` tables including `yow_login_codes` and `yow_sessions` (SQL and Valkey), the body migration `00005` with `device_ref`, `unattributed_readings`, `MoveScaleReading`, `ClaimUnattributed`, the device-bound tokens in `bodyapi`, and the purge operation |
| 3 | `feat: add scaleproto and the serve yow gateway` | sections 5, 6.1–6.4 and 8 (scale route, `config`, `heartbeat`); enrolment by pasted record, the slot routes; `yow_secret`, the `yow` mTLS role and `yowlink` in `secrets init`, `serve api` and Compose; the gateway's boundary test; `dexafix tls-check` (12.2.1). Everything a scale needs to log in and upload exists after this step |
| 3b | `feat: add shared device owners and moving readings` | section 6.5: owners, members, invitations, notices, moves, undo, the body handlers for them, the owner routes of section 8 |
| 4 | `feat: add the device pages` | section 11 without the wizard: Admin → Scales, User → Scales, Owner → Scale |
| 5 | `feat: add the yow-capture worker` | section 9 (capture; the `yow-firmware` worker came with the firmware store, section 24.7) |
| 6 | `feat: add the YOW bridge broker and setup wizard` | section 7, the bridge routes of section 8, the generic relay, the sockets (section 21), and the wizard page |
| 7 | `docs: document YOW scales` | the final pass over section 12: user, admin, developer and API docs complete and checked against the running server; screenshots from the manual run; the design status becomes "implemented" |

Each of steps 1–6 already carries the docs for what it adds (the source and keys in step 1, the tables in step 2, the listeners, flags and device API in step 3, the workers in step 4, the bridge API in step 5, the pages in step 6).

## 14. Verification

- **100 % unit test coverage, everywhere.**
  - Every **new** package (all of `pkg/yow/...`, `pkg/withings/...`, `pkg/gateway`, `tools/yowsync`) has **100 % statement coverage from its own unit tests alone** (`go test -cover ./<pkg>`, plain mode, SQLite). In **existing** packages, which are covered by the merged run of all test modes today (`tests.instructions.md`), the **new and changed lines** must be covered and the merged coverage stays at 100 %. This covers our new or changed code in `pkg/backend/main` (devices, relay, guard), `pkg/backend/body` (unattributed readings, move), `pkg/gateway`, `pkg/shared/tlsutil`, `pkg/shared/bodyapi`, `pkg/store/sqlstore` (the domain hook, the device methods), `pkg/models`, `pkg/frontend` (the new handlers), `cmd` (the new commands) and `tools/yowsync`.
  - The repository's merged coverage (`tests.instructions.md`) stays at **100 %**.
  - Error branches are covered as `tests.instructions.md` says: fault-injection stores, `httptest` servers that fail, and timeouts. Nothing is excluded from coverage.
  - **Every commit on the draft PR keeps both at 100 %.** `haiku-triage` runs the per-package and merged coverage at each step and reports any line that is not covered. A step is not done until both are 100 %.
- **Simulators (section 23).** Every flow, split, security, owner and wizard test uses our simulated scale (`scalesim`) and simulated bridge (`bridgesim`), which are built independently of the protocol code. They are built in steps 3 and 6, and each later step adds its scenarios to them in the same commit.
- **Security and performance tests** from section 17.3: pool exhaustion, timing parity, enumeration, bridge-message limits, step-up, quotas, log grep, move limits; the session benchmark (no body call at login), the one-query owner page with `EXPLAIN`, the 200-scale load test, and the idle-relay query count.
- **Ported YOW test cases.** The cases of the YOW server tests listed in section 1.1 become Go table tests next to the code they cover. Each table names the YOW test file it came from.
- **`scaleproto` unit tests.**
  - The SHA‑256 and MD5 login hashes, with examples worked from YOW's code.
  - Parsing and validation of `measuregrps`, including every limit.
  - The `ctp` results against YOW's time vectors.
  - The reply shape per model.
- **Backend flow tests.** A fake scale plays the full WBS13 call order, and the WS‑30 MD5 call order. Then check that:
  - the readings and measurements are in the body service with source `yow`, and the impedance keys are present;
  - a resend makes no duplicates;
  - unsure `userid` cases go to the body service's `unattributed_readings` (and nothing with body data is in the main database), and claim and reject work;
  - owners:
    - an owner moves a reading between two active members, and both users' estimates change;
    - a non-owner, a pending member, a reading from another scale or source, and a target that is not a member are all refused with 403;
    - a move without step-up is refused;
    - undo and "Not me" work;
    - the last owner cannot leave;
    - every action is in the audit log;
  - a wrong hash, a replayed code and an expired session are refused, and the lockout works;
  - a WBS06 without captured settings gets 503;
  - estimates with a DEXA scan are identical whether the same data is saved as `withings` or `yow`.
- **Worker tests.** `yow-capture` runs against `httptest` servers that imitate `scalews` and the CDN. They cover the hash mismatch and the error branches.
- **Bridge tests.** A fake bridge over a real WebSocket covers:
  - invitation, exchange, and a second exchange getting 401;
  - an expired credential getting 401, and a second run getting 409;
  - the ping timeout;
  - commands and events relayed across two api instances sharing one database;
  - enrolment.
- **Secret separation tests.** `yow_secret` gets 401 on every non-YOW internal route, and the service secret and worker secrets get 401 on `/internal/v1/yow/*`. `serve api` refuses equal secrets. The boundary test for `pkg/gateway` passes.
- **Listener tests.** The YOW listener serves only the YOW routes. The main and api public listeners give 404 for `/once`, `/session`, `/measure` and `/api/bridge/socket`. The YOW TLS handshake records stay ≤4096 bytes with an ECDSA P‑256 certificate.
- **Boundary tests.** `coder/websocket` and `scaleproto` stay inside their allowed packages.
- **Test runs**, through `haiku-triage`, one mode at a time:
  - `gofmt -l .`
  - `go build ./... && go vet ./...`
  - `go test -race -count=1 ./...`
  - `DEXAFIX_TEST_SPLIT=1` for the backend and frontend
  - PostgreSQL for `sqlstore`
  - coverage at 100 % per new or changed package (unit tests alone), and 100 % merged
  - `go mod tidy` with no diff
  - `govulncheck`
- **YOW's own simulation tools in CI.** Our simulators run with `go test`, but they are ours and can share our misreadings. The job `yow` of `ci.yaml` (`tools/yowcheck/run.sh`, which also runs on a developer's machine with Docker) starts `serve body`, `api`, `web` and `yow`, sets YOW up through the pages, runs `YOW:tools/check_worker_scale_api.py` against the plain HTTP listener, and pairs YOW's Python bridge with `--simulate` and walks the whole set-up with a simulated Body Smart as a household owner: probe, generate and install the firmware, server, Wi-Fi, time, enroll, complete. Then, with the firmware store on, it flashes through two more bridges: the server reads back the image the first one made, and sends it to the second, which has no stock image and so cannot make its own. YOW is checked out at the pinned commit and runs only in a throwaway container without mounts, secrets or, while it runs, a network. What is adapted, without changing YOW's code:
  - Three things of the check script (`tools/yowcheck/check_scale_api.py`): the secret of its WBS06 is not one a scale can have; it expects the roster once (section 22, "One-shot roster"); and it expects 503 from `/v2/weather`, which YOW's own server at that commit answers 200.
  - The driver plays the `yow-capture` worker, which would ask Withings, to give the WBS06 the settings the script expects.
  - The stock firmware the bridge patches is fetched from Withings' CDN before the network is cut, with the address and hash of YOW's recipe, into the bridge's cache.
  - `YOW:tools/check_bridge_integration.mjs` is not run: it logs in to YOW's own server. The driver sends what our wizard (`static/device-setup.js`) sends.
  - Not covered: the TLS listener, the browser's JavaScript, the other models' wizards, and anything that needs hardware.
- **Manual run.**
  1. Build, then start `serve body`, `serve api --body-url`, `serve web`, `serve yow --yow-listen :8090 --yow-tls-listen :8443` and `serve worker --providers yow-capture`, with generated secrets. Then run the Compose file the same way: `docker compose config -q`, and a fresh `up` with the new `yow` and `worker-yow-capture` containers, checking network isolation (`yow` cannot reach `db`, `body` or `valkey`; it can reach only api's internal port).
  2. Turn on YOW in the admin page, and paste an enrolment record.
  3. Play the WBS13 call sequence with `curl` against `:8090`, and see the reading on the Estimates page.
  4. Check that `:8080/once` returns 404.
  5. Pair YOW's real bridge, run with `--simulate` (`YOW:bridge/src/yow_bridge/simulation.py`) from a separate directory outside the workspace, against `:8443`. Walk the whole wizard with the simulated scale: probe, generate and install the firmware, set the server, Wi-Fi and time, enroll, complete setup.
  6. Run the conformance tools against the YOW listener: `YOW:tools/check_worker_scale_api.py --url http://127.0.0.1:8090` for a scale session, and `YOW:tools/check_bridge_integration.mjs`. The bridge tool is written for YOW's own bootstrap, so we adapt only its pairing step, and note in the PR what was adapted.
- **Not testable here.** No real scale or Bluetooth hardware is available, so flashing, Wi-Fi setup and real weigh-ins cannot be tested. The PR will say so.

## 15. Security review: how YOW fits the onion model

Our model is layers, each holding less and reaching less than the one inside it:

- `public` (web), then `link` (web to api; the workers have `workerlink`), then `bodylink` (body), then `data` (PostgreSQL);
- `state` (Valkey) for the api only;
- `egress` for workers only;
- **one secret per door**: the service, worker and body secrets, plus mutual TLS on each link (`deploy.instructions.md`, `docs/admin/11-limitations-and-security.md`, `docs/admin/06-split-deployment.md`).

YOW adds the most exposed entry point we have: a plain-HTTP LAN client with a firmware TLS stack that verifies nothing, and a Bluetooth helper on a user's laptop. So it gets **its own outer layer** rather than sharing one.

### 15.1 Layers

| Layer (network) | Process | Holds | Can reach | YOW change |
| --- | --- | --- | --- | --- |
| `yow-public` (new; publishes 80 and 443 only) | **`yow`** (`serve yow`, new) | `yow_secret`, its own mutual TLS client certificate; **no** database, encryption key, session, service secret or device secret (it holds only the YOW TLS key that it pulls from the api) | api's internal port, on `yowlink` | new |
| `public` | `web` | service secret, mutual TLS certificate | api's internal port | admin and owner pages for YOW; the UI socket proxy |
| `link` (internal) | `api` | everything sensitive: the device secrets (sealed), bridge credential and invitation hashes, one-time codes and sessions (DB or Valkey), the slots and owners, `unattributed_refs` (pointers only) | `bodylink`, `data`, `state` | the scale protocol, the bridge broker, the owner checks |
| `bodylink` (internal) | `body` | readings and measurements with source `yow`, including impedance; **unassigned weigh-ins**; `moved_from` | `data` | new token scopes `device-unattributed` (one scale) and `device-move` (one user and one scale) |
| `workerlink` + `egress` | `worker-yow-capture` | `worker_secret_yow-capture`; a device secret **only inside one job lease** | api; `https://scalews.withings.net` only | new container |
| `workerlink` + `egress` | `worker-yow-firmware` | `worker_secret_yow-firmware` | api; the Withings firmware hosts only | new container |

Compose: `yow` is on `yow-public` and `yowlink` **only**. `yowlink` is a new internal network with `api` and `yow` only: on `link` the gateway could also reach web and the workers' health ports. It is never on `public`, `data`, `bodylink`, `state` or `egress`. `yow-public` publishes ports, so it cannot be internal: it has masquerading off and the service has no outside DNS, and a host firewall rule is what closes the way out (see [The YOW gateway's network](../admin/06-split-deployment.md#the-yow-gateways-network)). It reads its secrets from its own `secrets-yow` volume, filled by `init`. It gets the same hardening as the other containers (`read_only`, `cap_drop: [ALL]`, `no-new-privileges`, uid 568), its own `x-limits-yow` resource limits, logging and health check. `api` stays off `egress`.

### 15.2 Threats and controls

| # | Threat | Control | Layer |
| --- | --- | --- | --- |
| 1 | A compromised gateway (parser bug, flood) | No encryption key or data in it (only its own TLS key). `yow_secret` opens only `/internal/v1/yow/*` (401 elsewhere). Mutual TLS. Small body caps (128 KiB scale, 16 KiB bridge). Its own load budget. Pure parsing in `scaleproto`, fuzz-tested (`go test -fuzz` targets for the form and `measuregrps` parsers, with the seed corpus checked in). | yow |
| 2 | Its traffic starving the pages or the api | A separate process and container with its own limits. Its internal calls count against a **YOW budget on the api's internal listener** (the same mechanism as the public/internal split; new limits documented in 11-limitations). | yow, api |
| 3 | Guessing a scale's login | Every guess needs a fresh one-time code (32 per address per 120 s). Failed logins are counted per (MAC, address) and, at a higher count, per MAC (`auth_failures`/Valkey) and fail closed. Unknown and known MACs get the same reply, the same hashes and the same database or Valkey calls (section 6.3 says what remains unequal). The hash is compared in constant time. | api |
| 4 | Replaying a login or an upload | One-time codes are single use. The session lasts 1 h and is **bound to the MAC** (and, only with `yow_bind_address`, to the client address). An upload whose `macaddress` is not the session's is refused. Resent groups are idempotent (`ExternalID`). | api |
| 5 | Sniffing on the LAN (WS‑30/WS‑50 over HTTP; or any scale, since its TLS verifies nothing) | **Cannot be fixed on our side.** It is documented as a limitation: an attacker on the path can read readings and session ids, and fake the server. The MD5 hash leaks material for an offline attack on the 64-bit secret. Advice: keep HTTP-only scales on a separate VLAN or LAN-only listener with firewall rules; disable a scale and re-enroll it (new secret, via the bridge) if it may have been exposed. | docs |
| 6 | Fake readings with a stolen session or secret | Readings land only for **active members** of that scale. Untrusted timestamps are not attributed automatically. Owners and users can reject readings. Every scale write is audited with the MAC and the address. | api, body |
| 7 | Device secret leaking | Sealed at rest. Never in the gateway, web, browser or logs. The api strips it from relayed bridge events. A worker sees it only inside a `yow.capture` lease. Deleting a scale wipes it. | api |
| 8 | Bridge takeover | The invitation is single use, lasts 10 minutes, is stored hashed and needs an admin or household owner, with a second-factor code if they have one. The credential is hashed, lasts 7 days and can be revoked. One run lock (409 for a second run). A credential works on the gateway only. Commands come only from the admin's UI, so a bridge can send events but never commands. `firmware.install` needs the typed `FLASH`, and is audited. | api |
| 9 | Wi-Fi password exposure | Sent from the browser to the relay to the bridge. **Sealed** in `relay_messages` and deleted on delivery. Never logged or stored elsewhere. | api |
| 10 | An owner overreaching | An owner sees and moves **only readings taken on their scale** (`Source: yow` and the scale's MAC), between **active members who consented**. The body service checks again, with tokens scoped to one user and one MAC, so even a bug in the api cannot move other readings. Moving needs step-up. Everything is audited and notified. Users can reject a move or leave the scale. | api, body |
| 11 | Body data outside the body layer | Unassigned and moved readings live only in the body service, encrypted with the body key. The main database holds pointers and candidate ids, plus **one sealed derived value per member, the recognition weight** (`yow_slots.reference`): an explicit exception, because a login must not call the body service (section 18). The gateway and web see no readings (except the owner page's own view, served through the api as today). | body |
| 12 | The api calling out | It never does. Copying from Withings and downloading firmware are worker jobs. Those workers may dial only their single fixed origin (an allow-list on top of the existing private-address and metadata refusals), with no redirect to another host, and a size cap on replies. | workers |
| 13 | A forged `Host`, or a request on the wrong listener | The gateway answers 404 to anything but the YOW routes, and 403 to the wrong `Host` (as `localListener` in `YOW:server/ts/local.ts`). The web and api public listeners return 404 for YOW paths. | yow, web |
| 14 | `X-Dexafix-*` headers spoofed through the gateway | They are believed only after `yow_secret` and mutual TLS check out, and never on a public listener (the existing rule). | api |
| 15 | A supply chain from YOW | We **reimplement** the protocol in Go. YOW code is never executed. Only data files are embedded (the schema, time vectors, firmware recipes with pinned SHA‑256, under the MIT notice), pinned to a commit. Firmware images are always checked against the pinned hash before they are offered. | build |
| 16 | A faulty or hostile firmware image (a parser bug, a patch that bricks a scale) | Images are parsed only by the `yow-patch` worker, which has no database, key or way out; offsets are bounds-checked and fuzzed. The api parses nothing and stores a built image only with the recipe's size and SHA-256. CI compares the patcher with YOW's on the real stock images. | workers, api |
| 17 | A bad DexaFix recipe reaching a scale | No upload of recipes (pull request only), writes inside the application only. An image built from one is sent by the set-up flow and installed with `FLASH`, which any owner may type; an image not known to DexaFix still needs `FLASH UNKNOWN`, administrator only. | build, api |

### 15.3 What changes in the security docs

- **`docs/admin/11-limitations-and-security.md`**: new bullets for the YOW gateway as a separate layer; the limits of the scale's TLS and of HTTP-only models (threat 5); the owner role; the new budgets.
- **`docs/admin/06-split-deployment.md`**: the topology diagram gains the `yow` process and its network.
- **`deploy.instructions.md`** and the AGENTS.md security section: a fourth secret (`yow_secret`), and the rule that `yow` is never on the inner networks.

The review is redone on the finished draft PR with `/security-review` before it is marked ready.

## 16. Code layout: the Withings protocol and YOW code kept apart from ours

**Goal.** Two trees hold what speaks to the outside, so that a change upstream is a change there and never a hunt through our code:

- **`pkg/yow/`** holds what is YOW's: the bridge communication, the firmware (the model profiles and the enrolment record) and the files copied from YOW.
- **`pkg/withings/`** holds the Withings scale protocol and what serves it. Withings' protocol covers more than scales, so it has a tree of its own, kept separate from generic code.

Runtime names keep "yow": the source `yow`, `serve yow`, the `yow_*` tables, settings, routes and strings.

**The other way round matters just as much.** Improvements to **our** code that these trees merely need are ordinary DexaFix features: they live in our packages, named for what they do. This covers shared devices, members and owners, readings to attribute and moving readings, the pages and wizard UI, the gateway process skeleton, user management, settings and the TLS check. They are written so any future device could use them, and they reach the two trees only through small interfaces.

**What is credited to YOW.** Only copied files and direct translations of its code: not what Withings' protocol dictates, and not our own designs. A translation carries `// yow:mirror <path>#<symbol>`; `THIRD_PARTY_NOTICES` ships YOW's licence with the image and the release archives.

### 16.1 The two trees

Each tree is split by **our process layer**, so the existing layer rules apply inside it.

| Package | Go name | Layer (same rules as) | Contents |
| --- | --- | --- | --- |
| **YOW** | | | |
| `pkg/yow/upstream` | `upstream` | pure | `UPSTREAM.md` (the pinned commit, licence, what is copied or translated); `data/` holds YOW files copied unchanged: `contracts/bridge/v1/command.schema.json`, `commands.json`, `contracts/time/v1/vectors.json`; `LICENSE` (MIT); `mirror.go`, the machine-readable map (Go symbol → YOW file#function) |
| `pkg/yow/profile` | `yowprofile` | pure | the firmware profile of each model (names, transport, versions, enrolment format), the enrolment record and MAC normalisation |
| `pkg/yow/backup` | `yowbackup` | pure | reads a YOW household backup (people, scale model and address, readings), bounded; secrets are never read |
| `pkg/yow/bridge/proto` | `bridgeproto` | pure | envelopes, events, the command list and parameter validation |
| `pkg/yow/bridge/record` | `bridgerecord` | pure | the record of a registered bridge and the store errors the bridge tells apart |
| `pkg/yow/bridge/scale` | `scale` | pure | our own bridge's Bluetooth core: WPP framing, the scale session and the firmware transfer, behind `Transport` and `Backend`; no I/O of its own ([plan](26-dexafix-bridge-plan.md)) |
| `pkg/yow/bridge/scale/tcpscale` | `tcpscale` | test support | a `Backend` over TCP for a simulated scale |
| `pkg/yow/bridge/api` | `bridgeapi` | shared contract | the job contracts of `yow-firmware` and `yow-patch` |
| `pkg/yow/bridge/backend` | `bridgebackend` | backend rules | the bridge protocol on the api side: invitations, exchange, credentials, run lock, translating envelopes and events, removing secrets from events, the server's firmware transfer; with the bridge simulator the only users of `coder/websocket`. It plugs into our generic relay (16.2) |
| `pkg/yow/bridge/firmware` | `bridgefirmware` | worker rules | the `yow-firmware` worker |
| `pkg/yow/recipe` | `recipe` | pure | YOW's and our own firmware recipes, loaded strictly; which image each must give |
| `pkg/recipes` | `recipes` | pure | the tree of firmware recipes, `<model>/<stock version>/<id>.json` (`yow<release>.json` for YOW's own), read-only; YOW's own are copied unchanged (`tools/yowsync`) |
| `pkg/yow/patch` | `patch` | pure; worker and tools only | `Apply`, `Inspect`, `Repair` of firmware images, and `ApplyOverlays` (over the equally pure `pkg/overlay`, see [recipes and overlays](41-firmware-recipes-and-overlays.md)) |
| `pkg/yow/patchworker` | `patchworker` | worker rules | the `yow-patch` worker |
| `pkg/yow/yowtest/bridgesim` | `bridgesim` | test support | a simulated bridge program on the api's bridge door (section 23) |
| **Withings** | | | |
| `pkg/withings/model` | `devicemodel` | pure | what each model speaks (it embeds the firmware profile) and the measure-type table |
| `pkg/withings/proto` | `scaleproto` | pure (`pkg/shared` rules) | the form parser, the login hash (SHA‑256/MD5), the reply builders per model, `measuregrps` parse/validate/canonicalise, `ZoneTriplet` (`ctp`) |
| `pkg/withings/api` | `scaleapi` | shared contract | gateway → api DTOs and client (`ScaleCall`) |
| `pkg/withings/gateway` | `scalegateway` | frontend rules (no backend, store, db) | the HTTP handlers for `/once`, `/session`, `/measure`, `/v2/*` on the gateway |
| `pkg/withings/backend` | `scalebackend` | backend rules | the login, sessions, building the roster from our members (through an interface), the `measure` mapping into `bodyapi.Reconcile` or our unattributed readings, what a checked capture changes (`ApplyCapture`) and the captured people |
| `pkg/withings/capture` | `scalecapture` | worker rules | the `yow-capture` worker |
| `pkg/withings/capturecheck` | `capturecheck` | pure | the checks of a capture result before the backend stores it |
| `pkg/withings/scalesim` | `scalesim` | test support | the simulated scale (section 23) |
| `pkg/withings/store` | `yowstore` | store rules | the `yow_scales`, `yow_slots` and `yow_bridge*` tables only, behind a `YOWStore` interface implemented with bun on the shared `*bun.DB` |

Only the packages of these two trees may carry `// yow:mirror` comments. The simulators are imported only from tests, from each other and from `tools/yowsim`. `tools/yowsync` (16.5) reads `upstream` and `yowprofile`. `tools/yowfirmware` runs `recipe` and `patch` on image files. No package of the backend or the frontend depends on `patch` (`pkg/yow/boundary_test.go`).

### 16.2 Our code: improvements YOW needs, kept generic

These are DexaFix features. They live in our packages, are named for what they do, have **no** `yow:mirror` comments, and know the two trees only as an implementation behind an interface.

| Feature | Where | Contents |
| --- | --- | --- |
| Households and shared devices (6.5, 24) | `pkg/backend/main/internal_households.go`, `internal_devices.go`, `devices.go`, store methods on our `Store` (`households`, `household_members`, `shared_devices`, `unattributed_refs`) | the device registry, invitations and consent, the owner role, the checks for moving readings, audit and notices, the internal routes (`/internal/v1/admin/households`, `/internal/v1/users/{id}/households` and `…/devices`) |
| Readings to attribute, and moving readings | `pkg/backend/body/unattributed.go`, `pkg/backend/body/move.go`, `pkg/shared/bodyapi` (`MoveReading`, scopes `device-unattributed` and `device-move`) | the body side of 6.5, keyed by device, not by YOW |
| Pages | `pkg/frontend/handlers_devices_*.go`, `handlers_households.go`, `handlers_admin_households.go`, `handlers_household_setup.go`, templates `devices*.html`, `household*.html` and `device_setup.html`, `static/device-setup.js` | the admin, user and owner pages and the setup wizard. The wizard drives "device setup steps" offered by the api, so the YOW bridge vocabulary stays in `pkg/yow/bridge` |
| Live relay for setup helpers | `pkg/backend/main/relay.go`, table `relay_messages` (sealed payloads) | a generic browser ↔ helper message relay across api replicas, with notify through Valkey. `bridgebackend` is its first user |
| Device gateway process | `pkg/gateway` (skeleton), `cmd/serve_yow.go` | listeners, Host check, limits, mutual TLS, a secret-scoped internal client; `serve yow` composes it with `withings/gateway` and `bridge/gateway` |
| Secret-scoped guard | `pkg/backend/main` (alongside the worker-secret guard) | a route group opened by one secret only; used for `yow_secret` |
| TLS check | `pkg/shared/tlsutil`, `cmd/tls_check.go` | `dexafix tls-check` |
| Domain values | `pkg/models` | `SourceYOW`, `WithingsFamily`, the impedance measure keys |
| Calibration inheritance | `pkg/backend/body/withingsmodel.go`, `versions.go` | the two one-line changes |
| API guard | `refuseConnectedProviderName` | `yow` is reserved |
| Secrets and deploy | `cmd/secrets_init.go`, `deploy/` | `yow_secret`, the gateway certificate, the containers |
| Settings | our settings code | the YOW settings rows of section 10 (named `yow_*`, because they configure the YOW feature) |

The generic hooks (a route registrar on the backends, a provider registrar, a relay endpoint registrar) are added to our packages where they are missing, named without "yow".

### 16.3 Mount files: the only places our code imports `pkg/yow` and `pkg/withings`

| Our package | Mount file | What it does |
| --- | --- | --- |
| `cmd` | `cmd/serve_yow.go` | builds the gateway from `pkg/gateway` plus `withings/gateway`; `cmd/serve.go` calls it for single-process mode |
| `pkg/backend/main` | `yow_*.go` and `internal_yow.go` | `yow_mount.go` registers `/internal/v1/yow/*` (from `scalebackend`) behind the `yow_secret` guard and the YOW admin routes; the other `yow_*.go` files hold the provider descriptors, the bridge, household and firmware parts, and the import of a YOW backup (`yow_import.go`, read by `pkg/yow/backup` and mapped by `scalebackend.ImportGroup`) |
| `pkg/workers/builtin` | `yow_mount.go` | adds `yow-capture`, `yow-firmware` and `yow-patch` to the provider list |
| `pkg/app` | `yow_mount.go` | wires the gateway in-process for `serve` |
| `cmd` | `yow_mount.go` | passes `pkg/withings/store`'s migrations, tables and sealed columns to the store (`yowstore.Options()`, the migration domain `yow`, version table `goose_yow_version`) and gives the backend the YOW store. `pkg/store/sqlstore` itself imports neither tree: the YOW migrations live in `pkg/withings/store/migrations/` |

`pkg/frontend` and `pkg/backend/body` **import neither tree at all**.

### 16.4 Enforced by tests

- **`pkg/yow/boundary_test.go`** (`go list`, like the existing boundary tests):
  - the layer rules per row of 16.1;
  - outside the two trees only the mount files of 16.3 (and `tools/yowsim` and `tools/yowsync`) import them;
  - `pkg/yow` never imports `pkg/withings` (the bridge simulator, test support, uses the scale simulator);
  - `pkg/withings` never imports the bridge; of `pkg/yow/bridge` it takes `bridge/record` only, which its store keeps;
  - the pure packages import the standard library and each other only, and those of `pkg/yow` nothing of `pkg/withings`;
  - no production package imports a simulator;
  - `coder/websocket` appears only in `bridge/` and the bridge simulator.
- **The mirror map test** (`pkg/yow/upstream`). It walks both trees: the `// yow:mirror <path>#<symbol>` comments and `upstream/mirror.go` must agree, and every path must be in `upstream/UPSTREAM.md`'s file list. It also **fails if a `yow:mirror` comment appears outside the two trees**, so our own code is never labelled as YOW code. It checks that `THIRD_PARTY_NOTICES` holds YOW's licence and ships with the image and the release archives.

### 16.5 Updating from YOW

This is documented in `pkg/yow/upstream/UPSTREAM.md`. What is used of YOW, and what is not, is in [What DexaFix uses of YourOwnWeigh](25-yow-reuse.md).

1. **Sync command.** `go run ./tools/yowsync -commit <sha>` (a dev tool in `tools/`, not in the binary; network access only when a developer runs it):
   - it downloads the pinned and the new commit's versions of every file in the mirror map and of the `upstream/data` files;
   - it replaces `pkg/yow/upstream/data/*` (and the copied fixture in `pkg/withings/capturecheck/testdata/`), puts new or changed recipes under `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<version>.json` for YOW's own), and bumps the commit in `UPSTREAM.md`;
   - it prints a **per-symbol diff** of the YOW functions we translate (for example `scale_api.ts#newSession changed: +12 −3`), so the developer knows exactly which Go functions to revisit;
   - it lists new or removed YOW files in mirrored folders (a new model folder under `firmware/`, a new migration, a new contract version).
2. **Hand-written tables, tested against the data.** The model profiles (`pkg/yow/profile`), the model traits and the measure-type table (`pkg/withings/model`) are written by hand, and a test compares them with the embedded YOW data (the model list and `METRICS`, as `yowsync` extracts them). A difference after a sync fails that test and shows exactly what to add. `command.schema.json` and the time vectors are embedded as they are. There is no TypeScript-to-Go generator.
3. **Tests from upstream data.** The time vectors, command schema and recipes are tested directly from `upstream/data`. The ported YOW test cases are kept as JSON fixtures in the `testdata/` of their package with their YOW origin, so they can be compared with YOW's tests after a sync.
4. **Commit.** A sync lands as `chore(yow): sync with YourOwnWeigh <short sha>`. It contains `pkg/yow/` and `pkg/withings/` changes only, plus docs. A change outside them in such a commit is a sign the separation leaked.

## 17. Review of this plan: security and performance

This is a second look at sections 5 to 11 against our code. Each finding has been applied to the section named in the last column. The findings that changed the design are marked **design**.

### 17.1 Security findings

| # | Finding | Risk | Resolution | Section |
| --- | --- | --- | --- | --- |
| S1 | The pool of live one-time codes could be filled by a botnet (or one IPv6 /64) so that every scale fails to log in | high (DoS) | Issuing is limited per client address (IPv6 per /64), the pool is capped at 1024 as in YOW, and when it is full the oldest code of the busiest address is dropped first. Codes are **not** bound to an address (as in YOW); the optional `yow_bind_address` binds them | 6.1 |
| S2 | Unknown MACs could be told apart from known ones by timing (a known MAC costs a hash) | medium | A dummy hash is computed for unknown or disabled MACs; same reply, status and database or Valkey calls (small differences remain) | 6.3 |
| S3 | Inviting a member "by login name" tells an owner whether a login exists | medium (user enumeration) | The reply is identical for existing and missing logins ("If that user exists, they have been invited"); invitations show on the invited user's page only. At most 10 invites per owner per day, 20 pending per scale | 6.5, 8 |
| S4 | An owner can read body data of other members (weight, fat, impedance) | medium (privacy) | Already limited to readings taken on that scale and to consenting members. Added: an owner never sees DEXA scans, estimates or other sources; impedance and `Raw` are not shown on the owner page (weight and fat % only); the consent text states exactly this; the audit log records each owner page view per day, shown to the member | 6.5, 11 |
| S5 | Events from the bridge are untrusted input that the admin's browser renders (XSS) and the api relays (memory, parsing) | high | Every bridge message is validated against `command.schema.json` and `bridgeproto` before it is relayed, with a 64 KiB cap and a depth limit. Unknown fields and kinds are dropped. The page writes events as text (`textContent`), never as HTML. `error.message` is length-capped. A CSP `connect-src 'self'` and `script-src 'self'` apply to the wizard page | 7.2, 11 |
| S6 | The UI WebSocket and the admin routes drive flashing and `set_server`: a hijacked admin session could re-point or brick a scale | high | The UI socket checks the `Origin` header, the cookie and 2FA, as the admin routes do. `firmware.install`, `device.set_server`, `device.enroll` and `device.reveal_secret` each need a recent second-factor code from an account that has one, in addition to the typed `FLASH`. A session of an account without one is not asked for anything (accepted, goal 17). Commands are rate limited per admin and audited with their parameters (never the Wi-Fi password) | 7.2 |
| S7 | A malicious or buggy bridge could push huge binary artifacts (`artifact.*`) through the relay and the database | medium (DoS, storage) | As built, artifact chunks pass through the relay, under the 64 KiB message cap and the rate limits; only administrators send them from the browser, and the api stores only images with a pinned hash from a bridge. Store limits are in section 24.7 | 7.2, 24.7 |
| S8 | A scale with a stolen secret could fill the body database with unattributed groups | medium | Per scale: at most 500 unattributed rows (the oldest are dropped, and an owner is notified), at most 200 groups per day, at most 32 groups per upload. Every scale write is rate limited per MAC as well as per address | 6.4, 10 |
| S9 | Session ids and the login hash cross plain HTTP on the LAN for WS‑30 and WS‑50 (and, on HTTPS, firmware does not verify the certificate) | accepted | Documented limitation (threat 5 in 15.2). Added: a session is bound to its MAC, and to the address too when `yow_bind_address` is on; a session id is useless without a one-time-code login, and **a stolen session id can only upload readings for the same MAC**, never read anything or change settings | 6.1, 15.2 |
| S10 | `Raw` and the form bodies hold device data; a debug log could leak the MAC, hash or secrets | medium | The gateway and the api never log request bodies or forms. Logs hold the route, status, the model and the client address, plus the **device id and label** for a known scale (readable, so an operator can find it) or a short keyed-hash prefix of the MAC for an unknown one (never read back; section 18). A test greps the log output of the flow tests for the secret and the hash | 5, 14 |
| S11 | `yow_secret` and the gateway certificate have no rotation story | low | Both are made by `secrets init`. The api accepts two `yow_secret` lines (the first is current), as the service secret does, so a rotation needs no downtime. The certificate is reloaded within 30 s, as for the other links | 15.1 |
| S12 | The audit log could be flooded by one entry per upload group | low | One audit entry per session (with the counts), not per group. Failed logins are summarised per client address and minute | 6.4 |
| S13 | Moving readings is powerful: an owner could move all of a member's readings away | medium | Moves are limited to readings of the last 90 days taken on that scale, at most 50 per move request and 200 per owner per day, step-up each time, notified and undoable by the owner and refusable by the member | 6.5 |
| S14 | A new dependency (`coder/websocket`) | low | Pinned, `govulncheck` in CI as today, used in one package; the boundary test keeps it there | 7.4 |
| S15 | The gateway has no DB, but it can still be used as a relay for large uploads | low | Hard caps: 128 KiB body, 10 s header timeout, 60 s total per request (the bridge socket is exempt after the upgrade; section 21), at most 256 concurrent connections per listener and 8 per address; slow-loris handled by `ReadHeaderTimeout` and `ReadTimeout`. The values leave room for slow embedded TLS stacks and are tested with a throttled client | 5 |

### 17.2 Performance findings

| # | Finding | Impact | Resolution | Section |
| --- | --- | --- | --- | --- |
| P1 | A weigh-in is about 9 requests, and the login built the roster with a body-service call per member (up to 8 signed tokens and 8 calls) | high (latency, load) | **design:** the recognition weight is kept in the sealed `yow_slots.reference` (section 18) and updated when readings change, so a login does no body call (except while a slot has no weight yet; section 22). The roster (members, names, heights, ages, `cs`) is cached in the api for 60 s per scale and invalidated by any change to members, slots or users. The `/v2/*` replies are static, but **each call still checks the session** (one indexed lookup or one Valkey get), as YOW does in `requireDeviceSession`. Only `/once`, `/session new`, `/measure` and `/session delete` touch state | 6.3 |
| P2 | Comparing a login against every live code is O(pool) hashes | low | The pool is capped at 1024 and the comparison goes newest first and stops at the first match: at most about 0.3 ms of SHA‑256, and an unknown MAC costs the same number of hashes (section 6.3) | 6.1 |
| P3 | One-time codes, sessions and counters in the database per request | medium | Valkey when configured (as for sign-in). Without it, rows are keyed so every operation is one indexed statement, and expired rows are purged in batches by maintenance | 10 |
| P4 | The relay polled every 250 ms for every open socket | medium (DB load) | In-memory fast path on the same instance; adaptive polling with the index `(channel, id)`; Valkey notify when available; hard socket caps | 7.4 |
| P5 | "Readings taken on this scale" could not use an index: the device is inside the encrypted `data` column | high (owner page and the move check would decrypt every row) | **design:** a plain `device_ref` column (our device id) with an index `(device_ref, measured_at)` on `scale_readings` and `measurements`, written by `Reconcile` (body migration `00005`). The owner page is one keyset-paged query, 50 rows per page, and does not load or decrypt `Raw` | 10 |
| P6 | Each upload invalidates the estimate cache of the user and the next page view recomputes the Kalman smoother | low to medium | Unchanged behaviour (as for a Withings import). Multi-group uploads reconcile once per user, not per group. A move invalidates exactly the two users | 6.4, 6.5 |
| P7 | YOW traffic could take database connections from the pages | high | YOW calls are counted as **public traffic** for the "at most half of the connections" rule (`AGENTS.md`, Security). The api's internal listener gets a separate admission class for `/internal/v1/yow/*` (its own concurrency and queue limits, and a rate per scale address, not per gateway; section 22), so a scale flood cannot starve web or the workers | 5, 8 |
| P8 | Reconcile for a day re-reads the readings of that day | low | Unchanged: `plan()` is bounded by the day. An upload touches only the days of its groups | 6.4 |
| P9 | The gateway buffers up to 128 KiB per request for a few hundred connections | low | At most 256 concurrent connections × 128 KiB = 32 MiB worst case; the container's memory limit and `GOMEMLIMIT` are sized for it (`x-limits-yow`) | 15.1 |
| P10 | Maintenance gets more work (relay, codes, unattributed rows, invitations, firmware images) | low | One purge per table, in batches of 1000 with a pause, run by the single maintenance process, with an index on every expiry column | 10 |
| P11 | The `yow-capture` job runs once per scale and per recapture | low | At most one queued or running capture per scale; recapture is limited to once per 10 minutes; the worker has a 30 s timeout and a 1 MiB reply cap | 9 |
| P12 | Impedance and phase values make `Measurement.Values` larger | low | About 10 more numbers per WBS13 weigh-in; no change to the query paths. The estimates read `Values` only for the keys they use | 4 |

### 17.3 How this is checked

- **Security tests:**
  - the S1 pool exhaustion and the S2 timing parity (deterministic tests: an unknown MAC costs the same number of hash computations as a known one, and a failed login makes the same store, counter and audit calls);
  - the S3 identical replies for existing and missing logins;
  - the S5 oversize and malformed bridge messages are refused;
  - the S6 commands without step-up are refused;
  - the S8 quotas;
  - the S10 log grep;
  - the S13 move limits.
- **Performance tests:**
  - a benchmark for a full WBS13 session (`go test -bench`), counting database statements and body calls: the login must do no body call and a fixed small number of statements;
  - a test that proves the owner page runs one query with `device_ref` (`EXPLAIN` on PostgreSQL shows the index);
  - a test that the admission class of `/internal/v1/yow/*` sheds load without touching the other classes (P7);
  - relay: a test counts the database queries while a bridge socket is idle, and expects at most 1 per 5 s per instance.
- The numbers above (4096 codes, 500 unattributed rows, 200 groups a day, 256 connections, 64 KiB messages) are the starting values. They are constants with tests, and the ones an admin may need to change become settings in a later step. They are documented in `docs/admin/11-limitations-and-security.md`.

## 18. Hashing, sealing and plain storage

**The question for every value:** does the server ever need it back?

- **Yes:** keep it **plain** (not secret) or **sealed** (secret, encrypted so it can be opened). **Never hash it.**
- **No, it is only ever compared:** **hash** it.
- **We must find a row by a low-entropy value we also keep:** store a **keyed hash** next to it (a blind index), and keep the value itself readable too.

**Rules:**

1. **Hash only what is only compared.** Credentials, session ids and invitation tokens: random 256-bit values with the existing `hashToken` (SHA‑256, `pkg/backend/main/auth.go`). They are long random values, so a fast hash is enough, and they do **not** use the capped password-check slots (those are for passwords and would starve real sign-ins).
2. **Never hash what a later step reads.** The device secret is an input of every login hash. The one-time code is too. The MAC is shown to admins and used for lookup. The captured settings are replayed to the scale. The candidate list is shown to users. These are plain or sealed.
3. **A low-entropy identifier is never hashed with a plain hash.** A MAC has 48 bits and can be brute-forced from a SHA‑256. Where a hash of it is needed, it is an **HMAC with a derived key**, like the existing e-mail lookup (`keyEntry.index`, `derive("dexa-fix e-mail lookup")` in `pkg/store/sqlstore/crypto.go`).
4. **Do not hash payloads.** No hash of request bodies, forms or whole groups. The group is kept as sent in `Raw` instead, so anything derived from it can be recomputed later.
5. **Everything derived is versioned and recomputable.** An id carries `v1:`. A keyed blind index (the failed-login key) is never read back, so a rekey does not need to recompute it. A new HKDF label follows the existing spelling (`dexa-fix …`) and is added to the key-rotation tests.
6. **The protocol's own hash is not storage.** The login `H(mac:secret:once)` (SHA‑256, or MD5 on WS‑30 and WS‑50) is computed per request and is never stored. It costs microseconds, so no caching and no shortcuts.

| Value | Stored as | Read back later? | Why | Notes |
| --- | --- | --- | --- | --- |
| Device secret (`yow_scales.secret`) | **sealed** (main key) | **yes**, at every login | the login hash needs it; WS‑30 needs it for MD5 | never hashed |
| Captured Withings settings (`yow_scales.captured`) | **sealed** | yes, replayed to the scale | | |
| MAC (`yow_scales.mac`) | **plain**, unique | yes: login lookup, admin display, roster | an identifier, not a secret; the secret is what protects the scale | |
| One-time code | **plain** value, short TTL, with the client address kept for the issuing limit | yes, to compute the expected hash | it is on the wire anyway | no hashing |
| Scale session id | **hashed** (`hashToken`), with MAC and client address | no, only compared | a bearer token | |
| Bridge credential | **hashed** (`hashToken`) | no | a bearer token | the bridge holds the only copy |
| Bridge invitation token | **hashed** (`hashToken`) | no | single use, shown once | |
| Bridge run id | plain | yes, to compare the lease | not a secret | |
| `ExternalID` of a reading | **plain composite** `v1:<device id>:<meastime>:<kind>` | yes (debugging, recompute) | identity needs no hash; it uses our device id so the **MAC never appears in a plain body column** | replaces the earlier content hash (section 6.4) |
| `Raw` group | inside the sealed body `data` | yes | lets anything derived be recomputed | |
| Device in a reading | the MAC inside the sealed body `data` (readable); `device_ref` is our numeric id | yes | the MAC stays readable and out of plain columns | |
| `device_ref` (body) | **plain** `device:<id>`, our own numeric device id | yes | the owner page and the move check select by it. It is not the MAC and not secret, so it needs no hash, no key and no rekey pass | |
| Failed-login key (`auth_failures`) | **keyed hash** (HMAC with a key derived in the api) of MAC, and of client address | no | fixed-size keys that cannot be enumerated from the database | the existing pattern |
| Candidate user ids (`unattributed_refs`) | **sealed** | yes | shown to the owner | |
| Reference weight (`yow_slots.reference`) | **sealed** | yes, at every login | health data outside the body layer | derived copy; recomputed from the body service |
| Relay payload | **sealed**, deleted on delivery | until delivered | may carry a Wi-Fi password | |
| Impedance, phase, status values | plain numbers inside the sealed body `data` | yes | the Withings model and calibration may use them later | |
| Firmware image | not stored (streamed and hash-checked once against the **pinned** hash, then kept only for the 1-hour handover) | no | | the pinned hashes come from YOW's recipes |
| Log identifiers | known scale: device id and label; unknown MAC: first 8 hex of the keyed hash | known: yes; unknown: no | an operator must be able to find a known scale | no MAC in logs |

**Checks:**

- **Round-trip tests.** Every sealed or plain value above is read back in a test (secret → login; reference → roster; candidates → page).
- **Key rotation.** The main rekey, `db copy` and their tests include the sealed YOW values (section 21), and a mixed-key state (some rows on the previous key) still logs in and finds readings.
- **Grep test.** No code in `pkg/yow`, `pkg/withings` or the device features calls a hash on a value listed as "read back".
- **ID stability.** A golden-file test pins the `ExternalID` of sample groups, so a future refactor cannot change identities and duplicate readings.
- **Docs.** `docs/admin/10-encryption-key.md` and `docs/developer/06-key-rotation-design.md` list the new label and index.

## 19. Fit with the micro-service design

Our services own their data and talk through small contracts, each behind its own secret: web ↔ api (service secret), workers ↔ api (worker secrets), api ↔ body (body secret and signed tokens). YOW is added in the same way. This is how each rule is kept:

| Principle (`AGENTS.md`, `deploy.instructions.md`) | How YOW follows it |
| --- | --- |
| **One process, one job, one secret** | `yow` gateway: protocol edge only. `api`: every decision. `body`: readings. Workers: outgoing calls. Four secrets stay different (`yow_secret` is checked against the others at start). |
| **A service owns its data and its key** | Main DB (api): devices, members, `yow_*` protocol state, sealed with the main key. Body DB: readings, unattributed readings, `device_ref`, sealed with the body key. The gateway and workers hold no data. **No service reads another's tables**: the api reaches the body only through `bodyapi`, and the pointer rows (`unattributed_refs`) hold no body data. |
| **Contracts are explicit and versioned** | `/internal/v1/yow/*` DTOs in `pkg/withings/api` and `bridge/api`; `bodyapi` gets new scopes and one new operation (`MoveReading`); workers use `workerapi`. Changes are additive within `v1`. During a rolling update the gateway is one version behind at most (the "same version" rule of `deploy.instructions.md` applies to all containers). |
| **Stateless processes, shared state in DB or Valkey** | The gateway is stateless. Codes, sessions, counters and the relay are in the database or Valkey. The roster cache is only a cache: a stale roster can show an old name for up to 60 s, but **who may upload is always decided from the database** at `/measure`. Bridge sockets stay on one api instance each, and the relay joins them across instances. |
| **The api makes no outgoing calls** | Unchanged: capture and firmware are worker jobs. |
| **Settings in the admin UI, flags only for boot-critical values** | Only the two listen flags and `--yow-secret-file` are flags. The gateway has no database, so it **pulls its settings** (enabled, Host, TLS certificate and key) from `GET /internal/v1/yow/config` at start and every 30 s, with `yow_secret` and mutual TLS. This is the same trust the web process already has when it gets the TLS key from the api. A change applies without a restart. |
| **Fail closed and degrade on purpose** | See the table below. |
| **Optional and removable** | YOW is off by default: no gateway container, no YOW workers, and no listeners. `serve api` runs without them. Turning YOW off keeps the data. |
| **Visible in the Admin page** | The gateway reports a heartbeat to `/internal/v1/yow/heartbeat` (as workers do), so the Admin page lists it, with its version, address and last seen. The two workers appear there already. |
| **Traceable** | A request id is created at the gateway and passed through `X-Dexafix-Request-Id` to the api and body, and is in every log line. Metrics follow the existing per-process endpoints. |
| **Hardened and limited like the rest** | `read_only`, `cap_drop: [ALL]`, `no-new-privileges`, uid 568, `x-limits-yow`, rotated logs, a health check with `dexafix healthcheck`. |

**Failure behaviour:**

| What is down | What happens | Recovery |
| --- | --- | --- |
| The gateway | Pages, API and workers are unaffected. Scales get no answer and retry on their next weigh-in; they keep readings on the scale | restart; nothing is lost |
| The api | The gateway answers 503 to scales (they retry). The web shows its usual error | |
| The body service | A login still works (the reference weight is local). `/measure` answers **503 before storing**, so the scale keeps the reading and resends it. Idempotent `ExternalID` makes the retry safe | |
| Valkey (when configured) | Codes, sessions and counters **fail closed**: logins are refused, as sign-in is today | |
| The `yow-capture` worker | Only enrolment and recapture wait in the queue. A WBS06 without captured settings cannot log in (503 with the documented message) | start a worker |
| The bridge or the admin's browser | Setup pauses. Nothing else is affected, and an orphan run lease expires after 45 s | |

**Modules with ports, so a split stays possible.** Inside the api process, YOW is a module (`pkg/yow/...` and `pkg/withings/...`), not scattered code. It depends on **interfaces** that our code implements, so it could later run as its own service, as the body service did:

- `YOWStore` (its own tables);
- `Members` (the roster of a device, from the generic device feature);
- `Readings` (a thin wrapper over `bodyapi`, for reconcile and unattributed readings);
- `Relay` (the generic relay);
- `Sealer` (seal and open with the main key);
- `Clock`, `Audit` and `Limits`.

It imports no other part of `pkg/backend/main`. A boundary test enforces this list.

## 20. How the work is executed: agents first, to keep the main context small

`CLAUDE.md` says to delegate, and the work is large. The main agent **coordinates only**. It holds the design document and a short log, and does not read test logs, large diffs or YOW sources itself.

**Rules:**

1. **The design document is the contract.** Every agent prompt names `docs/developer/12-yow-design.md` and the sections it needs (not the conversation). Because step 0 puts the plan on `main`, an agent can read it from the checkout.
2. **Test, lint, coverage and validation runs always go to `haiku-triage`** (per-package coverage and merged coverage included), with the exact command. It returns only failures and uncovered lines. The main agent never runs them.
3. **Uncovered branches and repetitive table tests** go to `haiku-test-scaffold`, with the coverage report and an existing test to copy.
4. **Mechanical changes** (renames, adding the same mount call in several places) go to `haiku-bulk-edit`.
5. **Implementation goes to `general-purpose` agents, one per independent package**, with a prompt that holds: the step, the design sections, the files they own, the layer rules (section 16), "`yow:mirror` only on copies and direct translations of YOW code, inside `pkg/yow` and `pkg/withings`", "100 % coverage for your packages", and "do not commit". The main agent reviews the summary and runs `haiku-triage`, then commits.
6. **Parallel only on disjoint files.** The mount files and shared types (`pkg/models`, `bodyapi`, `workerapi`) are done first by one agent, then the packages that use them in parallel.
7. **Docs** are drafted by agents from the design document and the code **after** the code for that step exists. The main agent checks every command and flag in them against `cmd/` (golden rule 9). Plain pages (user guide, proxy recipes' text) can go to `haiku-docs`; pages that depend on behaviour are written by a `general-purpose` agent that reads the code, and are spot-checked.
8. **YOW sources** are read by `haiku-web` or a research agent, which return a short summary and quote the lines that matter. This includes the sync tool's per-symbol diffs.
9. **Review is unanchored.** After each step, `/code-review` runs in an agent, and `/security-review` after steps 3, 3b and 6. Their findings go back to implementation agents.
10. **Commits and pushes** are done by the main agent after `haiku-triage` is green, with messages from `haiku-drafter` (given the diff stat, not the diff).

**Per step:**

| Step | Parallel agents (disjoint files) | Then |
| --- | --- | --- |
| 1 | A: `pkg/models` and the two body one-liners; B: the measure-type table and its test against the embedded data | `haiku-triage` |
| 2 | A: `sqlstore` migration-domain hook, `db migrate`, `db copy` and `db rekey` hooks; B: `pkg/withings/store` with its migrations and the Valkey variant; C: our device tables and store methods; D: body migration `00005`, `MoveScaleReading`, `ClaimUnattributed`, the purge, and the `bodyapi` device-bound tokens | `haiku-triage` on SQLite, the split mode and PostgreSQL |
| 3 | A: `withings/proto` (fuzz included); B: `pkg/gateway` skeleton and `withings/gateway`; C: `withings/backend` and the secret-scoped guard with exact mTLS roles; D: `tls-check`; E: Compose, `secrets init` and `yowlink` | integrate the mount files; `haiku-triage`; security review |
| 3b | A: the devices feature in the api (members, owners, invitations, notices); B: the move and claim handlers; C: the owner routes | triage; security review |
| 4 | A: admin pages; B: user pages; C: owner pages | triage; a browser check of the pages |
| 5 | A: `withings/capture` and its provider descriptor | triage |
| 6 | A: `bridge/proto`; B: `bridge/backend` and the relay; C: `bridge/gateway` and the socket handling; D: the wizard page | triage; security review; run YOW's `--simulate` bridge |
| 7 | A: user docs; B: admin docs (with the proxy recipes run in Docker); C: developer and API docs | `markdownlint` through `haiku-triage`; `go generate` |

If a sub-agent cannot be started (for example a usage limit), the main agent tells the user and does the smallest piece itself.

## 21. Corrections from the independent review

An independent reviewer read this plan against the code. Its findings are applied in place above (names, flags, numbers, step order, the device reference, claim and move, the codes and sessions tables, the 401 and exact-role rule, `yowlink`, scope cuts). The points below need more than a one-line change and **take precedence** over any older wording.

### 21.1 Long-lived sockets

- The api's internal server has `ReadTimeout` 60 s and `WriteTimeout` 2 min (`cmd/serve_split.go`), and the web server uses `edge.WriteTimeout`. A bridge or UI socket would be cut by them. After the upgrade, the handler **clears the deadlines** with `http.ResponseController` (`SetReadDeadline` and `SetWriteDeadline` to zero) and relies on the ping lease (45 s) for liveness.
- Open sockets must not hold a slot of `internalBudget`, which counts requests in flight. Sockets have **their own cap** (section 7.4) and are released from the budget at the upgrade.
- The gateway's 60 s request cap applies to scale requests only. The bridge socket is exempt after the upgrade.
- The proxy transport for sockets is **HTTP/1.1** (the internal listeners speak h2c/h2, which has no upgrade).
- In single-process `serve` mode the socket does not go through `inproc` (section 5).

### 21.2 Relayed bridge events

Events relayed to the browser pass an **allow-list of fields per event kind** (for example `progress {step, percent}`, `result {name, ok, data-without-secrets}`, `error {code, message, retryable}`). Everything else is dropped. This keeps the Wi-Fi password and the device secret from coming back in `accepted` or `progress` events, which removing `session_secret` alone would not do.

### 21.3 Admin step-up

`needsAdminStepUp` does nothing for an admin without 2FA. The review asked for a password step-up on the risky commands on top of it; goal 17 removed that.

**21.4 Our hooks that YOW's tables need** (generic, no "yow" in their names)

- **Migrations:** `sqlstore.WithMigrationDomain(name, fs, versionTable)`. `dexafix db migrate` and `db status` handle every domain. The Down command is `dexafix db migrate down` and gets a `--domain` flag. The Down order is **YOW before our device tables**, because of the foreign keys, and `Migrate` applies the reverse.
- **Sealing:** `pkg/withings/store` needs to seal and open values, but the cipher is unexported in `sqlstore`. A small generic `Sealer` interface (`Seal(ctx, context, plaintext)`, `Open(...)`) is exposed to registered domains.
- **`db rekey` and `db copy`:** a domain registers its **sealed columns** (`table`, `column`, `row context`), and `Rekey` and `Copy` process them. Tests cover `yow_scales.secret`, `yow_scales.captured`, `yow_slots.reference` and the sealed candidates.
- **Valkey:** a generic accessor for the client, used by the YOW Valkey store.
- **Maintenance:** the main backend's maintenance purges `relay_messages`, `yow_login_codes`, `yow_sessions`, expired invitations, `unattributed_refs` and calls the body purge.

### 21.5 Owners and privacy

- The user page shows an unattributed weigh-in's weight **only to an owner**. A plain member sees that a weigh-in exists for them (time and scale) and can claim or reject it by asking the owner, or sees it when the scale named them as a candidate.
- `yow` stays a reserved source for everyone (section 4).

### 21.6 More deliverables

- a `device_notices` table (the notices of 6.5) and a `device_moves` table (the history for undo), both in the main generic migration;
- when a user is deleted, their id is removed from the sealed `candidates` of `unattributed_refs`, and their slots and memberships are removed;
- the user data export includes memberships and moves;
- the gateway appears in `dexafix info` and on the Admin workers page (through its heartbeat);
- an internal route for the YOW settings (`/internal/v1/admin/yow/settings`), and the settings are saved with the existing settings code;
- new audit action names: `household.*` (create, invite, accept, leave, owner and so on), `device.assign`, `device.move`, `device.claim`, `device.reject`, `yow.enroll`, `yow.capture`, `yow.bridge.pair`, `yow.bridge.command`, `yow.firmware.*`;
- the scoped instruction file `yow.instructions.md` covers `pkg/yow/**`, `pkg/withings/**` and `pkg/gateway/**`, and has a row in the AGENTS.md table (`guidance_test.go` checks it).

### 21.7 Cut or reduced from the first PR

- The statistical timing test and the 200-scale load test; the TypeScript-to-Go generator (section 16.5). `tools/yowsync` stays, as a small script that downloads the mirrored files and prints which of them changed.

## 22. Compatibility with YOW client software

**Goal:** a scale on YOW firmware and YOW's Python bridge work against DexaFix without changes to either. **This is not proven yet and cannot be proven without hardware.** What is known, and what is not:

| Area | Status | Risk and rule |
| --- | --- | --- |
| Scale paths, form fields, JSON replies, call order | followed from `YOW:server/ts/scale_api.ts` | A reply that differs in shape breaks a firmware parser. Replies are checked against recorded YOW replies (below) |
| Bridge pairing, socket, envelopes, commands | followed from `YOW:contracts/bridge/v1` and `YOW:server/ts/bridge.ts` | The bridge may expect behaviour that the contract does not state. Checked by running the real bridge with `--simulate` |
| Our wizard | **new**: we do not reuse `YOW:server/static/firmware.js` | The order of commands, the parameters and the waiting between steps are our reading of the contract and of `firmware.js`. A wrong sequence can fail on real hardware. The wizard follows `firmware.js` step for step, and any difference is documented |
| **HTTP framing** | **taken from YOW's capture tools**, which were run against real scales | YOW's own Node server does not fix its framing (Node and the proxy in front decide), so it is not the reference. The reference is `YOW:tools/capture_wbs13_http.py` (`response_bytes`, l.360) and `YOW:tools/capture_ws30_http.py` (`_reply`, l.62), which answer real scales: `HTTP/1.1`, **`Content-Length`**, `Content-Type: application/json`, `Cache-Control: no-store`, `Date`, and `Connection` (`keep-alive` or `close` as the request asks on the WBS13 tool; always `close` on the WS‑30 tool). The body is compact JSON (`separators=(",", ":")`, ASCII only), with a trailing newline on the WBS13 tool and none on the WS‑30 tool (**to verify** which models need which). See 22.1 |
| **TLS** | **not verified** | The patched TLS does not check the certificate, but it accepts only some versions, ciphers and curves, and it limits handshake records to 4096 bytes (`YOW:docker/README.md`, `YOW:firmware/*/patch_tls*.py`). Go's defaults (TLS 1.3, many suites, session tickets) may not work. The YOW listener uses a fixed `tls.Config` (versions, suites, curve P‑256, no tickets, no renegotiation, small records) taken from those files. `dexafix tls-check` and a test against a TLS client that imitates the firmware check it. The real values are written into the admin docs only after they were checked |
| Source address | **same as YOW** (no binding) | Codes and sessions are not bound to the client address. `yow_bind_address` (default off) is optional hardening for a fixed network |
| Lockout | **deviation** | 10 failures in 300 s as YOW, per (MAC, address) pair, plus 100 per MAC from all addresses (6.1) |
| Roster refusals | same as YOW | 503 for a WBS04 or WBS06 without captured settings, and for a WBS13/WBS05 without users. No `sp` for WBS04, WBS06 and WS‑50 without a captured roster |
| One-shot roster | **deviation** | YOW sends `sp` to WBS04, WBS06 and WS‑50 once after a change (`roster_enabled`); we send it at every login when a roster was captured. The list is always complete (captured people unchanged, members laid over them), so repeating it loses nobody, and no state has to track delivery. Unlike YOW, an unchanged captured list is also sent. Over eight, members who are not captured are left out instead of refusing the login |
| Captured people taken off | same effect as YOW | YOW leaves out a captured person who is inactive or not on the scale. We remember the number (`left`) when a member's slot with it is removed; a slot with the number again puts a member there |
| Feature mask at capture | **deviation** | YOW refuses captured settings whose `ind.fm` differs from the `feature_mask` the scale reported. We do not store the reported mask, so this is not checked. The worker sends `mfgid=0` and `feature_mask=0`, as YOW's capture does |
| `ind` | same as YOW | `fm`, `tmp`, `w` are stored values (3, 11, 1 for Body+, else 0) until captured; a captured `ctp` is used while the scale has no time zone; the reported `feature_mask` is not sent back. WBS04, WBS05 and WBS05S also get `imt`, `f` and `g`: their own captured values (none when the capture lacks one), or YOW's defaults without a capture |
| Recognition weight | **deviation** | Seeded from the body service's latest weight when slots are saved, or at a login while a slot has none (the one body call a login can make); an administrator may type another. YOW asks for it in the profile form |
| Invalid values in an upload | **deviation** | A value out of range is left out (the rest of the group is stored) and answered 200, so that the scale does not send it forever. A repeated group replaces its unassigned copy |
| Load limits | **addition** | Scale requests take a slot of the public API's budget and are limited to 10 per second (burst 60) per scale address; over it the reply is 429 or 503. In the single process the slots are counted apart from the pages' budget. The daily quota of 200 groups counts stored groups only |
| Sleep discovery | **addition**: BLE discovery recognizes Sleep names and the model-specific `003f` service. The other WPP pair is shared with WBS12. A shared pair requires a Body Comp identity for WBS12 detection. A Sleep reply or authentication challenge stops the scale session. The [local diagnostic CLI](../research/firmware-analysis/wsm02/6201/11-bridge-research.md) can also list unfiltered candidates, inspect GATT layout and probe identity. No WSM02 setup or firmware support. |
| WBS08 (Body Scan) on the server | **addition** | The server accepts WBS08 (served, and since goal 21 set up from the DexaFix bridge as well as from a pasted record) with long weigh-ins, segmental impedance/phase keys, ECG result and signal endpoints, feature replies and a per-slot pacemaker option (6.6). Its profile is not detection-only; the bridge probes it as supported and reports OTA, Wi-Fi, complete-setup and set-time capabilities. Stock 3201 and df1 3201 report no server-address command; df2 3202 reports server read/write, HTTP and HTTPS transports and a 48-byte host limit. The signal is stored raw; nothing is labelled or diagnosed. Not tried on hardware |
| Unsupported models in DexaFix's bridge | **deviation** | A scale whose only Withings service is of another model is refused with a message that names it ("This is a Withings model …, which is not supported …"). YOW's bridge says that the WPP service and characteristic were not found. The bridge probes WBS12 over its WPP pair and reports it with `supported: false`; WBS08 is supported |
| WBS08 TLS bypass recipe (df1) | **addition** | The WBS08 has a DexaFix-authored recipe, `WBS08/3201/df1`, that clears the stock server-certificate verifier (`ctx+0x24`) so a patched scale accepts the DexaFix Ed25519 leaf, as YOW does for the WBS13: one in-place byte plus the repaired container CRCs, nothing else. TLS is then encrypted but not authenticated. The recipe touches only TLS, **not the host**: unlike the WBS13, stock WBS08 builds its cloud host in code and has no owner-settable host item, so a df1 scale is pointed at DexaFix by name redirection (or the untraced MPFM redirect) — see the "Pointing a patched WBS08 at DexaFix" part of [stock TLS verification](31-stock-tls-verification.md). It is `releaseStatus` candidate and unverified on hardware. Stock and df1 both report 3201, so the probe cannot tell them apart. See also the [WBS08 TLS analysis](../research/firmware-analysis/wbs08/3201/09-tls.md) |
| WBS08 BLE owner-host recipe (df2) | **addition** | [`WBS08/3201/df2`](31-stock-tls-verification.md) includes the same verifier bypass and adds WPP command `0x170` (read, write, staged write, slice read), the stock WPP dispatcher hook, the restricted-command gate allowance, and hooks in the in-code host builder and URL-scheme choice. Owner and staging records live in DBLIB items `0x1f0` and `0x1f1`; the application is expanded by 4096 bytes at its end and reports version 3202. The OpenThings setup-window `write_allowed` gate is not replicated, and bootloader acceptance, the unused item ids and every hook are unverified on hardware. The wizard preselects df2 (newest version) and lists both recipes. |
| Scale observations | **addition** | The backend records only successful identity replies to a pending probe on its paired bridge socket. This adds an administrator-only inventory without changing discovery, firmware lookup or the bridge contract. |
| Unsupported scale calls | **addition** | An administrator can opt in to observing calls to scale paths or actions DexaFix does not serve. The reply, including 404, is unchanged; observation is asynchronous and bounded. Only calls with a valid active session are recorded unless a second switch includes unverified calls. The sanitized patterns are shown under Admin → Scale unsupported calls and purged after 90 days. |
| Time zone and `ctp` | followed | Tested with YOW's `contracts/time/v1/vectors.json` |
| `/v2/*` replies | minimal, as YOW | Per model; WBS06 replays captured data |
| Firmware offers | never sent, as YOW | |
| Ports | fixed 80 and 443 on the scale | The bridge's server URL may carry a port for pairing; to be verified in `YOW:bridge/src/yow_bridge/application.py` |

**How compatibility is checked:**

1. **Recorded exchanges as golden tests.** Request and reply pairs from YOW's own tests and tools (`YOW:server/ts/tests/*.test.ts`, `YOW:tools/capture_wbs13_http.py`, `YOW:tools/capture_ws30_http.py`, `YOW:contracts/withings/ws30-baseline.sanitized.json`) become fixtures in the `testdata/` of the packages of section 16. Our replies must equal the recorded ones for the same inputs (after removing the values that differ by design, such as session ids).
2. **A differential run against YOW's own server.** During development, YOW's Node server (`YOW:server/ts`, run from a separate directory, never inside the workspace) and DexaFix are given the same scripted scale session and the same scripted bridge session. A dev tool compares the status codes, headers and JSON bodies. Every difference is either fixed or listed here with the reason.
3. **YOW's conformance tools** against our YOW listener: `YOW:tools/check_worker_scale_api.py` for a scale session, and the bridge in `--simulate` mode for pairing and the wizard (`YOW:bridge/src/yow_bridge/simulation.py`, `YOW:tools/check_bridge_integration.mjs`).
4. **A firmware-like client test.** A small Go test client sends the scale's requests in the scale's style (HTTP/1.1, **chunked request bodies, duplicate headers and trailers** as the capture tools record them, small writes, TLS 1.2 with the allowed suite only) against the TLS listener.
5. **Hardware acceptance.** `YOW:docs/hardware-acceptance.md` lists the checks YOW runs on real scales. We repeat them on at least a WBS13 or WBS06 when we can, and **until then the PR states that real scales were not tested**. The docs mark each model as "tested" only after that.
6. **A compatibility table in the admin docs** with the YOW commit and version each part was checked against, and the models tested on hardware. `docs/developer/14-yow-internals.md` explains how to repeat the checks after a YOW sync.

Goal 18 removed YOW's bridge: the rows about pairing, the bridge socket and the wizard are now about `dexafix-bridge` only.

**Rule:** any change that makes us deviate from YOW's observable behaviour is listed in this section, with a setting to turn it off when it could keep a scale from working.

**DexaFix's own bridge** is compared with YOW's by `tools/yowcheck` ([how](14-yow-internals.md#yow-check)). The one intended difference is the firmware: ours builds none. The server sends it the image it holds (24.7), so during `firmware.generate` the panel is told of the server's work instead of the bridge's stages, and the image has the server's file name. On the simulated scale the two bridges send the same bytes. This says nothing about real hardware. Both bridges are walked over Bluetooth LE and, since the Classic phase, over Bluetooth Classic too (WS-30, WS-50 and a Body on 551); that comparison still covers the protocol only, never the radios, which no automated test can reach.

## 23. Simulators in our own tests

YOW has a simulated bridge (`--simulate`, `YOW:bridge/src/yow_bridge/simulation.py`) that runs the whole setup without Bluetooth. We build the same for **both** YOW clients, in Go, and use them in every test level. Then the scale protocol and the bridge flow are tested end to end without hardware, in CI, on every commit.

**The packages** (test support, `pkg/withings/scalesim` and `pkg/yow/yowtest/bridgesim`):

| Package | What it simulates | Behaviour |
| --- | --- | --- |
| `pkg/withings/scalesim` | A scale, per model (WBS13, WBS05, WBS05S, WBS04, WBS06, WS‑30, WS‑50) | Holds a MAC, secret, firmware version, host and transport. Plays the **model's real call order** (`/once`, `/session`, `/v2/event`, `/v2/summary`, `/measure`, `/v2/measure`, `/v2/screen`, `/v2/feature`, `/session delete`), with SHA‑256 or MD5 as the model needs. Uploads weigh-ins that the test scripts: a known user, an unsure user (none or several `userid`), a bad clock, a resend, a WBS13 weigh-in with impedance and phase. Reads the roster and the time from the reply and checks that it fits (for example that the recognition weight and `ctp` are present). **Behaves like firmware**: HTTP/1.1 only, no chunked responses, small writes, no HTTP/2, TLS 1.2 with the allowed suite only, no certificate check, a 4096-byte handshake limit, and retries after a failure |
| `pkg/yow/yowtest/bridgesim` | A bridge program (on our bridge door) and the device it talks to over Bluetooth | A WebSocket client that does the real pairing (invitation, exchange, bearer credential, run header) and then answers the **full command set** from `commands.json` with a **simulated device state machine**: scan and candidates, connect, probe, read configuration, firmware generate, inspect and install (with progress events and the `FLASH` confirmation), set server, connect Wi-Fi, set time, reveal secret, enroll (a real `YOW-BLE-device-v1` or `YOW-Classic-device-v1` record), complete setup. It can **inject faults** on request: a dropped socket, a ping timeout, a 401 after revoke, a second run (409), an `error` event with `retryable` true or false, a message that is too large, malformed or has an unknown kind, a slow device |

**Rules:**

1. **Independent of the code under test.** The simulators build requests and check replies with **their own small encoders** and with YOW's data (the embedded schema, the time vectors, the recorded exchanges). They do **not** import `scaleproto` or `bridgeproto` for hashing, parsing or replies. Otherwise a mistake in our protocol code would be copied into the test and never found. A test of the simulator itself runs it against YOW's recorded exchanges.
2. **Test support only.** The packages are imported from `_test.go` files, from `tools/yowsim` and from other `yowtest` packages, and nowhere else. The mount test (section 16.4) fails if production code imports them.
3. **Fully covered.** They are packages like the others: 100 % statement coverage from their own unit tests (section 14).
4. **Deterministic.** A seeded random source, a fake clock and scripted scenarios, so a failure is repeatable. No sleeps: waits use the fake clock.
5. **Scenarios are data.** A scenario is a short list (`login`, `upload{user, weight, impedance}`, `drop`, `resend`, `bad-clock`, `unknown{path, action}` …) in a table test, so adding a case is one line.

**Where they are used:**

| Level | Use |
| --- | --- |
| Unit tests of `withings/backend` and `bridge/backend` | the simulators drive the handlers directly |
| Backend flow tests (plain) | a `scalesim` WBS13 session and a WS‑30 (MD5) session against a real backend with an in-memory SQLite and the body service in process. They check that the readings, the measurements with the impedance keys, the estimates and the recognition weight come out right. A `bridgesim` run pairs, enrols and completes setup, and the scale then logs in with the enrolled secret |
| Gateway tests | the `scalesim` firmware-like client against the YOW HTTP and TLS listeners: response framing as in 22.1, chunked requests accepted, ALPN, TLS limits |
| Split tests (`DEXAFIX_TEST_SPLIT=1`) | the same scenarios across a real TCP split: gateway → api → body, with the gateway's secret and mutual TLS |
| Security tests | the fault injections: replayed and expired codes, a wrong hash, the lockout, a stolen session id from another address, oversize and malformed bridge messages, a revoked or expired credential, a second bridge run, an unconfirmed `FLASH` |
| Owner and move tests | two simulated scales with several members and a weigh-in that the scale attributes to the wrong person |
| Wizard tests | the wizard page and the UI socket against `bridgesim`, from pairing to completion, including the retry after a retryable error |
| Manual run | `tools/yowsim`, a small command (not part of the `dexafix` binary) that runs a scenario file against a running server: `go run ./tools/yowsim scale --url … --model WBS13 --scenario weighin.json` and `… bridge …` |
| Cross-check with YOW | YOW's own Python bridge with `--simulate` and `YOW:tools/check_worker_scale_api.py` still run against our server in the manual run (section 22). They show that **our simulators and YOW's agree**: any scenario where they differ is a bug in one of them and is resolved by reading YOW's code |

**Scope in the steps:** `scalesim` is built in step 3 (the scale protocol and the gateway), `bridgesim` in step 6 (the bridge broker and the wizard). Steps 3b, 4 and 5 add scenarios (owners, pages, capture) to them. Each step's tests use the simulator from the start, and an agent that adds a feature adds its scenario to the simulator in the same commit.

### 22.1 Response and request framing

**Responses** (scale routes) copy the capture tools' format:

- status line `HTTP/1.1 <code> <reason>` (`200 OK`, `400 Bad Request`, `403 Forbidden`, `503 Service Unavailable`, and the others we use);
- `Content-Type: application/json`, `Content-Length: <bytes>` on **every** reply (the body is built in memory first, so it is never chunked), `Cache-Control: no-store` and `Date`;
- `Connection: close` always for WS‑30 and WS‑50. For the other models, as the request asks (`keep-alive` by default on HTTP/1.1, `close` when the request says so or is HTTP/1.0);
- the body is the same compact ASCII JSON as YOW (no spaces, non-ASCII escaped), with the trailing newline only where the model's tool has it;
- errors for a wrong `Host` (403, `Unrecognized Host header`), a path that is not a scale route (404, `Not Found`) and a too large body (413, `Request too large`) are YOW's plain-text bodies, as in `YOW:server/ts/local.ts`.

**Server settings** for the YOW listeners: HTTP/1.1 only (no h2c, no h2 and no HTTP/3; the TLS listener offers only the ALPN `http/1.1`), a read timeout and header timeout that leave room for a slow scale, and no `Server` header added by us.

**Requests** from real scales are untidy (`YOW:tools/capture_wbs13_http.py` saves "chunk framing, duplicate headers and trailers"). The listener accepts chunked request bodies, duplicate headers and trailers, rejects an ambiguous `Transfer-Encoding` plus `Content-Length` as YOW's tools do, and has the 128 KiB cap. Go's `net/http` is stricter than a tolerant parser in a few cases, so the **recorded raw requests** from YOW's capture fixtures and tests are replayed byte for byte against the listener in a test.

**Header order.** The gateway does not use Go's HTTP server to answer: it writes the response bytes itself, in the order `Date, Content-Type, Content-Length, Cache-Control, Connection` of YOW's tools.

## 24. Households and the firmware store

This section takes precedence over 6.5 (owners per scale), 7.1, 7.3 and 7.5 (one bridge, admin only), S7 in 17.1, `yow-firmware` in 9 and 21.7, and the firmware row in 18.

### 24.1 Decisions

- A **household** is a group of users with **owners** and **members** who share devices. A device belongs to at most one household.
- Every household owner can register devices with their own bridge, and several owners can do so at the same time. The Python bridge is unchanged.
- An admin setting says who may create a household: administrators only (default) or any user.
- Risky owner actions need the second factor for a user who has one, and no password (goal 17). Nobody is forced to turn 2FA on.
- Optionally, firmware goes through our server and is kept for a set time, both stock and patched.

### 24.2 Data model

Main schema, in `00014_shared_devices.sql` (SQLite and PostgreSQL):

| Table | Columns | Notes |
| --- | --- | --- |
| `households` | `id`, `name`, `created_by` (plain number), `created_at`, `updated_at` | the name is plain, like a device label |
| `household_members` | `household_id` and `user_id` (pk, both cascade), `owner`, `state` (`pending`, `active`, `declined`), `invited_by`, `invited_at`, `accepted_at`; index on `user_id` | membership is of the household, not of one scale |
| `shared_devices` | plus `household_id NULL REFERENCES households(id) ON DELETE SET NULL`, indexed | NULL is an unbound device: no members, no slots |
| `device_notices` | `device_id` becomes nullable; plus `household_id NULL` (cascade) | an invitation or a removed scale has no device |

`unattributed_refs`, `relay_messages`, `device_moves` and the body schema do not change.

YOW schema, in `pkg/withings/store/migrations/*/00001_init.sql`:

| Table | Change |
| --- | --- |
| `yow_bridges` | plus `user_id`, `household_id`, `created_at`; partial unique index on `(user_id, household_id)` where not revoked. `household_id` 0 (an administrator's pairing for no household) is a slot of its own |
| `yow_bridge_invitations` | plus `user_id`, `household_id` |
| `yow_firmware` | new, see 24.7 |

**Rules:**

- A household has at most **8 active members** (`MaxHouseholdMembers`, replacing `MaxActiveDeviceMembers`) and 8 devices. Every member therefore fits on every scale, unless people captured from Withings take the places.
- The invitation, 30-day cooldown, pending limit, neutral reply and last-owner rules stay as in 6.5. The lock is on the household row.
- **Consent is for the household**: all its scales, now and later. The invitation says that:
  - owners see and can move readings taken on its scales;
  - owners can write into the member's account, by assigning a weigh-in without an owner and by importing a YourOwnWeigh backup;
  - the member's name, height, age, sex and latest weight are sent to those scales;
  - an owner who set up a scale could technically read that list.
- **Slots** (`yow_slots`) stay per scale. Joining adds a slot on every scale of the household. Binding a scale adds a slot for every active member. Leaving removes them all. A slot user must be an active household member, so the slot editor no longer creates members.
- **Moves and assignments** work as before. "Active member of the scale" now means active member of the scale's household, checked before each reading. Moves stay within one device, not between two scales of a household.
- **A bound device never changes household.** To move it, remove it and enrol it again, which gives a new device id. The new household can then never reach old readings, moves or waiting weigh-ins. An admin can bind an unbound device.
- **Removing a scale** (owner or admin) works as `yowAdminDelete` does today: unassigned weigh-ins go, readings stay with their people.
- **Deleting a household** first removes its scales in that way.
- **The last owner** cannot leave while there are other members. An owner who is alone deletes the household instead.
- **Deleting a user** who was the last owner leaves the household without one. Nobody is promoted automatically, because ownership gives access to body data; the Admin page flags it. If nobody is left, the household is removed and its scales become unbound and disabled.

### 24.3 Who may do what

"Step-up" is a recent code from a user who has a second factor, and nothing for one who has not.

| Action | Admin | Owner | Member | Other user |
| --- | --- | --- | --- | --- |
| Create a household | yes | setting | setting | setting |
| Rename, invite, remove a member | yes | yes | no | no |
| Give or take the owner role, delete the household | step-up | step-up | no | no |
| Accept, decline, leave | own | own | own | own invitation |
| Edit a scale's label, time zone, slots; switch it off | yes | yes | no | no |
| See readings taken on a scale | only as an owner | yes | own | no |
| Move readings | only as an owner | step-up | send back own | no |
| Write into a member's account: assign a weigh-in without an owner | only as an owner | yes | claim own | no |
| Write into a member's account: import a YourOwnWeigh backup (adds only, never changes) | only as an owner | password and recent code | no | no |
| Pair a bridge for a household | step-up | step-up, own household | no | no |
| Flash, set server, enrol | step-up | step-up | no | no |
| Flash an unknown image, upload an image, reveal the secret | step-up | **no** | no | no |
| Flash a shipped recipe's image | step-up | step-up | no | no |
| Remove a scale | step-up | step-up | no | no |
| Recapture | yes | yes, limited | no | no |
| Bind an unbound scale, list and revoke any bridge | yes | no | no | no |
| Firmware list, download, fetch, delete, patch, verify | step-up | no | no | no |

A creator who is not an administrator becomes the first owner. An administrator may name another first owner, who is added directly, told by a notice and audited.

`needsAdminStepUp` and its cookie become generic (`needsSecondFactor`). Owner routes that need step-up use a guard that answers `CodeStepUp`, and the frontend shows the existing code page. The code is asked once per window.

**Deviation, firmware list and download:** as built, the two `GET` routes of the firmware store need an administrator who passed the second-factor step-up, as do fetch, delete, patch and verify.

### 24.4 One bridge per person and household

A person who owns several households keeps a paired bridge for each, all connected at once. YOW's Python bridge is unchanged: one running copy pairs once, so each household needs its own copy.

- **Pairing.** An invitation is made by a user for one household and stores both ids. A new invitation ends only that user's earlier ones for the same household. The exchange copies the ids to the bridge row and revokes only that user's earlier pairing for that household, in one transaction. "Another bridge is live" (409) means another live bridge of the **same user and household**. An administrator's pairing for no household (0) is a slot of its own.
- **Broker.** `Broker` keeps the shared parts (store, relay, clocks). Everything now single moves to a `line` per `helper_id`: socket, snapshot, run, pending commands, wanted enrolments, relay cursor and pace. A panel belongs to a user and a household and is attached to that line. Its client id starts with both, so that a command cannot name a panel of another household.
- **Routes.** `commands`, `revoke`, `status` and `ui-socket` take `?household=N` (0 or none: no household). The api checks on every call that the user is an administrator (and the household exists, or is 0) or an active owner of it. A refused user has any pairing they may no longer have revoked. The bridge never names a household.
- **Relay.** The channel is `yow-bridge:<helper_id>`. Trimming is by age or by count **within the channel**, not by `id - 256`, because ids are shared by all channels.
- **Isolation.** An event goes only to panels of the user and household that paired that bridge, also when both households are the same person's. Snapshots and operations are broadcast per line, never to all panels. A command is accepted only when its user and household are the bridge's, checked when it is posted and again on the instance that holds the bridge. Administrators see that a bridge exists (user, household, last ping) and can revoke it, but do not see its events.
- **Status.** `status` also lists every household the user has a pairing for, and whether it is connected; the wizard shows it.
- **Loss of rights.** On every ping (10 s) and every panel recheck (30 s) the api asks whether the user is still an active owner of the household, or an administrator, and whether YOW is on. If not, the pairing is revoked and both sockets close. Demoting or removing a user revokes at once, for that household only; deleting the user revokes all their pairings.
- **Command list per role.** Owners may not send `device.reveal_secret` or `artifact.*`, or use `FLASH UNKNOWN`. Their `firmware.install` must name the image of a shipped recipe of the model (the default is preselected in the set-up wizard), and their `device.set_server` host must be that of the YOW public origin. A recipe marked custom or candidate shows a warning. These rules protect honest owners from mistakes: an owner with their own computer can do anything to their own scale.
- **Limits:**

| What | Limit |
| --- | --- |
| Bridge sockets per pairing | 2 (one plus a reconnect) |
| Bridge sockets per user, per instance | 4, over all households |
| Bridge sockets per instance | 32 |
| Panels | 4 per pairing, 8 per user, 128 per instance |
| Commands | 20/s per pairing |
| Events | 100/s per bridge, as today |
| Invitations | 10 per user per day, over all households |

### 24.5 Enrolment and scale takeover

The household comes from the **bridge row**, never from the browser or the bridge's message. The api checks again at that moment that the user is an owner. It accepts a record only as the reply to that user's own pending `device.enroll`.

| The record's MAC is | Result |
| --- | --- |
| unknown | a new device bound to the household |
| on a scale of the same household | secret and versions are updated |
| on a scale of another household | **refused**; nothing is written; its owners get a notice, at most one a day |
| on an unbound scale | refused for an owner; an administrator may continue |

- A MAC is broadcast over Bluetooth and a record can be forged, so knowing it proves nothing. Without this rule, enrolling a neighbour's MAC would replace the scale's secret.
- The refusal says only "This scale is already registered on this server. Ask its owner or an administrator to remove it first."
- The unique MAC closes the race between two enrolments: `ErrDeviceMismatch` becomes the same refusal, and the empty device is removed.
- A forged record can also **reserve** somebody's MAC. An administrator removes such a scale.
- Limits per user per day: 5 new scales and 20 enrolment attempts.
- Pasting a record stays administrator only.

### 24.6 New threats

| # | Threat | Control |
| --- | --- | --- |
| H1 | An owner logs in to the gateway as the scale with its secret: reads the roster, uploads readings | Accepted inside a household and stated in the consent text. The secret opens that scale only. A removed owner still knows it and it cannot be changed, so the docs say to remove the scale if that person is not trusted |
| H2 | A hostile bridge sends forged events | Allow-list (21.2), per-line isolation, socket limits, `textContent` in the page |
| H3 | A stolen owner session flashes or re-points a scale | Step-up on pairing and on each risky command; audit; notice to the household's other owners |
| H4 | Non-admins make our worker call Withings with forged records | Captures: 1 per scale per 10 minutes, 3 per household per day, 20 per server per day for non-admins, all in the database |
| H5 | A second-hand scale brings the previous owner's people from Withings | Owners see only how many places are taken, never names or values |
| H6 | An owner fills the server with scales or weigh-ins | 8 devices per household, plus S8 per scale. Gateway traffic keeps its own admission class |
| H7 | A bridge plants a bad image in the shared store | Only bytes whose SHA-256 is pinned are stored from a bridge |
| H8 | The firmware worker is used to reach other addresses | Host allow-list, `netguard`, no redirects, size cap, administrators only |
| H9 | Household invitations are used for spam or to find accounts | The neutral reply and 10 per user per day, now counted across all households |

`windowQuota` counts in memory per instance. The new daily limits use `AddAuditEventCapped` instead.

### 24.7 Firmware store

See [How YOW patches firmware](22-yow-firmware-patching.md) and [Finding what to patch](23-yow-firmware-discovery.md) for how YOW itself builds and validates the images this store holds and transfers.

**Pins.** `pkg/yow/profile/firmware.go` holds, per model, YOW's stock and patched version, size, SHA-256 and the stock URL, taken from the recipes (MIT). Each recipe file gives exactly one patched image: a complete recipe starts from Withings' stock image, a derived recipe from the stock image or from the result of a complete recipe in the same folder. The recipes live at `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<release>.json` for YOW's own), copied byte for byte, patch data included; DexaFix's recipes use the canonical `DexaFix-recipe-v2` format (older `DexaFix-image-v1` and `DexaFix-recipe-v1` files are still read); the `yow-patch` worker applies them. A reference names a recipe within its model: `<stock version>/<id>`; an empty reference is the model's default, the recipe whose output matches the pin. A test keeps the pins equal to those copies ([what DexaFix uses of YOW](25-yow-reuse.md)). All pinned images are between 0.7 and 1.3 MB.

**Table `yow_firmware`:** `sha256` (pk), `model`, `version`, `kind` (`stock`, `patched`), `origin` (`recipe`, `bridge`, `lookup`, `url`, `catalogue`, `patch`, `custom`, `upload`), `verified` (`pinned`, `sha1`, `none`), `size`, `source_url`, `stored_at`, `stored_by`, `data` (`BLOB`, `BYTEA`). An image uploaded by an administrator through the Firmware page's **Upload firmware** form is stored as `stock`, origin `upload`, verified `none`, with a positive stock version; the bytes are checked only for size (at most 40 MiB) and their SHA-256.

- **In the database, not in files.** The api containers are read-only and may be several; backup and `db copy` then work as usual.
- **Not sealed.** Firmware is public vendor code, not personal data. The hash is checked on every read.
- **Limits.** 2 MiB for an image a bridge can take, 40 MiB for one that is only stored (the largest known image, the Aura dock, is about 34 MB), 64 images and 120 MiB in all. A full store refuses; it never deletes silently.
- **Retention.** Maintenance deletes images whose `stored_at` is older than the setting; 0 keeps them. Storing the same image again renews the date.

**Set-up flow with the store on.** (Goal 18: the store is always on and the bridge makes no image, so only the server's path remains.) Step 4 of the wizard shows a firmware recipe list, filtered by the probed model: the description, whether it is the model's default (preselected), and a "not tested on hardware" warning. The choice is hidden when the model has only one recipe. Anything an image from a shipped recipe classifies as `known_release`, so an owner may install it with `FLASH`, including DexaFix recipes and non-default YOW releases. The browser sends `firmware.generate` for the chosen reference, the instance that holds the bridge decides:

1. **The patched image of that recipe is stored:** the api sends it with `artifact.begin`, `artifact.chunk` (32 KiB) and `artifact.finish`, then answers the panel as if `firmware.generate` had succeeded. The bridge downloads nothing from Withings.
2. **It is not stored:** the command goes to the bridge, which downloads and patches with that recipe. When the result names a pinned hash, the api reads the image with `artifact.read`, checks size and hash, stores it, and only then passes the result on. The panel shows "Saving a copy". If the copy fails or takes over 60 s, the result is passed on anyway.
3. In both cases a `yow.firmware` job is queued when the recipe's **stock** image is missing and the store has room, at most once an hour and 4 times a day for each model and recipe, counted in the database whoever asked and however earlier jobs ended.

- In both cases, when the patched image is missing and the stock image is stored, the build of it is queued too (below), at most once an hour and 4 times a day for each model and recipe. This set-up does not wait: it goes to the bridge, and a later one gets the server's copy. Automatic building on stock arrival still builds only the default; other recipes are built when chosen in a set-up, or with **Patch** / **Patch all**.
- A patched image therefore comes from the `yow-patch` worker or from a bridge.
- The bridge runs one task at a time, so other browser commands are refused during a transfer, except cancel and describe. Transfer commands have their own reply address (`srv-…`), which never reaches a panel or the relay. A page that is reloaded meanwhile finds the transfer as the `activeOperation` of the snapshot, can cancel it, and gets its progress and its result: these go to every panel of the bridge's holder, not only to the one that asked.
- An image whose hash is not pinned is flashed as before, but not stored.
- With the store off, YOW's bridge makes its images as before.
- A DexaFix bridge makes no image, so its `firmware.generate` is never forwarded (section 25).
- A Sleep mat (WSM02) is prepared in the same way, for an owner of the household. Its image is sent with `sleep.artifact.begin`, because `artifact.begin` names scale models only, and `sleep.install` takes only a pinned patched build.

**Worker provider `yow-firmware`, kind `yow.firmware`** (`pkg/yow/bridge/firmware`). The image returns in the job result as base64, well inside the 64 MiB worker body limit, so no chunk API is needed. It is written to `yow_firmware`; the stored job result holds only hash and size.

| Mode | Input | Check |
| --- | --- | --- |
| `pinned` | model | the pinned URL, size and SHA-256 |
| `lookup` | a registered scale, or MAC, secret, model code, current version and manufacturer id typed by an administrator | the SHA-1 that Withings sends over verified HTTPS |
| `url` | a `https://cdnfw.withings.net/…` address pasted by an administrator | none; shown as "not verified" |
| `known` | a device and version of the list in `pkg/withings/model/firmware.go` (our own, not a YOW copy), or all that are not stored | the listed size and SHA-256; without them HTTPS only, shown as "not verified" |

- The worker tries HTTPS first. Plain HTTP is allowed only when a hash is known beforehand.
- A typed secret is only in the sealed job payload, which is cleared when the job ends.

**Worker provider `yow-patch`, kind `yow.patch`** (`pkg/yow/patchworker`; `pkg/backend/main/yow_patch_mount.go`). The job row holds the mode, model, recipe or image hash and who asked. The lease reads the image bytes from the store, which checks their hash. The stored result holds the hash and size, or the report of a check, never the image.

- **Build** (`patch`): the worker applies YOW's, OpenThings' or a DexaFix recipe, complete or derived. The api computes the size and SHA-256 itself and keeps the image only when they are the recipe's. A YOW or OpenThings release gets origin `patch`, verified `pinned`; a DexaFix recipe gets origin `custom`, verified `none`.
- **Check** (`inspect`): the report names the version, bootloader, class (`known_release`, `known_stock` or `custom`) and release status. A failed check is a failed job that names the check. The page takes the latest check of an image from the latest 200 patch jobs, so it goes when the job history does.
- **Automatic** (YOW's releases only): when the `yow-firmware` worker stores a pinned stock image (no cap of its own; one job of the same thing waits at a time), and from a set-up (the caps above). No worker or a full store is logged and fails nothing.
- A damaged stored stock image makes the job fail and say so. It is not deleted by itself.
- **DexaFix recipes** live at `pkg/recipes/<model>/<stock version>/<id>.json` (complete, or derived with base `stock` or another complete recipe in the same folder), in the canonical `DexaFix-recipe-v2` format, changed only by pull request, sealed with `yowfirmware seal`; a derived recipe writes inside the application only, and an image built from one may be installed from the set-up flow with `FLASH`.

**What the lookup can and cannot do.** It follows `lookupWithingsFirmware` (`YOW:server/ts/withings_protocol.ts`): log in at `scalews.withings.net` as the scale and read `syp.blc` (URL) and `syp.sha1` from the session reply. A WBS08 logs in at its factory host `wbs08-ws.withings.net`, and the worker trusts that host's `CN=WBS08` model CA.

- It needs the MAC and secret of a **real scale of that type**. There is no list of models or versions. An administrator saves them per model, with the scale's client certificate where the model needs one, as that model's lookup settings (the frontend accepts the certificate and key as uploaded files and converts them to PEM); the page offers a dropdown of the models whose settings are complete. A lookup that names only the model uses the saved MAC and secret. The list includes a model with a recipe but no pin (the WBS08), so its lookup settings can be saved as well.
- Withings may answer without an offer, for example when the reported version is current. A lookup may name a reported version; whether a lower one always gives an offer is **not known**.
- WBS13 needs a client certificate from inside the scale, according to YOW's notes, and newer models may too. The page reports this and refuses a lookup of a model that needs one until the certificate is saved.
- YOW's form accepts model codes of 2 to 4 letters and 2 digits, so WBS05S cannot be looked up.
- Images of a type without a recipe can be stored and downloaded, not flashed. The `url` mode, a firmware address on `cdnfw.withings.net`, remains in the internal API; the admin page fetches through the known list and the lookup dropdown only.

**Audit.** Store, download, send to a bridge, fetch and delete are audited with hash, model and version, and so are a built image (`yow.firmware.patch`) and a request to patch or check (`yow.firmware.patch_asked`, `yow.firmware.verify`). The store has no public or owner download.

### 24.8 Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `household_creation` | `admins` | `admins` or `users`; a non-admin may own at most 3 households |
| `yow_firmware_store` | on (unset means on; a saved "off" stays) | firmware goes through the server and is kept (removed by goal 18: always on) |
| `yow_firmware_days` | 90 | days to keep an image; 0 is without end |

Turning the store off stops storing and sending. Kept images stay available to administrators until they expire or are deleted.

### 24.9 Routes and pages

Internal API (`/internal/v1`), each authorised again in the api:

| Route | Guard |
| --- | --- |
| `GET`, `POST /users/{id}/households` | own data; creation by the setting |
| `GET`, `POST`, `DELETE /users/{id}/households/{hid}` | member; owner; owner with step-up |
| `GET …/{hid}/unassigned`, `POST …/{hid}/devices/{device}/unassigned/{uid}/assign` | owner; the device must be bound to the household |
| `POST …/{hid}/members`, `…/answer`, `…/leave` | owner; the invited user; member |
| `POST`, `DELETE …/{hid}/devices/{device}`, `POST …/capture` | owner (delete with step-up) |
| `POST /bridge/invitations` (household in the body), `/commands`, `/revoke`; `GET /bridge/status`, `/bridge/ui-socket` (household in `?household=N`) | owner of the household, or administrator |
| `GET`, `POST`, `DELETE /admin/households…`; `POST /admin/yow/scales/{id}/household` | administrator |
| `GET /admin/yow/bridges`, `POST …/{helper}/revoke` | administrator |
| `GET /admin/yow/firmware`, `GET …/{sha256}`, `POST …/fetch`, `POST …/upload`, `POST …/patch`, `POST …/{sha256}/verify`, `DELETE …/{sha256}` | administrator with step-up |

`/users/{id}/devices/…` keeps the slots, weigh-ins, readings and moves. Its `members`, `invites` and `leave` routes, `/admin/devices/{device}/owners` and `/admin/yow/bridge/*` are removed.

| Page | Change |
| --- | --- |
| `/u/{id}/households` | new: my households, invitations with the consent text, create |
| `/u/{id}/households/{hid}` | Overview: for owners the unassigned weigh-ins of all its scales, problems, devices and people; a member who is not an owner has this page only |
| `…/{hid}/people`, `…/devices`, `…/settings` | owners: members, invitations and profiles; one row per scale or mat and the YOW import; rename, leave, delete |
| `…/{hid}/sleep/{device}` | owners: the page of one Sleep mat |
| `/u/{id}/devices/add` | the one way to add a device: what (scale or Sleep mat), where (household, or create one), then the wizard |
| `/u/{id}/households/{hid}/setup` | the wizard for owners (`?kind=sleep` for a Sleep mat) |
| `/admin/scales/setup` | the same wizard with a household to choose |
| `/u/{id}/scales`, `/u/{id}/scales/{scale}` | keep readings and slots; lose invitations and members |
| `/admin/households`, `/admin/households/{hid}` | all households, owners, "no owner" warning; a page per household |
| `/admin/scales`, `/admin/scales/{id}`, `/admin/sleep/{id}` | scales and mats with their household, live bridges; a page per device, where an unbound scale is bound (`/admin/sleep` redirects to the list) |
| `/admin/firmware` | new: images, fetch forms, upload by hand, patch and verify, download, delete |

**Unassigned weigh-ins are a household matter.** The list merges the newest first of each scale (at most 8) with one cursor, names a scale it could not read, and assigns by the same code and rules as the page of one scale (90 days, active member, no step-up). The households list counts the pointers, without asking the body service.

The panel's socket has one fixed browser path without an id (`/bridge/ui-socket`), because `server.go` routes it by exact path around the request limits. The household is therefore a query parameter.

### 24.10 Migration

Migrations 00014 and YOW 00001 are unreleased and are edited in place (00015, the units, and YOW 00002, the body type, came later as migrations of their own). A development database that already ran them must be made again, because goose does not run an edited migration twice. No released data is affected. The user export has `household_memberships` instead of `device_memberships`.

### 24.11 Tests

- **Store:** last owner, household full, cooldown and two owners leaving at once, on SQLite and PostgreSQL; migration parity; rekey; `db copy` with an image.
- **Authorisation:** one table test of 24.3, with every route against admin, owner, member, owner of another household and stranger.
- **Broker:** two owners with two `bridgesim` bridges at once, and one owner with two households, on one instance and on two; neither sees the other's events, secrets or snapshots; 1,000 messages on one channel delete none of the other's; demotion closes the sockets.
- **Enrolment:** the four MAC cases and two owners racing for one MAC; a refused enrolment leaves scale, secret and sessions unchanged.
- **Firmware:** first set-up stores and second one sends without a download; wrong hash, short or endless transfers, busy bridge, restart half-way; retention 0 and n; full store.
- **Worker:** no offer, certificate required, redirect, wrong host, oversize; no secret in logs or errors.
- **Split mode** for every new route, and the simulators through the gateway.

### 24.12 Open questions and the defaults taken

The work goes on with these defaults until the user says otherwise.

| # | Question | Recommended default |
| --- | --- | --- |
| 1 | SSO-only users: 10 minutes since sign-in is too short for a whole set-up | Settled by goal 17: no recent sign-in is needed |
| 2 | May a user be in several households? | Yes, as with several scales today |
| 3 | More than 8 members, choosing who is on which scale? | No; 8 per household for now |
| 4 | Retention default, and counted from when? | 90 days from when the image was last stored |
| 5 | May owners flash Withings' own stock image back from the store? | Not at first. Admins only, after a test on a real scale |
| 6 | May owners upload their own image? | No, admins only |
| 7 | Handing a scale to another household | Remove and enrol again; no transfer button yet |
| 8 | Should admins see readings of households they do not own? | No, as today |
| 9 | Own container for `yow-firmware`, or shared with `yow-capture`? | Own container and secret, as for the other workers |

### 24.13 Deleting weigh-ins, and guest and child profiles

**Deleting an unassigned weigh-in** (goal 8). An owner deletes one from the household's page or the scale's page: `DELETE /users/{id}/households/{hid}/devices/{device}/unassigned/{uid}` and `DELETE /users/{id}/devices/scales/{device}/unassigned/{uid}`. The body service only finds a weigh-in of the device in the path, the pointer is removed with it, the 90-day window of assigning applies, and it is audited. There is no step-up, as for assigning.

**Profiles** (goal 11) are people of one household who cannot sign in.

**Storage: a row of `users` with `profile_household_id` set** (migration 00014), not a table of their own. Slots, household membership, readings, moves, candidates and the body service all know a person by a user id. A second table would have needed a second kind of id through every one of them, and ids that cannot collide across two tables. With a row, assigning, moving, recognising, rekeying and `db copy` work unchanged.

The risk is a place that takes a profile for an account. It is met in layers:

| Layer | Rule |
| --- | --- |
| Database | a `CHECK` refuses a profile with a role other than `user`, an address, an address lookup or a passkey handle |
| Store, adding | identity, session, access token, TOTP, passkey, password reset, role, address, stored provider login, sync permissions, job priority, a household of its own, another membership, the owner role, account deletion: all `ErrNotFound` |
| Store, finding | the lookups by session, token, passkey handle and reset link skip profiles; `ListUsers`, `HasUsers`, the first-administrator count and `Stats` count accounts only |
| Api | `foundUser` (every authenticator) and the Valkey session store refuse a profile; the Admin routes that name a user answer 404 |

A row is an account or a profile for its whole life, so a check before a write needs no lock. **A new query over `users` must decide which of the two it means**, and `ListProfiles` is only for naming people and for finding orphaned body data.

A profile's username is `~` and its id, which no account can have, so it takes no name from anybody. Its name is `first_name`. Its time zone is the creating owner's.

**Rules:**

- Only an active owner makes, changes or removes a profile, and sees its readings; an administrator who is no owner does not. The store checks this inside the transaction that holds the household's row.
- It counts towards the 8 members, gets slots like anybody, and needs a complete profile and a weight to be told to a scale. The birth date follows the rules of accounts, except that the youngest age is 1 (YOW's own minimum; an account needs 5).
- Removal is a step-up. It deletes the row, the moves to it and the candidacies naming it, its slots and its body data. A move that gave somebody else a reading of the profile stays, with `from_user` 0 as an assignment has it, so that they can still send it back.
- A household lives while it has an active member **with an account**. Deleting it, or losing the last account, removes its profiles with their data. An ownerless household with other accounts keeps them until it has an owner.
- Body data is deleted by the api after the store. What the body service could not delete then is found by the orphan sweep.
- A profile gets no notices and is no `device.view` audit target.
- The owner's user export does not include profiles.
- A profile has no schedules to resume (404).
- A YOW backup can be imported into a profile, which is an active member like any other (`importTargets`). The person's `body_type` in the backup is set on the member's slots of the household's scales that have the choice and none yet (`importBodyType`).

**Routes** (internal API, owners only): `POST /users/{id}/households/{hid}/profiles`, `GET`, `POST`, `DELETE …/profiles/{pid}`, `DELETE …/profiles/{pid}/readings/{rid}`. The page is `/u/{id}/households/{hid}/profiles/{pid}`.

## 25. DexaFix's own bridge program

`dexafix-bridge` is a desktop program with one window that does what YOW's Python bridge does, except building firmware. The plan and what is left are on the [bridge plan page](26-dexafix-bridge-plan.md). **Not tried on real hardware or Bluetooth.**

**Since goal 18 (2026-12-28) this is the only bridge DexaFix supports.** YOW's Python bridge, its `/api/bridge/*` routes on the gateway, the `kind` of a bridge and the server's read-back of an image a bridge made are removed. The server always makes the firmware image (the firmware store has no off switch) and a set-up needs the `yow-firmware` and `yow-patch` workers.

- **Contract.** The `yow.bridge` v1 envelopes and commands, so the broker, relay, wizard, step-up, audit and household isolation are shared.
- **Door.** `POST /api/v1/bridge/exchange` and `GET /api/v1/bridge/socket` on the api's public listener, not on the YOW gateway. Its invitation carries the server's base URL (`https`, or `http` on a loopback address) and `"type":"dexafix"`. The scale is still pointed at the YOW public origin.
- **Kind.** A pairing and an invitation have a `kind`, `yow` or `dexafix` (YOW migration `00003`). A credential works on the door of its kind only.
- **Firmware.** The server waits (at most 5 minutes) for the `yow-firmware` and `yow-patch` workers, then sends the stored pinned image with `artifact.begin`, `chunk` and `finish`. The bridge checks it with `patch.Inspect` and never patches.
- **Code.** The Go translation of YOW's bridge is in `pkg/yow/bridge/{scale,agent,client,ble}` (marked `yow:mirror`); the window and each system's Bluetooth calls are in the module `bridge/`.
- **Scope.** Bluetooth LE and Bluetooth Classic (WS-30, WS-50, and a Body/WBS06 on stock 551). The Classic radio backends for Linux, Windows and macOS are written but **not tried on real hardware or Bluetooth**; the simulator and `tools/yowcheck` prove the Classic protocol, not the radios ([Classic plan](29-bridge-classic-plan.md)). A browser bridge is not built.
