# Feature parity: DexaFix and YourOwnWeigh

Dated 2026-12-23. The tables compare DexaFix on branch `feat/yow` (at commit `54033ee`) with
[YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) at commit
`d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5`, the commit DexaFix is pinned to. What YOW has added since is
in [Upstream review of 2026-12-23](#upstream-review-of-2026-12-23).

> **Nothing here has been tried with a real scale or Bluetooth hardware.** YOW's scale check runs
> against DexaFix only in the CI job `yow` (`tools/yowcheck`), with a simulated scale. YOW's Python
> bridge was removed on 2026-12-28 (design goal 18); only DexaFix's own bridge is supported.
> "Done" means "implemented here", not "proven compatible".

Only committed code on this branch counts.

This page compares features. Which of YOW's code and files DexaFix uses is in
[What DexaFix uses of YourOwnWeigh](25-yow-reuse.md).

## How to read the tables

| Status | Meaning |
| --- | --- |
| Done | Implemented on this branch (see the note above) |
| Partial | Something is missing |
| Planned | In the [design](12-yow-design.md), section given |
| Not planned | Left out, with the reason |
| DexaFix only | YOW has no such thing |

**On `main` or only on this branch?** Everything about YOW scales (scale protocol, gateway, bridge, setup
wizard, scale pages, `yow-capture` worker) is only on `feat/yow`. `main` (`f271144`) has just the design
document. The DexaFix-only features below are on `main`, unless the row says "branch".

## Supported models

The firmware and the bridge are YOW's. DexaFix implements the server side for the same seven models.

| Model | YOW firmware | DexaFix server side | Status | Limits |
| --- | --- | --- | --- | --- |
| WBS13 Body Smart | v103 | Login, roster, readings, impedance | Done | Simulated only |
| WBS06 Body | v127 | Same, plus replayed Withings replies | Done | Needs a copy from Withings first |
| WBS05 Body+ | v100 | Local roster | Done | Simulated only |
| WBS05S Body+ | v100 | Local roster | Done | Simulated only |
| WBS04 Body Cardio | v101 | Roster, screens | Done | Needs a copy from Withings first |
| WBS03 (WS-30) | v102 | MD5 login, plain HTTP | Done | Classic Bluetooth, plain HTTP |
| WBS02 (WS-50) | v1023 | MD5 login, screens | Done | Roster only after a copy |

Enrolment accepts the firmware versions listed in [Scales that run YOW firmware](../admin/12-yow-scales.md).

## Scale API

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| `/once`, `/session`, `/measure`, `/v2/*`, `/cgi-bin/*` | Yes | `pkg/withings/proto`, `backend`, `gateway` | Done |
| SHA-256 and MD5 logins | Yes | Same package | Done |
| Separate scale-only listener, host check | Yes | `dexafix serve yow`, or flags on `serve` | Done |
| Built-in HTTPS for the scale | Optional, or a proxy | ECDSA P-256 listener, `tls-check` | Partial: not tried against the patched TLS |
| Resends and queued readings stored once | Yes | Yes | Done |
| Roster, recognition weight | Yes | Sent at every login, not once per change | Done |
| Screens per person (WBS04, WS-50) | Yes | Slot editor | Done |
| Body type per person (WBS04, WBS05, WBS05S) | Yes, one per person | One per person and scale, in the slot editor | Done; DexaFix does not preset "athlete" from a copied roster. The backup import sets it |
| Setup settings `imt`, `f`, `g` | Yes | Same | Done; a capture made before DexaFix kept them sends none (**Recapture settings**) |
| Webhooks, OpenID Connect sign-in, accounts, units (added upstream) | Yes | Not taken from YOW; DexaFix has its own accounts, sign-in and units (below) | Not adopted |
| Time zone and clock changes | Yes | Yes | Done |
| Weather, screen, summary replies | Minimal or replayed | Same | Done: no live forecast in either |
| Battery level | Shown | Stored and shown | Done |
| Firmware updates offered to the scale | Never | Never | Done |
| Copy settings and people from Withings | In the server | `yow-capture` worker | Done: feature mask is not compared |
| Failed-login limits | Yes | Per scale and address, and per scale | Done |

## Dashboard, readings and users

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| Latest readings for each person on one page | Dashboard | Each user sees their own estimates | Not planned: body data is private per account |
| All weight and body metrics, heart rate, raw groups | Yes | Scale readings and measurements | Done |
| Impedance and phase (WBS13) | Kept raw | Stored by name | Done: not used in any calculation |
| Weigh-in without a clear owner | Unassigned list | Claim, "Not me", owner assigns | Done |
| Move a reading already given to someone | No | Owner moves it; can move back | DexaFix only (branch) |
| Delete an unassigned weigh-in | Yes | Owners delete one; else it expires (30 days by default) | Done (branch) |
| Name a new person from a reading; their backlog follows | Yes | No | Not planned: people are accounts; invite them |
| Person without a login (child, guest) | Yes, local profiles | Guest and child profiles per household, age 1 and up | Done (branch) |
| Put people on a scale, short names, slots | Yes | Admin and owner pages | Done |
| Invitations and consent | No (one admin) | Per household | DexaFix only (branch) |
| Scale owners | No | Household owners | DexaFix only (branch) |
| Households shared over several scales | One household per server | Yes | Done |
| Several households on one server | No | Yes | DexaFix only (branch) |
| Weight and height units (kg, lb, stone, ft/in) | Yes | Per user, for what is read and typed on the pages; stored values and the API stay in kg and cm | Done (branch; [units plan](19-languages-and-units-plan.md)) |
| Interface languages | English, German | English | Planned: [languages and units plan](19-languages-and-units-plan.md), a proposal |

## APIs, sync and backups

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| Readings API | `/api/users/...`, shared password | `/api/v1`, per-user tokens | Done: different shape; YOW clients need changes |
| YOW's reader API paths | Yes | No | Not planned: `/api/v1` covers it (section 1) |
| Add readings by API | No | Yes | DexaFix only |
| Apple Health sync and iOS Shortcut | Yes, weight only | No | Not planned: left out of scope (section 1) |
| Download your data as JSON | Household export | Per user: profile and data | Done |
| Restore from that file (merge or replace) | Yes | No import of the per-user download | Partial: admins use database backups or `db copy` |
| Move a YOW server's history to DexaFix | Not applicable | A household owner imports a backup into members and profiles, with each person's body type | Done (branch) |
| Sync receipts and requeue | Yes | No | Not planned: belongs to Apple Health sync |

## Bridge and firmware

The bridge is YOW's program. "Done" here means DexaFix's side of it.

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| Pairing by invitation, WebSocket broker | Yes | Yes, across api instances | Partial: never run with the real bridge |
| Bridge on macOS, Linux, Windows (BLE) | Yes | Unchanged YOW bridge | Partial: unproven with DexaFix |
| Guided setup: scan, probe, server, Wi-Fi, clock | Firmware Bridge page | Admin, Scale setup (own wizard) | Partial: tried with a simulated bridge only |
| Generate and flash firmware | Yes | Yes, with `FLASH` and password | Partial: never flashed anything |
| Flash your own or an unknown image | Yes | Yes, `FLASH UNKNOWN`, admin | Partial: simulated only |
| Add the scale from the bridge | Yes | Yes; secret stays off the browser | Done |
| Add the scale from a saved record | Yes | Paste record, admin | Done |
| Download the generated image | Yes | Firmware page, administrators, with the store on | Partial: simulated only |
| Reveal the secret, export the device record | Yes | No page for it | Partial: protocol knows the command, wizard does not |
| Owners set up their own scale | Not applicable | Household owners | Partial: simulated only |
| One bridge per owner and household, several at once | One bridge | One per owner or administrator and household | DexaFix only (branch) |
| Keep firmware on the server, send it to a bridge | No | Optional firmware store | DexaFix only (branch); simulated only |
| Look up Withings' firmware for an unknown scale | Yes | Firmware page, administrators | Partial: not tried against Withings |
| Build or patch firmware | Python recipes | The bridge, or the `yow-patch` worker from a stored stock image | Partial: same bytes as YOW's in CI, never flashed |
| UART recovery and capture tools | `tools/` | None | Not planned: use YOW's |

## Sign-in, security and deployment

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| Accounts | One admin password, one sync password | A login per person, admin role | DexaFix only |
| Passkeys, two-step codes, OpenID Connect sign-in | No | Yes | DexaFix only |
| Password reset by mail, sign-up control | No | Yes | DexaFix only |
| Personal access tokens | No | Yes | DexaFix only |
| Audit log | Scale diagnostics | Security events per user | DexaFix only |
| Encryption of body data at rest | Not in the app | Yes | DexaFix only |
| Two-step code for risky scale actions (accounts with two-step verification) | Typed `FLASH` only | Yes | DexaFix only |
| Docker | One container, own proxy | Compose: web, api, body, workers, PostgreSQL; `yow` profile | Done: scale part is branch only |
| Local run with SQLite | Node and Caddy | One binary | Done |
| Free hosting on Cloudflare (Worker, D1) | Yes | No | Not planned: DexaFix is a Go server |
| PostgreSQL, separate processes, mutual TLS | No | Yes | DexaFix only |

## What else DexaFix has that YOW lacks

All of these are on `main` and are DexaFix only. They apply to YOW scale readings too: the source `yow` is
treated like `withings` (this last part is on the branch).

| Feature | Notes |
| --- | --- |
| DEXA scans and DEXA-corrected estimates | Kalman smoother, uncertainty, charts |
| Manual scale readings | With conditions such as fasted |
| Withings cloud import | History and new readings |
| Strength Level sync | Optional, per user |
| Blood pressure, temperature, ECG and other measurements | From Withings imports |
| Withings model page | Admin only; how Withings computes its numbers |
| In-app documentation and admin settings pages | No restart needed |

## Gaps in both directions

- **YOW has, DexaFix lacks:** proof on real hardware, Apple Health sync, German, restore from an export,
  Cloudflare hosting, secret reveal and export, and what the [upstream review](#upstream-review-of-2026-12-23) lists as new.
- **DexaFix has, YOW lacks:** DEXA correction, per-person privacy, passkeys and two-step codes, households,
  moving readings, encrypted storage, more data sources.

## Gaps worth closing, by value

1. **Test on real hardware with YOW's bridge**: one WBS13 or WBS06, from pairing to a weigh-in over HTTPS.
   Without this, nothing above is proven.
2. **The bugfixes in the upstream review below.**
3. **Apple Health sync**: often the reason to use YOW. It reverses a scope decision, so decide it first.

## Upstream review of 2026-12-23

Read: all commits from the pinned `d5dcefd` to `main` at
[`ae2e533`](https://github.com/TomAnthony/YourOwnWeigh/commit/ae2e533867b6bdecddf050fd435c175dee791e78)
(releases v0.6.0, v0.6.1 and what follows them), the open pull requests, and recently closed or active
issues. This was read, not run. "Ours" line numbers are those of commit `54033ee`.

Moving the pin to `ae2e533`, the setup settings `imt`, `f` and `g`, and the body type (`fm`;
[#82](https://github.com/TomAnthony/YourOwnWeigh/issues/82),
[PR 94](https://github.com/TomAnthony/YourOwnWeigh/pull/94),
[PR 70](https://github.com/TomAnthony/YourOwnWeigh/pull/70)) are done on this branch.

### Bugfixes to apply

By severity.

| # | Problem | Where ours is | State |
| --- | --- | --- | --- |
| 1 | A factory-reset Body+, or one never set up with Withings, uploads **weight only** and shows "X" for body fat, because the session reply lacks `imt`, `f` and `g` ([#82](https://github.com/TomAnthony/YourOwnWeigh/issues/82), [PR 85](https://github.com/TomAnthony/YourOwnWeigh/pull/85)). Upstream sends them to WBS04, WBS05 and WBS05S | `pkg/withings/proto/reply.go` (`SessionReply`: `ind` has `stp`, `fm`, `ws`, `tmp`, `w`); `pkg/withings/capturecheck/check.go` and `pkg/withings/backend/captured.go` drop the three from a capture | Done (branch); a capture made before needs **Recapture settings** |
| 2 | The scale's weight trend is out of date or missing: the summary is never built from our own readings. A WBS06 gets the captured reply for ever, the roster models and the WBS04 an empty list ([#68](https://github.com/TomAnthony/YourOwnWeigh/issues/68), [#69](https://github.com/TomAnthony/YourOwnWeigh/issues/69)). Affects the scale's screen only, not stored data | `pkg/withings/proto/reply.go:264` (`SummaryReply`) | Open upstream too: the fix was invited, no pull request yet |

Not a bug, but something the importer has to cope with: backups made by the next
YOW release have readings with `attribution` `import`, users with `body_type`, and accounts, password
hashes and the OpenID Connect client secret **in plain text** under `accessSettings`
([backup contract](https://github.com/TomAnthony/YourOwnWeigh/blob/main/contracts/backup/v1/README.md)).
The importer accepts the first two (a person's body type goes to their slots) and neither keeps nor logs
`accessSettings`.

### Features to consider

| Feature | Upstream | DexaFix today | Note |
| --- | --- | --- | --- |
| Screen choice on the Body+ (WBS05), a warning when no body composition screen is left (the scale then measures weight only), no choice for people without body composition | [PR 81](https://github.com/TomAnthony/YourOwnWeigh/pull/81), open, tested on two scales | Choice on WBS04 and WS-50 only | Take over once merged. The warning may also apply to the WBS04 (unconfirmed) |
| Import of a person's Withings "Download my data" ZIP | [PR 75](https://github.com/TomAnthony/YourOwnWeigh/pull/75) | Cloud import only | Useful without API access. Its CSV mapping is MIT, from a third project |
| Scales in the API: battery, firmware, last sync | [PR 95](https://github.com/TomAnthony/YourOwnWeigh/pull/95), [PR 96](https://github.com/TomAnthony/YourOwnWeigh/pull/96) | `/api/v1` has no devices route | Small. Helps Home Assistant |
| Webhook on a new or assigned reading, without values | [PR 62](https://github.com/TomAnthony/YourOwnWeigh/pull/62) | None | Would be a worker job: the backend makes no outgoing connection |
| Administrator role from a sign-in provider group | [PR 76](https://github.com/TomAnthony/YourOwnWeigh/pull/76) | OpenID Connect without groups | Its other parts (accounts, scoped view, API tokens) we have |
| More body metrics to Apple Health, sending again | [PR 80](https://github.com/TomAnthony/YourOwnWeigh/pull/80), [#97](https://github.com/TomAnthony/YourOwnWeigh/issues/97) | No Apple Health sync | Only with the Apple Health decision |
| Trend summary from our readings, live weather, custom screens | [#69](https://github.com/TomAnthony/YourOwnWeigh/issues/69), [#52](https://github.com/TomAnthony/YourOwnWeigh/issues/52), [#53](https://github.com/TomAnthony/YourOwnWeigh/issues/53) | Empty or replayed replies | Ideas upstream, no code yet |
| Check of the scale's choice of person against large weight jumps | [#67](https://github.com/TomAnthony/YourOwnWeigh/issues/67) | We trust the scale's single candidate | Idea upstream |

### Pull requests to watch

| Pull request | What | What it would need here |
| --- | --- | --- |
| [92](https://github.com/TomAnthony/YourOwnWeigh/pull/92) (draft) | WS-50 firmware v1024 uploads the scale's own body fat, fat mass and fat-free mass. Replaces PR 70. Not tried on a scale | Add 1024 to the pins and profile (`pkg/yow/profile/firmware.go` has 1023), or enrolment and flashing of 1024 are not possible. Check the three types are stored |
| [81](https://github.com/TomAnthony/YourOwnWeigh/pull/81) | Body+ screens, see above | Model screens and the slot editor |
| [80](https://github.com/TomAnthony/YourOwnWeigh/pull/80) | Apple Health metrics | Nothing, unless we add the sync. Changes the backup (receipts per metric) |
| [70](https://github.com/TomAnthony/YourOwnWeigh/pull/70) | WS-50 body composition on the server | Not taken: to be closed for PR 92 |
| [31](https://github.com/TomAnthony/YourOwnWeigh/pull/31) (draft) | WS-30 backup Wi-Fi: firmware and new bridge commands | New commands in the copied contract and the setup wizard. Unlikely to merge soon |
| [30](https://github.com/TomAnthony/YourOwnWeigh/pull/30) | WS-30 over Bluetooth Classic on Windows | Our DexaFix bridge has its own Windows Classic backend (our design, not read from this PR, not tried on hardware); the server is unchanged |

### Looked at, nothing to do

- Accounts and OpenID Connect ([PR 74](https://github.com/TomAnthony/YourOwnWeigh/pull/74),
  [PR 76](https://github.com/TomAnthony/YourOwnWeigh/pull/76)): DexaFix has its own.
- [PR 93](https://github.com/TomAnthony/YourOwnWeigh/pull/93) (redirects on Cloudflare): our
  `yow-capture` worker already refuses redirects.
- [PR 89](https://github.com/TomAnthony/YourOwnWeigh/pull/89) and
  [#86](https://github.com/TomAnthony/YourOwnWeigh/issues/86) (which profile field is wrong), [PR 79](https://github.com/TomAnthony/YourOwnWeigh/pull/79)
  (Shortcut date), release automation and documentation changes.
- [#87](https://github.com/TomAnthony/YourOwnWeigh/issues/87) (a Safari date field): browser behaviour, not
  tried here.
- [#91](https://github.com/TomAnthony/YourOwnWeigh/issues/91) (other Withings devices: declined upstream; we
  have [our own plan](21-more-withings-devices-plan.md)), [#39](https://github.com/TomAnthony/YourOwnWeigh/issues/39)
  and [#41](https://github.com/TomAnthony/YourOwnWeigh/issues/41) (newer scales).
- The bridge changed its version number only; `contracts/bridge/v1`, the setup page's `firmware.js`,
  `screens.ts` and the wire protocol file did not change.
