# Plan: Bluetooth Classic in the DexaFix bridge

> **History (2026-12-28).** DexaFix supports only its own bridge (design goal 18): `tools/yowcheck` no
> longer compares it with YOW's bridge, and `tcp_bridge.py` and `parity.py` are removed. The Classic walks
> remain, with checks of what the scale received, what the panel got and what the server holds.

Status: **not built**. It is phase 6 of the [bridge plan](26-dexafix-bridge-plan.md), made concrete. All of
it goes into one pull request, one commit per phase. It covers the WS-30 (`WBS03`), the WS-50 (`WBS02`)
and the Body (`WBS06`) on stock firmware 551, on Linux, Windows and macOS.

Checked against our code and, as text only, YOW at the pinned commit
`ae2e533867b6bdecddf050fd435c175dee791e78`. **No scale or Bluetooth adapter is available**, so nothing
here has been tried on hardware.

## How Classic differs from LE

| | Bluetooth LE (built) | Classic |
| --- | --- | --- |
| Link | GATT characteristic, writes and notifications | RFCOMM stream of the Serial Port Profile, UUID `0x1101` |
| Finding the channel | known service UUIDs | SDP query; no fixed channel number |
| Discovery | advertisements with the WPP service or a `body` name | inquiry (BR/EDR); name `WS-?30` or `WS-?50`, or address `00:24:E4` |
| Also listed | only what is advertising | paired or connected devices that were not seen |
| Framing | WPP frames | `01 00` resets; `01 01`, a 2-byte length, then bytes; packets may split WPP frames |
| First probe | MTU exchange (`0x155`) follows | reset, wait up to 1 s for its echo, 250 ms, probe with 5 s, retried once; no `0x155` |
| Packet size | ATT MTU minus 3 | 252 (WS-30, WS-50); 512 for dual-mode models, so 516 on the link |
| Server setting | pieces of 6 bytes | one command each to read and write; plain HTTP only |
| Enrolment record | `YOW-BLE-device-v1` | `YOW-Classic-device-v1` |
| Firmware update | `0x401`, chunks, `0x402`, `0x403` | the same commands; WBS06 551 must offer 512 bytes and a window of 4 |

Per model:

- **WS-30 and WS-50.** Classic only, for everything: probe, enrolment, server, Wi-Fi, time, Complete Setup
  and update. The probed hardware version is not checked. YOW reports WS-30 updates and settings working
  from Linux. We found no such report for the WS-50 by itself.
- **WBS06 on stock 551.** Classic is for the update only; configuration stays disabled. LE drops after
  about 40 seconds on the Mac YOW tested. YOW's Classic update passed once on macOS with a test harness.
  It is untested on Linux. Afterwards the user reconnects over LE.
- **WBS05 (Body+).** The registry also allows its update over Classic. It works over LE, so we do not
  offer it as the way to update it, and do not block it either.

## What our code already has

- `pkg/yow/bridge/scale`: the serial decoder and packets, reset and retry, one-command server read and
  write, capabilities, the 516-byte check before START, enrolment export and the WBS06 warnings. All are
  translated and tested against fakes. `Transport.Write` may be given a stream instead of one ATT write.
- `pkg/yow/bridge/agent` and `client`: no change expected. A scan names a model, and the backend is
  picked from it.
- Server: patch recipes, enrolment checks and plain-HTTP handling for `WBS02` and `WBS03` exist.
- Missing: every `Backend` for Classic (`bridge/internal/radio` returns an error today), a simulated
  Classic scale, and **a way in the set-up wizard to scan over Classic for a Body**. The list has only
  "Any Bluetooth LE scale", WS-30 and WS-50. YOW's page has a "Scan Classic" button that sends `WBS03`.
  We add an option "Body on firmware 551 (Bluetooth Classic)" with that value; it also helps with YOW's
  bridge. The probe then turns the session into `WBS06`.

## Shared design

A new pure package `pkg/yow/bridge/classic`, like `pkg/yow/bridge/ble`: the order of the steps, timeouts
and clean-up over a small interface for each system, covered to 100 % with fakes. `bridge/internal/radio`
holds only the system calls.

| Step | Rule (YOW's) |
| --- | --- |
| Scan | report `seen`, `paired_only` or `connected`; a remembered pairing is not presence |
| Model hint | `WBS03` or `WBS02` by name, otherwise `WBS03`; the probe decides |
| Connect | only a device of the last scan; SDP and open, bounded; a late success is closed again |
| Read | copy each block and pass it on; end of stream means disconnected |
| Write | one at a time, 30 s; a failure closes the link and nothing is resent |

The scan must return when its context ends, even if a system call is still running. Otherwise a connect
during a scan fails with "Scan is still stopping" after 5 seconds.

## Linux

- **API:** BlueZ over D-Bus, following YOW's `classic_linux.py`: discovery filter `bredr`, subscribe to
  signals before reading the objects, register a pairing agent and a client `Profile1` for the Serial Port
  UUID, call `ConnectProfile`, and receive the connected socket as a file descriptor in `NewConnection`.
- **Go:** `github.com/godbus/dbus/v5`, already a dependency; it passes file descriptors. The descriptor is
  made non-blocking and wrapped in `os.NewFile`. No cgo for this part and no new library.
- **Writes:** the kernel splits the stream, so `MaxWrite` is 516, as YOW's.
- **Pairing:** BlueZ does it when the connection needs it. A PIN or passkey is refused, with the advice to
  pair in the system settings.
- **Risks:** our LE path sets `PreferredBearer` to `le` on a dual-mode Body, and a Classic connect to the
  same BlueZ device afterwards is untried. Reject every `NewConnection` that is not for the chosen device,
  and close its descriptor.
- **Rejected:** a raw `AF_BLUETOOTH` socket, which would need our own SDP client.

## Windows

YOW has **no** Windows Classic at the pinned commit, so this is our own design, with nothing to compare
it with. Its open pull request 30 adds it (see [the comparison](17-yow-feature-parity.md)); we have not
read it.

- **Socket:** Winsock `AF_BTH`, `BTHPROTO_RFCOMM` through `golang.org/x/sys/windows`, which has
  `SockaddrBth`. With port 0 and the Serial Port service class, Windows does the SDP lookup itself. Go's
  `net` package does not know this family, so reading, writing and closing are our code.
- **Discovery:** `BluetoothFindFirstDevice` with an inquiry (`bthprops.cpl`, loaded lazily). It also gives
  the remembered and connected devices. The call blocks for the whole inquiry and runs aside.
- **Pairing:** first version: the user pairs in Windows Settings when the connect is refused, and the
  error says so. Later, if hardware shows a need: `BluetoothAuthenticateDeviceEx`. `winrt-go` generates no
  Classic device classes.
- **cgo:** none, so the programs stay cross-compiled.
- **Confidence:** fairly high that the socket calls work, as they are documented by Microsoft. Low that
  discovery and pairing behave well with a scale in setup mode. None of it can be shown without hardware.
- **Rejected:** the virtual COM port, which needs the user to pair first and pick a port.

## macOS

- **API:** IOBluetooth, following `classic_macos.py`: inquiry (1 to 48 s) plus paired devices, SDP query
  and a poll of the cached services (25 s), `openRFCOMMChannelAsync` (60 s; a first open of over 25 s was
  seen), `MaxWrite` from the channel's MTU.
- **Go:** our own small Objective-C file with cgo, as `quit_darwin.go` is. The program already needs cgo
  and already has `NSBluetoothAlwaysUsageDescription`. Link `-framework IOBluetooth`.
- **Main run loop:** IOBluetooth calls its delegates on the run loop of the thread that asked. YOW pumps
  that loop itself. We must not: Gio's `app.Main` runs `[NSApp run]` on the main thread. So every call is
  sent there with `dispatch_async(dispatch_get_main_queue(), ...)` and the callbacks come back to Go.
- **Do not block the main thread.** YOW uses `writeSync`; from the main queue that would freeze the window
  during an update. Use `writeAsync` and wait in Go for the completion callback.
- **Receive buffer:** copy it before the callback returns. No Go or Objective-C exception may leave it.
- **Risks, all untested:** this is the riskiest of the three. Callbacks for cached services may not come,
  the Bluetooth permission prompt may behave differently for IOBluetooth, and `writeAsync` with Apple's
  flow control has no YOW precedent. `tools/yowbridge` has no run loop and does not use this backend.

## Simulator and parity

- `pkg/yow/yowtest/wppsim` gets `WBS03`, `WBS02`, and `WBS06` on 551 over Classic. The TCP messages stay;
  after `C` the `W` and `N` messages carry pieces of the serial stream and `maxWrite` is 516. The serial
  packets are written again from YOW's behaviour, without importing our bridge.
- New faults: no echo of the reset, first probe unanswered, packets split anywhere, a write limit below
  516 (WBS06 must refuse before START), disconnect during an update, missing acknowledgment.
- `tools/yowsim wpp` and `pkg/yow/bridge/scale/tcpscale` pass the new models through. `tcp_bridge.py`
  replaces YOW's backend for every model, so YOW's code stays unchanged.
- `tools/yowcheck` walks each Classic model with both bridges and compares the bytes, the panel events and
  the server state, as for LE. A new difference needs a reason in `parity.py` and design section 22.
- Port YOW's Classic cases of `test_protocol.py` as table tests where ours lack them.
- **This proves the protocol, not the radios.** No platform backend runs in `yowcheck`.

## Phases

Each is a commit. Test runs go to `haiku-triage`. "Bridge checks" means `go vet ./... && go test ./...`
inside `bridge/`.

| # | Work and files | Check | Unverified after it |
| --- | --- | --- | --- |
| 1 | Simulator and parity: `yowtest/wppsim`, `tools/yowsim`, `scale/tcpscale`, `tools/yowcheck`; fixes in `scale` if it finds any | `go test ./pkg/yow/...`; `tools/yowcheck/run.sh` (Docker, CI job `yow`) | real firmware replies, OTA limits of WS-30 and WS-50 |
| 2 | Wizard option: `templates/device_setup.html`, `static/device-setup.js` | `go test ./pkg/frontend/...`; both bridge kinds on the simulator | a real WBS06 on 551 |
| 3 | Core `pkg/yow/bridge/classic`, `// yow:mirror`, `upstream/mirror.go`, `UPSTREAM.md`, `boundary_test.go`, `yow.instructions.md` | `go test -race ./pkg/yow/...`, 100 % coverage | nothing runs against a system yet |
| 4 | Linux: `bridge/internal/radio` (`radio.go`, `bus_linux.go`, `radio_linux.go`) | bridge checks, with a fake bus and a socket pair | BlueZ itself, pairing, the dual-mode Body |
| 5 | Windows: `radio_windows_classic.go` | bridge checks on the Windows runner; `GOOS=windows CGO_ENABLED=0` build for amd64 and arm64 | everything on a radio |
| 6 | macOS: `radio_darwin_classic.go` and its Objective-C file | bridge checks and build on the macOS runners, both architectures | everything on a radio, run loop with Gio, permission |
| 7 | Docs: design sections 22 and 25, developer 14, 17, 25, 26; admin 12; user 07; messages that say Classic is missing; `go generate ./pkg/frontend` | plain and split tests; `markdownlint-cli2` | |

`radio.Names()` gains `BlueZ RFCOMM`, `IOBluetooth` and `Winsock RFCOMM` with its phase. The release
workflow and `package.sh` need no change.

## Open questions

1. **Ship untested platforms?** A firmware update over a transport that no one has tried can fail half
   way. Proposal: ship all three, and say "not tried on hardware" in the program and the docs. The other
   choice is to allow discovery and settings but no update until someone has reported one.
2. **Windows at all?** Without hardware or a YOW reference it is the least certain part. It could wait
   until someone with a WS-30 or WS-50 can test it.
3. **The YOW string** "Classic requires a Mac or Linux computer" is in `scale` and in our wizard. With
   Windows Classic it is wrong for our bridge but right for YOW's. Proposal: keep it until Windows is
   tried, then change it and list the difference.
4. **Testers.** Who has a WS-30, a WS-50 or a Body on 551, and on which system?
5. **Pull request 30** of YOW: read it (as text) before phase 5?
