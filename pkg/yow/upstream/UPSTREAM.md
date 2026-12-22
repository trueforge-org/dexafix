# Upstream: YourOwnWeigh

DexaFix supports scales that run [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW)
firmware. The code in `pkg/yow/` follows YOW's wire contracts. This file records what it follows.

- **Pinned commit:** `d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5` (`main`, 2026-12-15). The constant
  `upstream.Commit` holds the same value; a test keeps the two equal.
- **Licence:** MIT, Copyright (c) 2026 Tom Anthony and YourOwnWeigh contributors. The notice is
  `data/LICENSE`, embedded and returned by `upstream.License()`. Every file under `data/` is copied
  unchanged from YOW, and the notice must travel with it.
- **Untrusted data:** YOW sources are fetched as text for reading and comparison only. Nothing from
  YOW is executed or built.

## Files

Files copied unchanged into `data/`:

- `LICENSE`
- `contracts/time/v1/vectors.json`
- `contracts/bridge/v1/command.schema.json`
- `contracts/bridge/v1/commands.json`

Files whose behaviour Go code mirrors (each Go symbol that does so carries a
`// yow:mirror <path>#<symbol>` comment, and `mirror.go` maps the symbol to the same text):

- `bridge/src/yow_bridge/__main__.py`
- `bridge/src/yow_bridge/application.py`
- `bridge/src/yow_bridge/models/session.py`
- `bridge/src/yow_bridge/simulation.py` (the bridge simulator follows its behaviour)
- `contracts/bridge/v1/README.md`
- `contracts/time/v1/README.md`
- `contracts/withings/README.md`
- `contracts/withings/ws30-baseline.sanitized.json` (copied unchanged to
  `../scale/capturecheck/testdata/` as a test fixture)
- `server/static/firmware.js` (the order of the setup commands)
- `server/ts/app.ts`
- `server/ts/bridge.ts`
- `server/ts/bridge_node.ts`
- `server/ts/metrics.ts`
- `server/ts/models.ts`
- `server/ts/recognition.ts`
- `server/ts/scale_api.ts`
- `server/ts/screens.ts`
- `server/ts/withings_capture.ts`
- `server/ts/withings_protocol.ts`
- `server/ts/ws30_md5.ts`
- `tools/capture_wbs13_http.py` (response framing)
- `tools/capture_ws30_http.py` (response framing)

## Updating

Change `Commit`, replace the files under `data/`, and read the diff of every mirrored function named
in `mirror.go`. See `docs/developer/12-yow-design.md`, section 16.5.
