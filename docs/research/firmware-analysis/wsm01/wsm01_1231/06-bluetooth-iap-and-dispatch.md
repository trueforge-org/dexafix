# 06 — Bluetooth host stack, Apple iAP / MFi, pairing

Static analysis. All strings observed; command semantics inferred. The BLE host
stack is in the **application** section (not the `bluetooth` bootloader section).

## Bluetooth stack (observed)

- **ATT/GATT**: `[ATT] Received confirmation from client` — the device is a GATT
  server answering indications/confirmations.
- **HCI low-power (EHCILL)**: `[EHCILL] Goto sleep, Change GPIo`,
  `[EHCILL] HCILL_GO_TO_SLEEP_ACK`, `[EHCILL] HCILL_GO_TO_SLEEP_IND` — the
  eHCILL deep-sleep handshake between host and controller (TI/Broadcom pattern).
- **LWBT** ("lightweight BT"): `[LWBT] current_fw = FW0/FW1`,
  `[LWBT] fwblk_init error …` — the BT layer also participates in firmware
  bank selection.
- `[DHD_RTOS] ERROR BT FW KO` — the BT controller firmware is loaded/checked at
  boot (a separate controller FW image, validated via `fwblk`).

The 12 KiB `bluetooth` container section is the **MCU bootloader**, not the BT
controller firmware; the controller's own firmware is referenced via `fwblk`
("BT FW") but is not one of the three carved sections. (inferred)

## Apple iAP (MFi accessory protocol) (observed)

The device is an Apple "Made for iPhone" accessory and speaks iAP over BLE:

- Session management: `OpenDataSessionForProtocol <%4.4x> on <%s>`,
  `CloseDataSessionForProtocol …`, `[iAP] Session closed for protocol <%4.4x>
  on <%s>`, `iPodDataTransfer on non opened session`.
- Identify / IDPS (identification): `[iAP] IDPS application mismatch`,
  `[iAP] Withings Factory. No Identify`, `[iAP] Withings Factory. No IDPS`.
- Authentication: `[iAP] iPod says : Authentication information
  supported/unsupported`, `[iAP] Received Withings ACK on command <0x%2.2x>`,
  `[iAP] Badly formated ACK received`, `ERROR : Bad authentication version`,
  `ERROR : Not authenticated`.
- State: `[iAP] NotifyiPodStateChange : Sleep mode`,
  `[iAP] track_information_type : %d`.

The accessory protocol id is **`com.withings.wsm01`** (VA `0x31D39`) — this is the
external-accessory protocol string the companion iOS app opens a session on.
(observed)

## AC20B — Apple authentication coprocessor (observed)

MFi authentication is performed by an external **AC2.0 / AC20B** crypto IC over an
I²C-style register interface:

- `[ACTEST] AC20B autotest OK`, `[ACTEST] AC20B self test %s`,
  `[ACTEST] AC20B probe %s` / `probe after reset %s`,
  `[ACTEST] Reset AC20 success!`.
- Register access + challenge: `[ACTEST] Can't write to AC register`,
  `[ACTEST] Can't readback challenge register after reset`,
  `[ACTEST] readback 0x%04X`, `[iAP] iPod says : Certificate is invalid`,
  `[iAP] iPod says : Certificate permissions are invalid`.

**The MFi certificate and private key live inside the AC20B chip, not in this
firmware.** No X.509 material was found in the image. (observed / inferred)

## Pairing (observed)

- Withings `libpairing`: `/home/dvielpeau/embedded-firmware-wsm02/generic/
  libpairing/pairing_proto.c` and `.../arg_definition.h` (VA in the `0x2B8xx`
  string block). The pairing protocol is shared with WSM02.
- `[BT CB] Pairing %s` — a BLE pairing callback.
- Identity/feature strings: `Accessory_fw_version`, `Accessory_hw_version`,
  `Accessory_serial_number`, `Accessory_rf_certification`,
  `[feature_mask] saved=0x%X & auth=0x%X => res=0x%X`.

## Secret handling — note (observed)

- `[DEVICE] Device key: %02x:%02x:…` (16 bytes) at VA `0x31BAF` is a **debug log
  format** that would print a per-device 16-byte key. The key value is **not**
  embedded in the stock image (it is provisioned per unit); only the format
  string is present. Recorded here as a potential key-logging path, not a secret.
  - kind: 16-byte device key (runtime); offset of the *format string*: VA
    `0x31BAF`; **no key bytes present ⇒ no SHA-256 to record**.
- No certificate, private key or password constant was located in the decompiled
  application. (observed)

## Relevance to DexaFix

This dispatcher is Apple-iAP / MFi-centric and tied to `com.withings.wsm01`; it is
**not** the Withings WBS scale BLE protocol that `pkg/withings` speaks. No scale
command set (weight/impedance measurement groups) exists here. (inferred)
