# 04 — Withings owner / cloud protocol (ws50_1521_stock)

All offsets are `application.bin` file offsets (load address = `0x4000 +
offset`). Anchor functions are the Ghidra functions whose bodies contain the
literal-pool pointer to the cited string (**inferred** mapping — see
`functions.md` for method). Marked observed / inferred / unknown.

## Transport: plaintext HTTP — observed

- URL builder format string `http://%s/%s` (off `0x5d8fd`), referenced from
  `FUN_00019d34`. The scheme is **`http://`**, not `https://`.
- **No TLS/SSL anywhere in the application**: a strings sweep for
  tls/ssl/x509/cert/handshake/https found **nothing** in the cloud/HTTP code
  (the only "wpa/aes" hits are Wi-Fi link-layer). WS-50 talks to the Withings
  cloud over **cleartext HTTP**. **Observed.** (This matches the model family:
  TLS verification applies to the newer WBS05/06/13; it is absent here.)
- HTTP client strings: `%s HTTP/%s` (`0x67a7a`), `Host: %s%s%s` (`0x67ac2`),
  `Host: %s%s%s:%hu` (`0x67aff`), `Withings UserAgent` (`0x5d977`),
  `http_proxy` (`0x67d2d`). DNS via lwIP `netconn_gethostbyname` (`0x661dc`).
  **The cloud hostname itself is not a plaintext string** in this image (it is
  likely built or stored in DbLib config) — **unknown** exact host. The YOW
  recipe shows Withings served WBS02 images from `cdnfw.withings.net`; the live
  API host is **not confirmed from these bytes**.

## Action-based request grammar — observed

The owner protocol is a set of HTTP requests with an `action=…` query string
and a `sessionid`. All of the following are literal format strings in
`application.bin`, referenced from the cloud cluster `0x19xxx..0x1b4xx`
(anchor functions `FUN_0001aac0`, `FUN_0001b104`, `FUN_0001b344`):

| Off | Format string | Purpose (inferred) |
| --- | --- | --- |
| `0x5d882` | `action=new&auth=%s&hash=%s&mfgid=%d&currentfw=%d&batterylvl=%d&duration=300&zreboot=%d&trigger=weather&enrich=t` | **login / session bootstrap** (see hash below) |
| `0x5d7f9` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s` | device-association lookup |
| `0x5d90a` | `action=deviceassociationenquiry&sessionid=%s&macaddress=%s&blindcode=%6.6d` | association with blind code |
| `0x5dc04` | `action=deviceassociationrequest&sessionid=%s&macaddress=%s` | request association |
| `0x5dcd5` | `action=deviceassociationrequest&…&ip=%d.%d.%d.%d` | association incl. local IP |
| `0x5d9ab` | `action=create&sessionid=%s&sessionidaccount=%s` | create account/session link |
| `0x5d9e1` | `action=getforecast&sessionid=%s&short=1&enrich=t` | weather forecast fetch (`trigger=weather`) |
| `0x5da43` | `action=delete&sessionid=%s` | delete |
| `0x5daec` | `action=storehf&sessionid=%s&measuregrps=` | store high-frequency measures |
| `0x5db15` | `action=store&sessionid=%s&source=%d&type=%d&data=` | store a typed measure |
| `0x5db47` | `action=batchstore&sessionid=%s&macaddress=%s` | batch store measures |
| `0x5dd38` | `action=getbyuserid&sessionid=%s&userid=%d&meastype=%d&range=1&startdateymd=%s&enddateymd=%s` | read back measures |

Measure payload JSON (built in `FUN_0001aac0`): `{"measuregrps":[` (`0x5d7de`),
`{"meastime":%u,"measures":[` (`0x5dcb7`), `,{"meastime":%u,"measures":[`
(`0x5da26`). The `sessionid` literal is at `0x5d7ef`. `v2/measure` path at
`0x5dbf9`.

## Login hash — observed (MD5), mechanism inferred

- The login request is `action=new&auth=%s&hash=%s&…` (`0x5d882`). `auth` and
  `hash` are the owner-protocol credentials; the `hash` is the **login hash**
  the brief asks about.
- **The image uses MD5, not SHA-256.** Observed from hash constants in
  `application.bin`:
  - MD5 sine-table constant `K[0] = 0xd76aa478` at off `0x41324` — a unique MD5
    signature.
  - MD5/SHA-1 shared init `0x67452301` at `0x24cf0` and `0x40f78`.
  - SHA-1 round constant `0x5a827999` at `0x24300` (SHA-1 is also present — for
    Wi-Fi WPA / general use).
  - **No** SHA-256 init constant (`0x6a09e667`) anywhere.
- The precise preimage fed to MD5 (device key + nonce? `auth` + secret?) is
  **inferred-unknown**. Supporting strings: a 16-byte device key is logged as
  `[DEVICE] Device key: %02x:…(16 bytes)` (`0x5d2b6`, anchor `FUN_00018060`);
  `secret=%s` (`0x5acd7`), `Key=%s` (`0x5af16`), and `secret` (`0x5b353`)
  appear in the setup/config paths. The classic Withings scheme hashes a
  per-device secret with a server nonce; the `once` token (below) is the nonce
  channel.

## The `/once` nonce — observed

The string `once` appears at `0x5ddec` with four literal-pool references in the
cloud cluster (`0x194fc`, `0x199e8`, `0x1b1cc`, `0x1b504`, all near
`FUN_0001b104`/`FUN_0001b344`). This is the Withings `/once` one-time-nonce
endpoint that seeds the login `hash`. The exact request line (full path/host)
is **not** a single plaintext string here — it is assembled by the URL builder
`http://%s/%s` — so the full `/once` URL is **inferred**, not observed verbatim.

## Roster / user handling — observed/inferred

`action=getbyuserid&…&userid=%d&…` (`0x5dd38`) and
`action=create&…&sessionidaccount=%s` (`0x5d9ab`) handle per-user accounts;
weigh-ins are tagged to a user id. A dedicated roster-parser routine was not
isolated (no distinct roster string); user recognition from the scale side is
weight/impedance based (see `05-measurement-and-display.md`). **Inferred.**
