# Where the stock firmware images come from

This page records the public addresses of Withings stock firmware images and where each one was
found, so that the collection in `firmware-files/` (fetched by
[`download-firmware.sh`](../../download-firmware.sh); see
[reverse-engineering the stock images](32-firmware-analysis.md)) can be reproduced and extended.

It lists **Wi-Fi devices only**. Bluetooth-only products (the Pulse and Go trackers, the Activité and
ScanWatch watches, the first blood-pressure monitor) are out of scope, because DexaFix and
YourOwnWeigh only ever face a device over the network.

Nothing here is a secret. A firmware image is public vendor code served without authentication from a
content-delivery host. The device secrets, which are what protect a scale, are never on this host and
are never in this repository.

## How an address is formed

Every image lives at:

```text
https://cdnfw.withings.net/<model>/<model>_<version>[_<suffix>].bin
```

The `<model>` folder sometimes differs from the marketing name: the WS-50 is `wbs02`, the WS-30 is
`wbs03`. Older files (before roughly 2016) have **no suffix**; newer ones carry a six-character
`<suffix>` of mixed-case letters and digits.

**The suffix cannot be computed.** It is a random, server-side token. It is not an encoding (hex,
base64 or base62) of any MD5, SHA-1 or SHA-256 of the file name, the version or the image bytes; this
was checked against every image whose suffix is known. With about 57 billion (62^6) possibilities it
is not guessable either, and probing the vendor's server to find one is not acceptable. So an image
whose published name omits the suffix cannot be downloaded from its name alone.

## The one reliable route to a suffixed address: the device itself

The address of a current image is handed out by the vendor only to the device it belongs to. A scale
logs in (`POST /once`, then `/session` with `hash = H(mac:secret:once)`), reports an older
`currentfw`, and the session reply carries the offer in `syp.blc` (the URL) and `syp.sha1`. This is
what the `lookup` mode of the firmware worker does (`lookupWithingsFirmware`), driven from
Admin → Firmware with a registered scale's MAC and secret.

There is **no way to obtain an offer without a genuine unit of that model**: the login needs the
per-device secret (not guessable, and the login is rate-limited), and the vendor serves only the
firmware of the model that authenticated. One model's credentials cannot ask for another model's
image.

### The MAC a lookup needs

A `lookup` is keyed by the unit's MAC. Withings holds two IEEE MA-L blocks, so every genuine device's
MAC begins with one of these vendor prefixes; the lower three bytes are assigned per unit and are
printed on the device (older scales carry it in the battery compartment). The MAC is not a secret — a
Bluetooth scan reveals it — but it is not guessable, and on its own it cannot ask the vendor for
anything without the per-device secret.

| OUI prefix | Registered | Seen on |
| --- | --- | --- |
| `00:24:E4` | 2009 | the scales, Thermo, the sleep mats and the other older Wi-Fi devices |
| `A4:7E:FA` | 2022 | newer devices; Home Assistant integrations note the old `00:24:E4`-only check misses it |

The prefix identifies the vendor, **not the model**: both blocks span many products, split roughly by
the era a unit was made, so a MAC cannot tell you which model a device is. A placeholder MAC in this
repository's tests therefore looks like `00:24:E4:xx:xx:xx`. Public Bluetooth scans confirm both
blocks are in active use, and tools such as openwithings and openthings recognise a Withings device by
exactly these prefixes.

Withings' own developer documentation shows that a device's serial is its MAC: the app and the serial
label print only the last three bytes (for example `69:B2:30`), and the full MAC prepends the prefix
(`00:24:E4:69:B2:30`); the API expects it colon-separated and lowercase. On a unit in the `A4:7E:FA`
block that last-three-bytes shorthand is ambiguous, because the prefix is no longer implied.

Real MACs, which show how the two blocks split by era. The maintainer's own units:

| Device | MAC | Block |
| --- | --- | --- |
| Sleep mat | `00:24:e4:fc:b2:08` | `00:24:E4` (older) |
| Sleep mat | `00:24:e4:fc:b0:38` | `00:24:E4` (older) |
| Body Scan | `a4:7e:fa:43:d8:2c` | `A4:7E:FA` (newer) |

And examples found in public sources:

| MAC | Device | Where it was posted |
| --- | --- | --- |
| `00:24:e4:1b:6f:96` | Smart Body Analyzer | UNSW IoT device dataset |
| `00:24:e4:08:15:87` | WS-30 | an `hcitool scan` write-up (retinal.dehy.de) |
| `00:24:e4:69:b2:30` | (illustration) | Withings' own developer guide |
| `a4:7e:fa:3a:7e:4e` | a Withings device | Withings support community post |
| `a4:7e:fa:15:32:54` | a scale | Withings support community post |

A MAC is not a secret — a Bluetooth scan or the serial label reveals it — so these are only device
identifiers, with no account or personal data attached.

## Images with a known public address

These are the images `download-firmware.sh` fetches. Size and SHA-256 are computed from our own first
download (the vendor publishes neither for most of them), and are pinned in the script and, for the
newer additions, in the Go catalogue `pkg/withings/model/firmware.go`.

| Device | Model | Version | Path under the host | Bytes | Source |
| --- | --- | --- | --- | --- | --- |
| Body Smart | WBS13 | 1311 | `wbs13/wbs13_1311_lb2w93.bin` | 1,213,984 | recipe (YOW) |
| Body | WBS06 | 1181 | `wbs06/wbs06_1181_XFUxfc.bin` | 897,172 | recipe (YOW) |
| Body | WBS06 | 551 | `wbs06/wbs06_551_z7Q6Dr.bin` | 838,532 | YOW `docs/wbs06-v551.md` |
| Body Cardio | WBS04 | 2231 | `wbs04/wbs04_2231_1xHtQN.bin` | 973,212 | recipe (YOW) |
| Body Cardio | WBS04 | 1751 | `wbs04/wbs04_1751_2NataR.bin` | 902,512 | FHEM `32_withings.pm` |
| Body+ | WBS05 | 1651 | `wbs05/wbs05_1651_LJ24pf.bin` | 919,180 | recipe (YOW) |
| Body+ | WBS05S | 171 | `wbs05s/wbs05s_171_jm1oTs.bin` | 983,600 | recipe (YOW) |
| WS-30 | WBS03 | 921 | `wbs03/wbs03_921_dR7wKb.bin` | 742,812 | recipe (YOW) |
| WS-50 | WBS02 | 1721 | `wbs02/wbs02_1721_qrH14m.bin` | 752,448 | recipe (YOW) |
| WS-50 | WBS02 | 1701 | `wbs02/wbs02_1701.bin` | 752,636 | Quarant dataset |
| WS-50 | WBS02 | 1521 | `wbs02/wbs02_1521.bin` | 700,692 | FHEM `32_withings.pm` |
| Thermo | SCT01 | 1401 | `sct01/sct01_1401_ZVjZyU.bin` | 813,080 | FHEM `32_withings.pm` |
| Sleep / Sleep Analyzer | WSM02 | 6201 | `wsm02/wsm02_6201_ecJHuz.bin` | 914,360 | OpenThings |
| Sleep / Sleep Analyzer | WSM02 | 1531 | `wsm02/wsm02_1531_fMvB9s.bin` | 863,768 | FHEM `32_withings.pm` |
| Aura sleep mat | WSM01 | 711 | `wsm01/wsm01_711.bin` | 273,936 | FHEM `32_withings.pm` |
| Aura sleep mat | WSM01 | 1231 | `wsm01/wsm01_1231.bin` | 250,500 | FHEM `32_withings.pm` |
| Aura sleep dock | WSD01 | 607 | `wsd01/wsd01_607.bin` | 34,283,696 | FHEM `32_withings.pm` |
| Aura sleep dock | WSD01 | 905 | `wsd01/wsd01_905.bin` | 21,713,072 | auraOS README |
| Aura sleep dock | WSD01 | 1008 | `wsd01/wsd01_1008.bin` | 21,713,072 | code |
| Aura sleep dock | WSD01 | 1206 | `wsd01/wsd01_1206_xPN4x8.bin` | 22,220,976 | FHEM `32_withings.pm` |
| Home camera | WBP02 | 168 | `wbp02/wbp02_168.bin` | 32,125,106 | FHEM `32_withings.pm` |

Sleep, Sleep Analyzer and Sleep Rx are the same WSM02 firmware family; no separate Sleep Rx image code
exists in any public source. The Aura sleep mat (WSM01) and dock (WSD01) are the two halves of the
Aura, which is a Wi-Fi device.

## Devices with a known version but no obtainable address

The version is known from a reverse-engineering write-up, but the random suffix was withheld by the
only source, so the address cannot be formed. Add it to `download-firmware.sh` and the Go catalogue
once a real unit's `lookup` (above) reveals it.

| Device | Model | Known version(s) | Why not available |
| --- | --- | --- | --- |
| BeamO | SCT02 | 781 | suffix withheld by the publisher |
| BPM Connect | WPM05 | 1501 | suffix withheld |
| BPM Vision | WPM08 | 221 | suffix withheld |
| Body Scan 2 | WBS15 | 1781, 1811, 1831 | suffix withheld (SHA-256 of all three are published) |
| Aura sleep dock | WSD01 | 1301 | no address published |

No public address was found for the newer scales Body Comp (WBS12), Body Pro (WBS09/WBS14) or
BodyFit (WBS16). For the Body Scan (WBS08), one unit's own firmware offer (requested from
`wbs08-ws.withings.net` with its device certificate) returned the suffixed stock image 3201; see
[`wbs08/firmware-offer.md`](../research/firmware-analysis/wbs08/firmware-offer.md) and the
[3201 analysis](../research/firmware-analysis/wbs08/3201/README.md). The lookup worker logs in at
that factory host for a WBS08 and trusts the `CN=WBS08` model CA embedded in the stock image, because
the host's leaf certificate is signed by it; other models log in at `scalews.withings.net`. The offer
named the host `wbs08-fw.withings.net`, whose certificate does not verify; `cdnfw.withings.net`
serves the same file with the same SHA-256, and that is the address of the recipe and of the catalogue in
`pkg/withings/model/firmware.go`. The suffix came from one unit and is no address for any other
unit's image. The `wbs08/wbs08_1181.bin` string that appears in YourOwnWeigh's tests is a placeholder
in a unit test, not a real address (it returns 404).

## Why the offer cannot be spoofed

A natural idea is to imitate one of these devices on the wire and read the suffixed address out of the
vendor's session reply, instead of owning a unit. The protocol study
[`rworne/withings-ble-protocol-study`](https://github.com/rworne/withings-ble-protocol-study) settles
that this does not work.

The firmware offer is an **authenticated, device-bound** operation, not an anonymous public query. The
study states it plainly: requesting a firmware offer "is not anonymous … device-session creation uses
the stored hardware MAC identity together with device-specific authentication/proof material …
approval is therefore explicitly device-bound" (`docs/BODY_SCAN_2.md`), and that these are
"authenticated, device-associated operations, not anonymous public firmware queries. A standalone
client must satisfy the relevant identity/session and challenge requirements; a firmware image alone is
insufficient" (`docs/BPM_VISION.md`).

How a unit proves itself depends on the model. The study maps two kinds of credential, and both live
only inside the device.

**A complete account certificate baked in** — a manufacturer-issued TLS 1.3 client certificate
(`CN=account:<id>`, Ed25519-signed by a model-specific CA, ~99-year validity):

- **Body Scan 2 (WBS15)** is documented using one: it completes the TLS 1.3 handshake with the
  certificate, even offline and after a factory reset, and the study's tampered-certificate tests were
  rejected with `bad_certificate` — reusing the metadata, or even the accepted public key, was not
  enough (`docs/BODY_SCAN_2.md`).
- **BeamO (SCT02)** firmware 781 *ships* the same TLS stack and can present a provisioned client
  certificate, but the captures did not negotiate TLS and it is not established that retail units carry
  one (`docs/BEAMO.md`) — a capability, not a confirmed fact.

**Just a live signature over a fresh challenge** — the `0x09B2` device proof, where the device signs
the server's challenge with an in-device Ed25519 key (scheme `0x0807`):

- **BeamO (SCT02)**, **BPM Vision (WPM08)** and **Body Scan 2 (WBS15)** all do this. On BeamO the
  device-proof key is the *same* Ed25519 keypair as its TLS client certificate; on Body Scan 2 the
  study notes the server-session signing key is *separate* from the TLS and association keys
  (`docs/BEAMO.md`, `docs/BODY_SCAN_2.md`).
- **BPM Connect (WPM05)** showed neither the `0x09B2` proof nor the `0x09C1` negotiation in the
  captured setup (`docs/BPM_CONNECT.md`): a simpler path, but it still needs that unit's own credential.

Either way the secret — the certificate's private key, or the device-proof key — lives in the unit and
is never published. Whether it sits in a hardware secure element or merely in flash is not something a
black-box study can settle, but reading it out needs a physical unit.

So there is no no-hardware spoof: the challenge is fresh (no replay) and answered with a per-device
credential you do not have. And even with the physical unit there is no shortcut — you would let the
real device authenticate, which is exactly the `lookup` route above, and it returns only that unit's
own model. A BeamO cannot be made to hand back a Body Scan 2 image, because the offer is bound to the
device's stored MAC and model.

Note that the two signing layers are separate, and the one that blocks us is not the image. A firmware
image is **signed but not encrypted**: the `.bin` files are plain binaries (the device verifies the
signature before flashing, but the payload is readable, which is why they can be collected and analysed
at all). Image signing is not what stops us — the lock is on the **offer request** that yields the URL.
DexaFix never imitates a device it does not have; it only ever fetches firmware for a device a user
actually owns.

## Sources

- [`firstnameinitial/withings-aura-os`](https://github.com/firstnameinitial/withings-aura-os) — the
  auraOS project for the Aura dock; its README names the dock firmware versions.
- [`tomanthony/YourOwnWeigh`](https://github.com/tomanthony/YourOwnWeigh) — the project DexaFix's
  scale support is built on; its firmware recipes pin the seven scale stock addresses.
- [`nphil/openthings`](https://github.com/nphil/openthings) — a Home Assistant integration for the
  Sleep mat, Body+ and Thermo; its firmware builder pins the WSM02 stock address.
- [`rworne/withings-ble-protocol-study`](https://github.com/rworne/withings-ble-protocol-study) — a
  protocol study that names the BeamO, BPM Connect, BPM Vision and Body Scan 2 versions and hashes but
  withholds the download suffixes. We keep
  [a copy of it](../research/01-about-the-withings-ble-study.md).
- [`ianmarmour/anvil`](https://github.com/ianmarmour/anvil) — an independent firmware archive manifest
  that confirms the scale stock addresses, sizes and hashes.
- The IEEE MAC registry via public lookups
  ([maclookup.app](https://maclookup.app/vendors/withings),
  [netify.ai](https://www.netify.ai/resources/macs/brands/withings)) — Withings holds the two MA-L
  blocks `00:24:E4` (2009) and `A4:7E:FA` (2022).
- [`totruok/openwithings`](https://github.com/totruok/openwithings) and
  [`nphil/openthings`](https://github.com/nphil/openthings) — Bluetooth tools that recognise a Withings
  device by its OUI; the latter's issue #4 records the `A4:7E:FA` block.
- [Withings developer guide, "Find a device serial number"](https://developer.withings.com/developer-guide/v3/tutorials/find-device-serial-number/)
  — the serial is the MAC; the label shows only the last three bytes, and the API wants the full
  colon-separated lowercase form.
- The FHEM home-automation module
  [`32_withings.pm`](https://github.com/mhop/fhem-mirror/blob/master/fhem/FHEM/32_withings.pm) — an old
  comment block listing the older image names for most device families.
- [`SureshotM6/scanwatch_ble`](https://github.com/SureshotM6/scanwatch_ble) and
  [`pierosavi/withings-local`](https://github.com/pierosavi/withings-local) — background on the host
  and the firmware-offer mechanism.
