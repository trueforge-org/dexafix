# Can a web page flash the scales?

Status: investigated on 2026-12-25, **not built, not tried on hardware**. It goes further than the browser
option (C3) of the [bridge alternatives](16-bridge-alternatives-plan.md#c3-in-detail) on flashing only.

Marks: **code** (read here), **web** (a source listed at the end), **inferred** (our reasoning),
**unconfirmed** (no source settled it) and **hardware** (only a real scale can show it).

## Answer

**Yes, on paper, for some browsers.** Nothing in the way of flashing forbids it. The transfer is ordinary
writes and notifications over one GATT characteristic, or a serial stream over Bluetooth Classic (**code**).
It is **not possible** on an iPhone or iPad, in Safari, or over Bluetooth LE in Firefox (**web**).
Whether it works on a real scale is unknown.

**Recommendation:** do not build browser flashing yet. Run the [read-only experiment](#the-first-experiment). Build
only if it passes, the desktop bridge has flashed real scales, and people need no install or Android.

## What the transfer needs

All **code**, from [`ota.go`](../../pkg/yow/bridge/scale/ota.go) and
[`session.go`](../../pkg/yow/bridge/scale/session.go).

| Need | Detail | In a browser |
| --- | --- | --- |
| GATT service and characteristic | One pair per model: `000000X0-5749-5448-00YY-000000000000` and `00000024-...`, with `YY` 07 (`WBS06`), 10 (`WBS13`), 05, 06 and 0d | List all five in `optionalServices`. None is on the GATT blocklist (**web**) |
| Write type | Always with response | `writeValueWithResponse()`, at most 512 bytes (**web**) |
| Sequence | `0x401` START with the length, raw chunks, an empty `0x402` after each window, `0x403` | Plain writes and notifications |
| Chunk size | The least of the scale's offer (at most 512 on LE), the link's write limit and the size the scale gave in command `0x155` | See [write size](#write-size) |
| Window | 1 to 32 packets; `WBS13` must say 15, `WBS06` over Classic 4 of 512 bytes | No limit from the browser |
| Timeouts | 90 s for START, 60 s for an acknowledgment, 90 s for completion, 30 s for a write | A frozen or sleeping page misses them |
| Pairing | `WBS13`'s characteristic needs encryption | The browser and system do it; see [pairing](#pairing) |
| Reconnects | **None during a transfer.** Nothing is resent or resumed | A lost link ends the update |
| Image | 0.76 MB (`WBS02`) to 1.22 MB (`WBS13`), checked by size and SHA-256 | Fits in memory easily |

START matters most: it erases a flash slot before the first chunk arrives
([discovery notes](23-yow-firmware-discovery.md)). About 5,000 writes follow for `WBS13` at 244 bytes each
(**inferred**). How long that takes has never been measured.

### Write size

A page cannot read the ATT MTU (**web**; a proposed Chrome addition covers only writes without response).
This matters less than [document 16](16-bridge-alternatives-plan.md#c3-in-detail) feared:

- `WBS13` answers `0x155` with value `0x992`, the link's MTU minus 3, as the scale sees it (**code**). The
  page needs nothing from the browser.
- The other BLE models answer with a list of sizes, and the code takes the smallest (**code**). Whether it
  follows the link's MTU is **hardware**. If it says more than the link carries, the system would use a long
  write, which no one has shown the scale to accept.

### Pairing

A page has no call to pair. Chromium's notes say macOS and Android pair by themselves, and that Windows and
Linux need the browser to start it (**web**). Its older status table marks on-demand pairing only for Android
and macOS. Our desktop bridge pairs explicitly on Windows (**code**). So `WBS13` on Windows is **unconfirmed**.

## Per model

| Model | Update link | Browser route | Judgement |
| --- | --- | --- | --- |
| `WBS13` Body Smart | LE | Web Bluetooth | Best case for write size; pairing is the risk |
| `WBS05` Body+ | LE (Classic also allowed) | Web Bluetooth | Likely; write size is **hardware** |
| `WBS05S` later Body+ | LE | Web Bluetooth | The same |
| `WBS04` Body Cardio | LE | Web Bluetooth | The same |
| `WBS06` Body | LE | Web Bluetooth | The same; a page cannot force LE on this dual-mode scale (**inferred**) |
| `WBS06` on stock 551 | Classic only | Web Serial | Needs the system to pair it first, and 516-byte writes; **hardware** |
| `WBS03` WS-30, `WBS02` WS-50 | Classic only | Web Serial | Plausible: the serial port profile needs no allow-list (**web**) |

The page sends the same serial packets as [Classic in the bridge](29-bridge-classic-plan.md).

## Per platform

| Browser and system | Bluetooth LE | Classic (Web Serial) |
| --- | --- | --- |
| Chrome, Edge: macOS, Windows | Yes | Yes (Bluetooth ports from Chrome 117) |
| Chrome: ChromeOS | Yes | Yes, from 117 |
| Chrome: Android | Yes | Yes, from Chrome 138 |
| Chrome: Linux | Only with the experimental web platform flag; unsupported | Yes, from 117; test it |
| Firefox desktop | No | Web Serial from 151; a WS scale through a system serial port is **unconfirmed** |
| Firefox Android | No | No |
| Safari, and any browser on iOS | No | No |

All **web**; Android Classic shipped in 138, not 137 as document 16 expected. Both APIs need HTTPS or localhost
and a click to open the chooser. Reopening a scale without it (`getDevices()`) is behind a flag (**web**).

## How it would be built

**Compile the Go bridge to WebAssembly. Do not write the protocol again in JavaScript.**

Document 16 recommends C3: Go on the server, the page a byte pipe, but the transfer loop in the page. Those
do not fit together. A page that runs the loop must frame and decode `0x402` and `0x403` and apply every
limit. That is a second, untested copy of the code that can brick a scale. Keeping the loop on the server
avoids it, but then a lost network stops an update half way.

`scale` and `agent` already build with `GOOS=js GOARCH=wasm` (**code**, run on 2026-12-25). The agent is
5.9 MB, or 1.5 MB with gzip. It keeps YOW's rules, the image inspection and the typed `FLASH` consent.

| Part | Work |
| --- | --- |
| `scale.Backend` | About 200 lines of `syscall/js` or JavaScript around Web Bluetooth and Web Serial |
| Journal of the last update | `agent` writes a file; a page needs an interface over `localStorage` |
| Server socket | `client` does not build for wasm, and a browser WebSocket cannot send an `Authorization` header. Add a cookie-authenticated, same-origin door in `web` that proxies to the api |
| CSP | `'wasm-unsafe-eval'` on this page only, and no third-party scripts |
| Tests | The Go parts against `wppsim`; the JavaScript adapter has no test tooling |

The page then is one more `yow.bridge` v1 bridge: the broker, wizard, step-up, audit and stored firmware
stay as they are. The page never patches.

The cost: the scale's secret and the Wi-Fi password pass through page memory, where a script injection could
read them. Today the secret never reaches a browser ([design 7.4](12-yow-design.md)).

## Bricking: what a page can and cannot do

A page keeps the bridge's protocol protections: pinned images, inspection, no resend, no cancel after
START. An interrupted update probably leaves the running slot usable (**inferred**, not guaranteed).

| Event | Desktop bridge (**code**) | Page |
| --- | --- | --- |
| Server or network lost | Continues | Continues, if the loop runs in the page |
| Window or tab closed, reload | Refuses to close during an update | Ends it. `beforeunload` can only ask (**inferred**) |
| Idle sleep | Holds a system power assertion | A screen wake lock keeps the screen on while the page is visible |
| Lid closed, sleep chosen | Not stopped | Not stopped (**inferred**) |
| Another tab or window in front | No effect | The wake lock is released (**web**) |
| Browser crash, discard or update | Not applicable | Ends it |

Hidden tabs need care:

- Chrome does not drop a GATT link because a tab is hidden; its code then stops only advertisement watching
  (**web**). Its Energy Saver freezing exempts pages that control a Bluetooth or serial device (**web**).
- Chrome slows timers in hidden pages, after five minutes to once a minute for chained ones (**web**). Go on
  wasm sleeps with `setTimeout`, and the loop pauses after each window. So the page build must not wait on a
  timer there (**inferred**).
- Web Bluetooth is not available in a Web Worker (**web**), so the LE loop cannot move there.
- What Android does to the link when the screen locks or the user switches app is **unconfirmed**. Treat
  a phone as usable only while the page stays in front.

A page cannot promise to finish. The GATT blocklist also bans some unsigned firmware update services
(**web**); the scales are not on it, but could be added (**inferred**).

## The first experiment

A static page on `localhost`, no server code, about 150 lines of JavaScript. It flashes nothing and sends
only the two requests the probe already sends:

1. Choose the scale, connect, subscribe.
2. Identity: write `01 01 01 00 0a 01 2a 00 06 01 01 00 00 00 01`.
3. Write size: write `01 01 55 00 06 09 90 00 02 02 00` and show the sizes in the reply.
4. Repeat the identity request every five seconds for ten minutes, with the tab hidden and, on Android, the
   screen locked. Log gaps and disconnects.

**Never show or log the identity reply as it is: it holds the scale's secret.**

Run it on Windows, macOS and Android, with a `WBS13` and one other BLE model. Note the negotiated MTU from a
Bluetooth trace (on Linux `btmon`, on Android the HCI log). For a WS-30 or WS-50, do steps 2 and 4 over Web
Serial.

This settles pairing, subscribing, the write size and whether a hidden page keeps its link. If a system
fails, do not offer it. If a scale reports more than MTU minus 3, do not flash that model from a page until a
long write is proven on a spare scale.

Then probe and settings, then flashing a spare scale with a wired recovery route (YOW documents one for only
some models), one model and system at a time, off by default.

## Sources

Read on 2026-12-25: the Web Bluetooth
[specification source](https://github.com/WebBluetoothCG/web-bluetooth/blob/main/index.bs),
[status table](https://github.com/WebBluetoothCG/web-bluetooth/blob/main/implementation-status.md) and
[GATT blocklist](https://github.com/WebBluetoothCG/registries/blob/master/gatt_blocklist.txt); Chromium's
[Bluetooth notes](https://github.com/chromium/chromium/blob/main/content/browser/bluetooth/README.md),
[visibility code](https://github.com/chromium/chromium/blob/main/content/browser/bluetooth/web_bluetooth_service_impl.cc)
and [proposed write size property](http://www.mail-archive.com/blink-dev@chromium.org/msg17805.html); MDN data for
[Web Bluetooth](https://github.com/mdn/browser-compat-data/blob/main/api/Bluetooth.json) and
[Web Serial](https://github.com/mdn/browser-compat-data/blob/main/api/Serial.json); the
[Web Serial specification](https://serial.spec.whatwg.org/) and
[serial over Bluetooth](https://developer.chrome.com/blog/serial-over-bluetooth);
[WebKit's position](https://github.com/WebKit/standards-positions/issues/570);
[timer throttling](https://developer.chrome.com/blog/timer-throttling-in-chrome-88),
[freezing](https://developer.chrome.com/blog/freezing-on-energy-saver) and
[Screen Wake Lock](https://developer.mozilla.org/en-US/docs/Web/API/Screen_Wake_Lock_API).
