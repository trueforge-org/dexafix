# Bluetooth

## The radio firmware (`sections/bluetooth.bin`)

54,202 bytes. The architecture-candidate scanner found **no** Cortex-M
vector table (`cortex-m-vector-table: no_match`) and the instruction-
signature census only weakly favours Thumb code (341 hits, 6.44/KiB — well
below `application.bin`'s 8.95/KiB). Combined with the brief's own
expectation ("sections whose kind is a data/radio blob have no
`decompiled/<section>` directory", which holds here — there is no
`decompiled/bluetooth/`), this section is treated as an **opaque radio
firmware/patch-RAM blob**, not opened as code in this pass. Its own string
inventory is short and uninformative (see [`strings.md`](strings.md)) —
most entries are garbled Thumb-opcode runs matched only because the
minimum-length string filter is permissive, not real text.

**Open question**: whether this is firmware for a *separate* Bluetooth
controller IC or the Bluetooth half of the same Broadcom combo chip that
hosts the Wi-Fi firmware in `sections/wifi.bin` — the Broadcom branding on
the Wi-Fi side ("BCM%04x 802.11 Wireless Controller") is suggestive of a
combo part, but nothing in `bluetooth.bin` itself names Broadcom or any
other vendor. Not confirmed.

## Host-side Bluetooth stack (in `application.bin`)

Two layers are visible in the host application's strings:

### 1. L2CAP (link layer)

```text
l2cap_process_sig: conn rsp success, pcb->scid == ((u16_t *)p->payload)[1]
l2cap_process_sig: conn rsp, active pcb->state == W4_L2CAP_CONNECT_RSP
```

Low-level Bluetooth Logical Link Control and Adaptation Protocol state
machine, consistent with a small embedded BT host stack (not bluez; the
assertion style — `pcb->state == W4_L2CAP_CONNECT_RSP` — matches lwIP's own
naming convention for protocol control blocks, suggesting this BT stack
shares code heritage or build tooling with the lwIP TCP/IP stack also
present in this image. **Not confirmed** as the same vendor SDK.

### 2. BT_WPP — Withings Pairing Protocol over Bluetooth, carrying iAP

A dedicated transport thread multiplexes the Withings Pairing Protocol (WPP,
see [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)) and
Apple's iAP accessory protocol over the Bluetooth link:

```text
bluetooth_wpp_init_cb
[BT_WPP] Iap init
[BT_WPP] Iap failed
[BT_WPP] Iap link up / Iap link down
[BT_WPP] Device = %d Techno = %d
[BT_WPP] Link = %d
[BT_WPP] Link down
[BT_WPP] Open ok / Close ok
[BT_WPP] Ready / Not ready
[BT_WPP] skip packet, not ready
[BT_WPP] Send: %d
[BT_WPP] rxpacket no mem !
[BT_WPP] Frame too long: %d
BT_WPP_PKT_RCVD
[BT_WPP] Continue thread / Stop thread / Thread killed
```

`"[BT_WPP] Device = %d Techno = %d"` implies the link is parameterised by
both a device identity and a "techno" (technology) selector — **consistent
with this one transport thread serving more than one Bluetooth profile**
(plain WPP framing vs. the iAP tunnel below), though the exact enum values
were not found (no symbol, no enum table recovered).

### 3. iAP — Apple "Made for iPod/iPhone" accessory authentication

A large, distinct `[iAP]` string family, only present in `application.bin`:

```text
@F[iAP] Pin30 OK
[iAP] ACK error
[iAP] Bad ACK size received (%d bytes)
[iAP] Badly formated ACK received
[iAP] Badly formated WifiConnectionInfo received
[iAP] Can't execute more than 1 request in parallel
[iAP] Changing Notification settings from <0x%16.16llx> to <0x%16.16llx>
[iAP] CloseDataSessionForProtocol while DoAuth
[iAP] Database records count : %d
[IAP] Deinit properly iap layer
[iAP] Discarded corrupted frame
[iAP] Error while parsing AckDevAuthenticationStatus
[iAP] Error while parsing GetDevAuthenticationSignature
[iAP] Error while parsing IDPSStatus
[iAP] Error while parsing RetFIDTokenValuesACKs
[iAP] Event Notification : type 0x%x size %d
[iAP] Event type not handled
[iAP] Fail to send user request
[iAP] Failed to create frame for user request
[iAP] NotifyiPodStateChange : Power ON
[iAP] NotifyiPodStateChange : Sleep mode
[iAP] Sending user request
[iAP] User request %d complete
ERROR : Accessory power mode request failed
```

`"Pin30 OK"`, `AckDevAuthenticationStatus`, `GetDevAuthenticationSignature`
and `IDPSStatus` are Apple iAP/MFi (Made for iPhone) protocol terms:
`DevAuthentication*` is the MFi authentication-coprocessor handshake, and
`IDPS` ("Identify") is the initial iAP session-identification exchange.
This confirms the WS-30 **can act as an MFi Bluetooth accessory** —
presumably so an iPhone/iPod could pair directly and exchange data (and
possibly push Wi-Fi credentials: `"Badly formated WifiConnectionInfo
received"` strongly suggests an iAP message exists specifically to hand the
scale its Wi-Fi SSID/password from a paired iOS device, similar to how some
Withings accessories were provisioned in that era). This capability is **not
documented anywhere in DexaFix's current `docs/` for the WS-30/WBS03**, and
no address was pinned to any of the handler functions above (all are
unnamed `FUN_<addr>` entries; see [`functions.md`](functions.md)).

## Relationship to the cloud protocol

Both the WPP-over-Wi-Fi and WPP/iAP-over-Bluetooth transports ultimately
feed the same device-association and sync logic documented in
[`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md) — the
`device_setup` console command (`"device_setup listen"`, `"device_setup
btconnect <reason>"`, reasons `user_request=0x01`, `device_request=0x02`,
`firmware_update=0x03`) is the one place the two transports' setup paths
are named side by side.
