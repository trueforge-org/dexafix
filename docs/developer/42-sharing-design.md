# Sharing health metrics: design {#sharing-design}

Status: **in progress**. A user shares chosen health metrics with somebody by e-mail address. Somebody without an account gets an invitation, and the share waits until they join or it expires. The recipient reads the data under **Friends**; the owner manages it under **Settings → Shares**.

## Decisions

| Topic | Decision |
| --- | --- |
| Closed sign-up | an administrator setting lets a share invitation create an account, for the invited address only; off by default |
| Accepting | through the e-mailed link or in the app |
| E-mail verification | an administrator setting, off by default. While it is on, signing in stops until the address is confirmed; administrators are exempt |
| History | the owner chooses: everything, or from a start date |
| Expiry | an unanswered share after 30 days; an accepted one when it is revoked, or at an optional end date |
| Metrics | body values one by one, health data by section, DEXA scans as one |

## States of a share

There is one share per owner and address.

| State | Meaning | Ends by |
| --- | --- | --- |
| `pending` | waits for an answer | accept, decline, revoke, or 30 days after it was last sent |
| `active` | the recipient reads the data | revoke, the recipient removing it, the end date, or either account being deleted |
| `declined` | the recipient said no; the owner cannot invite this address again for 30 days | purge after those 30 days |

## Rules

- **Only an account with the invited address** can see a pending share, accept it or decline it in the app. The address is compared through its keyed hash. Declining through the link needs no account.
- **A link is a bearer credential.** Whoever holds a forwarded one sees the sender's name, the invited address and which metrics, and can decline. It gives no data, unless the address has no account and the holder can make one with it.
- **While verification is on**, an unconfirmed address sees no pending share and can answer none in the app.
- **While verification is on**, accepting also needs a confirmed address, because an address can be changed during a session. While it is off, somebody who registered with another person's address can accept a share meant for that person. This is a known limitation.
- **Opening the link** while signed in to the account with that address confirms the address.
- **Every read checks the share again** and then asks the body service with a read token for the owner. The main backend filters before it answers, so the web process never receives a value that is not shared.
- **What is derived from older data:** an estimate on or after the start date is calculated from everything the owner has, also from before it. The nights of a Sleep mat hold times, durations and the two scores, not the heart, breathing or atrial fibrillation values.
- **Never shared:** raw scale readings, notes, sleep audio clips, Withings details, impedance and phase, birth date, height and sex.
- The answer to a new share does not say whether the address has an account.
- A guest or child profile neither shares nor receives.
- Creating a share, or adding metrics or history to one, asks for a recent second-factor code from an account that has one.

## Data

Migration `00018_shares.sql` of the main store:

- `data_shares`: `id` (random), `owner_id`, `recipient_id` (set when accepted), `recipient_email` (sealed), `recipient_lookup` (the keyed hash of `users.email_lookup`), `state`, `metrics`, `since`, `ends_at`, `token_hash`, `created_at`, `expires_at`, `answered_at`, `viewed_at`. Unique on (`owner_id`, `recipient_lookup`).
- `users.email_verified_at`, cleared by the statement that changes the address.
- `email_verifications`: `token_hash`, `user_id`, `email_lookup` (a link proves only the address it was mailed to), `expires_at`.
- `data_shares.signed_up_at`: the link made an account, so it makes no second one until it is sent again.

The list of metrics that can be shared is `pkg/models/sharemetrics.go`.

## Limits

| What | Limit |
| --- | --- |
| Invitations and resends | 10 per owner per day, 2 of them to one address |
| Confirmation mails | 10 per account per day |
| Pending shares | 20 per owner |
| Mails to one address | 3 per day, over all owners |

The daily limits are kept as events of the audit log (`share.mail`, with a keyed hash of the address).

## The link of a signed-out visitor

Opening a link signed out sets a sealed cookie for one hour. It lets `signupAllowed` open an account for the invited address while accounts are closed, if the administrator allows that, and `arriveFromShare` in `completeSignIn` leads the person to Friends and confirms the address. The cookie is `SameSite=Lax`, so the cross-site form of Sign in with Apple does not bring it.

## The e-mail

It names the sender and holds the link, built from the configured base URL only. It has no metric, no value and no free text of the sender. Without SMTP and a base URL no new share can be made; the existing ones keep working.

## E-mail verification

The check is in `completeSignIn`, before a session is made, so it covers passwords, providers, passkeys and password resets. Basic credentials and ID tokens of a provider on the public API are refused too. Sessions and access tokens that exist go on. A password reset of an unconfirmed account removes its passkeys and linked providers, which could belong to whoever typed the address. An address that a sign-in provider verified counts as confirmed. An account without an address has nothing to confirm. An administrator can confirm an address by hand, and the setting can only be switched on while e-mail works.

## Not included

The public API (`/api/v1`) has no routes for shares.
