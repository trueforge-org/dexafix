# Accounts and sign-in {#accounts}

Each user has an account and sees only their own data. The first account
created becomes the administrator. Passwords are hashed with bcrypt. They must
be 8 characters or more, and at most 72 bytes.

Creating an account asks for a username, an e-mail address and a password. The
e-mail address is the account's key, and it is what you sign in with. It is
compared case-insensitively and stored in lowercase. The username is unique too,
also ignoring case: 2 to 32 letters, digits, `.`, `_` or `-`, starting with a
letter or digit. A first and last name can be added on the Settings page. A new
account made by a provider takes its username from the provider's name field
(changed to those characters); when it is taken, `-2`, `-3` and so on is added.
Accounts that existed before usernames had to be unique keep their name; those
that only differed in case got their id added at the upgrade.

**New accounts are closed by default.** Only the very first account on an empty
server can be created without an invitation. After that nobody can create
their own account, with a password or on first sign-in through a provider,
until an administrator opens **New accounts** on the Admin page. Until then an
administrator adds people from the Users list. Existing accounts keep working.
This keeps a server that is reachable from the internet from handing out
accounts by accident.

## Your data {#data-export}

Under **Settings → Your data** every user can download two JSON files, which
serve a person's right of access and data portability (GDPR articles 15 and 20):

- **Settings and personal details**: username, first and last name, e-mail address, role, height, birth date, sex,
  settings, permissions, sign-in methods (provider and account id), passkey
  names and dates (never the keys), access token names and prefixes, whether
  two-step verification is on (`two_factor.enabled`; never the secret or
  recovery codes), whether Withings and Strength Level are connected (and the
  Strength Level e-mail address), and the audit events about the account.
- **DEXA scans and scale readings**: everything the user measured, including
  notes, the user's places in households (`household_memberships`) and the
  readings that were moved between users on them (`device_moves`).

The first file also lists the [shares](08-sharing.md) you gave and received.

Credentials are never included: the files say whether a password, token or
integration exists, not what it is. The same files are available to scripts at
`/api/v1/users/{id}/export/profile` and `/api/v1/users/{id}/export/data`.
Every export is itself recorded in the audit log. Deleting a user (Admin page)
removes all their measurements and settings.

## Signing up {#registration}

The very first account on an empty server can always be created. After that
sign-up is closed by default. While it is closed nobody can create their own
account, neither with a password nor on first sign-in through a provider. An
administrator adds people under **Users** in Admin, or opens
**New accounts** (see [New accounts](../admin/09-the-admin-page.md#admin-signup)).
The sign-up form on the home page only appears when sign-up is open and
password sign-in is on.

The administrator can also let the invitation of a
[share](08-sharing.md#sharing-invite) open an account while sign-up is closed. It
works for the invited address only.

## Confirming your e-mail address {#confirm-email}

An administrator can [require confirmed addresses](../admin/09-the-admin-page.md#admin-verify-email).
Signing in then stops at **Confirm your e-mail address** until you open the link
that was sent to you and press the button there. After that you sign in as usual.

- The link works once, for 24 hours. **Send again** on that page sends a new one.
- Accounts that existed before are asked at their next sign-in. A browser that is
  signed in stays signed in, and access tokens keep working.
- When you change your address, you confirm the new one the same way.
- If your address was never confirmed, resetting your password also removes your
  passkeys and linked providers: add them again afterwards.
- If no e-mail arrives, look in the spam folder, then ask the administrator. They
  can confirm the address for you.

## Sign-in providers and linked accounts {#linked-accounts}

Administrators add external providers (OpenID Connect, Sign in with Apple, or
plain OAuth 2.0; see [Sign-in providers](../admin/09-the-admin-page.md#providers)).
**Settings → Security** lists every configured provider with a **Link** or **Unlink** button.
Unlinking asks for your current password (or a sign-in from the last 10 minutes
when you have none). Linking sends you to the provider and back. The card is
hidden when no provider is configured. Accounts are matched only by the
provider's account id, never by e-mail address.

## Access tokens {#access-tokens}

- **What:** a personal token for scripts. It acts as you, on the JSON API only
  (not on the website). Create them under **Settings → Security**.
- **Format:** starts with `dxf_`. Send it as `Authorization: Bearer dxf_...`.
- **Fields:** a name (up to 64 characters) and an expiry: 30 days, 90 days
  (default), 1 year, or never.
- **Gotchas:** the token is shown once, right after you create it, and only a
  hash is stored. The list shows the first characters, when it was created, last
  used and when it expires. Revoke a token to stop it working at once.
- **Changing the password** revokes all your tokens. Tokens are created and
  revoked only on the website, not through the API.

Your user id is random. It is the number in the address of your pages,
`/u/<id>/`. How scripts authenticate is described in
[JSON API](../developer/02-json-api.md#authentication).

## Password sign-in {#password-login}

Password sign-in can be turned off on the Admin page. Providers and access
tokens keep working. The administrator who turns it off must have another way
to sign in first: a linked provider or a passkey.

To recover from a lockout, start the server with password sign-in forced on:

```bash
go run . serve --force-password-login
```

The same is set with `DEXAFIX_FORCE_PASSWORD_LOGIN=true`.

Users who forget their password can get a reset link. See
[Password reset](#password-reset).

## Password reset {#password-reset}

There are two ways to set a new password without the old one. Both make a link
that works once.

**An administrator** opens the user under **Users** in Admin and chooses **Reset link**.
The link is shown once on that page and is valid for
24 hours. Tick **E-mail it** to send it by e-mail instead, when e-mail is set
up.

**The user** can ask for the link when an SMTP server and a base URL are set on
the **E-mail** and **Network** pages of Admin, and password
sign-in is on. The sign-in page then shows **Forgot your password?**. The user
enters their e-mail address, and the page always gives the same answer, whether
or not an account with a password uses that address. If one does, a link valid
for one hour is mailed in the background. The link is built from the base URL
only, never from the Host header. Accounts that sign in only through a provider
get no e-mail. In 15 minutes at most 3 e-mails are sent to an address on request of
one client address (so whoever types your address cannot use up your own tries),
20 to an address in total, and 10 for one client address.

Using a link:

- The user chooses a new password of 8 to 72 bytes.
- With two-step verification on, the user also enters a code from the app, or a
  recovery code. A reset never bypasses two-step verification.
- The user is signed out everywhere: all sessions and access tokens are revoked.
- The link stops working once the password or the e-mail address changes.
- A user covered by the administrator's two-step policy who has no second step
  is sent to set one up after the reset.

The audit log records `password_reset_link_created`, `password_reset_requested`,
`password_reset_email_failed`, `password_reset_completed` and
`password_reset_invalid`. The e-mail settings have no flags or environment
variables; see [Settings on the Admin page](../admin/02-configuration.md#settings-on-the-admin-page).

## Two-step verification {#two-step}

Two-step verification adds a one-time code from an authenticator app to signing
in with a password. It protects password sign-in only. Providers (OpenID
Connect, Sign in with Apple and OAuth 2.0) do not ask for a second step, because
the provider is trusted to apply its own. Enforce a second factor at the
provider. Passkey sign-in does not ask for one either; see [Passkeys](#passkeys-doc).

### Turning it on

Only accounts that sign in with a password can turn it on. Under **Settings → Security →
Two-step verification**, confirm your current password and scan the QR code
with an authenticator app. You can type the key in instead. Standard apps work:
codes have 6 digits, change every 30 seconds and use SHA-1. Enter a code from
the app to confirm.

Ten recovery codes are then shown, once. Each has the form
`xxxx-xxxx-xxxx-xxxx` and works one time, in place of an app code. Store them
somewhere safe. To get new ones, confirm your password and a code under **Settings → Security**;
the old codes stop working.

Turning it off needs your password and a code, or a recovery code. It is not
possible while an administrator requires two-step verification.

### Signing in

After the password, the sign-in page asks for the code on a second page. Enter
the 6-digit code, or a recovery code, in the same field. The password check is
kept in a signed cookie for 5 minutes. The cookie is not a session, and it stops
working as soon as the password is changed or reset.

A code works once: a code that was already used is refused, even within its
30 seconds. Five wrong codes for an account within 15 minutes block that
account's second step. The per-address limit for failed sign-ins applies too.
A successful second step clears the count.

### Administrators

On the Admin page, **Two-step verification** chooses who must use it: **Nobody**
(the default), **Administrators** or **Everyone**. People covered by the policy
who have no second step are asked to set one up at their next password sign-in.
They scan the QR code, see their recovery codes once, and are then signed in.

In the Users list, **Remove two-step** turns off a user's two-step verification
and deletes their recovery codes. Use it when someone lost their device and
their recovery codes. If no administrator can sign in to do that, use the
command in [Commands](../admin/03-commands.md#account-commands).

An administrator who has two-step verification on is asked for a code again
before any Admin page (`/admin`). The code entered at sign-in counts, so there is
no second prompt straight after signing in. The step-up lasts 15 minutes, kept
in a signed cookie tied to the administrator's account and to the session it was
entered in, so signing out ends it. A recovery code works too. The JSON API does
not see that cookie: an administrator with two-step verification uses an access
token there (a session cookie alone is refused).

If the setting that requires two-step verification cannot be read (the database
does not answer), a sign-in fails instead of going on without the step.

The audit log records `admin_verified` for each step-up, and `totp_enabled`,
`totp_disabled`, `totp_removed_by_admin`, `recovery_codes_regenerated`,
`recovery_code_used`, `second_factor_failed` and
`second_factor_throttled`. The last two are rate-limited, like failed sign-ins.

## Passkeys {#passkeys-doc}

A passkey (WebAuthn) signs you in without a password. It is a credential kept on
a device or a security key, and it is unlocked with a fingerprint, a face or a
PIN. A passkey replaces the password for that sign-in. It is not a second step
after a password: the device and its unlock already make two factors, so a
passkey sign-in is never asked for a two-step code, and the
[two-step policy](#administrators) does not apply to it.

### Adding and managing

Under **Settings → Security → Passkeys**:

- **Add a passkey**: give it a name. With a password on the account, confirm
  the current password. Without one, the account needs a sign-in from the last
  10 minutes.
- **Rename** a passkey at any time.
- **Remove** a passkey: confirm your password. The last passkey cannot be
  removed while it is the only way to sign in. Add another sign-in method first.

### Signing in with a passkey

On the sign-in page, press **Sign in with a passkey**. Browsers that support
conditional UI also offer your passkey in the suggestions of the e-mail field.
Passkeys are discoverable, so no e-mail address has to be typed: the passkey
itself identifies the account.

### Requirements

- Browsers offer passkeys only on HTTPS, or on `localhost`. The Passkeys section
  says so when neither applies.
- A passkey belongs to the host name the browser used. When a base URL is set,
  that is its host name. The origin includes the port. If the host name changes,
  for example when you move to a new domain, existing passkeys stop working. Add
  them again.
- With the HTTPS listener (see [HTTPS, HTTP/2 and HTTP/3](../admin/05-reverse-proxy.md#https-http2-and-http3)),
  use its HTTPS address. Behind a proxy that terminates TLS, set an `https` base
  URL on the Admin page.

### Other places passkeys count

- A passkey sign-in is recorded with the method `passkey`, which the Users list
  on the Admin page shows in the **Sign-in** column.
- A passkey counts as a sign-in method. It satisfies the rule that you must link
  another sign-in method before you turn off password sign-in on the Admin page,
  and before you unlink your last provider.
- A passkey sign-in counts as the second step for the Admin pages, so no code is
  asked after it.
- Your data export lists passkey names and dates, never the keys. `db copy`
  copies passkeys too.

### Storage and security

- The server stores only the public key and metadata: name, dates and the sign
  counter, as JSON in the `passkeys` table. Public keys are not secret, so they
  are not encrypted. Each user has a random handle that identifies them to their
  passkeys. It says nothing about the person.
- The sign counter must not go backwards. If it does, the credential may have
  been copied: the sign-in is refused and recorded as `passkey_clone_warning`.
  Remove that passkey under **Settings → Security** if you think it was copied.
- The state of a registration or a sign-in is kept in a signed cookie that works
  once and is valid for 5 minutes. Nothing is stored for visitors who are not
  signed in.
- Failed passkey sign-ins count against the per-address limit (see
  [Storage and rate limiting](#storage-and-rate-limiting)). They are recorded as
  `passkey_login_failed`, rate-limited like other failed sign-ins.

The audit log records `passkey_added`, `passkey_removed`, `passkey_login_failed`
and `passkey_clone_warning`.

Passkeys cannot recover an account. If you lose the device, sign in another way,
with a password or a provider, or ask an administrator. See
[Limitations and security](../admin/11-limitations-and-security.md).

## Storage and rate limiting

Some values are encrypted in the database. See [Encryption](05-privacy-and-encryption.md) for
which ones and how to manage the key.

Failed password sign-ins are counted in the database, so every backend process on it
shares the counts: 10 per login name from one client address, 100 per login name
from all addresses together and 60 per client address in 15 minutes, after which
sign-in answers 429. A login name can therefore be locked for the address that
typed it wrong, not for its owner at another address. A login name longer than an
e-mail address (254 characters) is refused at once and counts against the client
address only. Every sign-up attempt counts against the client address too, and
hashing a new password (sign-up, a password change, an account added by an
administrator, a reset) waits for one of the few password slots like a check does:
a busy server answers 503. The address is the
visitor's: behind a reverse proxy, set **Trusted proxies** on the Admin page (see
[Running behind a reverse proxy](../admin/05-reverse-proxy.md)), or everyone
shares the proxy's address and its count. Limit sign-in attempts at the proxy as
well on a public deployment. Form posts are capped at 1 MiB. Writing an answer to a visitor may take two minutes (a slow reader is cut off); an export of all your data gets fifteen. Wrong second-step
codes are counted separately, as described in
[Two-step verification](#two-step).
