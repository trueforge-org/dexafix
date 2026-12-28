# WSM02 6201: Bluetooth research with the Go bridge

The first deliverable is **a repeatable identity probe, not setup**.
An operator selects one mat, connects, records its GATT layout and gets
an identity reply twice across separate connections. A WBS12 nearby
must still be recognized as a scale. No Wi-Fi credentials, account keys,
configuration, reset or firmware transfer are needed for this milestone.

This is the Bluetooth part of [W0 and W2](10-dexafix-support-requirements.md#work-packages).
The [BLE evidence](07-ble-setup.md) describes the two candidate layouts.
The [public Sleep study](../../../withings-ble-protocol-study/docs/SLEEP.md)
records **6251**, not a successful DexaFix connection to **6201**.
The procedure below has not been run on a mat.

## Before opening a connection

Use a mat you control and a machine with local Bluetooth access. Record
its current setup state without resetting it. Close any companion app
that might reconnect. Run one collector at a time: an open connection
from the first tool can make the second scan look empty. Do not remove
an existing bond just to get a clean trace. Record whether the OS was
already bonded before the attempt.

Keep the original output outside the checkout. Use a fresh directory
per run, and keep only the selected unit's observations in a fixture.
Replace device names, addresses and serials consistently. Rebuild any
binary fixture from synthetic fields rather than assuming a hex dump
has been sanitized by editing its printable strings.

## What the radio observations mean

Use the full UUID, not just its first eight digits. Look for each
characteristic **under its own service**. A scan reports advertisements,
not the connected GATT database. An omitted advertised UUID does not
rule out a service. Do not copy the numeric ATT handles from 6251.

| Observation | Interpretation | Next action |
| --- | --- | --- |
| `00000020-5749-5448-003f-000000000000` with `00000024-5749-5448-003f-000000000000` | Candidate model-specific WPP layout | Check characteristic properties and subscription, then request identity. |
| `00000000-0000-5749-5448-494e47530000` with `00000004-0000-5749-5448-494e47530000` | Candidate shared WPP layout; also used by WBS12 | Defer model selection until identity. Do not let table order pick the model. |
| `00000005-0000-5749-5448-494e47530000` under the shared service | A candidate WPPS characteristic, not an authenticated channel | Record properties separately. Do not send ordinary WPP frames there as a fallback. |
| Name only, unknown service, or incomplete service/characteristic pair | Not enough evidence for a protocol write | Report the missing observation and disconnect. |

### Evidence record for each attempt

Use one alias per physical unit and a new connection number per attempt.
Keep a private local copy of any original dump. The following is a blank
research worksheet, not the current tool's output schema:

```text
run / unit alias / connection number:
OS / Bluetooth stack / bridge revision:
mat state / previously bonded / companion app disconnected:
advertised name class / service UUIDs / signal strength if available:
selected service / characteristic UUIDs and properties:
subscription outcome / pairing prompt / retry result:
identity request kind / elapsed time / notification lengths:
model / firmware / bootloader / hardware revision reported:
last completed step / exact sanitized error / disconnect result:
second connection agrees / missing evidence / next change:
```

Use `not exposed` when a platform hides a field, `not attempted` when a
step never ran and `absent` only after successful enumeration. Keep
address aliases consistent across the two attempts. Do not use a BLE
address or an OS peripheral identifier as the enrolled Wi-Fi MAC.
