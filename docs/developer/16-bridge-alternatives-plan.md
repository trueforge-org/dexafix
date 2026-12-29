# Alternatives to the YOW Bridge: a proposal

> **History (2026-12-28).** This is the proposal as it was written. DexaFix now supports only its own
> bridge program; YOW's Python bridge and its routes were removed (design goal 18).

Status: investigated on 2026-12-22. The [server-side Go patcher](#server-side-go-patcher) is built.
Decided on 2026-12-24: **both** a Go bridge program (Option B) and the browser bridge (Option C3) are
made, the program first, because it is the better place to build the shared core. See the
[plan](26-dexafix-bridge-plan.md). The Go program is built for Bluetooth LE, not tried on hardware; the
browser bridge is not. It adds to the
[YOW design](12-yow-design.md), sections 7 and 24.

YOW means [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh), read at commit `d5dcefd`.
Marks used below: **code** (read in the code or docs of YOW or DexaFix), **web** (read in a source
listed at the end), **inferred** (our reasoning) and **hardware** (only a real scale can show it).
No scale or Bluetooth hardware was available, and nothing from YOW was run.

## Summary

1. **Build the Go patcher first.** It is small, needs no hardware and changes nothing on the bridge.
   It cannot silently produce a wrong image: every result must match YOW's pinned SHA-256.
2. **Then build a Go bridge program** with a small window, with the message framing, the scale
   session and the firmware transfer in a core that has the transport behind an interface.
3. **Then the browser bridge**, with that core on the server and the page only moving bytes. Start
   with a read-only probe page on a real scale.
4. **Keep YOW's Python bridge** working until ours have flashed real scales.

## What the bridge does today

The server hands commands to a local Python program over an authenticated WebSocket
(`yow.bridge` v1, [section 7](12-yow-design.md)). The program does the Bluetooth work (**code**).

| Task | Where in YOW's `bridge/src/yow_bridge/` |
| --- | --- |
| Pair with the server, keep the socket, reconnect | `__main__.py` |
| Command handling, one operation at a time, progress | `application.py` |
| Discovery, connection, Bluetooth pairing, write size | `transports/` |
| Message framing (WPP) and the serial layer for Classic | `models/protocol.py` |
| Identity probe, server, Wi-Fi, time, setup, enrolment record | `models/session.py` |
| Firmware transfer (start, batches, acknowledgments, completion) | `models/session.py` |
| Download the stock image, patch it, inspect any image | `firmware/` |

The Python bridge without tests and recipes is about 3,400 lines.

### Transport per model

| Model | Default transport | Notes (**code**) |
| --- | --- | --- |
| WBS13 (Body Smart) | BLE GATT | Characteristic needs encryption; OTA window of 15 |
| WBS05 (Body+) | BLE GATT | Also has a Classic update path in the registry |
| WBS05S (later Body+) | BLE GATT | Own service UUID and container layout |
| WBS04 (Body Cardio) | BLE GATT | Own service UUID |
| WBS06 (Body) | BLE GATT | Stock v551 must be **flashed over Classic** (BLE drops after about 40 s) |
| WBS03 (WS-30) | Classic RFCOMM, serial port profile | No BLE |
| WBS02 (WS-50) | Classic RFCOMM, serial port profile | No BLE |

### Facts that shape every option

- **Framing** is simple: a 5-byte header, then type-length-value fields. Classic adds a 4-byte
  serial header and a reset exchange (**code**).
- **BLE services** are five vendor UUIDs of the form `000000X0-5749-5448-....` (**code**).
- **Write size matters.** Control frames go in one write. The session uses the smallest of the
  scale's own size hint and, for WBS13, the link's ATT MTU minus 3 (**code**).
- **The session secret** comes back in the identity probe, except on a factory-new WBS13 (**code**).
- **OTA** is: start (command `0x401`), raw chunks, an empty acknowledgment (`0x402`) after each
  batch of 1 to 32, then completion (`0x403`). It is never retried or resumed (**code**).
- **The scale picks the flash slot**, and YOW's notes say it takes the one with the lower version.
  Startup selection and recovery differ per model and are only partly known (**code**).
- **The Python bridge keeps a running transfer going** when the server or browser disconnects
  (**code**). A replacement should keep that property.
- **Platform quirks** are where the work is: BlueZ picks Classic for the dual-mode WBS06 unless told
  otherwise; Windows needs explicit pairing, reports the MTU late and fails on a full service
  listing of WBS13; macOS needs a running Cocoa loop for Classic (**code**).

## Option A: keep YOW's Python bridge

**Feasibility:** built, and YOW reports hardware results on macOS, Linux and Windows. Our code has
not been tested against real hardware.

**Upsides:**

- No new code, and no Bluetooth or flashing risk of our own.
- YOW maintains new models and fixes; we update a pinned commit.
- Covers Classic on macOS and Linux.

**Downsides:**

- The user installs Python 3.11+, makes a virtual environment and uses a terminal.
- No WS-30 or WS-50 on Windows, and nothing from a phone.
- It downloads the stock image itself, over plain HTTP with a pinned hash, unless our firmware
  store sends the patched image.

**Size:** none. A cheap improvement is one packaged install command in our user docs.

## Option B: a Go command-line bridge

A `dexafix-bridge` program that speaks the existing contract, so the server does not change.

**Feasibility:** good on Linux, more work on macOS and Windows.

| Piece | State in Go |
| --- | --- |
| BLE central | `tinygo.org/x/bluetooth` v0.17.0 (BSD): BlueZ, CoreBluetooth and WinRT (**web**) |
| BLE pairing | No desktop pairing call seen. macOS pairs by itself; on Linux we would call BlueZ; Windows needs work (**inferred**) |
| BLE write size | `GetMTU` exists, but its meaning on macOS differs between versions (**web**) |
| macOS build | Needs cgo and Xcode, and cannot be cross-compiled (**web**) |
| Classic, Linux | A BlueZ profile over D-Bus, as YOW does, or an RFCOMM socket (**inferred**) |
| Classic, macOS | IOBluetooth through our own cgo code (**inferred**) |
| Classic, Windows | Bluetooth sockets or the virtual COM port (**inferred**, not checked) |

`tinygo.org/x/bluetooth` has no Classic support. Small Go libraries for Classic serial exist, but
they are young or need an external helper (**web**), so we should not depend on them.

**Upsides:**

- One downloaded binary, no Python.
- Server, broker and setup pages stay as they are.
- Keeps a transfer running when the browser or network drops.
- `pkg/yow/yowtest/bridgesim` already speaks this contract in Go, as a model (**code**). It stays
  test code, independent on purpose.

**Downsides:**

- Three operating systems of Bluetooth code that CI cannot exercise.
- A release pipeline for more binaries, plus signing on macOS and Windows to avoid warnings.
- The user still installs and runs a program.
- We own every bug that can happen during a flash.

**Size:** about 3,500 to 4,500 lines of Go plus tests. Linux BLE alone is about 2,000.

## Option C: the browser does the Bluetooth part

### What browsers allow

| Browser and OS | BLE (Web Bluetooth) | Classic serial (Web Serial) |
| --- | --- | --- |
| Chrome, Edge on macOS, Windows, ChromeOS | Yes | Yes, from Chrome 117, paired devices |
| Chrome on Android | Yes | RFCOMM planned for 137; sources differ on the exact version |
| Chrome on Linux | Behind a flag, "not supported" | Yes, from Chrome 117; test it |
| Firefox desktop | No | Web Serial from 151, but only ports the OS already made |
| Safari, and every browser on iOS | No, WebKit opposes it | No, WebKit opposes it |

All rows are **web**. Rules that apply (**web**):

- HTTPS (or localhost) is required.
- A device chooser opens only after a click, and the user picks the device there.
- Every service used must be listed in `filters` or `optionalServices`. We would list all five.
- Chrome's GATT blocklist does not include the scales' UUIDs.
- A value written is at most 512 bytes, and the page **cannot read the MTU**.
- Keeping permission between visits is behind a flag, so expect to choose the scale each time.
- Classic serial is reachable through Web Serial: the Serial Port Profile needs no allow-list.

iPhone and iPad users cannot do this. They need a computer today too.

### Three ways to build it

| Variant | Protocol logic | Judgement |
| --- | --- | --- |
| C1 | Written again in JavaScript | Works, but the repository has no JavaScript test tooling, and this code can flash a device |
| C2 | Go compiled to WebAssembly | Testable in Go, but needs `'wasm-unsafe-eval'` in our CSP and ships a large binary |
| **C3** | **Go on the server; the page is a byte pipe** | **Recommended** |

### C3 in detail

```text
panel ─> broker ─> virtual bridge in Go (same commands and events as YOW's)
                        │ "write these bytes" / "these bytes arrived"
                        v
              page: a small script ──Web Bluetooth / Web Serial──> scale
```

- The api gets a Go **virtual bridge**: framing, session and command handling, with the transport
  behind an interface. To the broker and the setup pages it looks like another bridge.
- The page connects, subscribes, writes what it is told and returns what it receives, over a
  same-origin WebSocket. The CSP stays `script-src 'self'`, with no CDN and no build step.
- **Firmware transfer runs in the page.** The server sends the image once over HTTPS with the packet
  size and batch size; the page does the chunk and acknowledgment loop. A lost server connection
  then does not stop a transfer. A closed tab, a sleeping computer or a reload does. Warn before
  leaving and hold a screen wake lock.
- The page checks the image's SHA-256 before the first byte is sent.
- **Patching stays on the server** (the Go patcher below). No WebAssembly is needed.

**What changes for secrets** (**inferred**):

- The identity reply, with the scale's secret, passes through the browser's memory. Today the
  secret never reaches the browser. This is a real change to sections 7.4 and 15 of the design: a
  script injection on this page could read it. The server takes the secret from the bytes, stores it
  sealed and sends nothing back that contains it. Never log these frames.
- The Wi-Fi password goes to the server, which builds the frame. That is no worse than today's relay.
  Never store or log it. Building that one frame in the page would be a later improvement.
- The server must not believe that what the page reports is a real scale. It is the same trust as
  the paste form of section 7.3, so the same checks apply.
- Flashing and enrolling keep the password step-up. An owner would now fetch the image for their own
  flash, which section 24.7 does not allow yet.

**Write size** is the main open risk (**hardware**). WBS13 reports its usable size itself. Other
models may answer with the requested 512. Writing with response above the MTU makes the system use a
"long write", and nobody has shown that the scale accepts that. Twenty-byte writes always fit, but
would make a 1.2 MB flash take very many round trips. Test which fixed size works per model and
system, and keep it in the model profile.

**Upsides:**

- Nothing to install; works on Android phones.
- All protocol logic in Go, tested against a simulated scale, once.
- May give WS-30 and WS-50 on Windows, which Python does not (**hardware**).

**Downsides:**

- No Safari, iOS or Firefox; Linux Chrome needs a flag.
- We own the protocol and its bugs, and follow YOW by hand.
- Pairing is done by the browser and system, with no control from the page. Windows pairing and the
  WBS13 service listing are known trouble in Python and may be in Chrome (**hardware**).
- WBS06 cannot be forced onto BLE from a page (**inferred** from the BlueZ quirk).

**Size:** about 1,500 to 2,000 lines of Go plus tests, 300 to 450 lines of JavaScript, and small
changes to the panel. The secret handling, broker rules and audit can mostly be reused.

## Server-side Go patcher

**Built since**, but run in a worker of its own (`yow-patch`) instead of the api, with room for own
recipes: see [design section 24.7](12-yow-design.md#247-firmware-store) and the
[plan](24-yow-server-patching-plan.md). What follows is the proposal as it was.

This is useful with every option, including A. See [How YOW patches firmware](22-yow-firmware-patching.md)
for the recipe format, the container checks and the maintainer-build pipeline in full, and
[Finding what to patch](23-yow-firmware-discovery.md) for how YOW located what to patch and
confirmed no signature blocks it.

### What a recipe is

YOW's end users need no compiler. A recipe is JSON (**code**): the stock address, size and SHA-256;
one inserted block of zeros (4, 8 or 16 KiB); in some models one copy of a stock table of 84 or 156
bytes into it; 128 to 302 byte replacements, each with the SHA-256 of what it replaces; and the
output size and SHA-256. The seven files are about 345 KB, of which about 26 KB are changed bytes.
YOW's `apply` function is about 40 lines.

### What checks an image

| Container | Models | Checks (**code**) |
| --- | --- | --- |
| Four sections | WBS02, 03, 04, 05, 06 | CRC32 of header, section table, each section and the whole file |
| TLV, 88-byte header | WBS13 | CRC32 of header and each component |
| Its own layout | WBS05S | CRC32 of header and each section |

In every model the radio and bootloader parts must equal the stock ones by SHA-256. The CRC is the
one in Go's `hash/crc32` (IEEE).

**No signature on the application was found.** YOW ran WBS05's own bootloader in an emulator: a
changed image with repaired CRCs was accepted. It also reports modified images booting on real
WBS13, WBS06, WBS03 and other scales (**code**).

### Proposed design

- A pure package, `pkg/yow/patch`: `Apply(stock, model)` and `Inspect(image, model)`, standard
  library only. About 350 lines, mostly inspection, plus tests.
- The recipe files are copied unchanged into `pkg/recipes/<model>/<stock version>/<id>.json` (`yow<version>.json` for YOW's own), pinned to the upstream commit
  like the other copied files, and listed in `UPSTREAM.md` and `THIRD_PARTY_NOTICES`.
- The api runs it when a pinned stock image is stored and the patched one is missing. The existing
  store and `artifact.begin`, `chunk`, `finish` then deliver it, so **the Python bridge needs no
  change** and needs no download from Withings.
- This replaces the line in the design that says the server does not patch and that patch data is not
  copied (sections "Current goals" and 24.7).

### Proving it is byte-identical

- `Apply` fails unless the output has the pinned size and SHA-256. That holds in production, not only
  in tests, so a porting bug gives an error, not a different image.
- CI cannot hold vendor images. Test with synthetic containers and recipes, one failing case per
  check.
- An opt-in test reads real stock images from a directory named by an environment variable and
  patches all seven. YOW does the same with `YOW_TEST_FIRMWARE_DIR`. Not run in this investigation,
  because no firmware was downloaded.
- A test keeps recipe values equal to our pins in `pkg/yow/profile`.

### Changes beyond YOW's recipes

Go can edit an image and repair its CRCs. Changing data, such as the startup bitmap, is practical.
Changing code is not Go work: YOW writes ARM code in C and assembly, builds it with Apple Clang and
checks it in an emulator (**code**). We should not take that over.

Any image of our own has an unknown hash, so the bridge asks for `FLASH UNKNOWN`. Keep that. Allow
it for administrators only, and only after it has run on a spare scale. A correct CRC says nothing
about whether the code boots.

## Comparison

| | A: Python | B: Go program | C3: browser | Go patcher |
| --- | --- | --- | --- | --- |
| User installs | Python and a terminal | one program | nothing | nothing |
| BLE scales | macOS, Linux, Windows | same, after work | Chrome and Edge, Android | any bridge |
| Classic scales | macOS, Linux | macOS, Linux, maybe Windows | Chrome desktop, maybe Android | any bridge |
| Phone | no | no | Android | not relevant |
| Survives server loss during flash | yes | yes | yes, while the tab lives | not relevant |
| Server changes | none | none | virtual bridge, page | store fill |
| New code (without tests) | none | 3,500 to 4,500 | 1,800 to 2,450 | about 350 |
| Risk of damaging a scale | YOW's | ours, new transports | ours, new transports | low: hash-bound |

## Risk of reimplementing

- A wrong image is prevented by the pinned hashes. A wrong **transfer** is not: chunk size,
  acknowledgment counting and aborting are ours.
- Copy YOW's limits exactly: never retry START or a chunk, require 15 packets per batch on WBS13 and
  512 bytes with 4 on the WBS06 Classic path, refuse unknown identities, and require a new probe
  after any transfer.
- An interrupted transfer probably leaves the running slot usable, but this is **inferred** and not
  guaranteed. YOW warns that it can leave an incomplete slot and has UART recovery notes for only
  some models. Treat every first flash on a new transport as able to brick the scale.
- Build the session against recorded command sequences from YOW's tests and our simulator, with
  faults: lost acknowledgment, early disconnect, wrong reply order.

## Keeping up with YOW and licensing

- YOW changes often: new models, recipe versions and platform fixes. With the pin and the
  `// yow:mirror` comments in `pkg/yow/upstream`, an update means: change the commit, replace recipes
  and pins, and read the diff of every mirrored function.
- Never update a recipe without its pins; the test above enforces it.
- YOW is MIT. Translated code and copied data (recipes, schemas, vectors) need the copyright and
  licence notice. Facts the protocol itself dictates, such as UUIDs, command numbers and framing, do
  not.

## Phased plan

Each step has a go or no-go check. The cheapest experiments come first.

| Phase | Work | Needs hardware | Go on when |
| --- | --- | --- | --- |
| 0 | On a real scale, one manual read-only run of YOW's bridge (`--probe`) to record model, firmware and write limit | yes | the scale is found and identified |
| 1 | Go patcher and inspector, store fill | no, needs stock images | all pins that can be obtained match |
| 2 | Static read-only probe page: choose, connect, subscribe, identity probe, show the reply without the secret | yes | BLE probe works on the systems users have; pairing needs no tricks |
| 3 | On the same page: read server and Wi-Fi name; try write sizes; try Web Serial on a WS-30 or WS-50 | yes | a write size is found per model and system |
| 4 | Go core and virtual bridge for reads and settings; simulator tests | no | tests pass; phase 3 results are in the profile |
| 5 | Settings writes and enrolment from the browser | yes | a full set-up works on a scale already on YOW firmware |
| 6 | Flash from the browser, one model at a time, on a spare scale with a recovery route | yes | repeated successful flashes; off by default until then |
| 7 | Classic over Web Serial, if phase 3 allowed it | yes | same as phase 6 |

These are the phases of the browser bridge. The Go bridge program comes first, with its own
[plan](26-dexafix-bridge-plan.md), and gives phase 4 its core. If phase 2 or 3 fails, the browser
bridge stops there.

## What only real hardware can show

- Whether Chrome can pair with each model on macOS, Windows, Android and Linux, including WBS13's
  encrypted characteristic.
- Whether the advertisement carries the service UUIDs or only the name (the filter needs both ways).
- Whether Windows Chrome can list WBS13's services.
- Which write sizes work, whether long writes are accepted, and how long a flash takes.
- Whether a dual-mode WBS06 connects over BLE from a browser.
- Whether Web Serial can open the serial channel of a WS-30 or WS-50, per system.
- Behaviour when the tab is in the background or the screen locks.
- What each model does after an interrupted transfer.
- That a server-patched image flashes and boots. The bytes are equal to YOW's, so no difference is
  expected.

## Open questions

| # | Question | Recommended answer |
| --- | --- | --- |
| 1 | Which scales and systems are on hand for testing? | Find out first; it decides what can be offered |
| 2 | May the server patch and keep patched images? | Yes; it updates sections "Current goals" and 24.7 |
| 3 | Is it acceptable that the scale's secret passes through the browser in C3? | Yes, on the setup page only, with no third-party scripts (turn analytics off there) |
| 4 | May owners flash from the browser, which hands them the image? | Yes, pinned images only, after the step-up |
| 5 | Is iOS and Safari support needed? | No; they keep the Python bridge on a computer |
| 6 | Offer custom images? | Not now |
| 7 | Keep Python as a supported path for the long term? | Yes, at least until phase 6 has passed on every model we offer |

## Sources

Read on 2026-12-22.

- [Web Bluetooth implementation status](https://github.com/whatwg/bluetooth/blob/main/implementation-status.md)
- [Web Bluetooth specification](https://bluetooth.spec.whatwg.org/) (512-byte limit, seen through a
  search summary)
- [Chrome: Web Bluetooth](https://developer.chrome.com/docs/capabilities/bluetooth)
- [GATT blocklist](https://github.com/WebBluetoothCG/registries/blob/master/gatt_blocklist.txt)
- [Chrome: serial over Bluetooth](https://developer.chrome.com/blog/serial-over-bluetooth)
- [Intent to ship: Web Serial over Bluetooth on Android](https://groups.google.com/a/chromium.org/g/blink-dev/c/BqUGCcurReE)
- [Mozilla: Web Serial in Firefox](https://hacks.mozilla.org/2026/05/web-serial-support-in-firefox/)
- [WebKit position on Web Serial](https://github.com/WebKit/standards-positions/issues/199)
- [WebKit position on Web Bluetooth](https://github.com/WebKit/standards-positions/issues/570) (seen
  through secondary sources)
- [tinygo-org/bluetooth](https://github.com/tinygo-org/bluetooth) and
  [its package page](https://pkg.go.dev/tinygo.org/x/bluetooth)
- [bluetuith-org/bluetooth-classic](https://github.com/bluetuith-org/bluetooth-classic)
- YOW at `d5dcefd`: `bridge/`, `contracts/bridge/v1/`, `firmware/`, `docs/hardware-acceptance.md`
  and `docs/wbs06-v551.md`
