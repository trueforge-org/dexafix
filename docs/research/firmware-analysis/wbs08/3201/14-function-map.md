# Function map and WBS13 pairing

This page names the WBS08 application functions behind each subsystem and
pairs them with their WBS13 1311 counterparts, so a future port can work
from concrete addresses instead of strings. WBS08 addresses use the
favored application link base `0x4000` (see [CPU and
boot](02-memory-and-boot.md)); WBS13 addresses are from its own entry and
use base `0x08008000`. Functions were located by resolving each
subsystem's strings to the pointer-pool words that hold them and the
functions that load those words, then reading the pseudocode. No symbol
table exists; names are `FUN_<addr>`. Nothing was executed.

## Cloud login and session

`FUN_0004F4C0` builds and sends the `/session action=new` request. It
formats the builder string `action=new&auth=%s&hash=%s&…` (pointer at
`0x4F670` → `0xBE039`), appends `&final=true` (`0x4F67C` → `0xBE186`),
and logs `[WS] Session error`. The login hash is assembled and hashed by
two helpers it calls:

- The material template is **`%s:%s:%s`** (`0x4F674` → `0xBE0B0`),
  formatted by `FUN_00076240` into `auth:secret:once`.
- `FUN_0004C518` hashes that material and hex-encodes the digest with
  `%02x`, calling a three-step hash (`FUN_00028C4C` init, `FUN_00028CA4`
  update, `FUN_00028CC8` final). With the `hashmethod=sha256` field in
  the login string, this is the SHA-256 of `auth:secret:once` in hex —
  the same construction WBS13 uses.

`FUN_0004D278` builds the request URL (`https://%s/%s` or `http://%s/%s`)
and appends `%cappliver=%d&appname=WBS08&apppfm=device`; it calls the
host builder `FUN_0003596C`, which formats `wbs08-bs%s.withings.net`
(`%s.%s` and the host template). `FUN_0004D474` is the shared transport
send. `FUN_0004EB60` issues `action=getlastupdate&objects=devices` on
`v2/measure`.

## Measurement upload

`FUN_0004E160` appends one measure entry with the format
`,{"value":%d,"type":%d,"unit":%d,"position":%d}` (`0x4E18C`). The group
builder around pointer table `0x4E430`–`0x4E450` formats
`action=batchstore&sessionid=%s&macaddress=%s`, `&devtype=%d`,
`&category=1`, `&measuregrps=`, `{"measuregrps":[`,
`{"meastime":%ld,"algo":%u,"measures":[` and the entry variants with and
without `position`. This is the standard Withings scale `batchstore`
upload; the measure type codes are supplied at runtime by the
measurement modules, so the exact set this model emits is not
enumerable from the static image.

## Measurement and recognition

- `FUN_00012678` runs a bioimpedance measurement: `BIA_START`,
  `BIA VERIF STOP`, `BIA_STOP`, and (nearby) `Z = %ld dOhm P = %ld
  centideg`. See [measurement](10-measurement-ecg-bia.md).
- `FUN_000128B8` is a measurement/recognition dispatcher: `MEAS_SUDO`,
  `MEAS_CARDIO`, `MEAS UNKNOWN`, `No users in dblib.`, with a leftover
  `WBS04SCREEN` identifier. It calls `FUN_00012678` among others.

## TLS client identity

`FUN_0007F83C` provisions the per-device TLS client certificate and key:
`ptls_init_ed25519_client_certificate_dynamic:`, `Client certif
available`, `Client certif not provisioned`, `Client keys not
provisioned`. See [TLS](09-tls.md) and [client
identity](12-client-identity-extraction.md). The compiled-in model CA is
data, not code, at application offset `0xC84BA`.

## TLS server verifier

`FUN_00029db4` installs the server-certificate verifier: `str
r3,[r0,#0x24]` (VA `0x29db8`) stores the verifier descriptor into
`ctx+0x24`, then `strd r2,r1,[r3]` fills the descriptor with the wrapper
`FUN_00029d40` (`0x29d41`) and the context argument. The wrapper returns
`0x2a` when the certificate count is zero and otherwise calls the chain
body `FUN_00029c78`; it carries the `[verify_cert]` and `[CRTVFY]`
diagnostics. The installer's only caller is the HTTPS-init
`FUN_0006b524` (`0x6b564`), where `r1` is `0` and the following
instruction is the client-identity initializer (`bl 0x7f83c`). The
[df1 recipe](09-tls.md) nulls `ctx+0x24` by changing that one store from
`r3` to `r1`. See [TLS](09-tls.md).

## WBS08 owner-host hooks (df2)

DexaFix's `df2` recipe adds the BLE owner-host extension
([stock TLS verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).
The stock functions and sites it uses are:

| Role | Stock address | Patch |
| --- | --- | --- |
| WPP dispatcher | `FUN_00049820` (helper call VA `0x49860`, file `0x458e4`) | Handles command `0x170`; other commands jump to stock `0x4a948` |
| Restricted command gate | VA `0x49894` (file `0x45918`) | Adds `0x170` beside `0x101`, `0x128`, `0x155` |
| WPP callback call | `FUN_00049d88`, callback pointer at `ctx+0x190` | Installed callback answers `0x170` from state at `ctx+8` |
| WPP reply | `FUN_00048c54`; init `FUN_00084d1c` | Stock reply helper with flag 1 |
| Host builder | `FUN_0003596C` (call VA `0x4d29c`, file `0x49320`) | Uses DBLIB owner host when mode 1 and a valid record exists |
| URL scheme choice | `FUN_0004D278` at VA `0x4d2a0`..`0x4d2b5` (file `0x49324`) | Uses the stored owner transport, else the stock argument |
| DBLIB get/update/create | `FUN_0007FBA0`, `FUN_0002AB70`, `FUN_0002AB14` | Owner record in item `0x1f0`, staging in `0x1f1` |

## WBS08 ↔ WBS13 pairing

Pairs are matched by role and by the strings each function carries, not
by shared bytes (the exact-byte matches are library code, see
[comparison](13-wbs13-comparison.md)). An entry is "same design" unless
noted.

<!-- markdownlint-disable MD013 -->

| Subsystem | WBS08 (`0x4000` base) | WBS13 (`0x08008000` base) | Notes |
| --- | --- | --- | --- |
| Session login builder | `FUN_0004F4C0` | `FUN_08047C20` | same `action=new` builder and `auth:secret:once` hash |
| Login hash (SHA-256 + hex) | `FUN_0004C518` (+ `FUN_00028C4C`/`CA4`/`CC8`) | `FUN_08044CEC` (+ `FUN_08027508`/`560`/`584`) | same three-step hash then hex |
| Request URL + appname | `FUN_0004D278` | `FUN_08045B38` | `https://%s/%s`; `appname=WBS08` vs `WBS13` |
| Host string | `FUN_0003596C` | `FUN_080459CC` | WBS08 formats `wbs08-bs%s…`; WBS13 reads DBLIB item 2 |
| `/once` | not separately pinned | `FUN_0804746C` | WBS08 once handling folded near `FUN_0004F4C0` |
| getlastupdate | `FUN_0004EB60` | — | WBS08 observed; not paired |
| Measure entry emitter | `FUN_0004E160` | within `FUN_0801361C` | same `{"value","type","unit","position"}` JSON |
| Bioimpedance | `FUN_00012678` | WBS13 BIA path (`suizei`) | WBS08 adds ECG/PWV, see measurement |
| TLS server verifier installer | `FUN_00029db4` (store at `0x29db8`) | `FUN_0805E670` | writes the verifier descriptor to `ctx+0x24`; df1 nulls it |
| TLS verifier wrapper / body | `FUN_00029d40` / `FUN_00029c78` | `0x080285FC` / `0x08028534` | wrapper returns `0x2a` when no certs, else the chain body |
| TLS client identity | `FUN_0007F83C` | `FUN_08070F1A` (getter `FUN_080298A0`) | picotls Ed25519 client cert/key from DBLIB |
| Model CA (data) | `0xC84BA` | `0x080A9BF7` | self-signed Ed25519 `CN=<model>` |

<!-- markdownlint-enable MD013 -->

## What this means for a port

The cloud and upload protocol is the same family DexaFix already serves,
so the reuse is concrete:

1. **Scale protocol** — `pkg/withings/proto` already implements the
   SHA-256 `auth:secret:once` login (`login.go`), the `/once`/`/session`/
   `/measure` flow, and the `measuregrps` parse with
   `type`/`value`/`unit`/`position` (`measure.go`). WBS08 emits exactly
   this, so no new protocol code is needed, only a model entry.
2. **Model traits** — `pkg/withings/model/models.go` has a `WBS13` entry
   (`SHA256`, `SendsHashMethod`, `LocalRoster`, `IndShort`); a `WBS08`
   entry would mirror it. Confirm `ind`, roster and screen behavior on
   hardware.
3. **Profile and bridge** — `pkg/yow/profile/profile.go` has a `WBS08`
   profile (at the time of this trace `DetectionOnly` with no bootloader
   or firmware list; now a served profile, goal 21 of the
   [YOW design](../../../../developer/12-yow-design.md)); `pkg/yow/bridge/scale`
   carries the WBS08 WPP service pair and an identity-only path. The flow
   still has to be verified on hardware.
4. **TLS** — the server verifier installer (`FUN_00029db4`, store at
   `0x29db8`) is traced, so the [df1 recipe](09-tls.md) nulls `ctx+0x24`
   and the scale accepts DexaFix's Ed25519 leaf without the model CA.
   Server-side, a TLS 1.3 endpoint offering ChaCha20-Poly1305 with that
   Ed25519 leaf within the record-size budget is the design to test; the
   stock verifier's hostname and validity rules are moot once it is
   bypassed.
5. **Firmware container** — `pkg/yow/patch` now has the WBS08 container
   profile (`wbs08.go`): the 44-byte outer preamble, the inner header,
   the four section records (kinds 1/4/13/14) and the whole-file trailer
   CRC ([container](01-container.md)). The [`WBS08/3201/df1`](09-tls.md)
   recipe builds the patched image from the stock one; `WBS08/3201/df2`
   expands the application and adds the owner-host hooks above.
6. **Measure types** — the keys WBS08 would need (pulse-wave velocity,
   afib, vascular age, segmental, impedance/phase) already exist in
   `pkg/models/measuretypes.go`; verify against the codes a real WBS08
   emits.

Each row is static evidence only; no device was contacted. DexaFix now
ships the server protocol, recipes and owner-host patch described here.
