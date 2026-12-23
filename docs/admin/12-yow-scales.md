# Scales that run YOW firmware {#yow-scales}

[YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) is a third-party, MIT-licensed project that patches the firmware of some Withings scales, so that a scale syncs over Wi-Fi to a server you choose. DexaFix can be that server: the scale uploads its weigh-ins straight to you, with no Withings account and no cloud round trip.

This page covers running the server side, [setting up a scale](#yow-setup) and managing the scales on the **Scales** page of the Admin section. Flashing a scale can make it unusable: read YOW's documentation first, and do it at your own risk. **Not tried against a real scale yet:** the scale protocol is tested with a simulator that follows YOW's code.

## Supported models {#yow-models}

| Model | Connection | Firmware versions accepted at enrolment | Copy from Withings |
| --- | --- | --- | --- |
| Body Smart (WBS13) | HTTP or HTTPS | 100, 101, 102, 103 | not needed |
| Body+ (WBS05) | HTTP or HTTPS | 1651, 100 | not needed |
| Body+ (WBS05S) | HTTP or HTTPS | 171, 100 | not needed |
| Body Cardio (WBS04) | HTTP or HTTPS | 2231, 100, 101, 102 | required |
| Body (WBS06) | HTTP or HTTPS | 1181, 123 to 127 | required |
| WS-30 (WBS03) | plain HTTP only | 921, 100, 101, 102 | not needed |
| WS-50 (WBS02) | plain HTTP only | 1721, 1023 | on request |

"Required" means that the scale's logins are refused until its settings are copied. See [Copying settings from Withings](#yow-capture). A WS-50 syncs without the copy, but is not sent the list of people until it is made.

A scale with another firmware version, or a bootloader that is not the one reviewed for its model, is refused at enrolment.

## Listeners {#yow-listeners}

The scales talk to `dexafix serve yow`, a small process without a database that passes their requests to the api (or, in the single process `dexafix serve`, the same listeners are part of it). It has two listeners, both off until you give an address:

- `--yow-listen`: plain HTTP, such as `:8090`. The WS-30 and WS-50 can only use this one, and their login hash and readings then travel in clear text: keep it on your own network.
- `--yow-tls-listen`: HTTPS, such as `:8443`: TLS 1.2 only, ECDSA P-256, no session tickets.

A scale expects ports 80 and 443, so publish the listeners there (a second IP address, a Docker port map, or a rule of your reverse proxy for a dedicated host name). Nothing else is served on these listeners. The flags and the `--yow-secret-file` of `serve api` are in [Configuration](02-configuration.md), the process in [Split deployment](06-split-deployment.md#the-yow-gateway).

## The TLS certificate {#yow-certificate}

A scale aborts a handshake whose records are bigger than 4096 bytes, and only handles an ECDSA P-256 key. It does not verify the certificate, so a self-signed one is fine. Make one:

```bash
openssl ecparam -name prime256v1 -genkey -noout -out yow.key
openssl req -new -x509 -key yow.key -out yow.crt -days 825 \
  -subj "/CN=yow.example.com" -addext "subjectAltName=DNS:yow.example.com"
```

Paste the contents of both files in the **YOW scales** card of the [Admin page](09-the-admin-page.md#admin-yow). The page makes a handshake with the certificate the way a scale does and refuses one that does not fit (an RSA key, or a chain that is too big). The key is stored sealed and never shown again.

To check any endpoint from outside, as a scale sees it, use `dexafix tls-check`. Against a test server with the certificate above it printed:

```text
address:         127.0.0.1:18443
tls version:     TLS 1.2
cipher suite:    TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256
key:             ECDSA P-256
chain length:    1
certificates:    425 bytes
largest record:  435 bytes (limit 4096)
result:          ok
```

It exits non-zero when the key is not P-256, the chain is longer than `--max-chain` (default 2) or a record is bigger than `--max-record` (default 4096).

## Settings {#yow-settings}

All of these are on the **YOW scales** card of the Admin page and apply within 30 seconds, without a restart.

| Setting | Default | Meaning |
| --- | --- | --- |
| On | off | Accept scale traffic. While off, the scale route answers 404, the bridge and the Scale setup page are disconnected, and no bridge command is accepted. |
| Host name | empty | When set, the `Host` header of a scale request must match it. |
| Bind codes to the client address | off | Ties a one-time login code and a session to the address that asked for it. Turn on only on a fixed network. |
| Public origin | empty | The address of the YOW listener, such as `https://yow.example.com`, used to [set up a scale with the bridge](#yow-setup). Its host name must be the **Host name** above, unless that is empty. |
| Certificate and key | empty | The ECDSA P-256 pair of the HTTPS listener. |

## Setting up a scale with the bridge {#yow-setup}

The **Scale setup** page (Admin menu, **Scale setup**) takes a scale from its original firmware to a scale that syncs to this server. It drives YOW's **bridge**, a small program that runs on a computer with Bluetooth near the scale. **Not tried against a real scale or YOW's bridge yet:** the page was run in a browser against a simulated bridge only.

Flashing replaces the scale's firmware. It can leave a scale unusable, and DexaFix cannot undo it. Read [YOW's documentation](https://github.com/tomanthony/YourOwnWeigh) first, use fresh batteries and do not interrupt an update.

Before you start:

- Turn **On** and set the **Public origin** on the [YOW scales card](#yow-settings). Without both there is no invitation. After turning it on, wait 30 seconds before pairing: until then the YOW listener answers the bridge with 404. The bridge connects to that address, so it must reach the YOW listener (`https`, or `http` on the same computer only).
- Install the bridge as [YOW describes](https://github.com/tomanthony/YourOwnWeigh/tree/main/bridge).

Every step needs the one before it. A button stays off while the bridge or the scale cannot do what it asks. The bar at the bottom shows what is happening, the errors, **Cancel** and, when the bridge says a failure can be retried, **Try again**.

1. **Pair the bridge.** Enter your password, choose **Make invitation**, copy it and paste it into the bridge. It is valid for 10 minutes and works once. The status says **Bridge connected** when it worked. A new pairing ends the earlier one. A pairing lasts 7 days; **End the pairing** ends it at once.
2. **Find and connect.** Put the scale in setup mode, choose the kind (Bluetooth LE for most models, Classic for the WS-30 and WS-50), **Scan**, then **Connect** on the scale in the list.
3. **Check the scale.** The page probes it and shows the model, address and firmware. **Read configuration** shows the server and Wi-Fi network the scale has, where its firmware can tell.
4. **Firmware.** **Generate firmware** lets the bridge build it, or choose your own image file (at most 2 MiB; this needs DexaFix over HTTPS in your browser). Type the confirmation, enter your password and choose **Install firmware**.
   - `FLASH` is asked for an image the bridge knows: a YOW release or stock firmware.
   - `FLASH UNKNOWN` is asked for any other image. Its application has not been verified and could leave the scale unable to start.
   - The update is sent once. The page never repeats it, and waits up to 30 minutes for the answer. It continues on the bridge when you close the page.
   - Afterwards, **Probe** again (or scan and connect) to see the running version.
5. **Server.** The name and connection come from the public origin. The scale always uses port 443 (HTTPS) or 80 (HTTP), so the name has no port. `localhost` and `127.0.0.1` would point the scale at itself. This needs your password.
6. **Wi-Fi.** A 2.4 GHz WPA2 network. The password goes through the server to the bridge and is not kept.
7. **Clock.** Give the time zone; the server computes the clock values.
8. **Add the scale.** Label, time zone and your password. The server takes the record, with the secret, from the bridge's reply; the browser never sees the secret. A WBS04 or WBS06 then has its [settings copied from Withings](#yow-capture).
9. **Finish.** **Complete setup**, then **Disconnect**. Put people on the scale on the [Scales page](#yow-slots).

### When something fails {#yow-setup-errors}

| Message | Meaning and what to do |
| --- | --- |
| "Turn YOW scales on first.", "Turn YOW scales on and set the YOW public origin first." | Set both on the Admin page. |
| "Enter your current password to make this change.", "Too many wrong passwords. Try again later." | The password of the step was missing or wrong. Accounts without a password leave it empty and must have signed in recently ("Sign in again to make this change."). |
| "Local Python bridge is disconnected", "The bridge is not connected." | The bridge stopped or lost the network. Start it again; pair again if the pairing ended. |
| "Reconnect the browser's bridge panel" | The page lost its connection. Reload it. |
| "Too many commands; slow down", "Too many pending commands" | Wait a moment and repeat the step. |
| "No final answer. Check the bridge's terminal." | The page stopped waiting. The bridge may still be working. After a firmware update, probe the scale before anything else: **Install firmware** stays off until then. |
| "The connection to the server was lost." | The page reconnects by itself. A running firmware update continues. |
| "STALE_CONNECTION: …" | The scale disconnected. Scan and connect again. |
| "DEVICE_BUSY: …" | The bridge is doing something else. Wait, or **Cancel** it. |
| "The server could not add the scale." | The bridge's record was refused (for example a firmware version outside [the table](#yow-models)); the server log says why. |
| "Unknown time zone." | Give an IANA name such as `Europe/Amsterdam`. |
| "Invalid bridge command" | A value was refused before it reached the bridge; check the fields of the step. |
| The bridge reports status 404 when pairing | The YOW listener has not picked up the settings yet (up to 30 seconds), or the public origin points elsewhere. |
| Anything else | The bridge's own message. See its terminal. A firmware update cannot be cancelled once the transfer started. |

## The firmware store {#yow-firmware-store}

The server can keep firmware images, so that a set-up does not depend on the bridge downloading or building one every time. The store is **off** until the setting `yow_firmware_store` is on. **There is no page for the store yet**, neither for the setting nor for the images.

With the store on, when **Generate firmware** is chosen for a scale whose firmware version DexaFix has reviewed (pinned):

- If the patched image is stored, the server sends it to the bridge. If sending fails, or takes more than 60 seconds, the bridge is asked to generate it as usual.
- If it is not stored, the bridge generates it and the server reads a copy back. The copy is kept only when its size and SHA-256 hash match the reviewed ones.
- If the stock image is missing and the store has room, the server queues a download of it, at most once an hour and 4 times a day for each model.

The `yow-firmware` worker downloads images from `cdnfw.withings.net` only. `dexafix serve` starts it, a split deployment runs `serve worker --providers yow-firmware` (in the Compose file the `worker-yow-firmware` service, started by the `yow` profile). An image is at most 4 MiB, and the store holds at most 64 images and 64 MiB. Images are deleted after `yow_firmware_days` days (90 by default); `0` keeps them. Storing, sending, fetching, downloading and deleting an image are written to the audit log.

## Enrolling a scale by pasting its record {#yow-enrol}

A scale that was set up with YOW's tools has an **enrolment record**: a small JSON text (`YOW-BLE-device-v1`, or `YOW-Classic-device-v1` for the WS-30 and WS-50) of at most 4 KB. It holds the scale's secret, so treat it like a password.

1. Open **Admin**, then **Scales**.
2. Paste the record under **Paste an enrolment record**, give the scale a label and its time zone (an IANA name such as `Europe/Amsterdam`; the label defaults to the model).
3. Enter your password (leave it empty if you sign in without one) and choose **Enrol scale**. If you have two-step verification you are asked for a code first, as on every Admin page.

The server checks the record as YOW does: the format matches the model, the advertised name matches the model, the MAC address is valid, the secret is 16 hex digits, the versions are the ones reviewed for the model, and the host the scale was told to use is a valid host name. The secret is sealed in the database and never shown again. Enrolling a scale that is already known (same MAC address) replaces its secret and versions and keeps its label, time zone and people.

## Putting people on a scale {#yow-slots}

A scale knows people by a **slot**: a number it echoes back with each weigh-in, a short name of up to three letters or digits that it shows, and, on the WBS04 and WS-50, the screens each person sees. A scale has room for 8 people.

On the scale's card, fill one row per person: the user name, the slot number (leave it empty to take the next free one), the short name (unique on that scale) and the screens, a list such as `2,1,3` (empty is the model's default). A person who is not yet a member of the scale is added as an active member, and the first member becomes its owner. Every such addition is written to the audit log and stored as a notice for that person, which they see on their [Scales page](../user/07-yow-scales.md). To take someone off a slot, empty their user name; they stay a member.

The scale recognises people by weight. A new slot starts with the person's latest reading. The weight field sets another one (2 to 500 kg), for example for someone without readings; their next reading from the scale replaces it. It is never shown back. The scale measures body composition only for a person whose profile has a height and a birth date, and the page warns when one is missing.

## Owners and members {#yow-owners}

A scale has **members** and at least one **owner** among them. The rules below are enforced by the server. Members and owners use their [Scales pages](../user/07-yow-scales.md); an administrator manages people on the Scales page of the Admin section.

- An owner, or an administrator, invites a person. An invitation must be accepted before the person is a member and gets a slot. The owner gets the same answer whether or not the account exists. An owner can send 10 invitations a day, 20 can wait per scale, and a scale takes 8 members through invitations. An unanswered invitation is removed after 30 days, and at once when the owner who sent it leaves, is removed or stops being an owner. An owner can withdraw one. A person who declined cannot be invited again for 30 days. Every owner is told when someone accepts. A scale takes no more than 8 members, also when an administrator puts people on slots.
- An owner sees only the readings taken on that scale in the last 90 days, by current members, with weight and fat percentage. Never other sources, DEXA scans, estimates or impedance. The member's audit log records, at most once a day, that an owner looked.
- An owner can move such a reading to another member, after confirming their password (or a recent sign-in) and, when they use two-step verification, a recent code: at most 50 at a time and 200 a day. Both people are told, and it can be moved back. The person who received it can send it back to the unassigned list.
- An owner can assign an unassigned weigh-in of the last 90 days to a member. A member can claim or reject one that the scale named them for; only an owner sees its weight.
- A member can leave. The last owner cannot leave, step down or be removed while others remain. An administrator can give or take the owner role on any scale, under **Members and owners** on the scale's card.

## Weigh-ins without an owner {#yow-unassigned}

A weigh-in goes to a person only when the scale names exactly one person on it. Otherwise (nobody, two people, a wrong clock, or a day that already has a reading from another source) it is kept as **unassigned**. The people the scale named claim them on their [Scales page](../user/07-yow-scales.md#yow-claim), and an owner assigns any of them on the scale's page (see [Owners and members](#yow-owners)). They are deleted after 30 days, or as set in **Keep unassigned weigh-ins for (days)** on the [Admin page](09-the-admin-page.md); raise it, or set 0 to keep them, to have more time. A scale keeps at most 500.

## Disabling, recapturing and removing {#yow-manage}

- **The scale may sync** off: the scale's sessions end and its logins are refused, as for an unknown scale. Its data stays.
- **Recapture settings** asks for a new [copy from Withings](#yow-capture). It can be pressed once in 10 minutes per scale. The models that keep their own list of people (WBS13, WBS05, WBS05S) have no such button.
- **Remove this scale** (it asks for your password) deletes the scale, its slots, its sessions and its unassigned weigh-ins. The weigh-ins that already belong to people stay with them.

## Copying settings from Withings {#yow-capture}

Some models need what they had at Withings before YOW: their settings and the list of people on them. The `yow-capture` worker logs in to Withings once, with the scale's own secret, reads those, and ends the session. It changes nothing at Withings and talks to `https://scalews.withings.net` only. It is the only YOW part that talks to Withings.

| Model | What is copied | When |
| --- | --- | --- |
| WBS06 | People, time and device settings, screen and summary replies | When added, and on **Recapture settings**. It cannot sync before this. |
| WBS04 | People with their screens, time and device settings | When added, and on **Recapture settings**. It cannot sync before this. |
| WS-30, WS-50 | People | On **Recapture settings** only |
| WBS13, WBS05, WBS05S | Nothing | Never |

The worker must run: `dexafix serve` starts it, a split deployment runs `serve worker --providers yow-capture` (in the Compose file the `worker-yow-capture` service, started by the `yow` profile). Without a worker the state stays `pending`. The states are `pending`, `captured` and `failed`; a failure shows its reason on the scale's card. Retries, time limit and pausing are set on the Workers page, as for any job.

What a later copy changes:

- The list of people is kept from the first successful copy.
- The settings of a WBS06 or WBS04 are taken only while the scale has none.
- The copy is stored sealed. The secret leaves the api process only inside the worker's lease.

The captured people are listed on the scale's card with their number, short name and name. The scale keeps them:

- To give a member the place of a captured person, enter that number as the member's **Slot**. The member's data then replaces the person's.
- A captured person with no slot is sent to the scale as Withings had them.
- A person whose slot is removed from the scale is left out from then on.
- A WBS04 or WBS06 also receives members who are not in the captured list. A WS-50 receives only the captured places, so give each member a captured number. A WS-30 is never sent a list.
- Captured people without a slot count towards the eight places of a WBS04 or WBS06.

Unlike YOW, the server sends the list at every login, not once after a change. It also does not compare the captured device settings with the feature mask the scale reports.

## Security {#yow-security}

- A scale proves it knows its secret with a hash over a one-time code; the secret is stored sealed with the server's key and never leaves the api process.
- Enrolling and removing a scale need an administrator who passed the second step, and the password again.
- Failed scale logins are counted over 5 minutes and limited, and the answer for an unknown or disabled scale looks like a wrong hash.
- Scale requests are limited per scale address and share the load limit of the public API.
- Enrolling, changing, recapturing, removing and the slots are written to the audit log (`yow.enroll`, `yow.scale_changed`, `yow.capture`, `yow.scale_deleted`, `yow.slots`, `yow.member_added`). The log never holds a secret.

## Troubleshooting {#yow-troubleshooting}

| Symptom | What to check |
| --- | --- |
| "Unsupported device enrollment record" | The format, the model and the name in the record must agree (see the table above). |
| "BLE identity is outside the reviewed profile" | The firmware or bootloader version is not one of the versions in the table. |
| "Invalid device capture time" | The record is dated in the future or is empty of a capture time. Export it again. |
| The Admin page refuses the certificate | It must be ECDSA P-256 and small; run `dexafix tls-check` against the listener. |
| A scale never shows **Last seen** | The scale cannot reach the listener on port 80 or 443, the **On** setting is off, or the host name differs from the one set. |
| "A person on a slot must have accepted the scale first" | The person has a pending or declined invitation. They accept it on their Scales page. |
| A WBS04 or WBS06 always gets 503 | Its settings are not copied yet: check the capture state and that the `yow-capture` worker runs; see [Copying settings](#yow-capture). |
