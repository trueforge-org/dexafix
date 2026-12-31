---
applyTo: "pkg/yow/**,pkg/withings/**,pkg/gateway/**,bridge/**,tools/yow*/**,cmd/serve_yow.go,cmd/yow_mount.go,pkg/app/yow_mount.go,pkg/backend/main/yow_*.go,pkg/backend/main/internal_yow.go,pkg/workers/builtin/yow_mount.go"
paths:
  - "pkg/yow/**"
  - "pkg/withings/**"
  - "pkg/gateway/**"
  - "bridge/**"
  - "tools/yow*/**"
  - "cmd/serve_yow.go"
  - "cmd/yow_mount.go"
  - "pkg/app/yow_mount.go"
  - "pkg/backend/main/yow_*.go"
  - "pkg/backend/main/internal_yow.go"
  - "pkg/workers/builtin/yow_mount.go"
description: "Rules for YourOwnWeigh scales and the bridge: the two trees and their mount files, layer boundaries, attribution of YOW code, the gateway, the simulators and following YOW."
---

# YourOwnWeigh instructions

These rules add to [`AGENTS.md`](../../AGENTS.md). The design is [`12-yow-design.md`](../../docs/developer/12-yow-design.md): read the sections you need (5 to 7 wire formats, 15 and 17 security, 16 layout, 22 compatibility, 24 households and firmware) and its "Current goals", which override older sections.

## Layout and boundaries

- `pkg/yow/` is what is YOW's (the bridge contract, our bridge's translated core, firmware profiles, backup reader, copied files). DexaFix supports only its own bridge program; YOW's Python bridge and its `/api/bridge/*` routes are gone (design goal 18). `pkg/withings/` is the Withings scale protocol and what serves it. Runtime names keep "yow": the source, `serve yow`, `yow_*` tables, routes, settings.
- **Each subpackage follows the rules of its process layer**: `gateway` and `api` like the frontend (no backend, store, database library or worker), `backend` like the backend, `capture`, `bridge/firmware`, `patchworker`, `bridge/agent` and `bridge/client` (the bridge program, which also serves `tools/yowbridge`) like workers, `store` like the store; `model`, `proto`, `profile`, `upstream`, `bridge/proto`, `bridge/record`, `bridge/scale`, `bridge/ble`, `bridge/classic`, `recipe` and `patch` are pure.
- **The bridge program** is the module `bridge/` (not part of the root module, so the boundary test does not see it). What translates YOW stays under `pkg/yow` (the order of the Bluetooth steps is `pkg/yow/bridge/ble`, over the interfaces `Radio` and `Bus`, and for Bluetooth Classic `pkg/yow/bridge/classic`, over `Radio` and `Conn`); `bridge/` holds only our own code and the calls of each system's libraries. Its `Changed` callback must neither block nor call back: it can run with the agent's locks held.
- `pkg/yow` never imports `pkg/withings` (only the bridge simulator uses the scale simulator); `pkg/withings` takes only `yow/bridge/record` from the bridge. `coder/websocket` stays in `pkg/yow/bridge/backend`, the bridge simulator and the main backend (the Sleep mat live view's socket). `pkg/gateway` imports neither tree and has no WebSocket upgrade.
- **Mount files** are the only places outside the trees (besides `tools/yowsim`, `tools/yowsync`, `tools/yowfirmware`, `tools/yowbridge` and the module `bridge/`, which takes `pkg/yow` only) that import them: `cmd/serve_yow.go`, `cmd/yow_mount.go`, `cmd/secrets_init_devices.go` (the list of devices), `pkg/app/yow_mount.go`, `pkg/backend/main/yow_*.go` and `internal_yow.go`, `pkg/workers/builtin/yow_mount.go`. `pkg/frontend`, `pkg/backend/body` and `pkg/store` import neither tree.
- What any device could use (households, shared devices, profiles, moving readings, the relay, pages, the gateway skeleton) is ordinary DexaFix code outside the trees, named for what it does.
- **Only the `yow-patch` worker, `tools/yowfirmware` and the bridge program's agent (`pkg/yow/bridge/agent`, which checks an image before flashing it, and never patches) parse a firmware image** (`pkg/yow/patch`); the backend and frontend never depend on it and use `pkg/yow/recipe` for the expected size and SHA-256. An image is untrusted: check every offset before slicing.
- DexaFix recipes are `pkg/recipes/<model>/<stock version>/<id>.json` (complete, or derived with base `stock` or another complete recipe in the same folder), in the canonical `DexaFix-recipe-v2` format (older `DexaFix-image-v1` and `DexaFix-recipe-v1` files are still read), changed only by pull request, sealed with `yowfirmware seal`; a derived recipe writes inside the application only, and an image built from one may be installed from the set-up flow with `FLASH`.
- `pkg/yow/boundary_test.go` holds these rules. Change the design and the test together, never the test alone.

## Attribution and following YOW

- `// yow:mirror <path>#<symbol>` marks **only** copies and direct translations of YOW code, only inside the two trees, never what Withings' protocol dictates or our own designs. `pkg/yow/upstream/mirror.go`, `UPSTREAM.md` and the comments must agree (a test checks), and `THIRD_PARTY_NOTICES` ships YOW's licence.
- To follow a newer YOW commit, use `go run ./tools/yowsync -commit <40 hex digits> [-dry-run]`, then revisit the Go symbols it names, as [`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md) says. Do not edit `upstream/data/` by hand. `tools/yowcheck/run.sh` reads the pinned commit from `UPSTREAM.md`; `ci.yaml` names it too.
- YOW is third-party code: run it only inside the containers of `tools/yowcheck`, never in the workspace.

## Security

- The gateway has no database and no encryption key and decides nothing; the api checks everything again. It reaches `/internal/v1/yow` only, with `yow_secret` and the mutual TLS role `yow`; in Compose it is on `yow-public` and `yowlink` only.
- A device secret, bridge credential, invitation or Wi-Fi password is sealed or stored as a hash, never logged, and reaches the web or the browser only in the flows of the design (section 15). A worker sees a secret only inside one job's lease.
- What a bridge or a scale sends is untrusted: keep the size limits, the allow-list of relayed event fields and the isolation per bridge.
- The backend makes no outgoing connection: copying from Withings and downloading firmware are worker jobs with a fixed host allow-list. Patching and checking are jobs of `yow-patch`, which needs no way out.
- List any deviation from YOW's observable behaviour in section 22 of the design.

## Tests

- The simulators (`pkg/withings/scalesim`, `pkg/yow/yowtest/bridgesim`) are built independently of the protocol code: they must not import it. Only tests, each other and `tools/yowsim` import them. A new feature adds its scenario.
- `tools/yowcheck` walks the wizard with our bridge (`tools/yowbridge`) on `pkg/yow/yowtest/wppsim` and checks what the scale received, what the panel got and what the server holds.
- A new model or wizard command needs a set-up flow that **starts from stock firmware** (`yow_wsm02_stock_test.go`, `TestAnOwnerSetsAScaleUpThroughTheRoutesOfTheWizard`). `pkg/frontend/testdata/wizard_commands.json` records what the wizard's script sends, and a backend test passes it through the server's real parser: after a change of the script run `DEXAFIX_UPDATE_GOLDEN=1 go test -count=1 -run '^TestTheWizardScriptRunsTheStepsInOrder$' ./pkg/frontend` (needs Node) and review the difference.
- `bridge/` has its own tests: `go vet ./... && go test ./...` inside it (CI job `bridge`).
- No real scale or Bluetooth hardware has been tried: do not write that a model works on one.
