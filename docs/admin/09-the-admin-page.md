# The Admin page

The Admin pages are at `/admin` and are for administrators only (**Admin** in the menu under your name). They hold the users, the sign-in settings, the provider credentials, the network and retention settings, e-mail, HTTPS, the workers and the audit log. The settings on them are stored encrypted in the database and take effect at once, without a restart. There are no flags or environment variables for them, except where a section says otherwise. For what must be known before the database opens (listen addresses, key and secret files), see [Configuration](02-configuration.md).

## The pages {#admin-pages}

A list beside every Admin page leads to the others, under the headings below. On a phone the list is above the overview, and the other pages have a **Back to Admin** link.

| Group | Entry | Address | What is on it |
| --- | --- | --- | --- |
| | Overview | `/admin` | What [needs attention](#admin-status) and the server status |
| People | Users | `/admin/users` | [Users](#admin-users); each opens `/admin/users/{id}` with their permissions and reset link |
| People | Households | `/admin/households` | [Households](12-yow-scales.md#yow-households); each opens `/admin/households/{hid}` |
| People | Sign-in | `/admin/sign-in` | [New accounts](#admin-signup), [confirmed addresses](#admin-verify-email), [two-step](#admin-two-step), [password sign-in](#admin-password-login) and [providers](#providers) |
| Devices | Scales and mats | `/admin/scales` | [Scales](12-yow-scales.md) and [Sleep mats](#admin-sleep); each opens its own page (`/admin/scales/{id}`, `/admin/sleep/{id}`) |
| Devices | Set-up | `/admin/scales/setup` | [Setting up a scale](12-yow-scales.md#yow-setup) or a Sleep mat |
| Devices | Firmware | `/admin/firmware` | [The firmware store](12-yow-scales.md#yow-firmware-store) |
| Devices | Overlays | `/admin/overlays` | [Overlays](12-yow-scales.md#yow-firmware-overlays): a CA of your own in a device's firmware |
| Devices | Diagnostics | `/admin/scale-observations` | Two tabs: **Scales seen** ([observations](12-yow-scales.md#yow-scale-observations)) and **Unsupported calls** ([`/admin/scale-unsupported-calls`](12-yow-scales.md#yow-scale-unsupported-calls)) |
| Server | Network | `/admin/server` | [Network and retention](#admin-network) |
| Server | E-mail | `/admin/email` | [E-mail](#admin-email) |
| Server | HTTPS | `/admin/https` | [HTTPS](#admin-tls) |
| Server | Integrations | `/admin/integrations` | [Withings application](#withings-app), [Withings Sleep mats settings](13-wsm02-sleep-mats.md#wsm02-hostname), [Sleep mat update settings](#admin-wsm02-updates) and [YOW settings](#admin-yow) |
| Server | Analytics | `/admin/site` | [Analytics and ads](#admin-analytics) |
| System | Workers | `/admin/workers` | [Workers](#admin-workers) |
| System | Withings model | `/admin/withings-model` | [The Withings model](#withings-model-page) |
| System | Audit log | `/admin/audit` | [Audit log](#audit-log) |
| System | Logs | `/admin/logs` | [Recent logs](#admin-logs) |
| System | Status | `/admin/status` | The state of every part, with the workers |

A form answers on the page it is on. The old address `/admin?edit=...` of a provider leads to the Sign-in page, and the old list of Sleep mats (`/admin/sleep`) leads to **Scales and mats**.

## Server status {#admin-status}

Version, Go version, database driver and schema version, whether encryption is on, counts of users, scans, readings, active sessions and access tokens, and whether Withings is configured.

Above it, **Needs attention** appears when there is something to do, with links: HTTPS could not start, the encryption key is due for rotation or the database still uses a previous key, a household has no owner, or a scale is in no household. It also says when households or scales could not be checked.

## Users {#admin-users}

The list has one row per user, with the name, e-mail, sign-in methods, two-step state, creation date and role. **Open** leads to that user's page, which has the job priority and the permissions as labelled on/off rows under **Sign-in**, **Withings** and **Strength Level**, each with its button. **Add a user** is folded below the list.

- **Add user:** name, e-mail and password. Works even when sign-up is closed.
- **Make admin / Remove admin:** the last administrator cannot be removed.
- **Set password:** sets a new password for a user (8 to 72 bytes). The user is signed out everywhere and their access tokens are revoked.
- **Reset link:** makes a one-time password reset link, valid for 24 hours and shown once on the user's page (see [Password reset](../user/02-accounts-and-sign-in.md#password-reset)). *E-mail it* sends it instead, when e-mail is set up.
- **Remove two-step:** turns off a user's two-step verification and deletes their recovery codes. Use it for a user who lost their device and their recovery codes.
- **Delete this user** (folded, at the bottom of the user's page): deletes the user with all their data, immediately and without undo. You cannot delete yourself.

### Strength Level permissions {#strengthlevel-permissions}

*Enable Strength Level sync* lets that user store a Strength Level login and send single days. Once enabled, *Allow multi-day sync* additionally lets them run the background sync of many days.

## New accounts {#admin-signup}

Default: closed. Only the very first account on an empty server can be created without an invitation. After that nobody can create their own account, with a password or on first sign-in through a provider, until you open **New accounts**. When it is closed, administrators still add users above. Existing accounts keep working. This keeps a server that is reachable from the internet from handing out accounts by accident.

### Invitations of shares {#admin-share-signup}

Default: off. A user can [share health data](../user/08-sharing.md) with an address that has no account. While new accounts are closed, that person cannot join by themselves, and the e-mail tells them to ask you. Switch on **Let share invitations open an account** to let them make one with the link of the invitation. It works only for the invited address, only while the share waits for an answer, and with a password or with a provider that may create accounts and vouches for that address (not with Sign in with Apple, whose answer does not carry the invitation). Any user of the server can then bring in new people, at most 10 invitations a day each.

## Confirmed e-mail addresses {#admin-verify-email}

Default: off. DexaFix then takes the address that somebody types when they sign up as it is. Switch on **Require confirmed e-mail addresses** to make everybody prove that the address is theirs:

- Signing in stops until the person has opened the link in an e-mail. Accounts that exist are asked at their next sign-in. Sessions and access tokens that exist go on; Basic credentials and provider tokens on the API are refused.
- Administrators are exempt, so that a broken mail server cannot lock you out. An account without an address has nothing to confirm.
- A password reset of an account whose address was never confirmed removes its passkeys and linked providers, so that whoever set it up cannot keep a way in.
- An address that a sign-in provider vouches for counts as confirmed, and so does one that opened the link of a share.
- You can switch it on only while [e-mail](#admin-email) and the base URL are set up. If e-mail breaks later, the rule stays: confirm an address by hand on the user's page (**Users**), or switch the rule off.

**While it is off, somebody can sign up with another person's address and accept a [share](../user/08-sharing.md) meant for that person.** Switch it on if people you do not know can make an account.

## Password sign-in {#admin-password-login}

See [Password sign-in](../user/02-accounts-and-sign-in.md#password-login). Turn it off only after linking your own account to a provider.

## Two-step verification {#admin-two-step}

Choose who must use it: *Nobody* (default), *Administrators* or *Everyone*. Administrators with it on are asked for a code again before any Admin page. See [Two-step verification](../user/02-accounts-and-sign-in.md#two-step).

## Sign-in providers {#providers}

Administrators add providers on the Sign-in page. There are three types:

- **OpenID Connect**, for example Google, with the issuer
  `https://accounts.google.com`.
- **Sign in with Apple**. Enter the Services ID as the client ID, then the team
  ID, the key ID, and the contents of the `.p8` key file as the secret. DexaFix
  generates Apple's short-lived client secret from these. Apple requires HTTPS.
- **OAuth 2.0**, with the authorisation, token and userinfo URLs.

Register this callback URL with the provider:

```text
https://your-host/auth/<short name>/callback
```

The Sign-in page shows the callback URL for each provider. Replace `<short name>`
with the provider's short name.

DexaFix connects to a provider from the `oidc` [worker](07-workers.md), never from the api process, so that process needs no route to the internet. A provider on a private
network address (Authentik or Keycloak on your own LAN, say) is refused until
you turn on **Allow sign-in providers on private network addresses** under
**Network and retention**. Cloud metadata and other
link-local addresses are always refused, and so are redirects to them. When a
provider cannot be reached, the Sign-in page says so and, for a refused address,
how to allow it; what the provider answered is only in the server log. See
[Outgoing connections](11-limitations-and-security.md).

Behind a reverse proxy, forward the `Host` header and set `X-Forwarded-Proto`.
The callback URL is built from them.

Users link a provider under **Settings → Security**. With **Create accounts on first sign-in**
turned on, a login from an unknown account creates a new account. Accounts are
matched only by the provider's subject, never by e-mail. A new account takes
the provider's e-mail address on first sign-in, unless the provider marks it
unverified. If that address is already in use, sign-in is refused. The person
must then sign in to the existing account and link the provider under **Settings → Security**.
Removing a provider also removes its links.

### The provider form, field by field {#admin-providers}

Register this server with the provider first (the callback URL is above).

#### Type {#provider-type}

`oidc` OpenID Connect with discovery (Google and others), `apple` Sign in with Apple, or `oauth2` plain OAuth 2.0. The form shows only the fields that apply.

#### Short name {#provider-slug}

Lowercase letters, digits and dashes, up to 32 characters, starting with a letter or digit, for example `google`. It is part of the callback URL and cannot be changed after saving.

#### Display name

The text of the button: *Continue with Google*.

#### Issuer URL {#provider-issuer}

OpenID Connect only. The base URL of the provider, which serves `/.well-known/openid-configuration`. Example: `https://accounts.google.com`. For Apple it is fixed. A provider on a private network address needs **Allow sign-in providers on private network addresses** under [Network and retention](#admin-network).

#### Client ID {#provider-client-id}

The id of the application you registered at the provider. For Apple, the *Services ID*.

#### Client secret {#provider-client-secret}

The secret of that application, stored encrypted. When editing, leave it empty to keep the saved one. For Apple, paste the contents of the `.p8` key file.

#### Apple team ID and key ID {#provider-apple}

Apple only. DexaFix generates Apple's short-lived client secret from team id, key id, services id and the `.p8` key. Apple requires HTTPS.

#### Authorisation, token and userinfo URL {#provider-oauth2}

Plain OAuth 2.0 only: the three endpoints of the provider. DexaFix reads the account id and name from the userinfo response.

#### Account ID field {#provider-subject-claim}

The field in the user information that uniquely and permanently identifies the account (the *subject*). Default `sub`. Change it for OAuth 2.0 providers that use another name, such as `id`. Never use something that can change, like an e-mail address.

#### Scopes {#provider-scopes}

Space-separated. Default for OpenID Connect and Apple: `openid email profile`; for OAuth 2.0: `name email`. Leave empty for the default.

#### Name field {#provider-name-claim}

The field to take the username from, with other characters changed to `-`. If empty or missing, `preferred_username`, `name` and `email` are tried in that order. A taken username gets `-2`, `-3` and so on. The `given_name` and `family_name` fields fill the first and last name.

#### Create accounts on first sign-in {#provider-allow-signup}

Default off. When on (and sign-up is open), an unknown person who signs in with this provider gets a new account. When off, only people who linked the provider under **Settings → Security** can use it.

## Withings application {#withings-app}

1. In the Withings developer dashboard, create an application and register the
   callback URL, for example
   `https://dexa.example.com/integrations/withings/callback`.
2. As an administrator, enter the application's client id and secret in the
   Withings application card of the Integrations page. They are stored encrypted in
   the database. The redirect URL defaults to this server's own callback
   address, so set it explicitly only if the address Withings must use differs
   (for example behind a proxy without a base URL on the Network page). Connecting is possible
   only when all three are set; until then the Add data page shows Withings as
   not set up. Withings is configured only on the Integrations page: the old
   `DEXAFIX_WITHINGS_*` variables and flags no longer exist and are ignored with
   a warning.
3. Under **+ Add data**, choose **Connect Withings** and grant
   access. Finish within 10 minutes, the lifetime of the connection state.
4. Choose **Sync all history**.

**Disconnect Withings** forgets the user's tokens. Imported readings are kept.

Imported: weight, fat ratio, fat mass, fat-free mass, muscle mass, hydration,
bone mass and visceral fat. Measurements Withings marks as possibly belonging
to someone else (for example a guest) are ignored. Days are calendar days in the
user's time zone.

## Withings workers and automatic imports {#withings-workers}

Talking to Withings is done by a [worker](07-workers.md), never by the web or
api process. Connecting and importing are jobs in a queue. Without a running
worker for the `withings` provider (in a split deployment, `serve worker
--providers withings`) they wait there and nothing is imported. An
administrator sets limits, retries and time limits per kind of job on the
Workers page of Admin.

**Allow Withings details** on a user's page under **Users** lets one user switch on the
[Withings details](../user/04-withings-and-strength-level.md#withings-details)
page: every value and the raw data of each Withings measurement. It stays off
until the user switches it on under Add data. **Disallow** also switches it off.

### Withings versions (hidden page)

For research there is a page that no menu links to: `/admin/withings-versions`. It lists, per model
of device, the versions of the algorithms found in the Withings measurements of all users, with the
first and last day each was seen, and the stretches in which all versions held still, which hint at
one firmware each. It names no user. It reads every user's measurements, so it is slow on a large
database. Versions are never compared across models of device. See
[A guess at the firmware](../developer/09-withings-api-notes.md#a-guess-at-the-firmware).

### The Withings model {#withings-model-page}

The **Withings model** page (its own entry under **System** in the Admin list) guesses how a Withings scale turns what
it measures into body composition, month by month, from the values the scale reported. It is about
the scale's own numbers: DEXA scans play no part in it. See
[Withings model design](../developer/07-withings-model-design.md) for the method.

The page fits **each user on their own readings and never together with others**. The formulas of the
scale depend on settings that the Withings API does not show, athlete mode above all, so another
user's readings would blur the picture. A switch of mode then shows up in that user's own history as
a change of formula.

A user is listed only while an administrator allowed the
[Withings details](../user/04-withings-and-strength-level.md#withings-details) for them **and** they
switched them on. Forbidding them, or the user switching them off, takes the user off the page at
once, without a new fit.

For the chosen user the page first shows, for each scale and version of its algorithm, the chain of
formulas from the findings in [Withings algorithm findings](../developer/10-withings-algorithm.md):
the exact rules (fat mass = weight − fat-free mass, muscle = fat-free mass − bone, the segments add up,
...) and the straight lines that are fitted (fat-free mass from the extracellular and intracellular
water and the weight, bone from fat-free mass, BMR, visceral fat index, metabolic age), each with its
error, how many readings it gets right to the rounding of the API, a held-out and a cross-validated
error and a graded likelihood. Then it shows, per month: the number of readings; the input ratios and
the sums that should be zero; how far the readings lie from the formulas of their own scale and
version (FFM, bone, BMR, visceral fat index); and a fit of fat-free mass on the water and the weight,
with the residual and a standard error for each coefficient. A value that moved beyond its noise
since the month before is marked. Below it, the **eras** are the stretches in which the distance from
the bone and fat-free mass formulas holds still. A new era starts where they step while the
inputs (water and weight) did not: a change of Withings' formulas, or of the user's mode. A step that
comes with a step in the inputs is a change of body and starts no era.

The fit runs once a day in the api process that runs the maintenance loop, and **Fit now** runs it
at once (it reads every Withings reading of those users, so it can take a while). The result is one
value among the sealed settings, so it is encrypted like them and can be made again at any time. The
api sends the body service each listed user's id, height, sex and birth date for the fit; the body
service uses them to work out the age on the day of each reading and stores none of them.

Automatic imports are off by default. An administrator turns them on by giving
*Withings import* an interval in hours on that page. Each run then fetches the
last 14 days for every user with a linked account. After the number of failed
runs in a row that the administrator set, a user's automatic imports pause. They
start again when the user disconnects and connects Withings again, or when an
administrator resumes them.

## Network and retention {#admin-network}

- **Base URL:** the public address, scheme and host only, such as `https://dexa.example.com`. Saving it is accepted only while you use that address.
- **Trusted proxies:** addresses or ranges of your reverse proxies, as in [Running behind a reverse proxy](05-reverse-proxy.md). Empty trusts nobody.
- **Accept the PROXY protocol from the trusted proxies:** off by default; needs trusted proxies. See [PROXY protocol](05-reverse-proxy.md#proxy-protocol).
- **Allow sign-in providers on private network addresses:** off by default. The server then refuses to connect to a sign-in provider on a `10.x`, `172.16.x`–`172.31.x`, `192.168.x`, `100.64.x` or `fc00::/7` address, so that a provider setting cannot be used to reach other machines on your network. Turn it on when your provider (Authentik, Keycloak, ...) runs on your own network. Cloud metadata and other link-local addresses are always refused, and a provider on this machine (`localhost`) is always allowed.
- **Allow the mail server on a private network address:** off by default, for the same reason, for the SMTP server of the [E-mail](#admin-email) settings. It is separate from the setting for providers: turning one on does not open the other. After an upgrade, a provider or mail server on a private address stops working until you turn on the setting for it; password sign-in keeps working.
- **Keep the audit log for (days):** 365 by default; `0` keeps it forever.
- **Remind me to rotate the encryption key after (days):** empty by default, which never reminds. See [Rotating the key](10-encryption-key.md#rotating-the-key).
- **Keep unassigned weigh-ins for (days):** 30 by default; `0` keeps them forever. Weigh-ins of a shared device that nobody owns yet are deleted after this long.

### Correcting readings for the time of day and the water {#admin-covariates}

Always on; there is no setting for it. The estimates look at each scale (a method with an athlete mode) that has at least 60 readings with a weight and a fat-free mass. They learn from those readings how the scale's fat-free share of the weight moves with the hour of the day, with weekends, with the hydration fraction (hydration over weight) and, when an import stored it, with the share of the water outside the cells. Every reading is then moved to the conditions of a morning reading. Scales with fewer readings are left as they are. It makes the estimates slower to compute and it changes them for every user, so the estimates are a little slower to compute. It runs before the Kalman smoother, which estimates the fat-free mass for everyone; then it matters less (the scans fix the level), and its effect shows mostly on readings taken at other hours than the morning: a midday reading is moved to what a morning reading would show, which raises the fat-free mass and lowers the body fat % a little (about 0.1 kg and 0.1 pp in one test). See [Covariates next to the Kalman smoother](../developer/03-estimation-details.md#covariates-and-smoother). Readings far from the others around them (a guest on the scale) are left out of the estimates.

### Forbes' rule for weight changes {#admin-forbes}

Always on; there is no setting for it. The Kalman smoother that estimates the fat-free mass assumes by itself that a change of weight is lean in proportion to the fat-free share, which is about 80 %. Forbes' rule, as used in the body weight models of Chow and Hall, says that a small change of weight splits as `ΔFFM / ΔW = 10.4 / (10.4 + fat mass in kg)`, so about 35 to 55 % of it is lean for a typical person, and a person with much fat loses relatively more fat. The smoother uses that rule to predict how the fat-free share moves while the weight does. How much weight the rule gets, from 0 (the plain smoother) to 1 (the full rule), is learned for each person from their own readings and scans; it starts at 0.5 and is never pooled between people. The weight change is taken from a 28-day average of the weight, so a day of water does not move it.

What to expect, from the [backtest](../developer/08-calibration-ideas.md#calibration-idea-forbes): the estimates change only while the weight changes steadily over weeks (a cut or a bulk), and there they were closer to the truth in simulated histories, by 0.1 to 0.2 points of body fat % on the days after the second scan, with honest uncertainty bands more often. With a steady weight nothing changes. It was not better in every simulated case (a typical cut with a scale whose error follows the lean mass was 0.05 points worse), and on the one real export it was a tie. It needs scans on both sides of a change of weight to learn the strength; without them the estimates lean on the starting 0.5. The strength found for a person is `smoother.forbes_strength` in [the JSON API](../developer/02-json-api.md#api-estimates-smoother).

**Both together.** The two work on different things: the time-of-day correction changes the readings before the smoother, and Forbes' rule changes how the smoother predicts between days. In the backtest the gains mostly added up, and on the one real export both together were better than the plain smoother in all four error measures (a shift of the estimates equal to the sum of the two). Two things to know. When a person's water wanders a lot, the strength found for Forbes' rule falls and its gain shrinks. And in simulations where the hydration follows the lean mass closely, the time-of-day correction alone made the estimates a little worse while the lean mass rose and fell; with Forbes' rule on, most of that went away. Details and numbers: [the covariates and the Forbes prior together](../developer/11-kalman-smoother.md#kalman-additions-together).

## Sleep mats {#admin-sleep}

Administrators manage Withings Sleep mats (WSM02) on **Scales and mats** (`/admin/scales`), which lists
them below the scales. **Open** leads to a mat's page (`/admin/sleep/{id}`). The host name and traffic
switch are on **Integrations**, described in [Withings Sleep mats](13-wsm02-sleep-mats.md). **Add a Sleep mat**
opens the [set-up wizard](13-wsm02-sleep-mats.md#wsm02-setup). Each mat shows its label, household, firmware and bootloader, setup state, whether the last login was over
TLS, the last check-in, update availability and its last upload. You can
change its label, time zone and whether it may sync, edit the sleep settings
sent in its next session reply (microphone, presence, apnea eligibility,
high-frequency sync and locale), and remove it; uploaded nights stay with their
owners. A diagnostics summary shows the same versions and connection facts
without secrets. The setup wizard is how Wi-Fi changes and Bluetooth
re-flashing are reached; dedicated Sleep mat actions are still pending. No
secret is shown.

Under **Sleeper mapping**, a sleeper number of the mat is mapped to an active member of its
household (an account or a guest/child profile) over a time range. That mapping is the sleep-specific
consent for that sleeper and range: only an active member can be mapped, changing it closes the
current mapping at the chosen time and starts the next sleeper number, and an older mapping is never
rewritten. **Unassigned nights** are shown as metadata only (when and how many minutes, no health
values). Assigning one needs the target to be an active member whose sleeper mapping covers that
night; it never crosses another member's mapping. Deleting removes the unassigned minutes and their
records. An administrator manages the devices and the metadata, not another account's night detail:
the detail of a night is visible only to the member it belongs to. The night analysis and its
assumptions are described in [WSM02 sleep analysis](../developer/39-wsm02-sleep-analysis.md).

## Sleep mat update settings {#admin-wsm02-updates}

The **Withings Sleep mats** card on the Integrations page holds the host name and traffic toggle,
the public origin for download links, and the firmware update choices. **Offer firmware updates
over Wi-Fi** is off by default. When it is on, each checked pinned patched build in the list is
offered to a mat that runs an older build and whose bed is empty; the server lists the pinned
target and fallback builds and refuses any other version. The mat installs an offered update
automatically on its next empty-bed check-in, with no prompt on the device, so leave a build off
until you want it installed. Only a build whose verified pinned image is stored can be offered;
the server never stages a build that is not pinned and verified for the Sleep mat. Each offer is
kept for two hours and offered at most three times, is retried after a partial transfer or bootloader
rollback, and is cleared once the mat reports the new build. The public origin is the URL prefix
of `syp.blc` (for example `https://wsm02.example.com`, no path, same host name as the WSM02 host);
empty uses `https://` followed by the host name. There is no background install job: updates are
decided only when the mat checks in. See
[firmware update over Wi-Fi](../developer/38-wsm02-extras-protocol.md#wsm02-extras-ota).

## YOW scales {#admin-yow}

Off by default; the card appears when the deployment includes the YOW feature. Switch on to let `dexafix serve yow` pass scale requests to the api. Fields: the default host, the default public origin, binding of codes and sessions to the address, the toggle **Use the default self-signed certificate** (there when `init` issued [one](05-reverse-proxy.md#default-certificate), and on until you save your own), and your own certificate and key for the gateway, used while the toggle is off (ECDSA P-256 only; a certificate whose TLS handshake record would exceed 4096 bytes is refused, as scales cannot take it). Saving is audited as a `yow` settings change and the gateway picks it up within 30 seconds. The key is never shown again; **Clear certificate** removes both. The **Device host names** card below it holds one host name per device model (except `WSM02`, which has its host name on the **Withings Sleep mats** card); see [Settings](12-yow-scales.md#yow-settings). The scales themselves, the people on them and the paired bridges are managed on **Scales and mats** (`/admin/scales`), the groups that share scales on **Households** (`/admin/households`), and stored firmware on **Firmware** (`/admin/firmware`); all are described in [Scales that run YOW firmware](12-yow-scales.md). **Set-up** (`/admin/scales/setup`) flashes and sets up a scale through the DexaFix bridge; see [Setting up a scale](12-yow-scales.md#yow-setup).

## Analytics and ads {#admin-analytics}

Off by default. A Scarf pixel ID (a UUID), a Google Analytics measurement ID (`G-…`) and a Google AdSense publisher ID (`ca-pub-…`). When one is set, a visitor who is **not signed in** is asked, on the sign-in page, the documentation, the status page and the terms and privacy pages, whether to accept it. Nothing is loaded from Scarf or Google before they press Accept, signed-in people never get it, and the footer's **Privacy choices** reopens the question. The sign-in page never offers AdSense (it widens the script policy to inline scripts, and the page asks for passwords), only Scarf and Google Analytics. On those pages the content security policy allows the hosts of the services that are on; AdSense also needs inline scripts and images from any HTTPS address, so turn it on only if you accept that. The privacy policy (`/privacy`) describes it to visitors. The ad wiring follows Google's published requirements and has not been tried against a live AdSense account.

## E-mail {#admin-email}

SMTP server, port (587 by default), encryption (`starttls` by default, `tls`, or `none` only for a server on localhost), user name, password (stored encrypted, never shown again) and sender address. *Send a test e-mail to me* checks the settings. The e-mail is used for [password reset](../user/02-accounts-and-sign-in.md#password-reset) links. The api process does not connect to the mail server itself: a `mail` worker does (see [Workers](#admin-workers)), so with no mail worker running a reset e-mail is reported as not sent and the test e-mail says that no worker is running. A mail server on a private network address needs **Allow the mail server on a private network address** under [Network and retention](#admin-network); when the test e-mail fails, the page says so without what the server answered, and the details are in the server log.

## HTTPS, HTTP/2 and HTTP/3 {#admin-tls}

An optional HTTPS listener on its own port, with the [default self-signed certificate](05-reverse-proxy.md#default-certificate) (one toggle) or your own uploaded one. When `init` issued the default certificate, the CA to trust on your devices is shown below the toggle. The page shows the certificate names, expiry, SHA-256 fingerprint and any bind error. See [HTTPS, HTTP/2 and HTTP/3](05-reverse-proxy.md#https-http2-and-http3).

## Workers {#admin-workers}

Imports and syncs with Withings and Strength Level, the connections to sign-in providers and the sending of e-mail run as jobs in a queue. The api process itself makes no outgoing connection; [workers](07-workers.md) do it. Without a worker for a kind of job, those jobs stay queued. The **Workers** page of Admin holds the settings, applied without a restart:

- per kind of job: whether it is on, the jobs at once, attempts, retry delay, time limit and the automatic run interval in hours (`0` is off)
- when to pause: after a number of failed runs in a row for one user's schedule, and after a number in a row for the whole kind (the circuit breaker). A paused schedule starts again when the user reconnects or imports by hand, or when an administrator resumes it.
- the priority of new accounts and how long finished jobs are kept
- the list of running workers and the queue

An administrator sets each account's job priority on the user's page under **Users**. The worker flags, the secrets and the providers are described in [Workers](07-workers.md).

## Audit log {#audit-log}

Security-relevant events are recorded in the database: sign-ins (successful,
failed and blocked), sign-outs, account creation, profile, password, token and
sign-in method and two-step verification changes, imports, integration connects,
data deletions, exports,
and every administrator action (users, roles, permissions, providers, server
settings). Each event has a time, who did it, whom it concerned, a short detail
and the client's IP address. Details never hold passwords, tokens, e-mail
addresses or login names.

Administrators see the latest 100 events on the Audit log page and can read the
whole log at `GET /api/v1/audit` (`limit`, `before_id` and `user_id` query
parameters; an administrator with two-step verification on uses an access token
there, because a session cookie is not enough for the Admin functions). Everyone sees the latest events about their own account under
**Settings → Security**, and at `GET /api/v1/users/{id}/audit`.

Events are deleted after the **Keep the audit log for N days** setting on the
Network page (365 by default; `0` keeps them forever). When a user
is deleted, the IP addresses in the events about them are cleared and the
events no longer refer to them. Recording an event never fails the request
that caused it; a failed write is logged.

## Recent logs {#admin-logs}

The **Logs** page of Admin shows recent operational events from the DexaFix
services: web, api, body, the optional YOW gateway and each configured worker
provider. It is separate from the audit log. Entries are newest first, with a
time in UTC, service, level and a fixed message; you can filter by service and
level.

The last 24 hours are kept, with at most 200 entries for each service or worker
provider. Each service reports when it starts and stops, when its connection to
the backend is unavailable or recovers, and each worker reports whether a job
succeeded or failed with its duration. The page never shows request bodies,
headers, credentials or raw process output. An event that cannot be delivered
or stored is dropped, so the page is a recent troubleshooting view, not an
archive. Use the container logs (`docker compose logs`) for the full output and
for PostgreSQL, Valkey and the one-time setup containers.

In a split deployment, the body entries come from the body service reached at
the configured body address. A body service that is unreachable leaves the
other services' entries on the page.
