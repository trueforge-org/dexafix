# Bluetooth and the WPP protocol

Offsets are relative to the named section; the separate `bluetooth`
section contains a **kind-14 Broadcom configuration payload with a
BCM43436S Bluetooth 5.2 banner**, unlike WBS13's kind-12 section.
The banner and markers do not establish the complete vendor tool format
or its use by the host.

## The `bluetooth` section

The section starts at container offset `0x13800C` and contains 47,924
bytes. The record has version 0 and section CRC-32 `0x90FF630A`. The
section's SHA-256 is
`515167f6ffd202316640bb7bf857aed8911f5cb4d459f4052bd9553f1091c429`.
Observed strings at section-relative offsets:

| Offset | String |
| --- | --- |
| `0x07` | `BRCMcfgS` |
| `0x50` | `BRCMcfgD` |
| `0x63` | `BCM43436S 26MHz Withings BT5.2 [Version: 1018.1043]` |

The banner identifies a BCM43436S target and a BT 5.2 version; the
`BRCMcfg` markers indicate configuration metadata. Together with the
separate [WLAN image](06-wifi.md), the banners give evidence for
Broadcom radio parts, not a confirmed radio integration. The payload
body is opaque here. Record version 0 is not the banner version:
the internal packing of `1018.1043` was not traced.

## LWBT host code

The application exposes the LWBT stack and BLE host paths:

- `[LWBT] current_fw = BANK_1` (`0xA9E62`) and `BANK_2`
  (`0xA9E7D`), `[LWBT] FWBLK_IE_BT not found` (`0xA9EB0`) and
  `[LWBT] ERROR BT FW KO` (`0xA9EE2`). These point to selection of
  the Bluetooth patch from the current bank; the exact transfer
  routine was not traced.
- SMP pairing and bonding: `smp_find_bonding: not found` (`0xAA259`),
  `smp_pairing_req` (`0xAA28B`) and `smp_load_bonding: no db`
  (`0xAA2A8`). These are host logs, not contents of the bond database.
- GAP peer-OS identification: `set lwbt_ble_gap_on_peer_os_identification`
  (`0xA9DB8`, within an `[LWBT]` message) and `Device type: iPhone`
  and `Device type: Android` (`0xAA4F1`, `0xAA505`).
- GATT client characteristic configuration descriptors (CCCDs):
  save (`0xAAAF5`), restore (`0xAABA6`), a restore version mismatch
  (`0xAAB3A`) and short-buffer diagnostics (`0xAAACD`, `0xAAB7B`).
  These identify save and restore paths, not the on-flash layout.

## WPP packet path

The Bluetooth transport is labelled `[BT_WPP]`. It logs `Close ok`
(`0xAA304`), `Open ok` (`0xAA316`), `Send: %d` (`0xAA355`),
`Link down` (`0xAA3A8`), `Link = %u` (`0xAA3BB`) and `Ready`
(`0xAA3CF`). `[bluetooth_wpp] Send %d bytes` (`0xAA368`) is a
separate transmit diagnostic. A receive-side diagnostic reports a
skipped packet when not ready (`0xAA446`).

The WPP command service is distinct from that transport. The string
area contains `CMD WIFI PARSED`, `CMD SCALE PARSED` and `CMD SESSION
PARSED` (`0xB8719`, `0xB8730`, `0xB8748`), as well as `Fallback to
wpp_lite bridge` (`0xB8762`) and `Process cmd=0x%x` (`0xB8822`).
`WPP_TYPE_SCALE_SESSION` appears in a receive log (`0xB8BF3`). These
are observed command paths by name; WBS13's dispatcher addresses and
command-number mapping are not carried over to this build.

## Owner-host extension in df2

The stock image has no handler for the BLE owner-host command `0x170`. The
DexaFix `df2` recipe adds one at the stock dispatcher and reply path:

- `FUN_00049820` is the WPP command dispatcher (`ctx = base + 0x358`,
  command in `r5`, payload in `r6`, length in `r7`). Its call to the
  stock helper chain at VA `0x49860` (file `0x458e4`) is patched to handle
  `0x170` and otherwise jump to the stock helper at `0x4a948`.
- The dispatcher's restricted state has a command allow-list at VA
  `0x49874`; the patch at VA `0x49894` (file `0x45918`) adds `0x170` to
  the allowed commands.
- `FUN_00049d88` invokes the callback pointer at `ctx + 0x190` after the
  dispatcher has set the connection state. The handler writes its reply
  state into the stock WPP area at `base + 0x360` (`ctx + 8`) and sets
  that callback, as the stock callbacks do. The reply helper
  `FUN_00048c54` sends the WPP reply with flag 1; `FUN_00084d1c`
  initializes the reply buffer.
- The owner record is DBLIB item `0x1f0` and the staging record `0x1f1`
  ([storage](05-storage-and-flash.md)); the URL host builder
  `FUN_0003596c` and scheme choice inside `FUN_0004d278` are also hooked
  by `df2` ([cloud protocol](08-cloud-protocol.md), [stock TLS
  verification](../../../../developer/31-stock-tls-verification.md#wbs08-body-scan-stock-3201)).

These are DexaFix patch findings from the stock code; none was tried on
hardware.

## Account secret and personalization

`[WPP] WPP_CMD_ACCOUNT_SECRET_SET` (`0xA92D9`) names the account-secret
command. The service also has `Authentication challenge requested`
(`0xB85AD`), `AUTH_REQUIRED` (`0xB85D0`) and `NOAUTH_OR_AUTHED`
(`0xB85EC`) log strings. The command's wire format and the path from
account setup to [certificate provisioning](09-tls.md) were not traced.

The custo-screen path has its own `WPP_CMD_CUSTO_SCREEN_SET` log
(`0xB8189`), image dimensions and depth (`0xB7F6E`), and transfer
progress/completion messages (`0xB8143`, `0xB8019`). Store success and
failure are logged separately (`0xB8108`, `0xB80D1`). These identify
a screen-content transfer over WPP; they do not establish its framing.

## Setup command strings

Console help (`0xAD0F3`–`0xAD266`) exposes `device_setup`:

- `listen` waits for Wi-Fi or Bluetooth setup connections (`0xAD0F3`).
- `btconnect <reason>` lists `user_request`, `device_request` and
  `firmware_update` (`0xAD14B`, `0xAD19B`).
- `get_factory_state` and `set_factory_state` describe the installed
  and factory states (`0xAD1E4`, `0xAD266`).
- The event name `SETUP_HTTPD_REQ_RCVD_EVT` (`0xADBC3`) is also present.

## Relevance to DexaFix

The WPP command names show the enrolment and scale-session concepts
used by DexaFix's bridge. The application and radio images were only
read; pairing, enrolment and transfer were not observed on hardware.
