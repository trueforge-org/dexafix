# Firmware update (OTA) and URL fetch

How the WBS08 obtains and applies a firmware image, for future use. All
findings are static (application link base `0x4000`); no update was run
and no device was contacted. The bootloader side (banks, gold recovery)
is in [boot and update](04-boot-and-firmware-update.md); the transport
and TLS the fetch rides on are in [endpoints](15-network-endpoints.md)
and [TLS](09-tls.md).

## Two delivery paths

The image has two ways to receive a new image, both staged to flash and
both checked by SHA-1:

1. **Network OTA** — the cloud tells the scale an update URL in the sync
   session reply, and the scale downloads it over the same HTTP(S)
   transport it uses for the cloud.
2. **WPP chunked update** — an image pushed over the BLE "WPP" link
   (`[WPP] Chunked update …`), used by a local/bridge flow rather than
   the cloud. See [Bluetooth/WPP](07-bluetooth-wpp.md).

A third, separate updater handles the **Wi-Fi coprocessor** firmware
(`[WIFIMFW] Firmware block %x : OK` / `CORRUPTED`), distinct from the
main-MCU image.

## Network OTA flow

| Step | Evidence (offset) | Function |
| --- | --- | --- |
| Session reports an update | `[WS] FW update needed at <%s>` (`0xB9F41`) | session path, near `FUN_0004F4C0` |
| URL present / absent | `FW UPDATE URL %s` (`0xBA016`), `NO FW UPDATE URL` (`0xBA028`) | `FUN_0004F370` |
| Download | `mhd_download_firmware` (`0xA21E4`), `Firmware downloaded` (`0xAA549`) | `FUN_0000FF68` |
| Chunked transfer | `WsLib_FirmwareUpdateChunked retry` (`0xBA2FE`), `Process fw update, packet size: %d` (`0xB847C`), `[UPDATE] expected %d bytes, received %d bytes` (`0xB4BE0`) | `FUN_0004F988` |
| SHA-1 check | `[WPP] Chunked update different sha1 than installed, restart` (`0xB4E1D`), `… than current, reinit` (`0xB4E5A`) | chunked updater |
| Stage to flash | `update state: check external flash firmware block status` (`0xB50D4`), `Firmware %d addr=0x%0x:` (`0xB506D`), `[IFLASH] Erase firmware section` | update state machine |
| Battery gate | `[CM] Battery too low for update!` (`0xAB714`) | `FUN_00027448` |
| Up to date | `Firmware uptodate` (`0xBB287`) | `FUN_00051AC8` |
| Record result | `update_stats_download_end` / `_post_update` / `_retry` (`0xB4C28`…) | update-stats |

1. **The URL comes from the server, not the image.** A sync session
   (`action=new`, [endpoints](15-network-endpoints.md)) returns an
   update indication; the scale logs `FW update needed at <URL>`. There
   is no firmware host compiled in — `NO FW UPDATE URL` is the path when
   the reply offers none. This is the family's `syp.blc` (URL) /
   `syp.sha1` (digest) mechanism; the exact reply field names were not
   traced on WBS08.
2. **The download uses the cloud transport.** `mhd_download_firmware`
   fetches the URL over HTTP or HTTPS per its scheme, chunked, the same
   stack as the cloud requests; the TLS constraints in
   [TLS](09-tls.md) therefore apply to the firmware host too.
3. **Integrity is a SHA-1 compare.** The chunked updater compares the
   image SHA-1 against the installed and current images and restarts or
   reinitialises on a mismatch; a correct image is accepted. (The
   family supplies the expected SHA-1 in the session reply.)
4. **Staging and hand-off.** The verified image is written to the
   inactive external-flash firmware block / bank (`check external flash
   firmware block status`, `IFLASH Erase firmware section`). Applying it
   reboots into the bootloader, which flashes the staged bank and falls
   back to the gold image on a CRC failure — see [boot and
   update](04-boot-and-firmware-update.md). `[RAMBKP] FW updated: Reset
   rambkp` (`0xA298C`) marks the post-update reset.
5. **A battery gate** blocks applying an update when the charge is too
   low.

## Triggers, install and factory state

The update reason codes are `user_request=0x01, device_request=0x02,
firmware_update=0x03` (`0xAD19B`). The console exposes `install_mode`
(`0xAF688`) and `factory_state` get/set (`0xAD1E4`, `0xADD81`): factory
state ON means "not installed yet", OFF means installed. `Gold status
%d` (`0xAE7CA`) reports the recovery image. These match the probe's
reported factory state in the
[Bluetooth debug dump](../bluetooth-debug-dump.md).

## WBS13 parity

The OTA design is shared with WBS13 1311 at the string level:

| Element | WBS08 | WBS13 1311 |
| --- | --- | --- |
| URL from session reply | `FW UPDATE URL %s` / `NO FW UPDATE URL` | same |
| Downloader | `mhd_download_firmware`, `WsLib_FirmwareUpdateChunked` | same |
| Integrity | SHA-1 compare (`[WPP] Chunked update different sha1 …`) | same, plus explicit `[CHUNKED_UPDATE] chksum ok/error`, `sha ctx` |
| Banks / gold | A/B banks, gold recovery ([04](04-boot-and-firmware-update.md)) | same; WBS13 also logs `fw_info_1/2.is_gold`, `fw_version` |
| Reason codes | `user_request/device_request/firmware_update` | identical |
| WPP push path | `[WPP] Chunked update …` | same |

WBS13 exposes a little more of the verifier (named checksum/SHA strings
and per-bank gold/version logs); WBS08 exposes the same flow through the
WPP SHA-1 strings and the external-flash block-status path. The
mechanism — server-named URL, same-transport download, SHA-1 check,
stage to the inactive bank, bootloader hand-off with gold fallback — is
the same, so one updater model covers both.

## Comparison with the WSM02 OTA server (`matoa`)

DexaFix already has a working server side of this exact mechanism for
the Sleep mat: `pkg/withings/wsm02/ota` (package `matoa`), with its wire
contract in
[38-wsm02-extras-protocol.md](../../../../developer/38-wsm02-extras-protocol.md).
It is the counterpart to the WBS08 client fetch above, and the two match
closely — which is good evidence the WBS08 reading is right and that one
server model can drive both.

What matoa does, beside each WBS08 observation:

| Element | WSM02 `matoa` (server, implemented) | WBS08 (client firmware, observed) |
| --- | --- | --- |
| Offer channel | the `syp` object of the `/session new` reply | the session reply names the URL (`FW UPDATE URL`) |
| URL field | `syp.blc` = `https://host:port/fw/<token>?v=1`, 16-hex token | `blc`-style URL logged as `FW update needed at <%s>` |
| Integrity field | `syp.sha1` = SHA-1 of the image (matoa pins its catalog image by SHA-256 internally) | on-device **SHA-1** compare |
| Image route | `/fw/<token>`: HEAD, GET, byte ranges, keep-alive | `mhd_download_firmware` HEAD/GET, chunked, keep-alive |
| Result signal | next `currentfw` → Applied / RolledBack / Retry / Exhausted | reports `currentfw` in the next login |
| Safety gate | offer only with the bed empty; `503 Retry-After` otherwise | battery gate (`Battery too low for update`) |
| Offer cap / expiry | `MaxOffers` 3; 2 h stage with 10 min grace | offered per `currentfw`; family offers until applied |
| Signature | none (bootloader checks only its own checksums) | none observed (bootloader CRC + gold, [04](04-boot-and-firmware-update.md)) |
| Build policy | patched builds only; stock is never a target | any URL the reply names; a patched build in practice |

The only substantive adaptations for a WBS08 OTA server are the **safety
gate** (a mat uses bed-empty; a scale would use a battery/idle
predicate, which the firmware already enforces on its side) and
supplying the **SHA-1** the scale checks (matoa already carries `sha1`
in its `Offer`, separate from its SHA-256 catalog pin). The offer
cadence, the `/fw/<token>` serving with ranges, and the `currentfw`
outcome machine carry over directly. matoa takes its clock, host and
"safe to offer" predicate from the caller and does no I/O, so factoring
it (or a sibling) to serve scales is reasonable.

**Not confirmed for WBS08:** whether it issues ranged GETs (matoa
supports them; the mat's real request shape is also unconfirmed), and
whether it uses a status-code nudge to reopen a session the way WSM02
sends `status 2555`.

## DexaFix reuse

For a DexaFix that hosts WBS08 and WBS13 from one codebase:

- The scale fetches firmware **only from a URL the sync reply names**,
  over the same TLS endpoint as the cloud. To push an image, a server
  returns the URL (and the expected SHA-1) in the session reply; to
  withhold updates, it returns none. DexaFix's YOW design deliberately
  **clears the update offer** so the scale never fetches
  ([12-yow-design](../../../../developer/12-yow-design.md)); that choice
  applies unchanged to WBS08.
- The alternative is the **WPP chunked push** the DexaFix bridge already
  uses to flash YOW models; WBS08 has the same WPP chunked-update path,
  so the bridge mechanism is the one to extend, subject to a reviewed
  WBS08 image and recipe (none exists yet — see
  [container](01-container.md) and the
  [function map](14-function-map.md) port plan).
- Either way the image must pass the scale's **SHA-1** check against the
  value the server supplies; the firmware-patching that DexaFix does for
  other models would need a WBS08 container profile first.

Nothing here was executed; the flow is read from strings and the
functions that reference them.
