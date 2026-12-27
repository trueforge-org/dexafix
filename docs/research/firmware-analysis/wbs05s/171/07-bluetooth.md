# Bluetooth / BLE

Status: identity of the radio blob is **observed**; the `application`-side
stack is **inferred from strings** only (same coverage gap as elsewhere —
all BLE/HCI/SMP/GATT strings sit at `0x8066*`–`0x8068*`, above the
`0x805e100` boundary in `02-memory-and-boot.md`).

## Two pieces, two chips (same pattern as Wi-Fi)

1. **Host-side Bluetooth/BLE stack, in `application`**: a bespoke-looking
   stack (not an identified third-party name) with an HCI layer, an SMP
   (Security Manager Protocol, pairing) layer, and a BLE GATT server, all
   running as (at least) one dedicated thread, `lwbtThread` (`0x80673be`).
2. **Radio firmware/config, the `bt` container section**: a **Broadcom
   BCM43436S** Bluetooth 5.2 controller's "BRCM" config/patchram blob (see
   `01-container.md`/`02-memory-and-boot.md`), reporting itself as
   `"4BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]"` at section
   offset 98. It is not independently executable code and has no
   `decompiled/bluetooth/` output, as the brief anticipated for a
   data/radio blob.

## HCI console (observed — a developer shell command)

A full interactive HCI test console exists, with this help text
(`0x8067938`):

```
up <mode> (0:NORMAL 1:MONITOR 2:PING 3:BLE NONCONN 4:NO LE START)
down
hcicmd <ogf> <ocf> [<byte1> ...] Ex: hcicmd 0x03 0x03 (hci reset)
hcicmd2 <opcode> [<byte1> ...]
flush
listen
ping <addr> <msg>
connect <reason>
l2ping <bdaddr> [<count>] Ex: l2ping 00:24:e4:06:16:5d 10
le_txtest [duration_ms] [chan]
le_rxtest start [chan]
          stop
```

This lets a UART user send raw HCI commands by OGF/OCF, run L2CAP pings,
and drive BLE PHY test mode (`le_txtest`/`le_rxtest`) directly — a
manufacturing/RF-test surface, not an end-user feature. `"[HCI]
hci_event_input: Disconn has occurred"` (`0x8066ec0`) is the disconnect
event log line.

## Pairing (SMP)

`"[SMPCB] smp_pairing_req: %s\n"` (`0x8067652`), `"[SMP] pairing
refused"` (`0x8067be8`), `"[SMP] send pairing failed, reason=0x%02x\n"`
(`0x8067c1e`) show a standard BLE SMP pairing-request/response flow with an
explicit refusal path and a numeric failure-reason code, but no deeper
detail (key-exchange method, bonding storage) was found in strings alone.

## BLE advertising and address privacy

`"[bluetooth_le] Created new random static MAC"` (`0x8067cef`),
`"[bluetooth_le] Advertise bdaddr type = %d\n"` (`0x8067d51`),
`"[bluetooth_le] Random addr will be %s MAC address:
%02x:%02x:%02x:%02x:%02x:%02x\n"` (`0x8067d7c`) — the device generates and
logs a random static BLE address, i.e. it does **not** always advertise its
factory MAC over BLE (**inferred**: the "product mac" string below is
logged for the *classic*/underlying radio address, separately from the
random static BLE address used for advertising). Two distinct advertising
flag-sets are logged: `"Bluetooth adv params: LIMITED_DISC_MODE +
BR_EDR_NOT_SUPPORTED\n"` and `"...GENERAL_DISC_MODE +
BR_EDR_NOT_SUPPORTED\n"` (`0x806800b`, `0x8068083`) — i.e. the device can
advertise in either limited- or general-discoverable mode, always as
BLE-only (classic BR/EDR explicitly unsupported in the advertised flags).
`"[Bluetooth] product mac = %02x:%02x:%02x:%02x:%02x:%02x\n"`
(`0x8068141`) logs the chip's underlying hardware address at debug level.

## GATT

A GATT server with persisted CCCDs (client characteristic configuration
descriptors, i.e. notification/indication subscription state) across
reboots: `"ble_gatt_save_cccds: buffer too small !"` (`0x8067e31`),
`"[BLE][GATT] ble_gatt_save_cccds: save hdl=0x%02x%02x
val=0x%02x%02x\n"` (`0x8067e59`), `"ble_gatt_restore_cccds: version
mismatch, expected %lu, got %lu\n"` (`0x8067e9e`), and a sanity check on
restore, `"[BLE][GATT] Unexpected service type %04x\n"` (`0x8067fa2`).
**Inferred**: the CCCD save/restore state very likely lives in the DbLib
store (`05-storage-and-flash.md`), given the matching "version mismatch"
phrasing style used elsewhere for DbLib banks, though this was not
confirmed by address.

## WPP-over-Bluetooth (the same framing as the cloud/App protocol)

A `BT_WPP` namespace exists alongside the `WPP` naming seen for the cloud
protocol and its own thread (`03-architecture.md`,
`08-withings-cloud-protocol.md`): `"[BT_WPP] Stop thread"`,
`"[BT_WPP] Continue thread"`, `"[BT_WPP] Thread killed"`
(`0x80676ee`–`0x806771c`), and `"[bluetooth_wpp] Send %d bytes\n"`
(`0x80677fb`). **Inferred**: the same "WPP" packet-framing/session layer
that carries the Withings app protocol over HTTP is reused verbatim over a
Bluetooth transport (e.g. for phone-app pairing/setup without Wi-Fi), but
this task did not trace the two to a shared function to confirm it is
literally the same code path rather than a parallel implementation sharing
only a name.

## Open questions

- *Unknown*: SMP pairing's exact security level/key-exchange method (Just
  Works vs. passkey vs. numeric comparison) — not found in strings.
- *Unknown*: whether GATT CCCD state is in DbLib or a separate store.
- *Unknown*: the exact relationship between the cloud-protocol `WPP` layer
  and `BT_WPP` — same code reused over two transports, or two independent
  implementations of the same framing. Not resolved without decompiled
  call sites for either.
