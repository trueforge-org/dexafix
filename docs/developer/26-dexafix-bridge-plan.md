# Plan: a DexaFix bridge, our own desktop program

Status: **phases 1 to 6 built** (approved on 2026-12-24); 7 (the browser bridge) not started.
Since 2026-12-28 (design goal 18) `dexafix-bridge` is the only bridge DexaFix supports: YOW's Python
bridge, its gateway routes, the two-bridge comparison in `tools/yowcheck` and the firmware store
switch were removed. The history below is the plan as approved. See [state](#bridge-plan-state). It adds to the [YOW design](12-yow-design.md) and the
[bridge alternatives](16-bridge-alternatives-plan.md).

## State {#bridge-plan-state}

What follows the next heading is the plan as approved. What is built is described in
[design section 25](12-yow-design.md) and [the internals](14-yow-internals.md#yow-bridge-program-internals).

| Phase | State |
| --- | --- |
| 1 to 3: simulator, core, server | built; compared with YOW's bridge on simulated scales by `tools/yowcheck` |
| 4: `bridge/` module, window and Bluetooth LE for Linux, Windows, macOS | built |
| 5: release and CI jobs, documentation | written; the release has not run with the bridge jobs |
| 6: Bluetooth Classic (WS-30, WS-50, Body on 551) | built; simulator and `tools/yowcheck` only, no radio tested ([Classic plan](29-bridge-classic-plan.md)) |
| 7: browser bridge | not built |

**Not tried:**

- any real scale or Bluetooth adapter, so no flashing on any system;
- the windows on Windows and macOS (never looked at);
- the macOS packaging (never run);
- the first launch of the unsigned program on any system;
- pairing through a reverse proxy.

## Context

Setting up a YOW scale today needs YOW's Python bridge: install Python, use a terminal. We add
`dexafix-bridge`, a double-clickable program with a small status window, released next to the server
binary. Firmware is patched **only by the server**. YOW's bridge keeps working unchanged. The binary
comes first; the browser bridge of `docs/developer/16-bridge-alternatives-plan.md` follows later and
reuses the same Go core.

Decided with the user:

- Bluetooth LE first (all models except WS-30, WS-50, WBS06 on stock 551). Classic is a later phase.
- The bridge connects to the **main server address**. The scale keeps its own separate entrypoint
  (YOW public origin, ports 80/443). These are two different addresses.
- The firmware store is **on by default**.
- Binaries are **unsigned** (ad-hoc on macOS), with first-launch steps documented.
- It is tested side by side with YOW's bridge for functional parity.

**Limit:** no scale or Bluetooth hardware is available here. Parity with YOW against a simulator does
not prove that real flashing works. The docs say "not tried on hardware" until someone has.

## Design

### Contract

Our bridge speaks the existing `yow.bridge` v1 envelopes and commands, so the broker, relay, wizard,
step-up, audit and household isolation are reused. Only the door and the firmware path differ.

### Server

1. **Door.** `POST /api/v1/bridge/exchange` and `GET /api/v1/bridge/socket` on the api's public
   listener (mounted from `pkg/backend/main/yow_*.go`, beside `yow_bridge_mount.go`). Same failure
   limiter, caps and credential rules. The YOW gateway routes are untouched.
   - The socket skips the request budget and timeouts in the api, in `serve web --api-upstream` and in
     single-process `serve` (as `ownerBridgeSocket` / `socketChain` do in
     `pkg/frontend/handlers_yow_bridge.go`). Path constants go in `pkg/shared`, because the frontend
     may not import `pkg/yow`.
2. **Bridge kind.** New YOW migration `00003` (SQLite and PostgreSQL): `kind` (`yow`, `dexafix`) on
   `yow_bridges` and `yow_bridge_invitations`. A credential works only on the door of its kind.
3. **Invitation.** The wizard offers "DexaFix bridge" or "YOW bridge". Ours carries the base URL and
   a `type` field; YOW's is unchanged. `device.set_server` keeps using the YOW public origin.
4. **Firmware** (`pkg/yow/bridge/backend/transfer.go`, `yow_firmware_mount.go`). For a `dexafix`
   bridge, `firmware.generate` is never forwarded:
   - patched image stored: send it (existing `sendImage`);
   - missing: queue the stock download and patch (existing `wantStockFirmware`, `wantPatched`, same
     daily caps), show progress, wait with a bounded timeout, then send; otherwise a retryable error
     that says what is missing;
   - store off: an error telling the user to ask the administrator.
   YOW's bridge behaves as before.
5. **Store default.** `yow_mount.go` `loadYowSettings`: unset means on. An installation that saved
   "off" stays off. YOW itself stays off by default.

### Go core (root module, no cgo, 100 % covered)

All translated from YOW's bridge, with `// yow:mirror` and entries in `mirror.go`, `UPSTREAM.md`:

| Package | Contents | From |
| --- | --- | --- |
| `pkg/yow/bridge/scale` | WPP framing, session (probe, server, Wi-Fi, time, enrol, complete), OTA, behind a `Transport`/`Backend` interface. No I/O of its own, so the browser bridge can reuse it | `models/protocol.py`, `session.py`, `registry.py` |
| `pkg/yow/bridge/agent` | commands, one operation at a time, cancel, dedupe, device id and generation, artifacts, snapshot | `application.py` |
| `pkg/yow/bridge/client` | pairing, socket, heartbeat, backoff, stored pairing (0600), no stop during a flash | `__main__.py` |

- Reuse `pkg/yow/bridge/proto` (add the event encoding) and the pins in `pkg/yow/profile`.
- The bridge never patches. It does check images with `patch.Inspect` before flashing, as YOW does
  (classification, structure, model). This widens the "only the worker and `yowfirmware` parse an
  image" rule; `boundary_test.go` and `yow.instructions.md` change with it.
- Keep YOW's safety rules exactly: never retry START or a chunk, WBS13 window 15, no cancel after
  START, probe again after an unknown outcome.

### The program (`bridge/`, its own Go module)

A separate `bridge/go.mod` (with `replace => ../`) keeps the GUI, Bluetooth and cgo dependencies out
of the server binary and out of the root `go build ./...`.

- **GUI (Gio):** paste invitation, server and scale state, progress bar, log without secrets,
  disconnect/forget, refuses to close during a flash. The set-up steps stay in the web wizard.
- **Bluetooth LE**, one adapter per system behind `Transport`:
  - Linux: BlueZ over `godbus` (force LE, pairing agent, MTU), following `bluez.py`;
  - Windows: `tinygo.org/x/bluetooth` plus `winrt-go` pairing and the late-MTU wait;
  - macOS: `tinygo.org/x/bluetooth` (CoreBluetooth pairs by itself), with our own timeouts.
  Writes are always with response, as YOW.
- Platform code cannot be covered in CI. This is a stated exception to the 100 % rule, limited to the
  adapters and window drawing; all logic lives in the core or in GUI-free code with tests.

### Release

- `release.yaml`: a matrix job builds the bridge: Linux amd64/arm64 (native, `tar.gz` with
  `.desktop`), Windows amd64/arm64 (`CGO_ENABLED=0`, `-H windowsgui`, zip), macOS universal `.app`
  (ad-hoc signed, `NSBluetoothAlwaysUsageDescription`, zip).
- The GoReleaser job needs it, downloads into a gitignored folder and lists the files in
  `release.extra_files` and `checksum.extra_files` (both in the free edition), so cosign and
  provenance cover them. A step asserts that the Linux and Windows archives are there; the macOS
  one is left out when GitHub had no macOS runner. `THIRD_PARTY_NOTICES` goes in each archive.
- `ci.yaml`: build, vet, test, tidy and `govulncheck` for `bridge/` on each system (optional on macOS).

## Parity testing

1. `pkg/yow/yowtest/wppsim`: a simulated scale that speaks WPP bytes over TCP and records every frame.
   Built independently of the core, with faults (error frame, disconnect mid-OTA, missing
   acknowledgment, wrong reply, unsupported identity, per-model quirks).
2. **First run YOW's Python bridge against it**, through a TCP transport that our `tools/yowcheck`
   driver plugs in without changing YOW's code. This validates the simulator before our core exists.
3. `tools/yowbridge`: a headless run of our `client` + `agent` with the TCP transport.
4. `tools/yowcheck` walks the wizard twice against the same server, once per bridge, for every LE
   model and every fault, and compares:
   - the bytes the scale received (times and ids normalised);
   - the events and errors the panel got;
   - the resulting server state (scale enrolled, settings, firmware version).
   Intended differences (server-side firmware) are listed in design section 22; any other fails CI.
5. Port the cases of YOW's `bridge/tests/test_protocol.py` as Go table tests.

## Phases (each a PR, from `feat/dexafix-bridge`)

| # | Work |
| --- | --- |
| 1 | `wppsim`, and YOW's bridge running against it in `yowcheck` |
| 2 | Core packages and `tools/yowbridge`; parity job green for reads and settings |
| 3 | Server: door, `kind`, invitation choice, store default, firmware wait; parity green including OTA |
| 4 | `bridge/` module: GUI and Linux BLE; then Windows and macOS |
| 5 | Release and CI jobs; docs |
| 6 | Later: Classic (Linux, Windows, then macOS, whose main-thread run loop must coexist with the GUI) |
| 7 | Later: browser bridge on the same core |

Implementation goes to sub-agents per package; test and lint runs to `haiku-triage`; code and security
review after phases 2, 3 and 4.

## Documentation

- `16-bridge-alternatives-plan.md`: **remove** the "no Go bridge unless the browser fails" advice
  (summary, comparison, phases). Both are planned, the binary first, sharing the core.
- `12-yow-design.md`: a new section and goal for our bridge, store default (24.8), deviations (22).
- Developer 05, 13, 14, 25; admin 12 (download, first launch on each system, the two addresses,
  WebSocket through a reverse proxy, store default, workers needed); user 07.
- Link on the wizard page (`templates/device_setup.html`); `go generate ./pkg/frontend`.
- `AGENTS.md`, `yow.instructions.md` (add `bridge/**`), `ci-release.instructions.md` (no longer "one
  binary"), `copilot-instructions.md`.

## Verification

- `gofmt -l .`, `go build ./... && go vet ./...`, `go test -race ./...`, split mode, PostgreSQL,
  merged coverage 100 % for the root module; the same build and tests inside `bridge/`.
- `tools/yowcheck/run.sh`: the existing YOW checks plus the two-bridge comparison.
- Run the split deployment and pair `tools/yowbridge` through web's `/api/` proxy and through a
  reverse proxy; confirm the YOW bridge still pairs on the gateway.
- A snapshot release (`workflow_dispatch`) produces and checksums all bridge files.
- Window: run on Linux under a virtual display and look at a screenshot. Windows and macOS windows,
  and all real Bluetooth, need a person with that hardware; the PR lists exactly what was not tried.
