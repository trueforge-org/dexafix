# Security improvements for scales, bridges and Withings sync

This page is for maintainers who plan security work. It lists design limits, known weaknesses and hardening ideas for scales on [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) firmware, the two bridge programs, the server's doors for them, and the Withings sync.

It comes from reading the code. **Nothing here was tested by attack, and nothing was tried on real hardware.** Statements about what firmware does come from [How YOW patches firmware](22-yow-firmware-patching.md) and [Finding what to patch](23-yow-firmware-discovery.md), not from our own checks. Vulnerabilities are reported privately. Some findings are tracked that way and are not listed here.

## Top priorities

1. Say in [Limitations and security](../admin/11-limitations-and-security.md) what a YOW scale cannot protect, and that the scale listeners belong on a LAN (S1, S2, S7).
2. Make our bridge ask on the computer itself: which server it pairs with, and before it reveals a secret or flashes an image it does not know (B1, B5).
3. Let the plain HTTP listener answer private source addresses only, unless an administrator allows more (S2).
4. Sign and notarise the bridge programs (B6).
5. Revoke the Withings token on disconnect and ask for no more scope than needed (W4, W5).
6. Keep the bridge credential in the system's keychain and end pairings sooner (B4, C2).

## How to read the tables

- **Severity** weighs what is gained against what it takes: high, medium or low. It is a judgement, not a score.
- **Now** says whether we already mitigate it: full, partly or no.
- **Effort** is small (days), medium (a week or two) or large (firmware work or more).
- **Whose** is *ours* (DexaFix can fix it), *Withings* (inherent in their firmware or protocol) or *YOW*.

## Scale to server {#security-scale-link}

What already holds: the device secret is sealed in the database, a one-time code is used once, a session is stored hashed and only uploads for its own MAC, failed logins are counted, and the gateway has no database or encryption key and keeps hard size, time and connection limits.

| ID | Issue, who and what they gain | Severity | Now | Improvement (effort) | Whose |
| --- | --- | --- | --- | --- | --- |
| S1 | Over HTTPS, YOW firmware does not verify the server's certificate. Someone who can redirect the scale's traffic can pose as the server, read readings and the household list, and answer the scale. | high on a hostile network | no | Firmware could pin a key given at set-up (large). Until then, advise a separate network. | YOW |
| S2 | WS-30 and WS-50 use plain HTTP, and any scale can be set to it. Anyone on the path reads names, heights, ages, weights, readings and session ids. YOW's patch adds this; stock sync uses HTTPS. | high over the internet, medium on a LAN | partly: own listener, documented | Accept only private source addresses on the plain listener by default (small). Behind a proxy this needs trusted proxies. | YOW for the protocol, ours for the guard |
| S3 | The login is a hash of MAC, secret and one-time code, with a 16 hex digit secret that never changes, and MD5 on WS-30 and WS-50. A captured login can be guessed at offline. The protocol gives the scale no proof of the server. | low to medium | no | None without new firmware. | Withings |
| S4 | Whoever once held the secret, such as a former owner, can still log in as the scale, get its household list and upload readings. | medium | partly: consent text, remove the scale | Say on removal that the secret stays valid if the scale is added again (small). | Withings |
| S5 | A session id is a bearer token for one hour. Someone who saw it can upload false readings for that scale. Binding to the client address is off by default. | medium | partly: per MAC, readings can be rejected | Suggest `yow_bind_address` on fixed networks; consider a shorter life (small). | ours |
| S6 | The pool holds 1024 one-time codes. Someone who reaches the listener from very many addresses can push out codes so that scales cannot log in. | medium (availability) | partly: 32 per address, busiest dropped first | Keep the listener off the internet; add a source allow-list or a wider IPv6 limit (small). | ours |
| S7 | A MAC is broadcast. Ten failures lock a (MAC, address) pair and 100 lock the scale for 5 minutes, so someone with several addresses can keep a scale locked. | medium (availability) | partly: noisy addresses stop counting | Notify the owner; do not lock the address that last logged in (small). | ours |
| S8 | A forged enrolment record can reserve somebody's MAC, so the real owner cannot add the scale until an administrator removes it. | low to medium | partly: limits, admin removal | Make a claim provisional until the scale logs in with that secret (medium). | ours |
| S9 | A pasted record or a typed secret (firmware lookup) passes through the browser and the web process. | low | partly: admin only, sealed in the job | Require mutual TLS when web and api are on different hosts, and say so on these pages (small). | ours |
| S10 | The daily limit of 200 weigh-in groups is counted in memory, per api instance. A restart or more instances raise it. | low | partly | Count it in the database or Valkey (small). | ours |

## Bridge programs {#security-bridge-programs}

Both bridges follow YOW's contract: the server drives, the bridge does. Ours follows no redirect, accepts only HTTPS or loopback, stores the pairing readable by its owner only and refuses to quit during a flash.

| ID | Issue, who and what they gain | Severity | Now | Improvement (effort) | Whose |
| --- | --- | --- | --- | --- | --- |
| B1 | The paired server controls the scale: it can read the secret, change the scale's server and send firmware. A hostile server, or someone who gets a user to paste their invitation, gets the same. The bridge connects without asking about the host. | high | partly: HTTPS only, step-up on an honest server | Confirm the host before pairing. Ask in the window before revealing a secret or flashing an unknown image (small to medium). | ours; the same design is YOW's |
| B2 | The bridge cannot authenticate a scale. A nearby device that looks like one could be picked, and receive the Wi-Fi password. | medium (needs proximity) | partly: the user picks, identity checks | Show the MAC and have the user compare it with the label (small). | Withings |
| B3 | Bluetooth pairing asks for no code, and the bridge adds no encryption of its own. Someone in range during set-up may read or alter what passes, including the Wi-Fi password. Which pairing mode each scale uses, and what it answers outside setup mode, was not checked. | medium | no | Advise setting up away from strangers and finishing set-up promptly (small). | Withings |
| B4 | The credential is a plain file (`pairing.json`; on Windows the profile's permissions protect it). Other software of that user can act as the bridge for the rest of its 7 days. YOW's Python bridge also keeps a file. | medium | partly: owner-only file, revocable, one live run | Use Keychain, DPAPI or the Secret Service (medium). | ours; YOW's for theirs |
| B5 | Firmware carries no signature: the bootloader checks layout and checksums only. Whoever can send an image by Bluetooth, or controls the server, can install changed firmware, or brick a scale. | high | partly: pinned hashes, checks on upload, `FLASH UNKNOWN` for administrators | Let the bridge know the pinned images itself and ask locally for any other (small). | Withings; our check is ours |
| B6 | The planned binaries are unsigned (ad-hoc on macOS). A user can be given a fake one, which gets everything a bridge gets. The release plan signs only the checksum file. | medium | partly: cosign-signed checksums | Developer ID and Authenticode signing; document how to verify (medium, and has costs). | ours |

## Bridge to server {#security-bridge-link}

What already holds: invitations are single use, last 10 minutes, are stored hashed and need step-up to make; credentials are stored hashed, revocable and tied to one kind of door; a changed or reset password ends a person's pairings and invitations; a bridge's events pass an allow-list and reach only its own user's pages.

| ID | Issue, who and what they gain | Severity | Now | Improvement (effort) | Whose |
| --- | --- | --- | --- | --- | --- |
| C1 | The invitation is copied by hand. Whoever uses it first is the user's bridge: it receives the commands, with the Wi-Fi password, and can answer them falsely. | medium | partly: short life, co-owners are told | Show the new bridge's system and address and confirm it before the first command (small). | ours |
| C2 | A credential is a bearer token for 7 days, on the gateway door (YOW) or the public listener (ours). | medium | partly: TLS, revoke, ends on loss of rights and on a password change | Shorter life, end it after set-up or idleness, or bind it to a key held by the bridge (medium). | ours; YOW's contract sets the form |
| C3 | The DexaFix bridge's two routes are on the public listener and take no session. Anyone can spend server effort on them. Guessing a 256-bit token is not practical. | low | mostly: rates, wrong attempts refused after 10 (a right one still gets in), 4 KB body, socket caps | A setting that turns this door off by itself (small). | ours |
| C4 | A hostile bridge can send false events and a false enrolment record, within what its own user may do. | low | partly: allow-list, limits, record checks | As S8. | ours |
| C5 | The Wi-Fi password passes browser, web, api and, between instances, a relay table. | low | partly: sealed there, deleted on delivery or after 30 s | Mutual TLS across hosts (small). | ours |
| C6 | Firmware fetched from a pasted address, or with no published hash, is checked by HTTPS alone. | low to medium | partly: admin only, shown as not verified, never sent by set-up | Let the administrator give the expected SHA-256 (small). | ours |

The limits on what an owner who is not an administrator may send protect against mistakes only. An owner with their own computer can do anything to their own scale.

## How Withings syncs {#security-withings-sync}

### The scale's own protocol

The login and its weaknesses are S3 and S4. In addition:

| ID | Issue, who and what they gain | Severity | Now | Improvement (effort) | Whose |
| --- | --- | --- | --- | --- | --- |
| W1 | On stock firmware the sync server can offer an image for the scale to install. Its integrity rests on TLS and a SHA-1 the server sends, not on a signature. | low likelihood, high impact | full on YOW firmware, which drops the offer; no on stock | None on our side. | Withings |
| W2 | A scale holds its people's names, ages, heights and weights. A second-hand or captured scale brings the previous list along. Whether a factory reset clears it was not checked. | medium (privacy) | partly: owners see only how many places are taken | Offer to delete the captured people, and say what a capture copies (small). | Withings; the copy is ours |

### DexaFix's Withings cloud sync

What already holds: the client secret and the tokens are sealed at rest; the OAuth state is sealed, single use and tied to the user who started; workers have no database and get credentials for one job; results are checked and can only land with that job's user; `yow-capture` talks to one host and `yow-firmware` to two, without redirects.

| ID | Issue, who and what they gain | Severity | Now | Improvement (effort) | Whose |
| --- | --- | --- | --- | --- | --- |
| W3 | A compromised worker, or a reader of an unencrypted internal link, gets the application's client secret and the tokens of the jobs it sees. | medium | partly: separate secrets, networks | Mutual TLS across hosts; alert on unusual leases (small to medium). | ours |
| W4 | Disconnect deletes the tokens here but asks Withings to revoke nothing. A copy from a backup or a leak may keep working. | low | no | Revoke at Withings, if its API offers that (small). | ours |
| W5 | Everyone is asked for `user.metrics`, `user.info` and `user.activity`. A leaked token reads heart, sleep and activity data too. | low | no | Ask for `user.activity` only from people who want that data (small). | ours |
| W6 | The connect and import worker has no list of allowed hosts and follows redirects. This matters only if Withings or its name is taken over. | low | partly: no private addresses, no downgrade to HTTP | Allow Withings' hosts only and follow no redirect, as the capture worker does (small). | ours |
| W7 | `yow-firmware` falls back to plain HTTP when the hash is known. An observer learns which image is fetched, but cannot change it unnoticed. | low | full for integrity | Make the fallback a setting (small). | ours |

## Where other pages overstate or lag {#security-doc-gaps}

The [design page](12-yow-design.md) is a plan, and parts of it no longer match the code.

- [Limitations and security](../admin/11-limitations-and-security.md) lacks the points that section 15.3 planned: the scale's unverified TLS, the plain HTTP models, the owner role and the YOW limits. [How YOW patches firmware](22-yow-firmware-patching.md) says that it has the first.
- Threat 7 (section 15.2) says the device secret is never in the web process or browser. A pasted record and the firmware lookup form are (S9).
- Threat 8 describes an administrator-only bridge with required two-step verification. Household owners pair too, two-step verification is optional, and our bridge uses the public listener.
- Threat 12 says each YOW worker reaches one fixed origin. `yow-firmware` reaches two hosts, also over plain HTTP (W7).
- Finding S6 (section 17.1) promises a fresh step-up within 5 minutes. The code asks only for a second-factor code, and only from an account that has one; no password is asked again (design goal 17).
- Finding S9 says a stolen session id cannot read anything. It can fetch the display replies of that scale.
- Finding S8's daily quota is per instance (S10).

## Not checked

- Real scales, Bluetooth sniffing, pairing modes and setup-mode behaviour.
- The firmware claims on certificate checks, signatures and update offers.
- YOW's Python bridge beyond how it pairs, stores its pairing and returns secrets. YOW's server.
- Withings' cloud: token lifetimes, revocation, PKCE and what a leaked client secret allows.
- The release artefacts themselves; no signature was verified.
