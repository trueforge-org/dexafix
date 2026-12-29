# Upstream: YourOwnWeigh

DexaFix supports scales that run [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW)
firmware. The bridge communication and firmware code is in `pkg/yow/`; the Withings scale protocol is
in `pkg/withings/`. This file records what of YOW's both copy or translate. The notice that ships
with releases is `THIRD_PARTY_NOTICES` at the repository root. The whole inventory, with what is only
read, run beside DexaFix or not used, is in
[`docs/developer/25-yow-reuse.md`](../../../docs/developer/25-yow-reuse.md).

- **Pinned commit:** `ae2e533867b6bdecddf050fd435c175dee791e78` (committed 2026-12-22). The constant
  `upstream.Commit` holds the same value; a test keeps the two equal.
- **Licence:** MIT, Copyright (c) 2026 Tom Anthony and YourOwnWeigh contributors. The notice is
  `data/LICENSE`, embedded and returned by `upstream.License()`. Every file under `data/` and every
  `yow<version>.json` under `pkg/recipes/` is copied unchanged from YOW, and the notice must travel
  with them.
- **Untrusted data:** YOW sources are third-party code. To write ours they are fetched as text for
  reading and comparison only, and DexaFix neither runs nor compiles YOW's sources. The files under
  `data/` and the recipes are embedded as data; the firmware recipes hold YOW's replacement bytes for the scale's
  firmware. The one place YOW's code runs is `tools/yowcheck` (the CI job `yow`): YOW's scale check
  against DexaFix, and YOW's `apply` and `inspect` of firmware images
  against `../patch/`, inside a throwaway container without mounts, variables of the caller or a
  network.

## Files

Files copied unchanged into `data/`, the recipes into `pkg/recipes/` (below):

- `LICENSE`
- `bridge/src/yow_bridge/firmware/recipes/WBS02.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS03.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS04.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS05.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS05S.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS06.json`
- `bridge/src/yow_bridge/firmware/recipes/WBS13.json`
- `contracts/time/v1/vectors.json`
- `contracts/bridge/v1/command.schema.json`
- `contracts/bridge/v1/commands.json`

Each recipe is at `pkg/recipes/<model>/<stock version>/yow<version>.json`, from the numbers in the
recipe. A new release or stock version adds a file; the older one stays until a person deletes it.
The commit each file came from:

| File | YOW commit |
| --- | --- |
| `pkg/recipes/WBS02/1721/yow1023.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS03/921/yow102.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS04/2231/yow101.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS05/1651/yow100.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS05S/171/yow100.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS06/1181/yow127.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |
| `pkg/recipes/WBS13/1311/yow103.json` | `ae2e533867b6bdecddf050fd435c175dee791e78` |

The pins of the recipes (versions, sizes, SHA-256 and the stock address) are also written by hand in
`../profile/firmware.go`; a test keeps them equal to the recipes. The pinned output of a model is what
makes a recipe its default.

A file copied unchanged elsewhere, as a test fixture:

- `contracts/withings/ws30-baseline.sanitized.json` (in `../../withings/capturecheck/testdata/`)

Files whose code Go or JavaScript translates. Each Go symbol that does so carries a
`// yow:mirror <path>#<symbol>` comment, and `mirror.go` maps the symbol to the same text:

- `bridge/src/yow_bridge/__main__.py` (pairing, the stored pairing and the socket, in
  `../bridge/client/`, and the guard of a running update)
- `bridge/src/yow_bridge/application.py` (the commands, their events and the snapshot, in
  `../bridge/agent/` and `../bridge/proto/`; the error codes and messages, and the secret reveal, in
  `../bridge/scale/`)
- `bridge/src/yow_bridge/models/protocol.py` (the WPP framing, in `../bridge/scale/`)
- `bridge/src/yow_bridge/models/registry.py` (the model registry, in `../bridge/scale/`)
- `bridge/src/yow_bridge/models/session.py` (the scale session and the firmware transfer, in
  `../bridge/scale/`)
- `bridge/src/yow_bridge/transports/__init__.py` (the transport interface, in `../bridge/scale/`)
- `bridge/src/yow_bridge/transports/ble.py` (the service pairs, the scan filter and the write size,
  in `../bridge/scale/`; finding, connecting and subscribing, in `../bridge/ble/`)
- `bridge/src/yow_bridge/transports/bluez.py` (choosing LE, pairing, the agent and the MTU, in
  `../bridge/ble/`)
- `bridge/src/yow_bridge/transports/classic_linux.py` (the Classic scan filter, connecting, reading,
  writing and closing, and the BlueZ steps of Linux, in `../bridge/classic/`; the model a name stands for, in `../bridge/scale/`)
- `bridge/src/yow_bridge/transports/classic_macos.py` (presence, a discovery that does not
  answer, and the IOBluetooth steps of macOS, in `../bridge/classic/`)
- `bridge/src/yow_bridge/firmware/__init__.py` (`inspect*`, `apply`, `STOCK_PROFILES` and `BLOCKED`,
  in `../patch/`; `atomic_write`, in `../bridge/agent/`; `generate`, its download and cache code and `RELEASES` are not translated)
- `server/static/firmware.js` (adapted in `../../frontend/static/device-setup.js`, which says so)
- `server/ts/app.ts`
- `server/ts/body_type.ts`
- `server/ts/bridge.ts`
- `server/ts/metrics.ts`
- `server/ts/models.ts`
- `server/ts/scale_api.ts`
- `server/ts/screens.ts`
- `server/ts/withings_protocol.ts`

## Updating

    go run ./tools/yowsync -commit <40 hex digits of the new YOW commit> [-dry-run]

Run it at the repository root. It downloads YOW's archive of the pinned and of the new commit (nothing
of it is run), then:

- reports the mirrored files that changed, the Go symbols that translate them (and, for TypeScript,
  whether the translated declaration itself changed), new or removed files in mirrored folders, and
  firmware recipes that differ from the pins and profiles in `../profile/`;
- replaces the files copied unchanged;
- adds or replaces the recipes under `pkg/recipes/`, and records their commit in the table above;
- bumps the pinned commit here, in `upstream.go` and in `.github/workflows/ci.yaml`
  (`tools/yowcheck` reads it from this file).

The rest is by hand: the Go code of the reported symbols, the pins and profiles, and
`THIRD_PARTY_NOTICES` if the licence changed. Links to YOW in the design documents keep the commit they
were checked at. See `docs/developer/12-yow-design.md`, section 16.5.
