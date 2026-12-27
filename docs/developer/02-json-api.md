# JSON API

All routes are under `/api/v1`. Bodies are JSON, and unknown request fields are
rejected. Errors have the form `{"error": "..."}`.

The public API is served by the api process's public listener (`--listen`, port
8080 by default). In `serve` it is the same listener as the web app. In a
[split deployment](../admin/06-split-deployment.md), the reverse proxy sends `/api/` to
that listener. `/internal/v1` is the private link between the web process and
the api process. It is not a supported API and can change between releases.

Every request must be authenticated, except `GET /healthz`, `GET /api/v1/info`,
`POST /api/v1/app/token` (see [The phone app](#api-app)) and static files.
Responses are 401 when the request is not authenticated, and 403 when the
user's role is not enough. See [Authentication](#authentication).

The administrator endpoints (`GET` and `POST /users`, `GET /audit`) do not take the
session cookie of an administrator who has two-step verification on: the Admin pages
ask that administrator for a code again, and the cookie that proves it never reaches
the API. Such an administrator uses an access token (403 otherwise).

| Method | Path                            | Description                                                                                                                                             |
| ------ | ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/users`                        | List users. Administrators only. Each has `username`, `first_name` and `last_name`; `name` repeats the username for scripts written for v0.0.1. |
| POST   | `/users`                        | Create a user. Administrators only. Body: `{"username": "...", "email": "...", "password": "..."}`. `username` and `email` are required and unique; a taken username is 409. `password` is optional. |
| GET    | `/users/{id}/dexa-scans`        | List DEXA scans.                                                                                                                                        |
| POST   | `/users/{id}/dexa-scans`        | Add a scan. `measured_at` is required (RFC 3339), unless `taken_at` (RFC 3339, optional: when the scan was done) is given, which then sets the date. `taken_at` must fall on the date of `measured_at` in your time zone. Optional context: `facility` and `scanner` (text, 100 characters each), `fasted` and `loaded_last_day` (booleans) and `phase` (`fasting`, `psmf` or `steroid_bulk`). A scale reading takes the same `fasted`, `loaded_last_day` and `phase`. An unknown phase is refused with 400.                                                                                                       |
| GET    | `/users/{id}/scale-readings`    | List scale readings.                                                                                                                                    |
| POST   | `/users/{id}/scale-readings`    | Add a batch: a JSON array of up to 5000 readings.                                                                                                       |
| GET    | `/users/{id}/measurements`      | List measurements: every value an integration returned. Optional `kind`. See [Measurements](#api-measurements).                                             |
| GET    | `/users/{id}/settings`          | Athlete-mode default, method ranking and the two [estimate switches](../user/03-estimates.md#estimate-switches).                                        |
| PUT    | `/users/{id}/settings`          | Replace them. Body: `{"athlete_default": true, "method_ranking": [...], "weight_smoothing": true, "dexa_calibration": true}`. A switch left out keeps its value. |
| GET    | `/users/{id}/export/profile`    | Download settings and personal details (JSON file). See [Your data](../user/02-accounts-and-sign-in.md#data-export).                                                                        |
| GET    | `/users/{id}/export/data`       | Download all scans, readings and measurements (JSON file).                                                                                                            |
| GET    | `/users/{id}/audit`             | Events about your account, newest first.                                                                                                                |
| GET    | `/audit`                        | The whole audit log. Administrators only.                                                                                                               |
| GET    | `/users/{id}/estimates`         | Daily estimates and calibrations (`factors`: the fat-free mass factor per scan and group; `offsets` is deprecated and always empty).                   |
| POST   | `/users/{id}/import/{provider}` | Import from a provider. Optional `since` and `day` query parameters.                                                                                    |
| GET    | `/info`                         | No sign-in: `{"product":"dexafix","api":1,"features":["app-sign-in"]}`. See [The phone app](#api-app).                                                   |
| GET    | `/me`                           | Who you are: `id`, `username`, `first_name`, `last_name`, `timezone`, `weight_unit` (`kg`, `lb` or `st`), `height_unit` (`cm` or `ft`) and `scope` (`app` or `full`). |
| POST   | `/app/token`                    | No sign-in: exchange a sign-in code of the phone app for a token.                                                                                        |
| DELETE | `/app/token`                    | Delete the app token the request uses. 403 for any other credential.                                                                                    |

Requests with a body must say `Content-Type: application/json`; another type is a
415 (a request with no `Content-Type` at all is still read, as before). A request that a browser marks as coming from another origin (it sends `Origin`
or `Sec-Fetch-Site`) is refused with a 403 unless it comes from the base URL set on
the Admin page, so a web page of another site cannot act as the signed-in user.
Scripts and tools send neither header and are not affected.

Scans and readings cannot be deleted through the API, and personal access tokens
cannot be created or revoked through it. Use the web interface for those (only
[the phone app](#api-app) gets and deletes its own token through the API). Changing a
password revokes all of the user's access tokens, and so does an administrator
setting it or a password reset, so create new tokens afterwards if you use the API.
The administrator's two-step code for the Admin pages does not apply here: API
calls use access tokens.

The list endpoints (`dexa-scans`, `scale-readings` and `measurements`) return the newest
first and are paged. Query parameters: `limit` (default 1000, at most 10000),
`before` (the cursor from the previous page), `since` and `until` (RFC 3339 or
`YYYY-MM-DD`, inclusive; a plain date as `until` covers that whole day). When
there are older items, the response has an `X-Next-Cursor` header; pass its
value as `before` to get the next page. The body stays a plain JSON array. The
scale page in the web interface shows 100 readings at a time. The export
endpoints always return everything.

Batch readings with an `external_id` are upserted on `source` and
`external_id`, so repeated imports do not duplicate. Readings without a
`source` get `manual`. A `source` is 1 to 32 characters of `a-z`, `0-9`, `_` and
`-`; an `external_id` is at most 128 characters; `measured_at` is required and
lies between 1900-01-01 and tomorrow (the same for scans). A
batch that breaks one of these is refused as a whole with a 400 that names the
item. Do not use the name of a provider (`withings`) for readings of your own: the
next import from that provider treats them as its own and may replace them. Once
you have connected a provider, a batch with its name as the `source` is refused
with a 400; before that the name is still accepted, as it always was. The names
`yow` and `review` are reserved for the server and always refused with a 400.

Readings also take `method` (`scale` by default, or `hydrostatic`, `bodpod`,
`caliper`, `tape`, `visual-ai`, `manual-entry`) and `athlete_mode`. When `athlete_mode` is left
out, the user's default applies. A re-import never changes the method or athlete
mode column of a stored reading. For a `withings` or `yow` reading with a known
`meta.fm`, the `athlete_mode` returned follows it (4 is athlete mode, 3 and 5 are
not), unless a person gave the mode: then `athlete_set` is true. In `method_ranking`, methods you leave out follow in
the default order.

```bash
export DEXAFIX_TOKEN=dxf_...   # personal access token from Settings, Security
export DEXAFIX_USER=...        # your user id: the number in the address of your pages, /u/<id>/

curl -s -X POST localhost:8080/api/v1/users \
  -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"username": "alice", "email": "alice@example.com"}'

curl -s -X POST localhost:8080/api/v1/users/$DEXAFIX_USER/dexa-scans \
  -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"measured_at": "2026-03-01T08:00:00Z", "weight_kg": 80.0}'

curl -s -X POST localhost:8080/api/v1/users/$DEXAFIX_USER/scale-readings \
  -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '[{"measured_at": "2026-03-01T07:00:00Z", "weight_kg": 82.0}]'

curl -s -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  localhost:8080/api/v1/users/$DEXAFIX_USER/estimates
```

## Estimates and their uncertainty {#api-estimates-smoother}

The fat-free mass is estimated by the [Kalman smoother](11-kalman-smoother.md) (unless the user switched
`dexa_calibration` off: then there is no `smoother`, `calibrations` is empty and only the bone mass has an `sd`), so
`GET /users/{id}/estimates` has
three things besides the values (they are missing only for a user with no reading that has a weight and a fat-free mass, and no scan).

- **`sd`** on a day's `bone_mass_kg` is always sent, scan or not (see [the bone mass](03-estimation-details.md)). `sd` on a day's `fat_free_mass_kg`, `fat_mass_kg`, `fat_ratio_pct` and `lean_mass_kg`: the standard
  deviation of the value, in the unit of the value (points for the body fat %). About two days in three the true
  value is within one `sd` of `value`. Other values have none, and `lean_mass_kg` combines the fat-free mass's and the bone mass's.
- **`scan`** on those four values on a day with a DEXA scan: what the scan itself said. The `value` is the
  model's best value for that day, which is near the scan but not the scan, and `origin` is still `dexa`. The
  weight, bone mass and the other values of the scan are the scan's own and have no `scan`.
- **`smoother`** beside `days` and `calibrations`: `iterations` (fitting rounds), `scans` (scans that were
  observations), `share_drift`, `bias_drift` and `dexa_noise` (standard deviations, as a fat-free share: 0.01 is one
  point of body fat %), and per scale `groups[]` with `method`, `athlete_mode`, `fat_plus5` (only on the group of fat method 5), `readings`, `noise`, and `bias` and
  `bias_sd` on the last day. A scale that reads body fat 2.7 points too low has a `bias` of +0.027. With the administrator's [Forbes prior](11-kalman-smoother.md#kalman-forbes) on, `forbes_strength` (0 to 1) is how much weight the rule got for this user, fitted on their own data; it is absent otherwise. The `calibrations`
  are returned for information only: nothing is multiplied by them.

```json
{"date": "2026-03-01T00:00:00Z", "values": {"fat_ratio_pct": {"value": 21.4, "origin": "dexa", "sd": 0.52, "scan": 22.1}}}
```

## Authentication

Send one of these with each request:

- `Authorization: Bearer <personal access token>`. Tokens start with `dxf_`.
  Create them under Settings, Security. A token is shown once and stored only as a hash.
  It works for the API only.
- `Authorization: Bearer <ID token>` from an OpenID Connect or Sign in with
  Apple provider, for an account linked to that provider. The token must be a
  JWT signed by the provider and issued for this application's client ID.
  Opaque access tokens are not accepted.
- HTTP Basic with the e-mail address and password, while password sign-in is
  on:

  ```bash
  curl -s -u you@example.com:password localhost:8080/api/v1/users/$DEXAFIX_USER/estimates
  ```

  This is refused for an account with two-step verification on, or required by
  an administrator, because a password alone is not enough for it. Such accounts
  use a personal access token.

- The browser session cookie, set when you sign in on the website.

The administrator routes of the API (`/users` and the like) accept the token of
an administrator without the second proof the Admin pages ask for. Treat an
administrator's token like their password: create it only where you need it, give
it an expiry and delete it when it is no longer used.

A user can reach only their own `/users/{id}/...` routes. Other ids answer 404.
`GET /users` and `POST /users` are for administrators only.

## The phone app {#api-app}

A phone app signs in through the browser, with the authorization code flow and
PKCE (`S256`, RFC 7636 and 8252). The app never sees a password.

1. It opens `/app/authorize?challenge=...&state=...&device=...` on the web
   address. `challenge` is the base64url SHA-256 of a verifier (43 characters),
   `state` 16 to 128 characters of `A-Z`, `a-z`, `0-9`, `_` and `-`, and `device`
   a name of 1 to 64 characters without control characters. Anything else is a
   400 page.
2. The person signs in if needed, and presses **Allow** or **Cancel**. Allowing
   asks for the password (and a two-step code, when the account has one) if the
   sign-in is more than 10 minutes old. An account without a password signs in
   again instead.
3. The page that follows leads to
   `dexafix://signed-in?code=...&state=...`, or to
   `dexafix://signed-in?error=access_denied&state=...`, by a link and a
   `Refresh` header.
4. The app sends `POST /api/v1/app/token` with `{"code": "...", "verifier": "..."}`
   (the verifier is 43 to 128 characters of `A-Z`, `a-z`, `0-9`, `.`, `_`, `~`
   and `-`). The answer is `{"token": "dxf_...", "expires_at": "...", "user": {...}}`,
   where `user` is what `GET /me` answers.

A code is valid for one minute and works once: the first try spends it, also
with a wrong verifier. It stops working when the session that allowed it ends,
for example by signing out or changing the password. Every refusal is the same
400. After 60 failed tries in 15 minutes from one address the answer is 429.

The token is **read-only** (scope `app`) and lasts one year. It opens only
`GET /info`, `GET /me`, `GET /users/{id}/estimates` (with `ETag` and
`If-None-Match`) and `DELETE /app/token`. Everything else answers 403 with
`{"error":"this token cannot do that"}`, also for an administrator. It is
listed under Settings, Security with the device's name, and can be revoked there.

## Measurements {#api-measurements}

`GET /users/{id}/measurements` lists what an integration (today Withings) returned for each
measure group: blood pressure, temperature, pulse wave velocity, ECG intervals and every other
value, including the body composition values of a weigh-in. Measurements are read-only in the API:
they cannot be added or deleted here, and they never change the estimates. The list is paged like
the other lists. The optional `kind` parameter is one of `scale`, `blood_pressure`, `temperature`
and `other`; another value is a 400.

```json
{
  "id": 12, "user_id": 2, "measured_at": "2026-03-01T08:30:00Z",
  "source": "withings", "method": "device", "kind": "blood_pressure", "external_id": "1234567",
  "values": {"systolic_bp_mmhg": 123, "diastolic_bp_mmhg": 81, "heart_pulse_bpm": 64},
  "raw": {"grpid": 1234567, "attrib": 0, "date": 1772353800, "category": 1, "measures": []},
  "created_at": "2026-03-02T06:00:00Z"
}
```

- `kind` is decided by the server from the values, never by the source: `blood_pressure` when there
  is a systolic or diastolic value, otherwise `temperature` when there is a temperature, otherwise
  `scale` when there is a body composition value, otherwise `other`.
- `method` is `device`, or `manual-entry` for a value typed into the Withings app.
- `values` uses the keys in [Measurements](../user/06-scans-and-readings.md#measurements), in real
  units. A type without a name there is kept under `withings_type_<code>` (with `_p<n>` for a body
  position), as Withings sent it. A value of a body segment is kept under a key that names the
  segment (`fat_mass_trunk_kg`, `muscle_mass_left_leg_kg`); measurements stored by an earlier
  version are renamed to these keys when the database is opened.
- `meta` holds what the source says about each value, under the same keys as `values`: `algo` (the
  version of the algorithm that calculated it, four bytes in one number: 218300672 is 13.3.1.0),
  `fm` (an undocumented flag), `position`, `algo_params`, `app_platform` and `app_version`. A value
  without any of them has no entry. `device` is the device that made the measurement (`id`,
  `model`, `model_id`), `timezone` the one the source recorded and `attrib` its attribution code.
  The fields are described in [Withings API notes](09-withings-api-notes.md). A scale reading
  carries `device` and the `meta` of its weight too.
- `meta.<key>.fm` is the fat method, the body-fat calculation selected for the person, and `fat_method`
  names it (`none`, `standard`, `athlete`, `standard_plus_5`; absent for an unknown number). The server
  works `fat_method` out from `fm` and ignores one that is sent. See
  [the API notes](09-withings-api-notes.md#fm) for how sure this is.
- `raw` is the group as the source sent it, with every field and every measure, including the
  undocumented ones, and is left out when it is larger than 16 KiB. `meta`, `device`, `timezone`
  and `attrib` are read from the whole group, so they are there when `raw` is not.
- `(source, external_id)` is unique per user, so a repeated import replaces a measurement instead
  of adding one. An id of the heart calls has a prefix: `ecg:<id>` (an ECG), `activity:<date>` (the
  daily heart rate) and `sleep:<id>` (a night); their values are `ecg_afib_class` (0 negative, 1
  positive, 2 inconclusive), `ecg_heart_rate_bpm`, `activity_hr_*`, `sleep_hr_*` and `sleep_rr_*`.
  The ECG signals and the heart rate through a day are kept as series, which the API does not list.

## Import endpoint

```bash
curl -s -X POST -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  'localhost:8080/api/v1/users/$DEXAFIX_USER/import/withings?since=2026-01-01T00:00:00Z'
curl -s -X POST -H "Authorization: Bearer $DEXAFIX_TOKEN" \
  'localhost:8080/api/v1/users/$DEXAFIX_USER/import/withings?day=2026-03-01'
```

- `since` is an RFC 3339 timestamp. It limits a bulk import to measurements at
  or after that time.
- `day` is a date such as `2026-03-01`. It re-imports that day. When `day` is
  set, `since` is ignored.

A successful import returns counts:

```json
{"provider":"withings","imported":3,"updated":0,"unchanged":12,"removed":0,"skipped":0}
```

`skipped_days` (a list of `YYYY-MM-DD`) appears only when `skipped` is above
zero. `measurements_imported`, `measurements_updated` and `measurements_removed` count the
[measurements](#api-measurements) the same way and appear only when they are above zero.

| Status | Meaning                                         |
| ------ | ----------------------------------------------- |
| 400    | `since` or `day` is malformed.                  |
| 404    | Unknown provider or user.                       |
| 409    | The user has not connected the provider.        |
| 501    | The server has no credentials for the provider. |

## Other routes

- `GET /healthz` returns `ok`.
- `GET /u/{id}/integrations/{provider}/connect` starts OAuth. The provider then
  calls `GET /integrations/{provider}/callback`. The callback is not per user,
  because Withings accepts one redirect URL. A short-lived cookie set by
  `connect` identifies the user. Both return 404 when the provider is unknown
  or not configured.
- `POST /u/{id}/integrations/{provider}/disconnect` forgets the user's tokens.
