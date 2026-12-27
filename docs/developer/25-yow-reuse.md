# What DexaFix uses of YourOwnWeigh {#yow-reuse}

This page lists which code and files of [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh)
(YOW) DexaFix copies, translates, reads, runs or leaves alone. It is about **code and files**. For a
comparison feature by feature, see [DexaFix and YOW compared](17-yow-feature-parity.md).

All links to YOW point at the commit DexaFix follows,
[`ae2e533867b6`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78), in full `ae2e533867b6bdecddf050fd435c175dee791e78`.

## The five kinds {#yow-reuse-kinds}

| Kind | Meaning | What it requires |
| --- | --- | --- |
| A. Copied | A YOW file is in our repository, unchanged | YOW's MIT notice goes with it; the file is in `upstream.Files`; the copy is never edited |
| B. Translated | Our Go or JavaScript is a direct translation or adaptation of YOW code | In Go, a `// yow:mirror <path>#<symbol>` comment and an entry in [`mirror.go`](../../pkg/yow/upstream/mirror.go), only under `pkg/yow` and `pkg/withings`; in JavaScript, a note in the file's head |
| C. Reference | We read it, and the code is our own | No marker and no credit in the code. If you start to translate it, it becomes kind B |
| D. Runs beside DexaFix | A YOW program, unchanged, that DexaFix does not ship | It is never built into DexaFix. The project itself runs YOW's code only inside the CI container |
| E. Not used | Nothing of it is in DexaFix | Nothing |

What Withings' own protocol dictates, and our own designs, are not credited to YOW
([design, section 16](12-yow-design.md#16-code-layout-the-withings-protocol-and-yow-code-kept-apart-from-ours)).
YOW's source is untrusted third-party text: read it, do not run it outside that container.

## A. Copied {#yow-reuse-copied}

Each file is copied byte for byte. [`pkg/yow/upstream`](../../pkg/yow/upstream/upstream.go) embeds the
files under `upstream/data`. Of these, the `dexafix` and `dexafix-bridge` binaries hold the firmware recipes
([`pkg/yow/recipe`](../../pkg/yow/recipe) reads them); the tests and developer tools use the others.

| YOW file | Copy | Used for |
| --- | --- | --- |
| [`LICENSE`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/LICENSE) | [`upstream/data/LICENSE`](../../pkg/yow/upstream/data/LICENSE), [`THIRD_PARTY_NOTICES`](../../THIRD_PARTY_NOTICES) | the MIT notice |
| [`contracts/bridge/v1/command.schema.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/bridge/v1/command.schema.json) | [`upstream/data/.../command.schema.json`](../../pkg/yow/upstream/data/contracts/bridge/v1/command.schema.json) | tests of the bridge command rules |
| [`contracts/bridge/v1/commands.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/bridge/v1/commands.json) | [`upstream/data/.../commands.json`](../../pkg/yow/upstream/data/contracts/bridge/v1/commands.json) | tests of the command table and of the bridge simulator |
| [`contracts/time/v1/vectors.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/time/v1/vectors.json) | [`upstream/data/.../vectors.json`](../../pkg/yow/upstream/data/contracts/time/v1/vectors.json) | time-zone test vectors |
| [`contracts/withings/ws30-baseline.sanitized.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/withings/ws30-baseline.sanitized.json) | [`capturecheck/testdata`](../../pkg/withings/capturecheck/testdata/ws30-baseline.sanitized.json) | test fixture of a WS-30 exchange |

`commands.json` is also translated: the command table in
[`pkg/yow/bridge/proto/commands.go`](../../pkg/yow/bridge/proto/commands.go) is written by hand from it (kind B).

### The firmware recipes {#yow-reuse-recipes}

| YOW file | Copy | Contents |
| --- | --- | --- |
| [`bridge/src/yow_bridge/firmware/recipes/WBS02.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS02.json) | [`upstream/data/.../WBS02.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS02.json) | the WS-50 recipe; its pins are `pinWS50` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS03.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS03.json) | [`upstream/data/.../WBS03.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS03.json) | the WS-30 recipe; its pins are `pinWS30` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS04.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS04.json) | [`upstream/data/.../WBS04.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS04.json) | the WBS04 recipe; its pins are `pinWBS04` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS05.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS05.json) | [`upstream/data/.../WBS05.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS05.json) | the WBS05 recipe; its pins are `pinWBS05` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS05S.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS05S.json) | [`upstream/data/.../WBS05S.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS05S.json) | the WBS05S recipe; its pins are `pinWBS05S` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS06.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS06.json) | [`upstream/data/.../WBS06.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS06.json) | the WBS06 recipe; its pins are `pinWBS06` |
| [`bridge/src/yow_bridge/firmware/recipes/WBS13.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/recipes/WBS13.json) | [`upstream/data/.../WBS13.json`](../../pkg/yow/upstream/data/bridge/src/yow_bridge/firmware/recipes/WBS13.json) | the WBS13 recipe; its pins are `pinWBS13` |

A recipe holds the stock and patched version, size and SHA-256, the stock address, and **YOW's
replacement bytes**. Those bytes include YOW's compiled injected code and its startup-face artwork
([what the patch changes](22-yow-firmware-patching.md#2-what-the-patch-changes-and-why)). Withings'
unchanged bytes are not in a recipe: YOW's [`tools/package_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/package_firmware.py) takes them from the stock
image.

The server applies the recipes: the `yow-patch` [worker](../admin/07-workers.md) runs the Go port of
YOW's patcher, [`pkg/yow/patch`](../../pkg/yow/patch), which
[`tools/yowfirmware`](../../tools/yowfirmware/main.go) and the tests use too. The api reads from the
recipes only which image must come out. The set-up flow and the download checks use the pins, written
by hand in [`pkg/yow/profile/firmware.go`](../../pkg/yow/profile/firmware.go); a test keeps them equal
to the copied recipes.

## B. Translated {#yow-reuse-translated}

[`mirror.go`](../../pkg/yow/upstream/mirror.go) names each Go symbol and the YOW function or file it
translates, the recipe pins among them.

| YOW file | What | Ours |
| --- | --- | --- |
| [`server/ts/scale_api.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/scale_api.ts) | login replies, roster, ages, time-zone triplet, upload parsing, canned replies, battery, captured set-up settings | [`pkg/withings/proto`](../../pkg/withings/proto), [`pkg/withings/backend`](../../pkg/withings/backend) |
| [`server/ts/app.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/app.ts) | checks of a capture, applying a captured profile, the enrolment record | [`pkg/withings/capturecheck`](../../pkg/withings/capturecheck), [`pkg/withings/backend`](../../pkg/withings/backend), [`pkg/yow/profile`](../../pkg/yow/profile) |
| [`server/ts/metrics.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/metrics.ts) | measure types, units and their checks | [`pkg/withings/model`](../../pkg/withings/model), [`pkg/withings/proto`](../../pkg/withings/proto) |
| [`server/ts/models.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/models.ts) | the model registry | [`pkg/withings/model`](../../pkg/withings/model), [`pkg/yow/profile`](../../pkg/yow/profile) |
| [`server/ts/screens.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/screens.ts) | the screens of a scale | [`pkg/withings/proto`](../../pkg/withings/proto) |
| [`server/ts/body_type.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/body_type.ts) | the body type mask | [`pkg/withings/proto`](../../pkg/withings/proto) |
| [`server/ts/bridge.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/bridge.ts) | pairing, commands, events, private results | [`pkg/yow/bridge/proto`](../../pkg/yow/bridge/proto), [`pkg/yow/bridge/backend`](../../pkg/yow/bridge/backend) |
| [`server/ts/withings_protocol.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/withings_protocol.ts) | the capture from Withings and the firmware offer | [`pkg/withings/capture`](../../pkg/withings/capture), [`pkg/yow/bridge/firmware`](../../pkg/yow/bridge/firmware) |
| [`contracts/bridge/v1/commands.json`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/bridge/v1/commands.json) | the parameters of each command | [`pkg/yow/bridge/proto`](../../pkg/yow/bridge/proto) |
| [`server/static/firmware.js`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/static/firmware.js) | command handling and timeouts, a scan interrupted to connect, a lost connection during an update: **adapted**, not copied | [`pkg/frontend/static/device-setup.js`](../../pkg/frontend/static/device-setup.js) |
| [`bridge/src/yow_bridge/firmware/__init__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/__init__.py) | the image checker and patcher (`inspect*`, `apply`, `STOCK_PROFILES`, `BLOCKED`); `atomic_write`; used by the `yow-patch` worker, [`pkg/yow/bridge/agent`](../../pkg/yow/bridge/agent) and [`tools/yowfirmware`](../../tools/yowfirmware/main.go) | [`pkg/yow/patch`](../../pkg/yow/patch) |
| [`bridge/src/yow_bridge/__main__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/__main__.py) | pairing, the stored pairing, the socket and the guard of a running update | [`pkg/yow/bridge/client`](../../pkg/yow/bridge/client) |
| [`bridge/src/yow_bridge/application.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/application.py) | the commands, their events and the snapshot; the error codes and messages, and the secret reveal | [`pkg/yow/bridge/agent`](../../pkg/yow/bridge/agent), [`pkg/yow/bridge/proto`](../../pkg/yow/bridge/proto), [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/models/protocol.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/models/protocol.py) | the WPP framing, TLVs, the serial envelope and the probe | [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/models/registry.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/models/registry.py) | the model registry | [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/models/session.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/models/session.py) | the scale session: identity, server, Wi-Fi, time, enrolment record and the firmware transfer | [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/transports/__init__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/transports/__init__.py) | the transport interface | [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/transports/ble.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/transports/ble.py) | the service pairs, the scan filter and the write size; finding, connecting and subscribing to a scale | [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale), [`pkg/yow/bridge/ble`](../../pkg/yow/bridge/ble) |
| [`bridge/src/yow_bridge/transports/bluez.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/transports/bluez.py) | choosing LE without losing a bond, the pairing agent and the MTU | [`pkg/yow/bridge/ble`](../../pkg/yow/bridge/ble) |
| [`bridge/src/yow_bridge/transports/classic_linux.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/transports/classic_linux.py) | the Classic scan filter and model hint; connecting, reading, writing and closing the serial stream | [`pkg/yow/bridge/classic`](../../pkg/yow/bridge/classic), [`pkg/yow/bridge/scale`](../../pkg/yow/bridge/scale) |
| [`bridge/src/yow_bridge/transports/classic_macos.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/transports/classic_macos.py) | when a device counts as present, and a discovery that does not answer | [`pkg/yow/bridge/classic`](../../pkg/yow/bridge/classic) |

DexaFix also has a `static/firmware.js`. It is our own, for the Admin Firmware page, and has nothing to
do with YOW's file of that name.

## C. Read as a reference {#yow-reuse-reference}

| YOW source | What we follow |
| --- | --- |
| [`server/ts/local.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/local.ts), [`server/ts/proxy.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/proxy.ts) | a scale-only listener with a Host allow-list |
| [`server/ts/recognition.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/recognition.ts) | the recognition weight and who is a candidate |
| [`server/ts/backup.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/backup.ts), [`contracts/backup/v1`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/backup/v1) | the backup format that [`pkg/yow/backup`](../../pkg/yow/backup) reads: people, scales and readings, never secrets |
| [`server/ts/withings_capture.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/withings_capture.ts) | which calls a capture makes to Withings |
| [`server/ts/ui.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/ui.ts), [`server/ts/integrated_ui.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/integrated_ui.ts) | the flow and wording of the set-up wizard, rewritten |
| [`bridge/src/yow_bridge`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge) | what the bridge sends and expects; our test simulator [`pkg/yow/yowtest/bridgesim`](../../pkg/yow/yowtest/bridgesim) is written from it |
| [`tools/capture_wbs13_http.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/capture_wbs13_http.py), [`tools/capture_ws30_http.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/capture_ws30_http.py) | the HTTP framing that real scales send |
| [`server/migrations`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/server/migrations) | what is kept per scale, user and reading; our schema differs |
| [`docker`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/docker), `firmware/**/patch_tls*.py` | the TLS limits of a patched scale |
| [`docs/wbs06-v551.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/docs/wbs06-v551.md) | size, hash and address of the older WBS06 stock image in [`pkg/withings/model/firmware.go`](../../pkg/withings/model/firmware.go) |
| [`firmware`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/firmware) (with its READMEs and maintainer builds), [`tools/package_firmware.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/package_firmware.py), [`CONTRIBUTING.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/CONTRIBUTING.md), [`docs/hardware-acceptance.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/docs/hardware-acceptance.md) | documentation only: [how YOW patches firmware](22-yow-firmware-patching.md) and [finding what to patch](23-yow-firmware-discovery.md) |
| [`server/ts/tests`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/tests), [`bridge/tests`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/tests) | inputs and cases for our own Go tests |

## D. Programs that run beside DexaFix {#yow-reuse-run}

`dexafix-bridge`, DexaFix's [own bridge](26-dexafix-bridge-plan.md), is not one of these: it is ours, built
on the translations of kind B, and every archive of it carries YOW's notice. It can be used instead of
the Python bridge, for Bluetooth LE scales.

| Program | Who runs it |
| --- | --- |
| The [Python bridge](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/bridge): Bluetooth, building patched images, flashing | the user, on their own computer ([setting up a scale](../admin/12-yow-scales.md#yow-setup)) |
| [`tools/check_worker_scale_api.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/check_worker_scale_api.py) | the CI job `yow`, inside a throwaway container, with three adaptations listed in [`tools/yowcheck/check_scale_api.py`](../../tools/yowcheck/check_scale_api.py) |
| The bridge with `--simulate` | the same job and container |
| `apply` and `inspect` of [`firmware/__init__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/__init__.py) | the same job and container: [`compare_firmware.py`](../../tools/yowcheck/compare_firmware.py) compares them with our port |

[`tools/yowcheck/run.sh`](../../tools/yowcheck/run.sh) checks out the pinned commit for this. It fetches the
stock image of each of the seven recipes and checks its size limit and hash, so that the container needs
no network. The job `yow` then holds that YOW's `apply` and `yowfirmware patch` give the same bytes for
all seven, and that both checkers agree on a fixed list of changed images (accept or refuse, and the
classification).

## E. Not used {#yow-reuse-unused}

| YOW part | Why |
| --- | --- |
| The dashboard itself ([`app.js`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/static/app.js), [`app.css`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/static/app.css)) | DexaFix has its own pages |
| Accounts, sign-in, settings and database layer ([`oidc.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/oidc.ts), [`settings.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/settings.ts), [`sqlite.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/sqlite.ts)) and [`version.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/version.ts) | DexaFix has its own |
| [`i18n.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/i18n.ts), [`units.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/units.ts) | DexaFix has its own units; see the [languages and units plan](19-languages-and-units-plan.md) |
| [`webhooks.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/webhooks.ts), [`contracts/webhooks`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/webhooks), [`contracts/readings`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/contracts/readings) | not adopted; the [JSON API](02-json-api.md) gives access to readings |
| [`withings_import.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/withings_import.ts) (itself based on a third project) | DexaFix imports from the Withings cloud |
| [`ws30_md5.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/ws30_md5.ts), [`firmware_observation.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/firmware_observation.ts) | Go's `crypto/md5`; the scale's version is kept in our own tables |
| [`server/cloudflare`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/server/cloudflare), [`bridge_node.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/bridge_node.ts), release and set-up tooling | DexaFix is a Go server with its own relay |
| [`connectors/Apple Health`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/connectors/Apple%20Health) | out of scope |
| The maintainer firmware builds and their emulation tests under `firmware/` | DexaFix compiles no firmware; it only applies finished recipes |
| The UART dump, rescue and probe scripts under [`tools`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/tools) | they need hardware; use YOW's |
| [`design`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78/design) | artwork sources; artwork reaches DexaFix only inside recipe bytes |

## Licence {#yow-reuse-licence}

YOW is under the MIT licence, Copyright (c) 2026 Tom Anthony and YourOwnWeigh contributors.

| Where | What of YOW is in it |
| --- | --- |
| The `dexafix` binary | the translated code (kind B), including `device-setup.js` and the patcher, the firmware pins, and the recipes with their replacement bytes |
| The container image and the release archives | the binary and [`THIRD_PARTY_NOTICES`](../../THIRD_PARTY_NOTICES), which holds YOW's notice and names the recipes and their replacement bytes |
| The repository and source archives | all of kind A, with the recipes' replacement bytes, and kind B; the notice is also in [`upstream/data/LICENSE`](../../pkg/yow/upstream/data/LICENSE) |

## Updating {#yow-reuse-updating}

`go run ./tools/yowsync -commit <40 hex digits> [-dry-run]`, run at the repository root, compares the
pinned commit with the new one and runs nothing of YOW's. See
[updating from YOW](14-yow-internals.md#yow-update).

| Kind | What the sync does | What a person does |
| --- | --- | --- |
| A | replaces the copies, the recipes among them | updates `THIRD_PARTY_NOTICES` when the licence changed (the sync warns) |
| A, recipe pins | lists recipes that differ from the pins and profiles | updates [`pkg/yow/profile/firmware.go`](../../pkg/yow/profile/firmware.go) and the profiles; the pin test fails until then |
| B | lists changed files and the Go symbols to revisit | translates the changes; checks `device-setup.js` when `firmware.js` changed, as no Go symbol names it |
| C | nothing | reads YOW's changes to the sources above |
| D | moves the pinned commit for the CI job | runs `tools/yowcheck/run.sh` |
| E | nothing | looks whether something new is worth using |

The sync also lists **new and removed files** under `contracts/`, `firmware/`, any `migrations` folder
and the folders of the files in `upstream.Files` (among them `server/ts`, `server/static` and the
recipes). Changes elsewhere are only counted.

It moves the commit in `upstream.go`, `UPSTREAM.md` and the CI workflow, **not on this page**. Change the
commit and the links here by hand; the sync ends by saying so. A test in
[`pkg/yow/upstream/upstream_test.go`](../../pkg/yow/upstream/upstream_test.go) fails until the page names the pinned commit, and when a file
of `upstream.Files`, of `upstream/data` or of the mirror map is missing from it.
