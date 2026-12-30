# Documentation

The [README](../README.md) gives an overview. The pages are in three groups, one for each reader, and a fourth with research by others. The same pages are served inside the app at `/docs`.

## Using DexaFix (`user/`)

For people who use the web interface.

1. [Using the app](user/01-using-the-app.md): getting started, the pages and the settings.
2. [Accounts and sign-in](user/02-accounts-and-sign-in.md): signing up, passwords, password reset, two-step verification, passkeys, access tokens and your data.
3. [Estimates](user/03-estimates.md): how the daily estimates are calculated, calibration, methods and athlete mode.
4. [Withings and Strength Level](user/04-withings-and-strength-level.md): linking accounts and importing or sending data.
5. [Encryption and privacy](user/05-privacy-and-encryption.md): what is encrypted.
6. [DEXA scans and scale readings](user/06-scans-and-readings.md): every field of the two forms.
7. [Shared scales that run YOW firmware](user/07-yow-scales.md): households, invitations, your My devices page, claiming weigh-ins and what an owner can do.
8. [Sharing your health data](user/08-sharing.md): letting somebody else read chosen metrics, invitations, and the Friends page.

## Running a server (`admin/`)

For the person who installs, configures and runs DexaFix.

1. [Getting started](admin/01-getting-started.md): run the app from source.
2. [Configuration](admin/02-configuration.md): flags, environment variables and how secrets are passed.
3. [Commands](admin/03-commands.md): the `db`, `user`, `settings` and `secrets` commands.
4. [Database](admin/04-database.md): SQLite and PostgreSQL, migrations and moving between them.
5. [Running behind a reverse proxy](admin/05-reverse-proxy.md): trusted proxies, the base URL, the PROXY protocol, and HTTPS with HTTP/2 and HTTP/3.
6. [Split deployment](admin/06-split-deployment.md): the web and api processes, Compose, Valkey and troubleshooting.
7. [Workers](admin/07-workers.md): the processes that talk to Withings, Strength Level, sign-in providers and the mail server.
8. [Body service](admin/08-body-service.md): readings, scans and estimates as a process of their own.
9. [The Admin page](admin/09-the-admin-page.md): users, providers, network, e-mail, workers and the audit log.
10. [The encryption key](admin/10-encryption-key.md): where the key comes from, backups and rotation.
11. [Limitations and security](admin/11-limitations-and-security.md): read before you expose the app.
12. [Scales that run YOW firmware](admin/12-yow-scales.md): the scale listeners, the certificate, setting up and enrolling scales, households, bridges and the firmware store.
13. [Withings Sleep mats (WSM02)](admin/13-wsm02-sleep-mats.md): the host name and certificate, the TLS 1.3 proxy entry, the UDP live port, limits, encryption and privacy, and what is still being built (not tested on a real mat).

## Developing DexaFix (`developer/`)

For people who change the code or write scripts against the API.

1. [Development](developer/01-development.md): tests, project layout, schema changes and adding an importer.
2. [JSON API](developer/02-json-api.md): routes, authentication and the import endpoint.
3. [Estimation details](developer/03-estimation-details.md): the exact rules and the estimate cache.
4. [Body service internals](developer/04-body-service-internals.md): the limits of the split.
5. [CI and releases](developer/05-ci-and-releases.md): what CI checks, the secrets to configure and how to cut a release.
6. [Key rotation design](developer/06-key-rotation-design.md): the key check and why rotation stays manual.
7. [Withings model design](developer/07-withings-model-design.md): how a Withings scale calculates its body-composition numbers, fitted per user, and when that changes (the admin page is built; the rest is proposed).
8. [Calibration ideas](developer/08-calibration-ideas.md): research and proposals for better calibration of scale readings against DEXA scans.
9. [Withings API notes](developer/09-withings-api-notes.md): the fields and types the Withings API returns, which are documented and which only observed, and where DexaFix keeps them.
10. [Withings algorithm findings](developer/10-withings-algorithm.md): the likely formulas from the water values to fat-free mass, bone, muscle, BMR and the visceral fat index, per scale and algorithm version, with how far off each is.
11. [The Kalman smoother](developer/11-kalman-smoother.md): calibration idea 7, the method that estimates the fat-free mass: a state-space model of the fat-free share that still calibrates against DEXA, what it replaces and does not replace, how it was fitted and tested.
12. [YourOwnWeigh scales and bridge design](developer/12-yow-design.md): the plan for scales that send readings straight to DexaFix, the bridge that sets them up, shared devices with owners, and the security, storage and testing rules for it (built, not tried on real hardware).
13. [YOW protocol reference](developer/13-yow-protocol.md): what a YOW scale and bridge send and get, and the browser routes of the set-up pages.
14. [YOW internals](developer/14-yow-internals.md): the gateway, households, uploads, firmware, the relay, stores, simulators and how to follow YOW.
15. [UI structure plan](developer/15-ui-structure-plan.md): a proposal to reorganise the pages around a Home overview, one page for adding data, and clearer settings, household and admin pages (not implemented).
16. [Alternatives to the YOW bridge](developer/16-bridge-alternatives-plan.md): an investigation of patching firmware on the server and of setting scales up with a program of our own or from the browser (the patcher is implemented; both bridges are planned).
17. [DexaFix and YOW compared](developer/17-yow-feature-parity.md): tables of what each does, what is planned and what is left out.
18. [Mobile app plan](developer/18-mobile-app-plan.md): a proposal for iOS and Android, starting with an installable web app and then a small native companion (not implemented).
19. [Languages and units plan](developer/19-languages-and-units-plan.md): a proposal for choosing units such as pounds and stone, and for translating the app (not implemented).
20. [Pushing firmware updates to YOW scales](developer/20-ota-firmware-plan.md): a plan for offering a modified firmware over Wi-Fi, the same way Withings offers its own updates, instead of only through the Bluetooth bridge (not implemented).
21. [More Withings devices plan](developer/21-more-withings-devices-plan.md): a table of every Withings Wi-Fi product and a plan for adding sleep trackers, blood pressure monitors and newer scales, both upstream in YOW and in DexaFix (not implemented).
22. [How YOW patches firmware](developer/22-yow-firmware-patching.md): the container formats, why no signature blocks a patch, the maintainer build and the compiler-free recipe, and a per-model summary.
23. [Finding what to patch: YOW's reverse engineering](developer/23-yow-firmware-discovery.md): the UART and Bluetooth methods used to take the firmware apart, how functions and headers were located, the three WBS13 credentials, emulation before hardware, and how a new model is added.
24. [Plan: patching stored firmware on the server](developer/24-yow-server-patching-plan.md): the plan, decisions and result of the server-side Go patcher, its worker and the reuse of YOW's recipes (implemented).
25. [What DexaFix uses of YourOwnWeigh](developer/25-yow-reuse.md): which of YOW's code and files are copied, translated, read, run beside DexaFix or not used, the licence and how each follows an update.
26. [Plan: a DexaFix bridge](developer/26-dexafix-bridge-plan.md): our own desktop program that sets YOW scales up, its server side, release, and the set-up walks of `tools/yowcheck` on simulated scales (built).
27. [What could go back to YourOwnWeigh](developer/27-yow-backport-candidates.md): the fixes, test tools and ideas worth offering to YOW, ranked, and what is not worth offering.
28. [Security improvements for scales, bridges and Withings sync](developer/28-device-security-improvements.md): design limits, known weaknesses and hardening ideas, with priorities.
29. [Plan: Bluetooth Classic in the DexaFix bridge](developer/29-bridge-classic-plan.md): how Classic differs from LE, what Linux, Windows and macOS need for it, how it is simulated and the phases (not implemented).
30. [Can a web page flash the scales?](developer/30-browser-flashing.md): whether DexaFix could update scale firmware from the browser, per model and browser, what it cannot protect against and a first experiment (not implemented).
31. [Stock firmware TLS verification](developer/31-stock-tls-verification.md): what each HTTPS scale's stock firmware checks in a TLS handshake, verified against the real images, and what it would take to re-enable server verification with our own CA (analysis only, not implemented).
32. [Reverse-engineering the stock firmware images](developer/32-firmware-analysis.md): the process for taking every stock image apart with REA and Ghidra — the toolchain, the batch helper, the per-image steps and output, and the honest limits (analysis only; results are not committed).
33. [Where the stock firmware images come from](developer/33-firmware-download-sources.md): the public address of every known Withings Wi-Fi firmware image, how the download name is formed, why the random suffix cannot be guessed, the devices whose address is still unknown, and the sources.
34. [iPhone app plan](developer/34-ios-app-plan.md): a native app in `ios/` with Apple Health sync, the user's data and Bluetooth scale setup, how it signs in and which public API routes it needs (being built).
35. [Plan: Bluetooth diagnostics for scales](developer/35-scale-bluetooth-diagnostics-plan.md): a standalone Go CLI for read-only scale diagnostics and public certificate export where supported.
36. [Capturing a WBS13 firmware URL](developer/36-capturing-wbs13-firmware-url.md): what the stock updater does with the offered URL, when rerouting the download host reveals it, and why HTTPS and self-signed certificates change the answer.
37. [Plan: Withings Sleep mats (WSM02)](developer/37-wsm02-sleep-plan.md): taking the nights of a Sleep mat straight from the mat: patched firmware, set-up with our bridge, the server's protocol and storage, the pages, and the progress of each step (being built).
38. [WSM02 extras: live stream and command channel](developer/38-wsm02-extras-protocol.md): the wire contract of what a patched Sleep mat adds to its sync, from OpenThings and not verified on hardware by us (reference; the live frame decoder, header builders and HTTP firmware update delivery are written).
39. [WSM02 sleep analysis](developer/39-wsm02-sleep-analysis.md): how the minutes of a Sleep mat become nights, naps, two scores and a bed state, and which of the assumptions behind it are not verified on a mat (written, not used yet).
40. [Withings Sleep mats (WSM02): what is left after PR #124 merges](developer/40-wsm02-post-merge-guide.md): the phases still open (dashboard, live stream, clips, calibration, firmware updates), the full test commands including split mode, coverage, Postgres/Valkey, Compose and `tools/yowcheck`, and a manual hardware/acceptance plan for a retail WSM02 6201/BL6 mat (nothing tried on hardware).
41. [Firmware recipes and overlays](developer/41-firmware-recipes-and-overlays.md): recipes have one name whoever wrote them; plans describe a replaceable site, content supplies it, and only their binding forms an overlay (design; implementation in progress).
42. [Sharing health metrics](developer/42-sharing-design.md): how a user shares chosen metrics with somebody by e-mail address, the rules every read follows, and the optional e-mail verification.

## Withings protocol research (`research/`)

Research by DexaFix and attributed copies of third-party research.

[Stock firmware catalog](research/firmware-analysis/README.md): device, version, container and integrity metadata for 22 images.

1. [About the Withings BLE Protocol Study](research/01-about-the-withings-ble-study.md): Robert Worne's study of how Withings devices talk over Bluetooth: who wrote it, its licence, what each document holds, and how to update the copy.
