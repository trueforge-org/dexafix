# Limitations and security

- **Rate limiting is basic.** Failed password sign-ins are limited per login
  name and per address. The counts are kept in the database, so they survive a
  restart and are shared by all backend processes on it. On a public
  deployment, limit sign-in attempts at the reverse proxy too. See
  [Storage and rate limiting](../user/02-accounts-and-sign-in.md#storage-and-rate-limiting).
- **Height and names are not encrypted.** Protect the database
  file or Postgres database and its backups with disk or database encryption.
  Losing the encryption key makes the encrypted values unreadable. See
  [Encryption](../user/05-privacy-and-encryption.md).
- **Behind a proxy**, set **Trusted proxies** on the Admin page, or everyone
  shares the proxy's address and the forwarding headers are ignored. Trust only
  ranges that nothing else can send from. See
  [Running behind a reverse proxy](05-reverse-proxy.md).
- **The default HTTPS certificate** is trusted by no browser or app until someone
  adds the CA that issued it (or, without `secrets init`, the certificate itself),
  and browsers use HTTP/3 only with a trusted certificate. Use an uploaded
  certificate for public access. The private key of an uploaded certificate, or of
  one the api generated, is stored encrypted. There is no redirect from HTTP to
  HTTPS yet. See [The default certificate](05-reverse-proxy.md#default-certificate).
- **Whoever has `./secrets/ca_key` can pose as any website** to the devices that
  trust your CA. Only the `init` container, which has no network, reads it; keep
  the folder and its backups private. It opens nothing between the containers,
  whose certificates come from other CAs. A reverse proxy may mount
  `./secrets/proxy` and nothing else of that folder: whoever reads it can pose as
  this server's own names until the certificates expire.
- **Passkeys need HTTPS** (or `localhost`) in the browser, and belong to the host
  name the browser used, with the port in the origin. Changing the host name, for
  example moving to a new domain, makes existing passkeys unusable: each user
  adds them again. Passkeys cannot recover an account. A lost device needs another
  sign-in method or an administrator. See [Passkeys](../user/02-accounts-and-sign-in.md#passkeys-doc).
- **Password reset links are bearer credentials.** Anyone who reads the mailbox,
  or a reset link shown on the Admin page, can set a new password. Use STARTTLS
  or TLS for the SMTP server; the `none` option is only for a server on
  localhost. See [Password reset](../user/02-accounts-and-sign-in.md#password-reset).
- **E-mail addresses are not checked by default.** Somebody can sign up with
  another person's address and accept a [share](../user/08-sharing.md) meant for
  that person. Switch on
  [Require confirmed e-mail addresses](09-the-admin-page.md#admin-verify-email)
  when people you do not know can make an account.
- **What somebody saw cannot be taken back.** Stopping a share works on the next
  request, but the other person may have copied the data.
- **The Withings model fit sends the body service a user's birth date, sex and
  height** (and the user's id), for each user who switched on the Withings
  details, so that it can work out the age on the day of each reading. The body
  service uses them for that call and stores none of them. Keep the link to a
  body service in another process private, as for the other body calls. The
  fit is one sealed value among the settings. See
  [The Withings model](09-the-admin-page.md#withings-model-page).
- **Estimates are cached in memory** by the body service, per user, for the 32
  most recently used users, and recomputed when the data, the settings that
  matter or the date change. See [Estimate cache](../developer/03-estimation-details.md#estimate-cache).
- **Server-patched firmware was never flashed.** The server's YOW releases are
  byte for byte what YOW's own patcher makes (compared in CI), but no scale was
  tried with them, and YOW marks some releases as not yet tested on hardware.
  An image of a DexaFix recipe has no such comparison (one recipe ships, marked
  candidate). Flashing can make a scale unusable. See
  [Patching and checking](12-yow-scales.md#yow-firmware-patch).
- **Network isolation in Compose depends on the host.** On a Linux host the
  workers and web share no network, and Docker (tested: Engine 29.10) does not
  let one bridge network reach the container addresses of another. The YOW gateway's way out is closed only in
  part by the Compose file; add the two firewall rules in
  [The YOW gateway's network](06-split-deployment.md#the-yow-gateways-network).
  Docker Desktop does not isolate the gateway or web's published port. A port
  published on all addresses (`0.0.0.0`) is reachable from containers with a way
  out, as from any other client.
- **The internal link carries sessions, passwords and the TLS private key.** In
  a [split deployment](06-split-deployment.md) the web process calls the api
  process over it. The service secret says which web process may call, but it
  does not encrypt the link. Keep the link on a private network: a Docker or
  Compose internal network, or the Kubernetes cluster network. Across hosts, use
  TLS through a service mesh or a tunnel. DexaFix warns at start when the
  backend URL is plain HTTP to an address that is not private. The api process
  never trusts `X-Dexafix-*` headers on the public listener. Personal access
  tokens and Basic authentication work only on the public API. Sealed cookies
  and keys stay in the api process; the single-use nonces are in the database.
- **Mutual TLS is available for the internal link, and recommended across
  hosts.** It encrypts the link and requires a client certificate in addition to
  the service secret. See [Mutual TLS](06-split-deployment.md#mutual-tls-between-web-and-api).
- **State is in the database, not in the process.** Failed-attempt lock-outs,
  single-use nonces (a sealed sign-in value can be spent once, on any backend)
  and the status of Strength Level syncs are stored in the database, so several
  backend processes on one database agree. A sync itself runs on the backend
  that started it; if that backend dies, the status is reported as interrupted
  after 2 minutes. What stays in memory is only a cache (the estimates) and the
  de-duplication of noisy audit events. See
  [Running more api processes](06-split-deployment.md#running-more-api-processes).
- **Load budgets are per listener.** The public API admits 32 requests at once,
  queues 64 and allows 20 requests per second per client. The internal listener
  admits 128 at once, queues 256 and allows 50 per second per client. Excess
  requests get 503 or 429 with `Retry-After`. The budgets keep a flood on the
  public API from starving the internal one. See
  [Split deployment](06-split-deployment.md#running-more-api-processes).
- **Messages that follow a redirect are signed.** The notice a page shows after
  you save something comes in the address (`?msg=`) with a signature made from
  the service secret that the web and api processes share. A link somebody made
  up has none, and its text is not shown. After a change of the first line of
  the service secret, a message from before it is dropped, which is harmless.
- **Sign-in providers are fetched with care, and not by the api process.** An
  `oidc` [worker](07-workers.md) reads a provider's OpenID discovery document and
  signing keys and swaps the code of a sign-in; no answer of a provider is read
  beyond 1 MiB. The api process keeps what the worker found and checks every ID
  token itself against those keys (signature, issuer, audience, expiry and the
  nonce of the sign-in), so a token is never trusted because a worker passed it
  on. A token signed with a key the stored set lacks is refused and queues a
  refresh of the keys, at most once a minute per provider; the keys are also
  fetched again once a day. The result of a code exchange is kept encrypted with
  its job and is cleared as soon as the sign-in has read it. The state of a provider sign-in is in a `SameSite=Lax`
  cookie (only Apple, which answers with a cross-site POST, gets `SameSite=None`),
  and the state of a Withings connection is sealed and good for one callback.
- **The api process makes no outgoing connection.** The sign-in providers and
  the mail server an administrator configured are reached by the `oidc` and
  `mail` [workers](07-workers.md), so the api container can run without any route
  to the internet (the Compose file keeps it off the `egress` network). The
  connections of those workers are checked when they are made, on the address the
  name resolved to. Cloud metadata services and other
  link-local addresses (`169.254.0.0/16`, `fe80::/10`, `fd00:ec2::254`,
  `100.100.100.200`) are always refused, and so are redirects to them. Private
  networks (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `100.64.0.0/10`,
  `fc00::/7`) are refused unless an administrator turns on the setting for that
  kind of connection: **Allow sign-in providers on private network addresses** or
  **Allow the mail server on a private network address**. The two are separate,
  and turning one on does not open the other. A server on the same machine
  (`localhost`) is always allowed. A failed connection is reported to
  the administrator without what the other end answered; the details are in the
  server log. The `oidc` worker uses the proxy from `HTTPS_PROXY` and the like
  only when private network addresses are allowed for providers, because the check
  applies to the proxy, not to the address behind it. The other workers (Withings,
  Strength Level) refuse private, link-local and metadata addresses too, follow
  at most ten redirects and never one from `https` to `http`; behind a proxy
  (`HTTPS_PROXY`) they may dial the proxy's private address. Without a running
  `oidc` worker nobody can sign in with a provider, and without a `mail` worker
  no e-mail goes out; the api process never falls back to connecting itself.
- **Scale, firmware and household actions do not ask for the password again.**
  Pairing a bridge, flashing, setting a scale's server, enrolling or removing a
  scale, firmware changes, household owner changes, moving readings and imports
  need only a signed-in session, plus a two-step code for an account that has
  two-step verification. Somebody who holds a signed-in browser or a stolen
  session can do them. Turn two-step verification on, at least for
  administrators and household owners.
- **Sensitive changes need a recent sign-in when there is no password.** A user
  who signs in with a provider or a passkey only, or any user while password
  sign-in is off, must have signed in within the last 10 minutes to make a
  personal access token, link another sign-in method or change the e-mail
  address. Users with a password confirm it instead.
- **Wrong passwords and codes are counted before they are checked,** per account
  (login name, second-step code, password confirmation), so guesses sent in
  parallel cannot all pass the limit. A correct answer clears the count. The
  per-address count only counts failures, so many people behind one proxy are not
  charged for right answers. Password checks (sign-in, confirmation and Basic
  credentials) share a few slots; when all are busy a request waits a moment and
  then gets a "busy" answer without counting as a failed attempt.
