# Running behind a reverse proxy

DexaFix speaks plain HTTP. For HTTPS, put a reverse proxy such as nginx, Caddy
or Traefik in front of it, and bind DexaFix to a private address so that
nobody can bypass the proxy: `--listen 127.0.0.1:8080`. DexaFix can also serve
HTTPS itself, see [HTTPS, HTTP/2 and HTTP/3](#https-http2-and-http3).

A proxy hides two things from the app: who the visitor is (every connection
comes from the proxy) and whether they used HTTPS. The proxy passes both on in
the `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` headers. Any
visitor can send those headers too, so DexaFix only believes them on
connections from the trusted proxies. From everyone else they are ignored, and
a warning is logged once.

## Trusted proxies and base URL

Both are set on the Admin page, under **Network and retention**. They are stored
in the database, not in flags, and take effect at once without a restart.

| Setting             | What it does                                                                                                                              |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| Trusted proxies     | Comma-separated addresses or CIDR ranges of your proxies, such as `127.0.0.1,10.0.0.0/8`. The keyword `loopback` stands for `127.0.0.0/8` and `::1`; `private` adds the RFC 1918 ranges and `fc00::/7`. Empty trusts nobody. |
| Base URL            | The public address, scheme and host only (no path), such as `https://dexa.example.com`. Optional when the proxy forwards `Host` and `X-Forwarded-Proto` correctly; set it for a fixed, predictable address. Saving it is accepted only while you use that address, so a typo cannot lock you out. |

What changes when the proxy is trusted:

- **Sign-in limits and the audit log** use the visitor's address. Without this,
  everyone shares the proxy's address: one person's failed sign-ins would block
  everybody, and the audit log would show only the proxy.
- **Cookies are marked `Secure`** and `Strict-Transport-Security` is sent, as
  soon as the visitor used HTTPS (as reported by the proxy), or the base URL is
  `https`.
- **Sign-in provider callback URLs** (the ones to register at your identity
  provider, shown on the Admin page) are built from the base URL, or else from
  `X-Forwarded-Proto` and the host.
- **Form posts pass the same-origin check.** The browser's `Origin` has to match
  the host it visited, which is why the proxy must pass the original host, either
  as `Host` or as `X-Forwarded-Host`, or you set the base URL.
- **Passkeys** need HTTPS in the browser, and belong to the host name the browser
  uses. Behind a proxy that terminates TLS, set an `https` base URL. See
  [Passkeys](../user/02-accounts-and-sign-in.md#passkeys-doc).

For the address, the app reads `X-Forwarded-For` from the right: it skips every
address that belongs to a trusted proxy, and the first address after that is
the visitor. Anything the visitor wrote further left is never used. Make sure
the proxy appends to this header instead of passing along what the client sent.
Without `X-Forwarded-For`, `X-Real-IP` is used.

## Examples

Examples, assuming DexaFix listens on `127.0.0.1:8080` on the same machine:

```text
# nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}

# Caddy: forwards the headers by default
dexa.example.com {
    reverse_proxy 127.0.0.1:8080
}

# Traefik (docker labels)
traefik.http.routers.dexa.rule=Host(`dexa.example.com`)
traefik.http.routers.dexa.tls=true
traefik.http.services.dexa.loadbalancer.server.port=8080
```

On the Admin page, set **Trusted proxies** to `loopback` and **Base URL** to
`https://dexa.example.com`, then start DexaFix with:

```sh
dexafix serve --listen 127.0.0.1:8080
```

In Docker, the proxy reaches the app from the network's bridge address, so use
the network's range, or `private`. Only trust ranges that nothing but your
proxies can send from.

DexaFix must be served from the root of its host. A sub-path such as
`example.com/dexa/` is not supported. If you use Withings, the redirect URL on the Admin page
has to be the public callback address, for example
`https://dexa.example.com/integrations/withings/callback`.

## YOW scales

Scales that run YOW firmware talk to a gateway of their own, on a host name of
their own, with limits on the certificate that the usual recipes do not meet.
See [Behind a reverse proxy](12-yow-scales.md#yow-proxy) for Caddy, Traefik,
Nginx Proxy Manager and TCP passthrough. If the gateway uses a certificate of
[your own CA](#default-certificate), let the proxy pass its HTTPS through.
Nginx Proxy Manager can do that
[next to its other sites](12-yow-scales.md#yow-proxy-npm-passthrough). A proxy that ends
HTTPS can [mount that certificate](#proxy-certificates) instead.

Withings Sleep mats (WSM02) are served by the same gateway on a host name of
their own; see [Withings Sleep mats](13-wsm02-sleep-mats.md) and
[their proxy entry](#wsm02-proxy).

## Withings Sleep mats (WSM02) {#wsm02-proxy}

Withings Sleep mats (WSM02) are served by the same YOW gateway as scales, on a
host name of their own. The server side, firmware and settings are in
[Withings Sleep mats](13-wsm02-sleep-mats.md). Mat support is still being built
and has not been tested on a real mat.

The mat is a TLS 1.3 client. OpenThings reports that it uses X25519 and
`TLS_CHACHA20_POLY1305_SHA256`, but DexaFix has not checked this on a real mat.
The gateway's own `--yow-tls-listen` is the scale profile (TLS 1.2, ECDSA
P-256); there is no WSM02 TLS profile for it yet. Terminate TLS 1.3 at the proxy
and forward plain HTTP/1.1 to `--yow-listen` (port 8090 in Compose), keeping the
`Host` header. Use the WSM02 certificate from
[the proxy store](#proxy-certificates), which `DEXAFIX_WSM02_TLS_NAMES` and
`init` make.

The proxy must:

- offer TLS 1.3 (prefer X25519 and ChaCha20-Poly1305 where it can be set);
- speak HTTP/1.1 and keep the connection alive: the mat sends `/session` on the
  connection of `/once`;
- leave the reply's `Content-Length` and `Connection: keep-alive` intact: the
  mat's parser refuses a length with `Connection: close`;
- accept chunked request bodies of at least 512 KiB (the CSV upload);
- forward the mat's `Host` header unchanged and set `X-Forwarded-For` and
  `X-Forwarded-Proto https` (or use the PROXY protocol), with the proxy's
  address or range in **Trusted proxies**;
- not redirect HTTP to HTTPS on this host, not ask for a sign-in and not answer
  with HTML error pages: the mat expects JSON.

The recipes below were not run against a real mat either.

### nginx {#wsm02-proxy-nginx}

```nginx
server {
    listen 443 ssl;
    server_name wsm02.example.com;

    ssl_certificate     /dexafix-certs/wsm02/fullchain.pem;
    ssl_certificate_key /dexafix-certs/wsm02/privkey.pem;
    ssl_protocols       TLSv1.3;
    # With OpenSSL 1.1.1 or newer; remove if this nginx does not know it.
    ssl_conf_command    Ciphersuites TLS_CHACHA20_POLY1305_SHA256;
    ssl_ecdh_curve      X25519;

    client_max_body_size 1m;

    location / {
        proxy_pass http://yow:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}
```

Leave `proxy_buffering` at its default, on, so the reply keeps its
`Content-Length`; nginx accepts the mat's chunked request body and passes it on.

### Caddy {#wsm02-proxy-caddy}

```text
{
    auto_https disable_redirects
}

wsm02.example.com {
    tls /dexafix-certs/wsm02/fullchain.pem /dexafix-certs/wsm02/privkey.pem {
        protocols tls1.3
    }
    reverse_proxy yow:8090
}
```

Caddy forwards the `Host`, accepts HTTP/1.1 with keep-alive and chunked request
bodies by default, and keeps the upstream `Content-Length`. For Traefik, give
the mat's Host a `websecure` router with TLS options whose `minVersion` and
`maxVersion` are `VersionTLS13`, no redirect middleware, and a service at
`http://yow:8090`.

### Live stream and UDP {#wsm02-proxy-udp}

The live stream uses UDP, which an HTTP reverse proxy does not carry. Start the
gateway with `--yow-live-listen :8446` (`DEXAFIX_YOW_LIVE_LISTEN`) and publish
UDP port 8446 directly to the gateway host (`8446:8446/udp`), or forward it at
the firewall. The mat is told an IPv4 address and port (`wsm02_live_target`, no
host name; port 8446 if omitted), so do not point it at the proxy's name for
that traffic. The Compose file does not enable the UDP listener or publish the
port yet, and there is no live view page in DexaFix yet. See
[Withings Sleep mats](13-wsm02-sleep-mats.md#wsm02-live).

## PROXY protocol

The PROXY protocol (HAProxy versions 1 and 2) passes the visitor's address on
the TCP connection itself, before any HTTP. Use it with a balancer that works at
TCP level and adds no `X-Forwarded-For` header.

Turn on **Accept the PROXY protocol from the trusted proxies** on the Admin page.
It needs trusted proxies. With it on:

- A connection from a trusted proxy may start with the header. The address in it
  becomes the visitor's address. The header is optional there, so a balancer
  that does not send it cannot lock anyone out.
- A connection from any other address may not start with the header. It is
  refused, so nobody can claim an address.
- With the setting off, connections pass through untouched.

It applies to the plain and the HTTPS listener, and to each new connection at
once. The header does not say whether the visitor used HTTPS, so set an `https`
base URL to get `Secure` cookies.

HAProxy terminates TLS and sends the address with `send-proxy-v2`:

```text
# haproxy.cfg
frontend dexa
    mode http
    bind :443 ssl crt /etc/haproxy/dexa.pem
    http-request set-header X-Forwarded-Proto https
    default_backend dexa

backend dexa
    mode http
    server dexa 127.0.0.1:8080 send-proxy-v2
```

An AWS Network Load Balancer works at TCP level and adds no headers. Use a TCP
listener on port 443, forward it to a target group on port 8443 (the HTTPS port
of DexaFix, with a certificate you upload on the Admin page), and turn on
**Proxy protocol v2** for the target group. Trusted proxies must cover the
addresses the load balancer connects from, for example your VPC range.

nginx passes TCP through with the `stream` module and sends the address with
`proxy_protocol on`:

```text
# nginx.conf, stream context
stream {
    server {
        listen 443;
        proxy_pass 127.0.0.1:8443;
        proxy_protocol on;
    }
}
```

Here DexaFix serves HTTPS on port 8443 and trusts `loopback`.

## HTTPS, HTTP/2 and HTTP/3

DexaFix can serve HTTPS itself. Behind a reverse proxy you usually leave this
off and let the proxy terminate TLS. Plain HTTP stays on the `--listen` port,
with HTTP/1.1 and cleartext HTTP/2 (h2c, with prior knowledge) for proxies that
speak it to the backend.

Set it on the Admin **HTTPS** page (`/admin/https`):

- **Use the default self-signed certificate**: turns HTTPS on with a certificate
  DexaFix makes and renews. See [The default certificate](#default-certificate).
- **Or your own certificate**: upload a PEM certificate chain and a PEM private
  key, with the default certificate off. The key is stored encrypted and is never
  shown again. Leave both fields empty to keep the saved certificate.
- **HTTPS port**: 8443 by default. It must differ from the plain HTTP port. HTTPS
  runs on its own listener, so a bad certificate or port cannot lock you out of
  the plain one. HTTP/2 and HTTP/1.1 are offered by ALPN on TLS 1.2 and later.
- **Also serve HTTP/3 (QUIC)**: runs on the UDP port with the same number as the
  HTTPS port, and is advertised to HTTPS clients with an `Alt-Svc` header. The
  UDP port must be reachable.

The Admin page shows the certificate names, expiry, SHA-256 fingerprint and any
bind error.

With Docker, publish both ports, and the UDP one for HTTP/3:

```bash
docker run -p 8080:8080 -p 8443:8443 -p 8443:8443/udp -v dexafix-data:/config ghcr.io/trueforge-org/dexafix:rolling
```

Browsers use HTTP/3 only with a certificate they trust. There is no redirect from
HTTP to HTTPS yet.

Passkeys belong to the address you open, port included. Use the HTTPS address
for them, such as `https://dexa.example.com:8443`, and not the plain HTTP one.

### The default certificate {#default-certificate}

**With the [Compose deployment](06-split-deployment.md#the-recommended-deployment-deploy)**,
the `init` container keeps a CA (certificate authority) of your own and issues three
certificates from it: one for browsers, one for
[YOW scales](12-yow-scales.md#yow-certificate) and one for the Withings Sleep mat.
Your devices need to trust that CA once. A renewed certificate then needs nothing.

1. Name the server in a `.env` file next to the Compose file: every host name or
   IP address people open it by, separated by commas, without `https://` or a port.
   `localhost`, `127.0.0.1` and `::1` are always included.

   ```bash
   DEXAFIX_TLS_NAMES=dexa.example.com,192.0.2.10
   DEXAFIX_YOW_TLS_NAMES=yow.example.com
   DEXAFIX_WSM02_TLS_NAMES=wsm02.example.com
   ```

   The Withings Sleep mat needs a host name of its own, such as
   `wsm02.example.com`, in `DEXAFIX_WSM02_TLS_NAMES`. Use a DNS name of at most
   48 ASCII characters, different from the scale host. Mat support is still in development.
   Forward requests to the YOW gateway over HTTP, preserving the Host header.
   In **Admin → Integrations → Withings Sleep mats**, enter the same name in
   **WSM02 hostname**, without a scheme, port or path. Select **Accept Sleep mat
   traffic** and save. The gateway picks up changes within 30 seconds. Scale traffic
   can stay off. Turning mat traffic off keeps the name reserved for mats, so
   requests to it get a 404 instead of reaching the scale handlers.

2. Run `docker compose up -d`. After a change of names `init` issues the
   certificate again, and the running containers pick it up within seconds.
3. Turn on **Use the default self-signed certificate** on the Admin page.
4. Trust the CA on each device. Its certificate is `./secrets/ca_cert` on the
   host, and the Admin page shows it under the toggle. Save it as `dexafix-ca.crt`
   and add it as a trusted **root** or **authority** in the settings of the system
   or the browser (Firefox has a list of its own). To check it:

   ```bash
   curl --cacert dexafix-ca.crt https://dexa.example.com:8443/healthz
   ```

The CA is valid for 100 years and `init` never replaces it. A certificate is valid
for 397 days, and `init` issues a new one when less than half of that is left, so
run `docker compose up -d` at least once every half year.

The CA's private key, `./secrets/ca_key`, never leaves that folder: only `init` can
read it. **Keep it private and back it up**: whoever has it can pose as any
website to the devices that trust the CA. If it leaks, or to start over, delete
`ca_key` and `ca_cert`, run `docker compose up -d`, remove the old CA from your
devices and trust the new one.

A reverse proxy that ends HTTPS itself can use these certificates too: see
[The certificates in a reverse proxy](#proxy-certificates).

**Without `init`**, such as with a single `dexafix serve`, the api process generates
the web certificate itself. It is ECDSA P-256, valid 365 days and renewed 30 days
before it expires, and it covers the base URL's host, `localhost`, `127.0.0.1` and
`::1`. There is no CA, so devices trust the certificate itself, again after each
renewal.

**Upgrading.** The Admin page no longer asks for the names of a self-signed
certificate. A Compose deployment that used one now serves the certificate from the
CA: put the names in `DEXAFIX_TLS_NAMES` and trust the CA. Without `init`, names
typed before stay in use until you turn HTTPS off.

### The certificates in a reverse proxy {#proxy-certificates}

`init` puts a copy of all three certificates on the host, in `./secrets/proxy`:

| Folder | Certificate | Files |
| --- | --- | --- |
| `./secrets/proxy/web` | for browsers (`DEXAFIX_TLS_NAMES`) | `fullchain.pem`, `privkey.pem` |
| `./secrets/proxy/yow` | for YOW scales (`DEXAFIX_YOW_TLS_NAMES`) | `fullchain.pem`, `privkey.pem` |
| `./secrets/proxy/wsm02` | for Withings Sleep mats (`DEXAFIX_WSM02_TLS_NAMES`) | `fullchain.pem`, `privkey.pem` |

A proxy on the same machine can mount that folder and present the certificates
itself. `init` replaces a copy whenever it issues that certificate again, and only
then.

- **Mount the folder, not the files.** A renewed file is a new file, and a file that
  is mounted by itself stays the old one.
- **Mount only `./secrets/proxy`** (and `./secrets/devices` read-only for the
  [certificates for devices](#device-certificates)), read-only. `./secrets` itself holds the
  encryption keys and the CA's key; `device_ca_keys` the keys of the small CAs.
- **Reload the proxy after every `docker compose up -d` of DexaFix.** Most proxies
  read a certificate only when they start or reload, and `init` cannot reach
  yours. For Nginx in a container named `npm`:

  ```bash
  docker compose up -d && docker exec npm nginx -s reload
  ```

- **The proxy must read the files as root.** The keys belong to `568:568` with mode
  `0400`.
- Start DexaFix once before the proxy. Otherwise Docker makes the folder as root, and
  `init` stops and says how to give it back.

**Nginx Proxy Manager** needs each certificate added once on its screens. These steps
follow from its code (version 2.17.1) and were not run.

1. In the manager's Compose file, mount the folder and run `docker compose up -d`.
   Do not mount it below `/data`: the manager changes the owner of everything in there.

   ```yaml
   volumes:
     - /path/to/dexafix/secrets/proxy:/dexafix-certs:ro
   ```

2. Add a **Custom Certificate** with the two files of `web` (read them with `sudo`).
   Do the same with `yow` and `wsm02` if you need them.
3. Find the number of each certificate with
   `docker exec npm ls /data/custom_ssl`, and replace its files with links. For
   number 5 and `web`:

   ```bash
   docker exec npm sh -c 'cd /data/custom_ssl/npm-5 &&
     ln -sf /dexafix-certs/web/fullchain.pem fullchain.pem &&
     ln -sf /dexafix-certs/web/privkey.pem privkey.pem &&
     nginx -t && nginx -s reload'
   ```

4. Choose the certificate in the **Proxy Host**.

The manager keeps showing the expiry date of the file you added. Leave its `PUID` at the
default: as another user Nginx could not read the keys, and would not start for any site.

For the YOW name, [passthrough](12-yow-scales.md#yow-proxy-npm-passthrough) is the better
way: it needs no reload, and it also serves a scale that sends no server name.

### Certificates for devices {#device-certificates}

`init` makes a certificate for each Withings device that could check which server it talks to, and
the CA that such a device would have to trust. Each device model can have a host name of its own,
such as `wbs13.example.com`, set with `--device-name MODEL=HOST` (Compose:
`DEXAFIX_DEVICE_TLS_NAMES=WBS13=wbs13.example.com,WBS08=wbs08.example.com`), given to the server on
the Admin page under **Device host names**, and served by the reverse proxy with the model's
certificate. A model without a host name uses the default host of the YOW scales (`--yow-name`,
such as `scales.example.com`) and its certificate. **No firmware carries these CAs yet**: YOW
firmware does not check the server's certificate, and no device has been tried with them.

The kind of certificate differs per device model. `init` makes it from the table in
`pkg/withings/model/certificates.go`; the host name is only the name put in it.

| Devices | Trust anchor | Server certificate | Proxy must offer | Based on |
| --- | --- | --- | --- | --- |
| WBS04 (2231), WBS05, WBS05S, WBS06, WBS08 (3201), WBS13, WSM02 (6201), WUP01 | A small CA of the model's own, the same layout and size as the one in the stock firmware | Ed25519, at most 480 bytes | TLS 1.3, Ed25519 | The CA found in the firmware; for WBS08 the CA was found but not the checks |
| WBS07, WBS09 to WBS12, WBS12C, WBS14 to WBS16, WPM04 to WPM08 | The same kind | The same | The same | A guess: no firmware was analysed |
| WBS04 (1751), WSM02 (1531) | Not known: the firmware seems to hold a server public key | RSA 2048 | TLS 1.2 or older, RSA key exchange, AES-CBC | The cipher names in the firmware: a best guess |
| WSD01 (HTTPS), SCT01 | `ca_cert` | RSA 2048 | Not traced | A guess |
| WBP02, WBP01, and `wsd01-xmpp` for WSD01 (XMPP, up to firmware 905) | The server certificate itself: it is self-signed, as the one the firmware pins | RSA 2048, for `xmpp.withings.net`, the same key type, signature and extensions as the stock one | Not HTTPS | The certificate in the firmware; WBP01 a guess from the camera |

- **Two certificates on one host name.** WBS04 and WSM02 have two entries: the firmware version
  decides which one a device takes. `--device-name WBS04=wbs04.example.com` puts the name in both
  (`devices/wbs04` and `devices/wbs04-rsa`). The proxy presents both on that name, and picks by
  what the device offers; nginx and Caddy can ([below](#device-hosts-nginx)).
- **Pinned certificates** name only `xmpp.withings.net`. WBP01 and WBP02 have nothing else, so they
  cannot have a host name of their own; `--device-name` refuses them.
- The small Ed25519 certificates have room for only a few names: `init` says which ones it left out.
- WS-30, WS-50, WBS01 and WSM01 get none: they use plain HTTP, or nothing is known.

| In `./secrets` | Holds |
| --- | --- |
| `devices/<model>/ca.pem`, `ca.der` | The CA to trust, as PEM and as the bytes for a firmware |
| `devices/<model>/ca.pub.pem` | Its public key alone |
| `devices/<model>/fullchain.pem`, `privkey.pem` | The server certificate and its key |
| `device_ca_keys/<model>.pem` | The private keys of the small CAs and the pinned certificates |

`<model>` is the lower-case model; the second entry of a model that has two adds `-rsa`
(`wbs04-rsa`, `wsm02-rsa`, and `wsd01-xmpp` for the pinned XMPP entry).

A model without `--device-name` carries the names in `DEXAFIX_YOW_TLS_NAMES` (the Sleep mat models
the names in `DEXAFIX_WSM02_TLS_NAMES`) and is renewed when they change. Every device name from
`--device-name` also goes into the YOW certificate (`./secrets/proxy/yow` and the gateway's
default), so one HTTPS certificate covers them all. A model's CA or pinned certificate is made once
and never replaced, because a device's firmware may hold it.
**Back up `./secrets/devices` and `./secrets/device_ca_keys`**, and keep the latter private.

#### nginx: one server block per device host {#device-hosts-nginx}

Mount both folders of the host, read-only. Put `./secrets/devices` outside `/data` if a proxy
manager shares the host:

```yaml
volumes:
  - /path/to/dexafix/secrets/proxy:/dexafix-certs:ro
  - /path/to/dexafix/secrets/devices:/dexafix-devices:ro
```

One `server` block for the default host (also the server for a device that sends no name or an
unknown one), and one for each device host. The `<model>` folder is for a model with one kind of
certificate (WBS13 below); a model with two gets two `ssl_certificate` pairs in its block (WBS04):

```nginx
server {
    listen 443 ssl default_server;
    server_name scales.example.com;

    ssl_certificate     /dexafix-certs/yow/fullchain.pem;
    ssl_certificate_key /dexafix-certs/yow/privkey.pem;
    ssl_protocols       TLSv1.2 TLSv1.3;

    location / {
        proxy_pass http://yow:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}

server {
    listen 443 ssl;
    server_name wbs13.example.com;

    ssl_certificate     /dexafix-devices/wbs13/fullchain.pem;
    ssl_certificate_key /dexafix-devices/wbs13/privkey.pem;
    ssl_protocols       TLSv1.3;

    location / {
        proxy_pass http://yow:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}

server {
    listen 443 ssl;
    server_name wbs04.example.com;

    # The two certificates of WBS04. nginx presents the Ed25519 one to a client that offers
    # Ed25519, and the RSA one to a client that offers RSA only.
    ssl_certificate     /dexafix-devices/wbs04/fullchain.pem;
    ssl_certificate_key /dexafix-devices/wbs04/privkey.pem;
    ssl_certificate     /dexafix-devices/wbs04-rsa/fullchain.pem;
    ssl_certificate_key /dexafix-devices/wbs04-rsa/privkey.pem;
    ssl_protocols       TLSv1.2 TLSv1.3;
    # Firmware 1751 offers RSA key exchange only. That is weak; allow the old suites here only.
    ssl_ciphers         ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-RSA-AES256-GCM-SHA384:AES128-SHA:AES256-SHA:AES128-SHA256:AES256-SHA256;
    ssl_prefer_server_ciphers on;

    location / {
        proxy_pass http://yow:8090;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
    }
}
```

`wbs04.example.com` and `wbs13.example.com` are also the **Device host names** on the Admin page,
and the names in `DEXAFIX_DEVICE_TLS_NAMES`. The Sleep mat's host needs the `server` block of
[Withings Sleep mats](13-wsm02-sleep-mats.md#wsm02-proxy-nginx) instead (HTTP/1.1 keep-alive,
chunked uploads).

**What was run (2026-12-30):** with nginx 1.28.3 as a plain binary on Linux arm64 and two
self-signed test certificates (Ed25519 and RSA) for one name, `nginx -t` accepted the two
`ssl_certificate` pairs in one `server` block. `openssl s_client` offering Ed25519 got the Ed25519
certificate (TLS 1.3 and 1.2); one offering RSA only, and one with `-cipher AES128-SHA` (RSA key
exchange), got the RSA certificate. Not run: the generated `devices/` files themselves, a device, or
a real scale.

#### Caddy, Traefik and Nginx Proxy Manager {#device-hosts-proxies}

- **Caddy** 2.10.2: two `tls` lines in one site block
  (`tls /dexafix-devices/wbs04/fullchain.pem /dexafix-devices/wbs04/privkey.pem` and
  `tls /dexafix-devices/wbs04-rsa/fullchain.pem /dexafix-devices/wbs04-rsa/privkey.pem`) are
  accepted and Caddy picks by what the client offers (tested with two self-signed certificates on
  one name: Ed25519 offered, Ed25519 given; RSA offered, RSA given). Caddy offers no RSA
  key-exchange cipher suites, so firmware that needs them (WBS04 1751) cannot reach a Caddy proxy;
  use nginx for that model.
- **Traefik** 3.6.2: given both certificates in the provider's certificate store for one name, it
  presented only one (RSA in the test) whatever the client offered; the Ed25519-only handshake
  failed. Use nginx or Caddy when a model has two certificates.
- **Nginx Proxy Manager:** its Proxy Host form takes one certificate and sets the TLS versions and
  ciphers itself. For device hosts, put the nginx `server` blocks above in
  `/data/nginx/custom/http.conf` of its data volume, mount `./secrets/devices` at
  `/dexafix-devices:ro` in its Compose file, add no Proxy Host for those names, check with
  `nginx -t` and reload. **Not run** in Nginx Proxy Manager itself; the blocks are the ones tested
  in nginx. With the [passthrough map](12-yow-scales.md#yow-proxy-npm-passthrough), add the
  device names to the branch that goes to the manager's own port 443 (`127.0.0.1:443`), where
  these blocks answer.

## Behind a CDN or caching proxy

Everything DexaFix serves except `/static/` is personal: pages, exports, the JSON API and error pages. Every
such response carries `Cache-Control: no-store`, `CDN-Cache-Control: no-store` and `Surrogate-Control: no-store`.
The last two speak to CDNs such as Cloudflare, Fastly and Akamai directly. The one exception is the estimates
endpoint of the API, which sends `Cache-Control: private, no-cache` with an ETag, so a browser may keep a copy
and ask whether it is still good, while a shared cache may not keep it. A test (`cache_test.go`) checks this on
pages, redirects, errors and the API, and that `/static/` lists no directory.

Only `/static/` files with a `?v=` version may be cached for long. They hold no personal data.

A CDN rule can override an origin's headers. A rule such as Cloudflare's *Cache Everything* with an *Edge Cache
TTL* that overrides the origin would serve one visitor's page to another. To be safe:

- Cache `/static/*` only, and bypass the cache for everything else. Do not use *Cache Everything* on the whole site.
- Do not let a rule override the origin's cache headers for paths other than `/static/*`.
- Do not use a page-cache feature on a site that has sign-in.

I have not tested this against a real CDN account; the headers and the test above are what the code does.

For the visitor's address, add the CDN's address ranges to **Trusted proxies** (Cloudflare publishes its list at
`https://www.cloudflare.com/ips/`). DexaFix then walks `X-Forwarded-For` from the right, past every trusted proxy,
and takes the first address nobody trusted. A visitor cannot make up their address that way, and a request that
reaches the origin directly, not through the CDN, has its `X-Forwarded-*` headers ignored. Without the CDN's
ranges in the list every visitor looks like the CDN, and the limit on failed sign-ins per address (60 in 15
minutes) would lock out everybody together.

## Two processes: path split

With the [split deployment](06-split-deployment.md), the proxy sends `/api/` to
the api process's public listener and everything else to the web process. Both
must see the proxy as trusted. Set **Trusted proxies** once on the Admin page:
it is stored in the database, so it applies to both processes.

The examples assume the web process listens on `web:8080` and the api process
on `api:8080`, for example on one Docker network:

```text
# nginx
location /api/ {
    proxy_pass http://api:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}

location / {
    proxy_pass http://web:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}

# Caddy
dexa.example.com {
    handle /api/* {
        reverse_proxy api:8080
    }
    handle {
        reverse_proxy web:8080
    }
}

# Traefik (docker labels on the api service)
traefik.http.routers.dexa-api.rule=Host(`dexa.example.com`) && PathPrefix(`/api/`)
traefik.http.routers.dexa-api.tls=true
traefik.http.services.dexa-api.loadbalancer.server.port=8080

# Traefik (docker labels on the web service)
traefik.http.routers.dexa-web.rule=Host(`dexa.example.com`)
traefik.http.routers.dexa-web.tls=true
traefik.http.services.dexa-web.loadbalancer.server.port=8080

# haproxy.cfg
frontend dexa
    mode http
    bind :443 ssl crt /etc/haproxy/dexa.pem
    http-request set-header X-Forwarded-Proto https
    http-request set-header X-Forwarded-For %[src]
    use_backend dexa_api if { path_beg /api/ }
    default_backend dexa_web

backend dexa_api
    mode http
    server api api:8080

backend dexa_web
    mode http
    server web web:8080
```

The path split needs a proxy that reads the path, so it must terminate TLS. If
the web process serves HTTPS itself, a proxy that only passes TCP cannot split
the paths. Then set `DEXAFIX_API_UPSTREAM` on the web process instead, and see
[Split deployment](06-split-deployment.md#tls-and-http3).
