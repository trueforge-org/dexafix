# Pushing firmware updates to YOW scales from our server: a plan

Status: **proposal**, investigated on 2026-12-23. Nothing here is built. It adds to the
[YOW design](12-yow-design.md) (sections 2, 6, 15 and 24.6–24.7) and to
[Alternatives to the YOW bridge](16-bridge-alternatives-plan.md). Implement nothing from this page
without a separate decision; it is written so the choice can be made with the facts in hand.

YOW means [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (MIT), read at commit
[`d5dcefd`](https://github.com/tomanthony/YourOwnWeigh/tree/d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5).
Marks below: **code** (read in YOW's or our own code/docs), **inferred** (our reasoning from that
code) and **hardware** (only a real scale, which we do not have, can settle it). Nothing from YOW
was run; its source was read only, as untrusted data.

## 1. What "OTA" means here, and why today we never offer one

A Withings scale has two separate update paths, and only one of them is a candidate for "our server
pushes an update":

1. **Vendor-style Wi-Fi OTA.** During an ordinary sync session, the server's `/session action=new`
   reply can include `syp.blc` (a firmware URL) and `syp.sha1` (its SHA-1). The scale downloads that
   image itself, over its own Wi-Fi connection, using the HTTP client it already has for syncing, then
   flashes and reboots on its own; no Bluetooth and no bridge are involved **(code**, confirmed in
   YOW's analysis of WBS13 v1311 and WS-30/WBS03, which both still contain this path; stock `syp.blc`
   / `syp.sha1` parsing and a chunked downloader with retry logic are present in every model's firmware
   that YOW's maintainer disassembled**)**. This is the mechanism a stock Withings scale uses to update
   itself from Withings' own CDN, and it is the one a request to "push OTA updates from our server"
   would have to reuse, because it is the only update path that travels over Wi-Fi at all.
2. **Bluetooth app-triggered OTA.** A nearby Bluetooth client (the Withings app, or YOW's bridge) sends
   WPP command `0x401` (start, with the image size), then raw chunks acknowledged every so often
   (`0x402`), ending with `0x403` (complete) **(code**, `pkg/yow/yowtest/bridgesim` mirrors this and
   YOW's `bridge/src/yow_bridge/models/session.py` implements the client side**)**. This is what the
   bridge already does to put YOW firmware on a scale for the first time, and it needs a person with a
   computer and Bluetooth next to the scale. It cannot be triggered by our server at all, by design: it
   is a local protocol, not a network one.

**Today we use neither.** `pkg/withings/proto/reply.go`'s `SessionReply` has no field for an offer, so
the backend never sends one (design doc, section 2: "The firmware clears any update offered
(`syp.blc`/`syp.sha1`), and we never send one."). And even if it did, every patch YOW ships **removes
or neutralises the vendor OTA hook** once an owner server is configured:

| Model | What the current YOW patch does to the Wi-Fi offer | Scope |
| --- | --- | --- |
| WBS13 | `owner_firmware_offer` passes the url/hash through only when **no owner record is set**; once a server is configured it passes `(0, 0)` instead, clearing the offer. `owner_sync_offer_gate` additionally clears any **previously cached** offer before the firmware's own download decision runs, on every session. | suppressed once enrolled to us |
| WBS06, WBS04, WBS05, WBS05S, WS-30, WS-50 | The call that hands a received offer to the updater is replaced with two no-ops, and the updater's own entry point is turned into an immediate return. This is **unconditional**, not gated on an owner record. | always suppressed |

So the patches do not merely fail to use `syp.blc`; they actively discard it. This is why, before any
of what follows, the answer to "can a scale already on today's YOW firmware be moved onto a
server-pushed OTA path without touching it by hand" is **no**: that scale's own code throws away
anything we would put in the field this plan would use. It needs **one more Bluetooth flash**, from
the bridge, onto a firmware build that keeps the hook open. Only after that flash could a Wi-Fi-pushed
update reach it. There is no way around this bootstrap step; it follows directly from code already
shipped and already running on an enrolled scale.

## 2. What would have to be true for it to work afterwards

See [Finding what to patch](23-yow-firmware-discovery.md#6-emulation-before-hardware) for the full
emulation methodology and results behind the no-signature finding below, and
[How YOW patches firmware](22-yow-firmware-patching.md#4-why-no-signature-blocks-a-patch) for how
this shapes every container's patch.

Assume a future firmware build, flashed once by hand as above, that does **not** discard `syp.blc`
and `syp.sha1` the way today's build does, and instead starts the scale's own stock downloader
whenever our session reply offers something newer than the scale reports. Three more things decide
whether that downloader would accept an image of ours:

- **No cryptographic signature is checked on the result, only structure.** YOW's own emulation of the
  WBS13 bootloader (`firmware/wbs13/v1311/verify_body_composition.py` and the build's
  `verify_candidate`/`finalize` checks) accepts a modified application once its container CRCs,
  component sizes and version words are internally consistent; the maintainer's notes say outright
  that this "supports an application patch without a Withings application-signing key on this
  bootloader." The same CRC-and-descriptor shape, not a signature, is what every model's `build.py`
  satisfies before producing a release. This is **why YOW's patching works at all**, and it is also why
  a self-hosted image, built the same way, would pass the same bootloader check as the pinned release
  — there is nothing in the bootloader that distinguishes "signed by Withings" from "internally
  consistent." **(code**, backed by instruction-level emulation in YOW's own test suite, not by
  reading the bootloader's intent; no model's bootloader source is available to confirm this is
  deliberate rather than merely unobserved**)**.
- **The scale's own HTTP(S) client would need to reach wherever we host the image.** `syp.blc` is just
  a URL; nothing in the stock parser restricts its host. The scale already does this against Withings'
  CDN, over the same unauthenticated-TLS stack described in section 2 of the design doc.
- **The hash check is a plain SHA-1 of the bytes, not a trust decision.** `syp.sha1` only proves the
  downloaded bytes match what the server's reply said they would be; it says nothing about who may set
  that field. Whoever can complete a session with the scale decides what SHA-1 to assert, and the
  scale downloads and flashes whatever matches it.

Put together: **nothing in the scale stops our server, once such a firmware exists on it, from
pointing it at an image we built and host ourselves, the same way Withings points it at theirs.**
That is the whole mechanism. It is not a new exploit; it is the same field Withings already uses,
left enabled instead of nulled, with our own URL and hash in it.

## 3. Per-model feasibility

| Model | Vendor-OTA code present (parse + chunked HTTP download) | Transport for the *initial* flash onto an OTA-capable build | Verdict |
| --- | --- | --- | --- |
| WBS13 (Body Smart) | **yes** — confirmed by disassembly and a live OTA-offer lookup against Withings (`body.syp.blc`/`sha1`, chunked `0x0967`/`0x0968`) | BLE | **Best candidate.** Already has the richest offer/download/retry implementation of any model in YOW's notes, and the owner patch already gates the suppression on the owner record, so the "do not clear it" change is one condition, not new code |
| WS-30 / WBS03 | **yes**, same `syp.blc`/`syp.sha1` fields read by YOW's probe tool against both WS-30 and WBS06 | Bluetooth Classic SPP | **Plausible**, but WS-30 is HTTP-only, so the offer and the download both travel in clear text; see section 5 |
| WBS06 | **yes** (same fields; YOW's `docs/wbs06-v551.md` and firmware notes describe the vendor OTA path existing in stock firmware, separately from the Bluetooth-app path they use) | BLE or Bluetooth Classic, model-dependent | **Plausible on the firmware side**, but WBS06's own Bluetooth story in YOW's notes (the v551 instability investigation) shows this model's radio stack is the least settled of the set; that is a reason for caution on the *bootstrap* flash, not on the Wi-Fi mechanism itself |
| WBS04 (Body Cardio), WBS05 (Body+), WBS05S | **inferred, not yet read in detail** — these share WBS06's compiler build and container, and the same unconditional offer-suppression pattern, which is itself evidence that stock firmware had something to suppress | BLE (WBS05 also has Classic) | **Plausible by analogy**; needs the same disassembly work YOW already did for WBS13/WS-30/WBS06 before treating it as confirmed |
| WS-50 / WBS02 | not specifically confirmed in what was read | Bluetooth Classic SPP | **Unknown**; same family as WS-30, so likely similar, but unverified |

None of this has been tried on real hardware by YOW or by us; every row above is from static analysis
of firmware YOW's maintainer disassembled, or from a live read-only lookup against Withings using a
real scale's credentials (never a write). It is also worth separating two kinds of risk the per-model
column hides: a model whose Bluetooth transport is unreliable (WBS06) is a reason to be more careful
about the one Bluetooth flash every scale would still need, not a reason to doubt the Wi-Fi mechanism
once that flash has happened.

## 4. Where images would come from, and how the existing firmware store fits

Section 24.7 of the design doc already has a firmware store (`yow_firmware` table), a worker
(`pkg/yow/bridge/firmware`, `pkg/yow/profile/firmware.go`) and three ways to obtain an image: the
pinned stock download, a live lookup against Withings using a real scale's credentials, or a pasted
URL. All three already produce a byte-identical, hash-checked image with no server-side patching
(the design doc is explicit: "The server does not patch images itself."). This plan does not change
that boundary. What it adds is a fourth kind of row the store would need to keep track of and a new
place those images get used from, once we decide to build an OTA-capable patch at all:

- **The OTA-capable patched image is still built by the bridge**, exactly as today's patched images
  are, from a stock image the worker or the bridge fetched. The server stores the result exactly as
  section 24.7 describes (`artifact.read`, hash-checked, at most 2 MiB).
- **A new field on the store's `kind`**, or a new boolean next to `verified`, so the admin page and the
  enrolment check can tell an OTA-capable build from an ordinary one. `pkg/yow/profile/firmware.go`
  would gain the new build's pin (version, size, SHA-256) the same way it gains every other pinned
  release, once one exists to pin.
- **Nothing about where the stock image is fetched from changes.** The worker's host allow-list
  (`origin = "https://scalews.withings.net"`, plus the firmware CDN host) stays exactly as it is.
- **The session reply gains the two new fields.** `scaleproto.SessionInput` and `SessionReply`
  (`pkg/withings/proto/reply.go`) would need `BLC *string` and `SHA1 *string`, filled in only when the
  backend decides this particular scale should be offered this particular image — never
  unconditionally, and never from anything a browser or bridge sent (golden rule 3).

## 5. Who may trigger it, staging and safety

The Bluetooth bridge path has a safety property this plan would otherwise lose: a person stands next
to the scale, watches the transfer, and types `FLASH` to confirm (section 24.7; `docs/admin/12-yow-scales.md`).
A Wi-Fi-pushed update has no such witness — the scale is simply told, on its next ordinary sync, that
a new image exists, and it fetches and flashes it unattended. That is the point of the feature (no
bridge, no laptop, no Bluetooth needed for a *second* update), but it removes the only safeguard the
current design actually has against an update reaching the wrong scale or going wrong unobserved. The
proposal that follows tries to put that safeguard back in software, since it is gone in person:

- **Opt-in per scale, set by a household owner or an administrator**, never automatic. Enrolling a
  scale, or an image being available, must not by itself schedule anything.
- **Step-up required to arm an update** (the same bar as pairing a bridge or flashing today: a recent
  password, plus the second factor if the account has one), and again to confirm the specific image
  and scale once the household owner has reviewed them.
- **One scale first.** A household or an administrator with several scales of the same model should
  be steered towards updating one, confirming it still syncs normally for a few days, before arming
  the rest. The design doc's existing per-household and per-server quotas (section 24.6, H6) are a
  natural place to also cap how many scales may have an armed update at once.
- **Version pinning, not "latest."** An armed update names an exact pinned image (by its SHA-256), the
  same way `FirmwareFor` names an exact pinned release today. Nothing is ever offered to "whichever
  version is current."
- **Notification and an undo window.** The owner who armed it, and every other owner of the household,
  should see it on the scale's page before it fires and be able to cancel it. Once the scale reports
  the new version (an ordinary field in every session, already read by the backend), the row is closed
  out and audited, the same way a bridge flash is audited today.
- **Bricking, power and rollback are the scale's problem, not ours, and we cannot change that.**
  Every model keeps two firmware slots and writes an update to whichever one is not currently running
  (YOW's `README.md`: "The models I looked at all have two firmware slots, and updates are always
  written to the slot with the lowest version... An incomplete firmware write... invalidates a slot,
  and future updates will prefer an invalid slot, so you can try again."). A Wi-Fi OTA that is
  interrupted — Wi-Fi drops, the scale loses power on battery, the download times out — behaves exactly
  as an interrupted Bluetooth one does today: the written slot is marked bad and a later update
  (ours or, if our firmware's suppression of the vendor offer ever lapsed, in principle Withings')
  retries into it. We have no way to watch the transfer or to know it is happening except that the
  scale eventually reports a new version, or does not. **This is strictly worse visibility than the
  bridge flow**, where the page shows a live progress bar from the bridge, and it is the main reason
  the first candidate for this feature should be the model with the most reliable radio story
  (section 3), not a universal rollout.
- **No partial-firmware fleet tracking exists today and would be needed.** The store already
  distinguishes a scale's reported firmware (`models.Device.Firmware`, read every session) from what
  is pinned; an admin page listing "scales on an OTA-capable build, and what each is currently running"
  would be new, not a reuse of an existing page.

## 6. The security question this plan is really about

Section 15.2 of the design doc already names the underlying weakness, as threat 5: the scale's TLS
**does not authenticate our server**, so anyone who can get onto the path between the scale and us —
on the LAN for an HTTP-only model, or by controlling DNS or routing to the hostname for any model,
since the certificate is never checked — can already pose as our server for an entire sync session.
Today the cost of that is bounded: a MITM(a man in the middle who intercepts that network traffic)
can read and fake readings, and can learn a session id, for the scales reachable from wherever they
sit on the path.

**This plan turns that same unauthenticated channel into a path for pushing firmware, on any scale
running the OTA-capable build**, because the scale's trust decision about `syp.blc`/`syp.sha1` is
exactly the trust decision it already makes about everything else in the session reply: whoever
completed the TLS handshake, said. Nothing added by this plan narrows that: the scale does not check
who set the field, only that the downloaded bytes match the hash in it, and both of those come from
the same untrusted-by-the-scale reply. Concretely, once a scale is on an OTA-capable build, the same
MITM that could fake a reading today could instead serve a session reply naming their own hosted image
and hash, and the scale would fetch and flash it, with no owner action and no step-up, because step-up
only gates what *our* server offers — it cannot gate what an attacker's forged reply offers once the
scale is persuaded it is talking to us.

This is not a flaw in the plan's own design; it is a property of the scale that the plan cannot
change, the same one section 15.2 already documents and already tells administrators to mitigate with
network isolation (a separate VLAN or a LAN-only listener for HTTP-only models). What the plan does is
**raise the stakes of that existing, undocumented-to-the-owner weakness from "my readings could be
read or faked" to "my scale could be reflashed with someone else's firmware,"** for every scale we
move onto an OTA-capable build. Two things follow:

1. **This should be stated plainly to anyone who enables it**, not left as an implication of section
   15.2. The consent text that already exists for pairing a bridge (section 24.6, H3) is the right
   place to extend, not a new separate notice that people skip.
2. **It is a reason to keep the bootstrap flash's gate (one Bluetooth flash per scale, done through the
   same step-up and `FLASH` confirmation as any other flash) rather than looking for a way around it.**
   A scale that has never been moved onto an OTA-capable build cannot be remotely reflashed by this
   mechanism at all, because its current firmware discards the field. That accident of today's YOW
   patches is, in effect, a free safety property; this plan's bootstrap requirement is what keeps it.

No change proposed here narrows the pre-existing MITM exposure of HTTP-only or self-signed scales; it
only changes what that exposure can be used for, on the subset of scales an owner deliberately moves
onto this path.

## 7. Code, store and API changes this would need

- `pkg/withings/proto/reply.go`: `SessionInput` gains `BLC *string` and `SHA1 *string`; `SessionReply`
  writes them into `syp` only when non-nil. A unit test needs a vector with and without the fields.
- `pkg/backend/main`: a new decision, next to the existing enrolment and settings checks, of whether
  *this* session should carry an offer — reading an "armed update" row for the device, never from
  anything the frontend sent in the request (golden rule 3).
- `pkg/store` (or `pkg/withings/store`): a new table or columns for "this device has an update armed:
  which pinned image, who armed it, when, and its outcome," plus the audit entries section 24.7
  already writes for store/download/send/fetch/delete, extended with arm/cancel/applied.
- `pkg/yow/profile/firmware.go`: the new build's pin, once the bridge has produced one, exactly like
  every existing pin.
- `pkg/frontend`: the household/device page gains "update available," "armed, starts on next sync,"
  and "applied, now on vX" states; the admin page gains the fleet view from section 5.
- Nothing changes in `pkg/workers/*` or the worker API: the worker's job is still only to fetch and
  store an image, as today; it has no part in arming or sending an OTA offer, which happens inside a
  normal scale session in the api process.
- **Not proposed here: having the bridge or a worker build the patch.** Today's patched images are
  built by YOW's own Python recipes running on the bridge machine (the design doc: "A worker downloads
  the stock image from Withings... The patched image is read from the bridge... The server does not
  patch images itself."). An OTA-capable build is just another patched image by that same path; this
  plan does not ask the server to compile or patch anything itself, consistent with golden rule 2's
  shape (only workers reach outward; only the bridge, run by the owner's own machine, touches a
  scale's bytes).

## 8. Test strategy, and what only real hardware can show

- **The session-reply change** (`scaleproto`) is an ordinary table test: with an offer, without one,
  and the WBS13 case where `ind` and `syp` interact.
- **The arming decision and its audit trail** are a backend flow test, the same shape as the existing
  bridge-flash and firmware-store tests (`pkg/yow/bridge/firmware/worker_test.go`,
  `pkg/withings/store/firmware_test.go`): armed, cancelled, applied, and the step-up gate on each.
- **A scale actually fetching and flashing an image in response to `syp.blc`/`syp.sha1`** cannot be
  exercised by anything we control: `pkg/withings/scalesim` simulates the Wi-Fi protocol faithfully
  enough to check our side of the session reply, but it does not model the scale's own flash, CRC and
  reboot behaviour, because that behaviour lives in firmware YOW's maintainer disassembled by hand and
  we have never run. The same is true of `pkg/yow/yowtest/bridgesim` for the Bluetooth path.
- **Only real hardware can show:** whether a given model's stock vendor-OTA code path still functions
  once the owner patch stops suppressing it (built, not merely reasoned about, the way YOW's maintainer
  built and tested the existing patches); whether the download, applied over the scale's own Wi-Fi
  rather than Withings' CDN, survives a flaky connection the way the design hopes; whether a slot
  marked bad by an interrupted transfer is recovered by a retry the way YOW's `README.md` describes;
  and the actual time an owner would wait looking at a scale with no progress indicator. None of this
  can be simulated into confidence; it needs the same kind of owner-supplied, logged hardware run that
  built today's patches, for each model this plan is extended to.

## 9. Open questions

- Does WBS04/WBS05/WBS05S's stock firmware in fact retain the same vendor-OTA parse-and-download code
  the three disassembled models do? Section 3 treats this as likely by analogy, not confirmed.
- Does the WBS13 bootloader's CRC-only check (section 2) hold for the other models' bootloaders too,
  or did YOW's analysis only establish it for WBS13? The build scripts for every model produce images
  that pass their own bootloader's validator in emulation, which is suggestive but was only directly
  read for WBS13 in this investigation.
- Should the bootstrap Bluetooth flash *always* be required, even for a brand-new scale being enrolled
  for the first time (i.e., should the very first flash ever put onto a scale already be OTA-capable,
  skipping a second Bluetooth round-trip later)? That would remove the one free safety property
  section 6 identifies, in exchange for saving one Bluetooth visit; this page takes no position on
  that trade.
- What should happen to an owner's *existing* enrolled, already-YOW-flashed scales: are they offered
  the one-time Bluetooth flash to become OTA-capable, or does this feature only ever apply to scales
  enrolled after it ships? The former needs its own UI; the latter is simpler but leaves most of the
  installed base unable to use it.

## 10. Feasibility verdict

**The mechanism is sound and does not need anything from the scale that is not already there.**
`syp.blc`/`syp.sha1`, a scale-side downloader, and a bootloader that checks structure rather than a
Withings signature are all things YOW's own analysis already establishes exist in stock firmware; our
part is a firmware patch that stops throwing the field away, plus a thin backend decision about when
to fill it with our own pinned image, reusing the firmware store section 24.7 already built.

**WBS13 is the model to build first**, because it already has the richest OTA-related code YOW's
maintainer found anywhere (offer parsing, chunked download and retry, and a patch that already gates
suppression on the owner record rather than disabling the hook outright), which makes "do not clear
it" the smallest change of any model. WS-30 is a plausible second, with the caveat that its HTTP-only
transport makes section 6's MITM concern immediate rather than conditional on DNS or routing control.
WBS06, despite having the same vendor-OTA fields, is the model YOW's own hardware notes show the most
Bluetooth instability on (the v551 investigation), which argues for leaving its *bootstrap* flash for
later even if its Wi-Fi mechanism turns out fine. WBS04, WBS05 and WBS05S are plausible by family
resemblance but unverified; WS-50 is unverified.

**Every scale already running today's YOW firmware needs one more Bluetooth flash before any of this
can reach it**, because every current patch discards the field this plan would use. That is not a
limitation to work around: given section 6, it is presently the only thing stopping an unauthenticated
network attacker from reflashing an enrolled scale, and it should stay a deliberate, owner-confirmed
step for exactly that reason, not be removed for convenience.

**The open risk is not in our code; it is in the scale's TLS**, which this plan cannot fix and which
section 15.2 already names. Shipping this feature means telling every owner who enables it, in the
same consent text as pairing a bridge, that enabling it trades "my scale could be fooled into showing
someone else's reading" for "my scale could be fooled into running someone else's firmware" — and
that no part of DexaFix can close that gap, only network isolation on the owner's own side can.
