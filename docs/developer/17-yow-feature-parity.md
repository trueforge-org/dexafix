# Feature parity: DexaFix and YourOwnWeigh

Dated 2026-12-22. It compares DexaFix at commit `5bcd963` (branch `feat/yow`) with
[YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) at commit `d5dcefd41ac1fcf63e9e7e0b050c78b488f330a5`.

> **Nothing here has been tried with a real scale or Bluetooth hardware, and YOW's real Python bridge has
> never been run against DexaFix.** The scale protocol and the bridge flow were built from YOW's code and
> are tested with our own simulators. "Done" means "implemented here", not "proven compatible".

Only committed code counts. Households, the firmware store and a bridge per owner were being built when
this was written, so they are listed as planned.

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
| Delete an unassigned weigh-in | Yes | Only expiry (30 days by default) | Partial: no delete button |
| Name a new person from a reading; their backlog follows | Yes | No | Not planned: people are accounts; invite them |
| Person without a login (child, guest) | Yes, local profiles | Needs an account (password optional for API-made ones) | Partial: no login-free profile |
| Put people on a scale, short names, slots | Yes | Admin and owner pages | Done |
| Invitations and consent | No (one admin) | Per scale | DexaFix only (branch) |
| Scale owners | No | Per scale | DexaFix only (branch) |
| Households shared over several scales | One household per server | Not built | Planned: section 24 |
| Several households on one server | No | Not built | Planned: section 24 |
| Weight units kg, lb, stone | Yes | kg only | Not planned: not in the design |
| Interface languages | English, German | English | Not planned: not in the design |

## APIs, sync and backups

| Feature | YOW | DexaFix | Status |
| --- | --- | --- | --- |
| Readings API | `/api/users/...`, shared password | `/api/v1`, per-user tokens | Done: different shape; YOW clients need changes |
| YOW's reader API paths | Yes | No | Not planned: `/api/v1` covers it (section 1) |
| Add readings by API | No | Yes | DexaFix only |
| Apple Health sync and iOS Shortcut | Yes, weight only | No | Not planned: left out of scope (section 1) |
| Download your data as JSON | Household export | Per user: profile and data | Done |
| Restore from that file (merge or replace) | Yes | No import | Partial: admins use database backups or `db copy` |
| Move a YOW server's history to DexaFix | Not applicable | No importer | Partial: only by scripting `/api/v1` |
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
| Download the generated image | Yes | No | Planned: firmware store, section 24.7 |
| Reveal the secret, export the device record | Yes | No page for it | Partial: protocol knows the command, wizard does not |
| Owners set up their own scale | Not applicable | Admin only | Planned: sections 24.3, 24.4 |
| One bridge per owner, several at once | One bridge | One bridge | Planned: section 24.4 |
| Keep firmware on the server, send it to a bridge | No | No | Planned: section 24.7 (DexaFix only) |
| Look up Withings' firmware for an unknown scale | Yes | No | Planned: section 24.7, admin only |
| Build or patch firmware | Python recipes | Uses the bridge | Not planned: the server does not patch images |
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
| Password again for risky scale actions | Typed `FLASH` only | Yes | DexaFix only (branch) |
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

- **YOW has, DexaFix lacks:** proof on real hardware, Apple Health sync, login-free profiles, lb and stone,
  German, restore from an export, Cloudflare hosting, firmware download, secret reveal and export.
- **DexaFix has, YOW lacks:** DEXA correction, per-person accounts and privacy, strong sign-in, moving
  readings, encrypted storage, more data sources.

## Gaps worth closing, by value

1. **Test on real hardware with YOW's bridge**: one WBS13 or WBS06, from pairing to a weigh-in over HTTPS.
   Without this, nothing above is proven. Run the real bridge with `--simulate` first.
2. **Households and a bridge per owner** (planned): a family can then set up without the administrator.
3. **Delete button for unassigned weigh-ins**: small, and guests otherwise linger until they expire.
4. **An importer for a YOW export**: people who already run YOW keep their history.
5. **Firmware store with download** (planned): a kept copy of the stock image helps if something goes wrong.
6. **Pounds and stone**: needed for many scale owners.
7. **Apple Health sync**: often the reason to use YOW. It reverses a scope decision, so decide it first.
