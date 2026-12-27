# Bluetooth — `wbs05_1651_stock`

Scope: the `bluetooth.bin` radio data section and the `application` section's Bluetooth
stack/command dispatch.

## `bluetooth.bin` is a Broadcom BT config/firmware blob, not MCU code

- `evidence/sections.json` marks this as `kind: 0x100003`; `evidence/bluetooth/` has **no**
  `003-inspect_firmware_vector_table.json` and `decompiled/` has **no** `bluetooth/` directory at
  all — confirmed consistent with the brief's note that data/radio-blob sections are not
  decompiled.
- `strings -n 7 sections/bluetooth.bin` gives, at the very start of the file:
  ```
  BRCMcfgS
  BRCMcfgD
  0BCM4343A1 UART 26 MHz Withings WSM02 BT4.2-0119
  ```
  `BRCMcfgS`/`BRCMcfgD` are Broadcom's own tags for a BT "config" blob (the format BRCM/Cypress
  tooling calls a `.hcd`/config patch for their BT controllers, applied over HCI at boot).
  **Observed**: the chip is a **BCM4343A1**, connected over **UART** with a **26 MHz** crystal,
  running **Bluetooth 4.2**. `Withings WSM02` is the project/board identifier Withings assigned
  to this module, and `0119` is a build/config revision tag embedded by Broadcom's config tool.
- Byte 0 of the file is `0x4c` (`'L'`? no — raw byte dump: `4c fc 46 10 18 21 00 42 52 43 4d 63 66 67 53 00`
  — i.e. `4c fc` then a length byte `46`, then what looks like an HCI vendor-specific command
  header, followed immediately by `BRCMcfgS\0`). This matches the known shape of Broadcom's BT
  "config blob" container: a short HCI vendor command/length prefix, then a config-tag string,
  then a table of register-write records. This report did not fully parse the record table
  (**inferred** container shape from the header bytes and tag strings only, not a byte-exact
  field map the way `01-container.md` has for the outer DexaFix container).
- The **BCM43438** combo-chip identity used elsewhere in this report (from `application.bin`'s
  `bcm43438_release`/`bcm43438_request` strings, see `05-wifi.md`) and the **BCM4343A1** identity
  found here are consistent: BCM4343A1 is the specific silicon revision of the BCM43438 Wi-Fi+BT
  combo family that Broadcom's own tooling names in its BT config blob header. Both names refer
  to the same physical chip (**inferred**, standard Broadcom part-numbering convention: the
  "4343" family die is marketed as "BCM43438" and its BT-side config blob self-identifies by the
  more specific `4343A1` die revision).
- This file is **byte-identical** to `wbs04_2231_stock/bluetooth.bin` (SHA-256
  `6520052631dbb0a27219f7c5518c20c0333cf6f94e4cb3b9756140de42f36b74`,
  `evidence/bluetooth/copied-from.txt`), so this exact BT radio configuration is shared, unchanged,
  between at least these two Withings scale models/firmware captures.

## The application MCU's Bluetooth command dispatcher ("LWBT" stack)

Observed strings in `application.bin` (`strings -n 5`), under the `[LWBT]` log prefix (a Withings-
internal "LW-BT" — likely "lightweight Bluetooth" — glue layer over the BCM BT controller's own
HCI/GATT firmware, name inferred from prefix only):

```
lwbtThread
[LWBT] thread killed
[LWBT] != UP_STATE
[LWBT] bt_crc_1: %d
[LWBT] bt_crc_2: %d
[LWBT] current_fw = FW0
[LWBT] current_fw = FW1
[LWBT] do id = %d
[LWBT] drop id = %d
[LWBT] FWBLK_IE_BT not found (take current_bank)
[LWBT] FWBLK_IE_BT not found (take other_bank)
[LWBT] fwblk_init error (take current_bank)
[LWBT] fwblk_init error (take other_bank)
[LWBT] l = %d, iap = %d, fsm = %d
[LWBT] override id = %d
[LWBT] set lwbt_ble_gap_on_peer_os_identification to %s
[LWBT] stack id = %d
[LWBT] unstack ble id = %d
[LWBT] unstack id = %d
```

- A dedicated `lwbtThread` runs the Bluetooth stack's own event loop/state machine
  (`fsm` is referenced directly, `"l = %d, iap = %d, fsm = %d"`).
- **Dual-bank BT firmware**: `FW0`/`FW1` plus `FWBLK_IE_BT`/`fwblk_init` (`current_bank` /
  `other_bank`) show the application keeps *two* candidate copies of the BT controller's own
  firmware/config in the external flash block store described in `04-boot-and-update.md`, and
  picks one at init time, falling back to the other bank on error. This is consistent with an
  A/B update strategy for the radio's own firmware, independent of the MCU application/bootloader
  A/B logic (**inferred**: the two schemes share only the underlying `fwblk` block-store
  mechanism, not necessarily the same bank state).
- `lwbt_ble_gap_on_peer_os_identification` names a BLE GAP peer-OS-detection hook (used by many
  BLE stacks to tweak connection parameters per detected OS — iOS vs. Android).

### BLE GATT

```
[BLE][GATT] ble_gatt_restore_cccds: restore hdl=0x%02x%02x val=0x%02x%02x
[BLE][GATT] ble_gatt_save_cccds: save hdl=0x%02x%02x val=0x%02x%02x
ble_gatt_restore_cccds: buffer not read completely ?
ble_gatt_restore_cccds: buffer too small !
ble_gatt_restore_cccds: version mismatch, expected %lu, got %lu
ble_gatt_save_cccds: buffer too small !
[BLE][GATT] Unexpected service type %04x
[BLE][GATT] value handle 0x%04x have cccd handle 0x%04x
```

CCCD (Client Characteristic Configuration Descriptor) state is persisted across
connections/reboots (`save_cccds`/`restore_cccds`, with its own versioned buffer format), typical
of a BLE peripheral that wants to remember subscribed notifications per bonded phone.

### Classic Bluetooth: SPP/RFCOMM and iAP2 (Apple accessory protocol)

```
[RFCOMM CB] rfcomm_disconnected: CN = %d
[SDP CB] Trying default android UUID
[SDP CB] Trying IAP UUID
[SDP CB] Trying new android UUID
iAP2_Task
[iAP][ERROR] Cannot create IAP Task
[iAP][ERROR] Task cannot create queue set
```

- The device advertises/accepts **SPP over RFCOMM** for Android companion-app connections, with
  SDP probing a default Android UUID, a new/alternate Android UUID, and an **iAP (Apple "Made
  for iPhone") UUID** depending on the connecting peer — i.e. one physical BT Classic channel is
  shared between an Android-specific SPP profile and Apple's proprietary iAP2 accessory protocol,
  selected by which SDP record the phone looks up.
- `iAP2_Task` is a dedicated RTOS task for the Apple iAP2 session; it is distinct from the generic
  `lwbtThread`.

## Open questions

- The exact record format of `bluetooth.bin`'s Broadcom config blob (register-write table) was
  not parsed byte-by-byte in this pass; only its header/tag strings were confirmed.
- No pseudocode function in `decompiled/application/` was individually attributed by address to
  any of the `[LWBT]`/`[BLE][GATT]`/`[RFCOMM CB]`/`iAP2` strings above (string-literal-to-function
  cross-referencing was attempted for a handful of other subsystems — see `07-cloud-protocol.md`'s
  notes — and was inconclusive there too; the same limitation applies here).
- Whether the Android SPP service exposed here is the one DexaFix's own bridge/session code
  (`pkg/yow/bridge/scale`) already models for WBS05/WBS05S was not cross-checked in this pass.
