# About the Withings BLE Protocol Study

The [Withings BLE Protocol Study](https://github.com/rworne/withings-ble-protocol-study) by **Robert Worne** describes how Withings devices talk over Bluetooth Low Energy: how they are found, authenticated and set up, how measurements are read, and how their firmware is built and updated. DexaFix keeps a complete copy, so that the work is not lost if the original goes away.

**This is not DexaFix's work.** The findings, texts, drawings and tools are the author's. We have not checked them, and none of the code is part of DexaFix or runs in it. Neither project is affiliated with Withings.

## Credit and licence

| | |
| --- | --- |
| Author | Robert Worne ([`rworne`](https://github.com/rworne) on GitHub) |
| Original | [github.com/rworne/withings-ble-protocol-study](https://github.com/rworne/withings-ble-protocol-study) |
| Licence | MIT, copyright (c) 2026 Robert Worne: [`LICENSE`](withings-ble-protocol-study/LICENSE) |
| Copied commit | [`4cdb5099fcb6badb68ccd69a292af85ed61a634f`](https://github.com/rworne/withings-ble-protocol-study/tree/4cdb5099fcb6badb68ccd69a292af85ed61a634f), 26 December 2026 |
| The author's own terms | the [research disclaimer](withings-ble-protocol-study/DISCLAIMER.md) |

The `LICENSE` file covers the software "and associated documentation files". The study's README names only the source code when it mentions the licence. We keep the notice with everything we copied, documents and images included. It is also in [`THIRD_PARTY_NOTICES`](../../THIRD_PARTY_NOTICES), which ships with every DexaFix release.

The study itself thanks two other projects: [withings-local](https://github.com/pierosavi/withings-local), for its work on Withings Bluetooth communication, and [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh), for its firmware work.

**What we changed.** Three photos of a BeamO (`beamo_extra_menu.jpg`, `beamo_game_menu.jpg` and `beamo_press_to_play.jpg`) held the place where they were taken. We removed the metadata from them; the pictures are the same. Every other file is identical to the original. The app shows the documents as web pages with a notice above each, and shows flowcharts as their source text.

## What is in it

Start with the [README](withings-ble-protocol-study/README.md) for an overview, or the [practical summary](withings-ble-protocol-study/docs/TLDR.md) for what it means for the owner of a device.

### Protocol and security

| Document | Contents |
| --- | --- |
| [Protocol report](withings-ble-protocol-study/docs/PROTOCOL.md) | the whole investigation: Bluetooth services, message framing, pairing, set-up, Wi-Fi, reading measurements and signals, open questions |
| [Command and TLV reference](withings-ble-protocol-study/docs/COMMAND_REFERENCE.md) | every known command and data field of WPP, Withings' own protocol |
| [Security design](withings-ble-protocol-study/docs/SECURITY_DESIGN.md) | factory identity, account access, device proof, how firmware updates are approved, with flowcharts |
| [USB-C debug interface](withings-ble-protocol-study/docs/USB_C_DEBUG_INTERFACE.md) | the serial console on the USB-C port of three devices: wiring and settings |

### Devices

| Device | Document | More |
| --- | --- | --- |
| Body Scan 2 (WBS15) | [Reference](withings-ble-protocol-study/docs/BODY_SCAN_2.md) | [texts on its screen](withings-ble-protocol-study/docs/BODY_SCAN_2_LOCALIZED_STRINGS.md) |
| Body Smart (WBS13) | [Reference](withings-ble-protocol-study/docs/BODY_SMART.md) | |
| BeamO (SCT02) | [Reference](withings-ble-protocol-study/docs/BEAMO.md) | [texts on its screen](withings-ble-protocol-study/docs/BEAMO_LOCALIZED_STRINGS.md), [data it keeps](withings-ble-protocol-study/docs/BEAMO_DATABASE_INVENTORY.md), [an annotated set-up](withings-ble-protocol-study/docs/examples/BEAMO_PROVISIONING.md) |
| BPM Connect (WPM05) | [Reference](withings-ble-protocol-study/docs/BPM_CONNECT.md) | |
| BPM Vision (WPM08) | [Reference](withings-ble-protocol-study/docs/BPM_VISION.md) | [texts on its screen](withings-ble-protocol-study/docs/BPM_VISION_LOCALIZED_STRINGS.md) |
| Sleep (WSM02) | [Reference](withings-ble-protocol-study/docs/SLEEP.md) | |

### Data, images and tools

| Folder | Contents |
| --- | --- |
| [`docs/examples`](withings-ble-protocol-study/docs/examples) | JSON examples of the settings a Body Scan 2 and a BPM Vision receive, and firmware inventories of the Body Smart and Sleep |
| [`docs/images`](withings-ble-protocol-study/docs/images) | the fonts, icons and colour pictures of four displays with their data as JSON, photos of the BeamO's hidden menu, a wiring diagram and a Sleep example |
| [`tools/packetlogger`](withings-ble-protocol-study/tools/packetlogger/README.md) | a Python program that decodes WPP messages from an Apple PacketLogger capture |
| [`tools/BodyScan-2-WPP-Emulator`](withings-ble-protocol-study/tools/BodyScan-2-WPP-Emulator/README.md) | a Python program for a Raspberry Pi that plays an existing Body Scan 2 while it is paired |

## What it leaves out

The author does not publish secrets, keys, certificates, firmware files, complete download addresses, where a device keeps its credentials, or Withings' body-composition formulas, and does not answer requests for them. The addresses we know from other sources are on [Where the stock firmware images come from](../developer/33-firmware-download-sources.md).

## From the issues

Two discussions on GitHub hold facts that are not in the documents. They are not part of the licensed repository, so this is a summary in our words, read on 26 December 2026.

[Issue #5](https://github.com/rworne/withings-ble-protocol-study/issues/5), about the BodyFit (WBS16):

- The scale talks WPP inside TLS 1.3 over Bluetooth, on characteristic `00000005` of Withings' own service. It answers the first WPP message with a TLS `ClientHello`: X25519, Ed25519 and `TLS_CHACHA20_POLY1305_SHA256`.
- It refuses a self-signed Ed25519 certificate with a `bad_certificate` alert. It wants the certificate and private key that Withings assigned.
- According to the author, Withings assigns these to the account at the first pairing, which needs the internet, and does not seem to replace them later.
- Set up without Wi-Fi, the scale works over Bluetooth only. A reporter confirmed this on firmware 441: new measurements with body composition reached the Android app with Wi-Fi and mobile data off. So the app holds what it needs on the phone.
- The author expects the authentication and firmware approval described for the Body Scan 2 to hold for the BodyFit and other newer scales. This was not tested there.

[Issue #4](https://github.com/rworne/withings-ble-protocol-study/issues/4), about a firmware image of the Body Scan 2: the author has analysed the image but does not share it, or how to get it, because reports to Withings about security problems are under way.

## Updating the copy

Never edit the files in the folder. To follow a newer version:

1. Clone the original outside this repository, check out the new commit and replace the folder with its files, without `.git`. Its `.gitignore` can hide files, so add them with `git add -f`.
2. Look for secrets and personal data, and remove the metadata from photos. A test fails when a JPEG in the folder still has any.
3. Change the commit here, in `upstreams` in `tools/docsgen/main.go` and in `THIRD_PARTY_NOTICES`. Check whether the licence changed.
4. Run `go generate ./pkg/frontend`.

To check the copy against the original:

```bash
git clone https://github.com/rworne/withings-ble-protocol-study.git /tmp/study
git -C /tmp/study checkout 4cdb5099fcb6badb68ccd69a292af85ed61a634f
diff -rq -x .git /tmp/study docs/research/withings-ble-protocol-study
```

Only the three photos may differ.
