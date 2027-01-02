# UI structure plan

**Status: in progress.** It describes how the
web pages are reorganised so that DexaFix reads as a health app with an
accurate body-composition core. The [user guide](../user/01-using-the-app.md)
describes the pages as they are today.

## Problems today

- The start page is "Estimates". A user's blood pressure, ECG or temperature is
  not visible until they go looking for it.
- The top tabs mix levels. "DEXA scans" and "Scale" are data entry forms,
  "Heart" and "General" are results, and "Estimates" is the result of the first
  two.
- Data gets in through five places: the DEXA tab, the Scale tab, the buttons
  above the estimates table, the Withings card in Settings and the YOW scale
  pages.
- Settings is one long column: profile, estimate options, password, two-step,
  passkeys, tokens, linked accounts, Withings, Strength Level, export, activity.
  The only link to shared scales sits at its top.
- Admin is also one long page (status, users, audit log, network, YOW,
  analytics, e-mail, TLS, sign-in rules, providers, Withings). Workers, Scales,
  Scale setup and the Withings model are reached from different places.
- The user menu holds Settings, Scales, Withings details and three admin links
  in one flat list.
- "General" says nothing, and "Other" appears or disappears with a Withings
  switch.
- Households are about to add four more pages with no natural place to go.

## What "health suite" can rest on

| Area | Data that exists today | Comes from |
| --- | --- | --- |
| Body composition | weight, fat, fat-free, lean, bone, BMI, FMI, FFMI, DEXA regions | scale readings, DEXA scans |
| Heart and circulation | blood pressure, pulse, daily and sleep heart rate, continuous heart rate, ECG, pulse wave velocity, vascular age, SpO2, VO2 max | Withings |
| Wellbeing | body and skin temperature, breathing rate in sleep, nerve health | Withings |
| Other | blood glucose, urine values and whatever has no section | Withings, only with details on |

DexaFix does not import steps, workouts, sleep duration or lifts. Strength Level
is **send only**: DexaFix writes weight and body fat to it. The plan shows no
empty areas for data that does not exist.

## New structure

### Navigation tree

```text
Home                       /u/{id}
Body                       /u/{id}/estimates
  Daily estimates          /u/{id}/estimates
  DEXA scans               /u/{id}/dexa
  Scale readings           /u/{id}/scale
Health                     /u/{id}/heart
  Heart                    /u/{id}/heart
  Sleep                    /u/{id}/sleep
  Wellbeing                /u/{id}/wellbeing
  Other measurements       /u/{id}/other          (Withings details on)
Add data                   /u/{id}/add
  Overview and connections
  DEXA scan                /u/{id}/add/dexa
  Scale reading            /u/{id}/add/reading
[Avatar menu]
  Notifications            /u/{id}#attention
  Settings                 /u/{id}/settings
  Households               /u/{id}/households
  My scales                /u/{id}/scales
  Admin                    /admin                 (administrators)
  Sign out
Docs
```

The areas and their sub-tabs are one table in the frontend, which draws the top
bar, the phone bar and the sub-tabs.

### Room for later data

The top level does not grow when a new kind of data arrives.

| Later data | Place |
| --- | --- |
| Sleep stages and duration, sleep apnea | Health, Sleep |
| Stethoscope recordings | Health, Heart, next to the ECG recordings |
| Basal metabolic rate, energy expenditure | Body, a new "Energy" sub-tab |

"Energy" is not built until there is something to show. Sleep exists from the
start, with the sleep heart rate and the breathing rate in sleep that are
imported today.

### Desktop

```text
+------------------------------------------------------------------------------+
| DexaFix   Home  Body  Health  [+ Add data]          Docs   (K) Kim (1) v     |
+------------------------------------------------------------------------------+
|           Heart | Sleep | Wellbeing                <- sub-tabs of the area   |
+------------------------------------------------------------------------------+
```

The number on the avatar counts things waiting for the user (invitations,
weigh-ins to claim, unread notices).

### Phone

```text
+--------------------------------------+
| DexaFix                  Docs  (K) v |
+--------------------------------------+
| Heart | Sleep | Wellbeing            |   sub-tabs, scroll sideways
|                                      |
|            page content              |
|                                      |
+--------------------------------------+
| Home     Body     Health     + Add   |   fixed bottom bar
+--------------------------------------+
```

Settings and Admin use a side list on desktop. On a phone the list is its own
screen and each entry opens a page with a "Back to Settings" link.

## Where every page goes

Existing addresses are kept unless the table says otherwise. All `POST` routes
keep their addresses, so forms, the internal API and most tests do not move.
"Moved" rows answer the old `GET` with `301`, keeping the query string (flash
messages travel in it), in the way `movedPages` already does.

### User pages

| Today | New place | Address |
| --- | --- | --- |
| `/` (visitor) | unchanged | unchanged |
| `/u/{id}` (redirects to estimates) | **Home** | same, now renders a page |
| `/u/{id}/estimates` | Body, Daily estimates | same |
| estimates columns, graphs, uncertainty | same page | same |
| `/u/{id}/dexa` (form and list) | list under Body; form under Add data | list same; form `/u/{id}/add/dexa` |
| `/u/{id}/scale` (form and list) | list under Body; form under Add data | list same; form `/u/{id}/add/reading` |
| `/u/{id}/heart`, `/heart/ecg/{item}` | Health, Heart | same |
| heart rate in sleep (on Heart), breathing rate in sleep (on General) | Health, Sleep | `/u/{id}/sleep` |
| `/u/{id}/general` | Health, Wellbeing | moved to `/u/{id}/wellbeing` |
| `/u/{id}/blood-pressure` (redirect) | Heart | unchanged |
| `/u/{id}/temperature` (redirect) | Wellbeing | points at `/wellbeing` |
| `/u/{id}/other` | Health sub-tab | same |
| `/u/{id}/withings-details` | linked from the Withings card on Add data | same |
| Import and disconnect buttons above the table | Add data; "Import now" stays on Body | same `POST` |
| Re-import day and send day buttons | stay in the daily table | same |
| `/u/{id}/integrations/...`, `/integrations/{provider}/callback` | land on Add data | same |
| `/u/{id}/scales`, `/scales/{scale}` | My scales | same |
| `/u/{id}/export/profile`, `/export/data` | Settings, Your data | same |
| `/login/2fa`, `/password/*`, `/terms`, `/privacy`, `/status`, `/docs` | unchanged | unchanged |

### Settings

| Card today | New page |
| --- | --- |
| Profile | `/u/{id}/settings` (the default page) |
| Athlete mode, method accuracy | `/u/{id}/settings/body` |
| Password, two-step, passkeys, linked accounts, tokens, activity | `/u/{id}/settings/security` |
| Withings, Strength Level (including details and sync) | `/u/{id}/add` |
| Your data (export) | `/u/{id}/settings/data` |

A `#fragment` is never sent to the server, so `/settings#withings` cannot be
redirected. Keep stub cards with the ids `withings`, `strengthlevel`,
`password`, `passkeys` and `tokens` at the foot of the default settings page,
each with one link to the new place. Remove them a release later.

Redirects made by the server must move too: the flash after linking a provider
or adding a passkey (`settingsPath` in the backend) goes to
`/settings/security`, the Withings and Strength Level handlers go to `/add`, and
the "add your e-mail" step stays on `/settings`.

### Admin

| Today | New page |
| --- | --- |
| `/admin`: server status figures | `/admin` (overview) |
| `/admin`: users, add user, reset link | `/admin/users` |
| `/admin`: sign-in rules, providers (`?edit=` moves here) | `/admin/sign-in` |
| `/admin`: network and retention, TLS, e-mail | `/admin/server` |
| `/admin`: Withings application, YOW settings | `/admin/integrations` |
| `/admin`: analytics and ads | `/admin/site` |
| `/admin`: audit log | `/admin/audit` |
| `/admin/workers` | same, in the side list |
| `/admin/status` | same, in the side list |
| `/admin/scales`, `/admin/scales/setup` | same, under "Scales" |
| `/admin/households`, `/admin/firmware` (new) | under "Scales" |
| `/admin/withings-model` | same, its own side-list entry |
| `/admin/withings-versions` (hidden) | stays hidden |
| `/admin/verify` | unchanged |

Everything stays below `/admin`.

## Wireframes

### Home

```text
Good to see you, Kim                                      Today 22 Dec 2026

Needs attention
  ! 2 weigh-ins to claim                                        [ Review ]
  ! Withings imports are paused                                 [ Fix ]

Body composition                                             Open Body ->
  +------------+ +------------+ +------------+ +------------+
  | Weight     | | Body fat   | | Fat mass   | | Fat-free   |
  | 81.4 kg    | | 18.2 %     | | 14.8 kg    | | 66.6 kg    |
  | v 0.8 /30d | | v 0.5 /30d | | v 0.6 /30d | | ^ 0.1 /30d |
  +------------+ +------------+ +------------+ +------------+
  [ the chosen estimate chart, 90 days ]

Heart                Open ->   Sleep               Open ->   Wellbeing     Open ->
  Blood pressure 121/78         Breathing 14   today          Temperature 36.6 C
  Resting pulse    58 bpm       Heart rate 58  today            3 days ago
  Last ECG: sinus rhythm
```

Rules:

- A card appears only when its area has data. Old values show their age.
- No advice, no colour judgement and no "normal range". DexaFix shows numbers;
  it is not a medical device.
- "Resting pulse" uses the sleep minimum. If there is none, label it "Pulse".
- One source per card header. The estimate chart keeps the user's saved choice.

### Home for a new user

```text
Welcome, Kim

Three steps to your first corrected estimate
  [ ] 1. Enter your height                 [ Open profile ]
  [ ] 2. Add scale readings                [ Connect Withings ] [ Type one in ]
  [ ] 3. Add a DEXA scan                   [ Add scan ]

No DEXA scan yet? Your scale readings are shown and averaged, but not corrected.
Heart and temperature appear here after a Withings import.      How it works ->
```

A step gets a tick when done, and the list goes away when all three are. If the
server has no Withings application, step 2 offers typing only (an administrator
also sees a link to set it up). Someone with invitations sees "Needs attention"
above the steps.

### Add data

```text
Add data                        Overview | DEXA scan | Scale reading

By hand
  +---------------------------+  +---------------------------+
  | DEXA scan                 |  | Scale reading             |
  | Last: 3 Oct      [ Add ]  |  | Last: today      [ Add ]  |
  +---------------------------+  +---------------------------+

Connections
  Withings        (Connected)        brings data in
    [ Import last 2 days ] [ Sync all history ]     Daily sync: on
    Reconnect - Raw details - Disconnect
  Strength Level  (Login saved)      sends weight and body fat out
    Login, automatic send, sync of many days

Scales that send by themselves
  Bathroom scale (household Home), last seen today    [ My scales ]

Scripts
  Use the JSON API with an access token              [ Access tokens ]
```

The two forms are today's forms, unchanged. After saving, the user lands on the
list under Body with a "Saved" message. A failed save re-renders the form.
Admins must still enable Strength Level and the Withings extras; a card the user
may not use is not shown.

### Settings wireframe

```text
Settings

+--------------------+  Profile
| > Profile          |    Username  First name  Last name
|   Body and method  |    E-mail    Time zone
|   Security         |    Height    Birth date  Sex
|   Your data        |                                   [ Save profile ]
|                    |
|   Households  ->   |
+--------------------+
```

Security orders its cards: password, two-step, passkeys, linked accounts, access
tokens, recent activity.

### Household

The addresses and rights are those of
[section 24 of the YOW design](12-yow-design.md); only the layout is added here.

```text
Households                                              [ New household ]
  Invitation: "Gym" by Sam, with the consent text     [ Decline ] [ Accept ]
  Home        owner     3 members, 1 scale                        Open ->

Home                                        Members | Scales | Settings
  Members            Role      State
    Kim (you)        owner     active
    Alex             member    invited          [ Withdraw ]
    [ Invite by user name or e-mail ]
  Scales
    Bathroom         last seen today            [ Open ]
    [ Add a scale ]  -> setup wizard            (owners)
```

"Members", "Scales" and "Settings" are anchors on one page
(`/u/{id}/households/{hid}`). "My scales" stays about the person's own readings:
weigh-ins to claim, readings moved to them, notices. With one household, the
menu entry opens it directly.

### Admin wireframe

```text
Admin

+--------------------+  Overview
| > Overview         |    Version  Database  Encryption  Users
|   Users            |    Needs attention: key rotation due
|   Sign-in          |
|   Server           |
|   Integrations     |
|   Site             |
|   Workers          |
|   Scales           |
|     Households     |
|     Firmware       |
|     Setup wizard   |
|   Withings model   |
|   Audit log        |
|   Status           |
+--------------------+
```

The user table gets one row per user with a "Manage" disclosure (`<details>`)
holding today's permission buttons, so the table fits on a phone.

The Withings model keeps its own entry and page. It is not placed with Body,
DEXA or calibration: they are different features and must stay apart.

## Naming

| Now | Proposed | Why |
| --- | --- | --- |
| Estimates (tab) | Body, with "Daily estimates" below | the area is body composition; "estimate" stays for the numbers |
| (none) | Home | the overview |
| Scale (tab) | Scale readings | "Scale" also means the device |
| General | Wellbeing | says what kind of thing it is |
| (none) | Health | groups Heart, Sleep and Wellbeing, so the bar does not fill up |
| (none) | Sleep | sleep data has a place of its own |
| Heart | Heart | clear already |
| Settings, "Estimates" card | Body and method | it configures the estimates |
| Scales (menu) | My scales | personal, unlike Admin, Scales |
| Import | Add data | covers typing, connecting and sending scales |

The product name and tagline stay. The landing page can add "and keeps your
heart and temperature data next to it". It now says it imports "your lifts from
Strength Level", which is not true and should be corrected in any case.

## Accessibility and phone width

- One `<h1>` per page. Each navigation is a `<nav>` with its own `aria-label`
  ("Main", "Body", "Health", "Settings"), with `aria-current="page"` on the current entry.
- Add a "Skip to content" link as the first focusable element.
- Sub-tabs are ordinary links, not ARIA tabs.
- Menus stay `<details>`, so they work without JavaScript.
- The attention badge has text for screen readers ("2 items need attention").
- State is never colour alone: "Connected", "Paused", arrows with a sign.
- Bottom bar: CSS only, text labels (icons are optional and `aria-hidden`), at
  least 44 px high, with bottom padding on `main` and footer so nothing is
  hidden.
- Test at 360 px: no sideways page scroll; wide tables scroll inside `.scroll`,
  which gets `tabindex="0"` and a label.

## Constraints

- CSP: `script-src 'self'`, no inline scripts, handlers or `<style>` blocks, no
  CDN. Everything here is HTML, `app.css` and the htmx already used.
- The frontend has no database and decides nothing. Hiding a menu entry is
  convenience; the backend keeps enforcing owner, member, admin and step-up.
- Keep today's `404` for `/other` without details and for admin pages seen by a
  non-administrator. Keep user-visible error strings and status codes.
- Keep every `{{help}}` and `{{docsURL}}` id. New ids: `home-page`, `add-data`.
  `TestTemplateDocLinksResolve` checks them; run `go generate ./pkg/frontend`.
- Optional analytics stays on signed-out pages only. No new page sets `Track`.
- The sponsor note moves from the estimates page to Home.
- The YOW panel socket keeps its fixed path, which skips the request limits.

## Phases

Each phase can be released alone. Line up every phase with the split test run,
and update [the user guide](../user/01-using-the-app.md) and admin pages with
it.

| # | Phase | Files mainly touched | Tests affected |
| --- | --- | --- | --- |
| 1 | Navigation: new top bar, bottom bar, sub-tab and side-list partials, menu renames, skip link | `base.html`, `app.css`, `server.go` (`pageData`) | page text checks in `pkg/frontend` and `pkg/backend/main/web_test.go` |
| 2 | Settings split, stubs for old anchors | `settings.html`, `handlers_settings.go`, `handlers_security.go`, backend `consts.go`, passkey and sign-in step redirects | settings, passkey, two-factor, OIDC, birth date, sex, username tests |
| 3 | Add data: forms move, connections move from Settings, import redirects | new `add.html`, `dexa.html`, `scale.html`, `estimates.html`, `handlers_measure.go`, `handlers_import.go`, Strength Level and Withings handlers | measure page, Strength Level status, Withings details tests |
| 4 | Home | new `home.html`, `handlers_home.go`, `overview.go`; maybe one `GET /pages/home` endpoint | new tests: empty, partial, full; `/u/{id}` redirect expectations |
| 5 | Wellbeing rename and redirects, Sleep page | `handlers_measurements.go`, `general.html`, `sleep.html` | measurement page tests |
| 6 | Admin split | `admin.html`, `handlers_admin.go` and the other admin handlers (redirect targets) | admin, step-up, server settings, TLS, analytics, key notice tests |

Phase 4 can start with the calls that exist (overview, measurement points,
device page). Add a single backend endpoint only if Home is slow; it must return
the signed-in user's own data only.

Phases 2, 3 and 6 need no new internal API: a handler fetches the same page data
as today and a smaller template shows part of it.

### Households, which are being built now

1. Build `/u/{id}/households`, `/{hid}`, `/{hid}/setup`, `/admin/households` and
   `/admin/firmware` straight into this design. Their addresses already fit.
2. Do the side-list and sub-tab partials of phase 1 first, or as part of the
   household work, so the new pages are not laid out twice.
3. Add the "Households" menu entry with them. Do not put household controls on
   Settings; a link is enough.
4. Remove members and invitations from the scale pages as section 24.9 says, and
   keep the `/u/{id}/scales` addresses.
5. Do not split the Admin page in the same change as households. Add the two new
   admin links where Scales is linked today; phase 6 moves them to the side
   list.
6. The wizard template is shared by admins and owners; change its layout once.

## Simpler households, devices and Admin (2026-12-30)

**Status: implemented** (tested with simulators only; no real scale, mat or Bluetooth).

The second round, for the three parts that grew the most. It replaces the
"Household" and "Admin" layouts above where they differ. Permissions, defaults,
`POST` addresses, the internal API and the store do not change.

#### 1. Households (`/u/{id}/households/{hid}`)

| Page | Address | Contents |
| --- | --- | --- |
| Overview | same as today | weigh-ins to assign, problems (failed capture, person with missing profile data), short lists of devices and people, **Add a device** |
| People | `.../people` | one row per person with a folded **Manage** (make/remove owner, remove); invite and withdraw; guest and child profiles |
| Devices | `.../devices` | one row per scale or mat (last seen, battery, state), **Open**; YOW history import |
| Settings | `.../settings` | rename, leave, delete |

- **A page per device.** `/u/{id}/scales/{scale}` becomes the scale's only page: people on it, readings, unassigned, and (moved here) name, time zone, sync, recapture, remove. Mats get `.../sleep/{device}`, drawn by the existing `sleepdevices` template with one device.
- A member who is not an owner sees Overview (with Leave) only; the owner pages answer as the backend does today.
- After a change, go back to the page the form was on. The return page is picked by the server from a fixed list, never from the request (as `householdBack` does); the two-step code page follows the same list.
- The invitation's consent text stays word for word. Pending invitations stay invisible to owners (the neutral reply is a security rule), so "Withdraw" keeps asking for a name.
- Menu: "My scales" becomes "My devices" (same address).

#### 2. Adding a device

- **One entry:** `GET /u/{id}/devices/add`, linked from Add data, My devices, Home's "add scale readings" step and the household.
- **One Add device wizard:** first **What** (scale or Sleep mat) and **Where** (household) on that page, then the household's setup page (`?kind=sleep` for a mat) with the five steps below.
  - owner of one household: it is preselected, **Continue**; of several: choose one
  - none, may create: name it, **Create and continue** (existing create route with a fixed `next=setup` value)
  - none, may not create, or only a member: says who to ask; an open invitation is shown first
- **Wizard, 5 steps**, one visible at a time, with a progress line, Back and Next, and a dialog over the page while the bridge works (first built as a sticky activity bar):

| Step | Person does | Page sends, in today's order |
| --- | --- | --- |
| 1 Bridge | download, copy the invitation | moves on when connected |
| 2 Find | pick scale or mat, Scan, Connect | connect, probe |
| 3 Firmware | Install, type `FLASH`; or continue when it already runs YOW firmware | generate, install, probe again after reconnect |
| 4 Wi-Fi | network and password | set server, then connect Wi-Fi |
| 5 Name | name and time zone (filled in) | set clock (not for a mat), enrol, complete |

- A chained step stops at the first error, says which part failed, and **Try again resumes at that part**. Enrol and install are never re-sent when the outcome is unknown. The Wi-Fi password is taken from the field only when it is sent.
- **Advanced** (folded, per step): Classic models, read configuration, probe, recipe choice, own image, server host and transport (administrators), single-command buttons. Any custom or candidate recipe and any unknown image still shows its warning outside the fold.
- After a reload or the code page, the step is worked out from the bridge's snapshot. If that is not certain (for example whether Wi-Fi was set), it opens the earlier step.
- "Already runs YOW firmware" uses what the bridge reports (check `capabilities` and version in `pkg/yow/bridge/agent` first); when unknown, do not suggest skipping.
- Same page for administrators (household choice in step 1). `/bridge/*` and its messages are untouched.

#### 3. Admin

Side list with headings (`adminSections` in `nav.go` gets a group):

| Group | Entries |
| --- | --- |
| (top) | Overview, which also lists what needs attention (ownerless households, unbound scales, key, TLS) with links |
| People | Users, Households, Sign-in |
| Devices | Scales and mats, Set-up, Firmware, Diagnostics |
| Server | Network (`/admin/server`), E-mail (new `/admin/email`), HTTPS (new `/admin/https`), Integrations, Analytics (`/admin/site`) |
| System | Workers, Withings model, Audit log, Status |

- **Lists with detail pages:** `/admin/users/{id}`, `/admin/households/{hid}`, `/admin/scales/{id}`, `/admin/sleep/{id}`. Handlers pick the item from the list call that exists; unknown is 404.
- User permissions become labelled on/off rows (sign-in, Withings, Strength Level) instead of a stack of buttons; same forms.
- `/admin/scales` lists scales and mats; `/admin/sleep` redirects there with its query. Paired bridges and "Paste an enrolment record" move below, folded.
- Diagnostics joins observations and unsupported calls under one entry with two tabs; addresses stay.
- Long explanations fold behind "More about this" or move to the docs through `{{help}}`; lock-out and security warnings stay visible.
- `/admin/withings-versions` stays hidden. The Withings model stays its own entry.

## Open questions

| # | Question | Recommended answer |
| --- | --- | --- |
| 1 | Should Home replace estimates as the page after sign-in? | Yes. Someone who only wants estimates is one click away. |
| 2 | Rename addresses too (`/body/...`)? | No. Keep them; only `/general` changes. Renaming adds redirects and test churn that users do not see. |
| 3 | "Body" or keep "Estimates" as the tab name? | "Body". |
| 4 | "Add data" or "Import"? | "Add data". Typing a scan is not an import. |
| 5 | May users hide areas they do not use, or order Home cards? | Not at first. Empty areas already hide themselves. |
| 6 | Hide the Heart, Sleep and Wellbeing tabs when there is no data? | No. Stable navigation is easier; the empty page explains how to get data. |
| 7 | Show glucose and urine values to everyone, not only with Withings details on? | Yes, as a later step, as sections under Wellbeing. |
| 8 | Add manual entry for blood pressure and temperature? | Worth it for a health suite, but a separate feature with its own API work. |
| 9 | Import a file (CSV from other scales or apps)? | Later, as another card on Add data. |
| 10 | A new tagline and landing page? | Small text change now; a redesign only once Home exists. |
