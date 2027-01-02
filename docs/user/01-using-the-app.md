# Using the app

## Getting started

DexaFix corrects smart-scale results with DEXA scan results. A smart scale is
convenient but biased. A DEXA scan is accurate but rare. The app uses the
difference between the two on the days you have both, and applies it to the
scale readings in between. You get one estimated value per day.

1. Create the first account. On a new server it becomes the administrator.
   After that, new accounts are closed until an administrator allows sign-ups
   (see [Signing up](02-accounts-and-sign-in.md#registration)).
2. Choose your [units](#units) under Settings if you do not use kg and cm, and
   enter your height (needed for BMI, FMI, LMI, FFMI and the Physique Score).
3. Add one or more [DEXA scans](06-scans-and-readings.md#dexa-page).
4. Add [scale readings](06-scans-and-readings.md#scale-page) by hand, by the
   [JSON API](../developer/02-json-api.md), or by importing them from
   [Withings](04-withings-and-strength-level.md#withings). A DEXA scan only
   calibrates a scale if the scale has a reading on the same day.
5. [Home](#home-page), the page you land on after signing in, ticks off these
   steps. Open **Body** to see the daily table, the chart and the calibrations
   in use.

Stored readings are never changed. Every estimate is calculated from them, so
you can change settings at any time and see the result at once. Small **?**
badges throughout the app link to the matching section of this documentation.

## The pages

The pages are grouped in areas. The header names them, and each shows its pages as tabs below it:

| Area | Tabs |
| --- | --- |
| **Home** | none: it is one page |
| **Body** | Daily estimates, DEXA scans, Scale readings |
| **Health** | Heart, Sleep, Wellbeing, and Other (only with the [Withings details](04-withings-and-strength-level.md#withings-details) on) |
| **Friends** | none: [what others share with you](08-sharing.md#friends) |
| **+ Add data** | Overview, DEXA scan, Scale reading |

On a phone the areas are in a bar at the bottom of the screen, where the last one is called **+ Add**.

Notifications, Settings, Households, [My devices](07-yow-scales.md) and Admin are in a menu under your first name (or your
username, when you have not set one) in the header, which also has **Sign out**. A number on your
initial there counts what waits for you: invitations to a household, shares to
answer, weigh-ins to claim and unread notices. **Notifications** opens the
[Needs attention](#home-page) list on Home. With one household and no invitation, **Households** opens that household; **&larr; Households**
on it leads to the list.

- `/`: the home page for visitors: a short introduction next to the sign-in
  page (the sign-in page comes first on a phone). Sign in with an e-mail address and password, with a
  passkey (**Sign in with a passkey**), create an account, or use a provider
  button. A username is unique (ignoring case) and has 2 to 32 letters, digits,
  `.`, `_` or `-`, starting with a letter or digit. You sign in with your
  e-mail address, not your username.
- `/u/{id}`: [Home](#home-page), the page after signing in.
- `/u/{id}/estimates`: one row per day with the estimated values, an overview
  with the latest values and a trend chart, the calibrations in use, and, once
  Withings is connected, **Import last 2 days from Withings**.
- `/u/{id}/dexa`: your DEXA scans; delete them here.
- `/u/{id}/scale` (**Scale readings**): your readings; delete them here. Times are in your time zone (Settings).
- [Add data](#add-data): `/u/{id}/add`, `/u/{id}/add/dexa` and `/u/{id}/add/reading`.
- `/u/{id}/households`: your [households](07-yow-scales.md#households), the invitations that wait
  for your answer and, if you may, a form to create one. An owner's household has the tabs Overview,
  People, Devices and Settings; a member sees the Overview, with the household's scales and Sleep mats.
- `/u/{id}/heart`, `/u/{id}/sleep` and `/u/{id}/wellbeing` (**Heart**, **Sleep** and
  **Wellbeing**): what was imported from Withings. See
  [Scans and readings](06-scans-and-readings.md#heart-page).
- `/u/{id}/scales` (**My devices**): the shared scales you are on, the Sleep mats of your households, weigh-ins to claim, readings moved to you and
  notices. An owner opens a scale or a Sleep mat for its page. **Add a device** there starts
  [adding a scale or a Sleep mat](07-yow-scales.md#yow-owner-setup) (`/u/{id}/devices/add`), as do
  **Add data** and Home.
- `/u/{id}/settings` (**Settings**): four pages, listed beside each other on a
  desktop, with a link to Households. On a phone the list is above the Profile
  page, and the other pages have **Back to Settings**.
  - **Profile** (`/u/{id}/settings`): username, first name and last name (both
    optional, up to 64 characters), e-mail, time zone, height, birth date and
    sex. The e-mail is required, because it is how you sign in; changing it asks
    for your current password. The time zone (an IANA name such as
    `Europe/Amsterdam`, default `UTC`) decides which calendar day a scale
    reading belongs to, how the date and time of a reading are read and shown,
    what "today" is and which day a Withings import covers. DEXA scans are plain
    dates and are not moved. The page also has the [units](#units) you read and
    type weights and heights in.
  - **Body and method** (`/u/{id}/settings/body`): the athlete-mode default,
    the accuracy rank of each method and the two
    [estimate switches](03-estimates.md#estimate-switches). The ranking is a drag-to-reorder list,
    with up and down buttons for keyboard use. Without JavaScript it has rank
    number inputs instead.
  - **Security** (`/u/{id}/settings/security`), in this order:
    - **Password**: set or change the account's password. Changing it signs out
      the other sessions and revokes all access tokens.
    - **Two-step verification**: turn it on or off, and replace your recovery
      codes. See [Two-step verification](02-accounts-and-sign-in.md#two-step).
    - **Passkeys**: add a passkey, rename it or remove it. See
      [Passkeys](02-accounts-and-sign-in.md#passkeys-doc).
    - **Linked accounts**: link or unlink sign-in providers (unlinking asks for
      your current password, or a recent sign-in when you have none).
    - **Access tokens**: create and revoke personal access tokens for the API.
    - **Recent account activity**.
  - **Your data** (`/u/{id}/settings/data`):
    [download what is kept about you](02-accounts-and-sign-in.md#data-export).
- `/admin` and the pages below it (users, sign-in, server, integrations, site,
  workers, scales, the Withings model, audit log and status), with a list beside
  them: administrators only. See [The Admin page](../admin/09-the-admin-page.md#admin-pages).

Numbers may use a decimal comma, but no thousands separators: `1.234,5` is
refused. Notes are limited to 500 characters.

While a scale reading or DEXA scan is being entered, an empty field shows a gray
value when it can be calculated from what was typed. Weight, body fat %, fat
mass and fat-free mass calculate from each other: any two give the rest. On the
DEXA form, lean mass + bone mass gives fat-free mass. A typed value is never
replaced. Gray values are saved with the form unless a value is typed instead.
This needs JavaScript; without it the fields stay empty.

On the estimates page, a `DEXA` badge marks a value from a DEXA scan, and a
`corr.` badge marks a corrected value. A value without a reading of its own
that day (interpolated or held) is gray, one value at a time. A gray `est` tag
in front of the date marks a day where every value is estimated, with no
reading or scan at all; see [Gray values and the est
tag](03-estimates.md#estimate-gray-est). Hovering a value shows its
origin, the method and mode it is based on, and the raw reading. The
calibrations section lists each scan's factor for the fat-free mass (DEXA's
share of the weight over the reading's) per method and mode. Days with only a DEXA scan appear too. The
daily table shows the same period as the chart (30 days, 90 days, 1 year or
all time, 90 days by default). The Columns menu above the daily table shows
and hides columns, and the choice is remembered per account.

## Home {#home-page}

Home (`/u/{id}`) is a summary. It gives no advice and does not judge a value.
DexaFix is not a medical device.

- **Needs attention**: invitations to a household, weigh-ins to claim, unread
  notices, and Withings imports that are paused or need a new connection. It is
  only shown when something waits.
- **Three steps**: enter your height, add scale readings and add a DEXA scan. A
  step is ticked when it is done, and the list goes away when all three are. If
  the server has no Withings application, readings can only be typed here.
- **Body composition**: weight, body fat, fat mass and fat-free mass with their
  change over about 30 days, how old your newest reading or scan is, and the
  chart of the graphs you chose on **Body**, over 90 days.
- **Heart**: blood pressure, resting pulse (the lowest heart rate in sleep;
  without it, **Pulse**: your newest pulse) and your last ECG result.
- **Sleep**: breathing rate and average heart rate in sleep.
- **Wellbeing**: your temperature.

A card is shown only when it has a value, and each value says how old it is. Other
measurements, such as blood oxygen or nerve health, are on the Health pages only.
If a part cannot be loaded, for example while the body service is down, the rest
of the page is still shown.

## Add data {#add-data}

Everything that brings data in, or sends it out, is under **+ Add data**.

- **Overview** (`/u/{id}/add`):
  - **By hand**: a DEXA scan and a scale reading, each with the date of your
    newest entry.
  - **Connections**: the [Withings](04-withings-and-strength-level.md#withings)
    card (connect, import, daily sync, details, disconnect) and, when an
    administrator enabled it for you, the
    [Strength Level](04-withings-and-strength-level.md#strengthlevel) card.
    The Withings card says so when the Withings credentials are missing on the
    Integrations page of Admin.
  - **Scales that send by themselves**: the shared scales you are on, if any,
    with a link to [My devices](07-yow-scales.md).
  - **Scripts**: a link to your access tokens for the
    [JSON API](../developer/02-json-api.md).
- **DEXA scan** (`/u/{id}/add/dexa`): the form for a scan. A scan needs a date
  and at least one measurement.
- **Scale reading** (`/u/{id}/add/reading`): the form for a reading. Choose the
  measurement method in the drop-down and tick **Athlete mode** if it applies.

After saving you land on the list under **Body** with a short message. A refused
entry shows the form again with the reason.

## Settings

### Profile {#profile-settings}

Username (unique), first and last name (both optional), e-mail (required, it is
how you sign in; changing it asks for your current password) and height
(50 to 280 cm, optional). Height is needed for BMI, FMI, LMI, FFMI and the Physique Score.

Birth date is optional. Pick a day that gives an age of 5 to 120 years; clear the
field to remove it. Nothing uses it yet: it is stored (encrypted, see
[Encryption and privacy](05-privacy-and-encryption.md)) so that your age at the
time of each reading can be used when the estimates learn to take it into account.

Sex is optional too: male, female or intersex, or "Not entered" to remove it. It is
stored (encrypted) for the same reason as the birth date, and nothing uses it yet.

### Units {#units}

**Settings, Units** sets what you read and type. It changes nothing that is
stored.

| Choice | Options | Default |
| --- | --- | --- |
| Weight | kilograms, pounds, stone and pounds | kilograms |
| Height | centimetres, feet and inches | centimetres |

**Use metric** sets kg and cm. **Use US units** sets pounds and feet.

- Fat mass, lean mass and the other body masses follow the weight. With stone
  they are in pounds, and so are changes, `±` values and the chart axes.
- Stone and feet have two fields. An empty second field counts as 0.
- A [DEXA scan](06-scans-and-readings.md#dexa-page) form can use other units
  than yours: pick them under **Units on this report**.
- Saving your profile without touching the height keeps the stored height, even
  where the shown value is rounded.
- Household owners see each other's weigh-ins in their own units.
- Temperature (°C), blood glucose (mg/dL), BMI and the other values per m² stay
  as they are. So does the administrator's Withings model page.
- The [API](../developer/02-json-api.md) and the exports stay in kg and cm,
  whatever you choose. Strength Level gets kilograms.
- DexaFix does not change the unit a scale shows on its own screen.

### Time zone {#time-zone}

Your IANA time zone, such as `Europe/Amsterdam` (default `UTC`). It decides
which calendar day a scale reading belongs to, how the date and time you type
for a reading are read and shown, what "today" is, and which day a Withings
import covers. DEXA scans are plain dates and are not moved by it. Changing it
re-groups your readings into days, so the estimates are recalculated.

### Password {#password}

Set or change your password (current password required when you have one).
Shown only while password sign-in is on. Minimum 8 characters, at most 72
bytes. See [Password sign-in](02-accounts-and-sign-in.md#password-login).

### Shares {#shares-settings}

What you let other people read. See [Sharing your health data](08-sharing.md).

### Recent account activity

Under **Settings → Security**: the latest security events on your account (time in UTC, event, who did it,
detail, IP address). If you see something you do not recognise, change your
password and revoke your access tokens.

## The footer, terms and privacy

Every page has a footer with links to the documentation, the status page, the
**Terms of Service** (`/terms`), the **Privacy Policy** (`/privacy`), the
project's sponsor page on [Open Collective](https://opencollective.com/dexafix)
and, as a GitHub icon, the source code (which the AGPL asks a server to offer).
Signed-in people see a short, dismissible reminder on Home that the
project lives on support; closing it is remembered for 90 days in a cookie.
