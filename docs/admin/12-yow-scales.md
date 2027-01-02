# Scales that run YOW firmware {#yow-scales}

[YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW) is a third-party, MIT-licensed project that patches the firmware of some Withings scales, so that a scale syncs over Wi-Fi to a server you choose. DexaFix can be that server: the scale uploads its weigh-ins straight to you, with no Withings account and no cloud round trip. The same gateway also serves Withings Sleep mats (WSM02) on a host name of their own; see [Withings Sleep mats](13-wsm02-sleep-mats.md).

This page covers running the server side, [setting up a scale](#yow-setup), [households](#yow-households), and the **Scales and mats**, **Households**, **Firmware** and **Diagnostics** pages of the Admin section. Flashing a scale can make it unusable: read YOW's documentation first, and do it at your own risk. **Not tried against a real scale yet:** the scale protocol is tested with a simulator that follows YOW's code.

## What comes from YOW {#yow-from-yow}

The patched firmware is YOW's; you run the [DexaFix bridge](#yow-bridge-program) on your own
computer, a program of ours translated from YOW's bridge. The
server is DexaFix's own code, parts of it translated from YOW's. DexaFix keeps copies of some YOW
files, among them its firmware recipes, which it can apply to stock images itself
([patching](#yow-firmware-patch)). The developer page
[What DexaFix uses of YourOwnWeigh](../developer/25-yow-reuse.md) has the full list and the licence.

## Supported models {#yow-models}

| Model | Connection | Firmware versions accepted at enrolment | Copy from Withings |
| --- | --- | --- | --- |
| Body Smart (WBS13) | HTTP or HTTPS | 100, 101, 102, 103 | not needed |
| Body+ (WBS05) | HTTP or HTTPS | 1651, 100 | not needed |
| Body+ (WBS05S) | HTTP or HTTPS | 171, 100 | not needed |
| Body Cardio (WBS04) | HTTP or HTTPS | 2231, 100, 101, 102 | required |
| Body (WBS06) | HTTP or HTTPS | 1181, 123 to 127 | required |
| WS-30 (WBS03) | plain HTTP only | 921, 100, 101, 102 | not needed |
| WS-50 (WBS02) | plain HTTP only | 1721, 1023 | on request |
| Body Scan (WBS08) | HTTPS only | 3201, 3202 | not needed |

"Required" means that the scale's logins are refused until its settings are copied. See [Copying settings from Withings](#yow-capture). A WS-50 syncs without the copy, but is not sent the list of people until it is made.

The Body Scan (WBS08) is set up with the bridge like the other models, with two DexaFix recipes. Its stock image and the `3201/df1` recipe both report firmware version 3201 and have **no server-address command over Bluetooth**; they build the Withings host name `wbs08-bs*.withings.net` in code and are pointed at DexaFix by redirecting that host name to the gateway in your DNS. The `3201/df2` recipe reports version 3202, adds the owner-host command, lets the wizard set HTTP or HTTPS and a host name of up to 48 bytes, and expands the application by 4096 bytes. Both recipes clear the server-certificate check rather than replacing the model's CA. The wizard preselects `df2` and lists both recipes. Everything about the WBS08 protocol and its recipes is **not yet verified on real hardware**.

The DexaFix bridge also **recognises the Body Comp (WBS12)** over Bluetooth: it connects over the scale's WPP service pair and reports the model, firmware, bootloader, MAC and secret (if the scale gives one). It is detection only for now: there is no reviewed firmware for it, so it is shown as unsupported and cannot be flashed or enrolled.

A scale with another firmware version, or a bootloader that is not the one reviewed for its model, is refused at enrolment.

## Listeners {#yow-listeners}

The scales talk to `dexafix serve yow`, a small process without a database that passes their requests to the api (or, in the single process `dexafix serve`, the same listeners are part of it). It has two listeners, both off until you give an address:

- `--yow-listen`: plain HTTP, such as `:8090`. The WS-30 and WS-50 can only use this one, and their login hash and readings then travel in clear text: keep it on your own network.
- `--yow-tls-listen`: HTTPS, such as `:8443`: TLS 1.2 only, ECDSA P-256, no session tickets.

A scale expects ports 80 and 443, so publish the listeners there (a second IP address, a Docker port map, or a [reverse proxy](#yow-proxy) for a dedicated host name). Nothing else is served on these listeners. The flags and the `--yow-secret-file` of `serve api` are in [Configuration](02-configuration.md), the process in [Split deployment](06-split-deployment.md#the-yow-gateway).

## The TLS certificate {#yow-certificate}

A scale aborts a handshake whose records are bigger than 4096 bytes, and only handles an ECDSA P-256 key. It does not verify the certificate, so a self-signed one is fine.

With the Compose deployment there is nothing to do: `init` issues such a certificate, and **Use the default self-signed certificate** on the **YOW scales** card is on until you save another. A scale does not verify it. The bridge connects to the **Base URL**, whose certificate it does verify, so trust the main certificate's CA on the bridge's computer, as [The default certificate](05-reverse-proxy.md#default-certificate) says.

To use your own instead, or in a deployment without `init`, make one:

```bash
openssl ecparam -name prime256v1 -genkey -noout -out yow.key
openssl req -new -x509 -key yow.key -out yow.crt -days 825 \
  -subj "/CN=yow.example.com" -addext "subjectAltName=DNS:yow.example.com"
```

Turn the toggle off, if it is there, and paste the contents of both files in the **YOW scales** card of the [Admin page](09-the-admin-page.md#admin-yow). The page makes a handshake with the certificate the way a scale does and refuses one that does not fit (an RSA key, or a chain that is too big). The key is stored sealed and never shown again.

To check any endpoint from outside, as a scale sees it, use `dexafix tls-check`. Against a test server with the certificate above it printed:

```text
address:         127.0.0.1:18443
tls version:     TLS 1.2
cipher suite:    TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256
key:             ECDSA P-256
chain length:    1
certificates:    425 bytes
largest record:  435 bytes (limit 4096)
result:          ok
```

It exits non-zero when the key is not P-256, the chain is longer than `--max-chain` (default 2) or a record is bigger than `--max-record` (default 4096).

## Behind a reverse proxy {#yow-proxy}

A reverse proxy can stand in front of the YOW gateway in two ways:

| Way | Who has the certificate | What it needs |
| --- | --- | --- |
| TCP passthrough on 443 (recommended for HTTPS scales) | DexaFix: the [YOW certificate](#yow-certificate) | the PROXY protocol for the client address |
| TLS ends at the proxy | the proxy: the scale sees the proxy's certificate | an ECDSA P-256 key for the models below (Ed25519 for a WBS08), a short chain, and a trusted proxy setting |

Each recipe needs the same things:

- A host name of its own, such as `yow.example.com`, with the proxy forwarding to port 8090 (plain) or 8443 (HTTPS) of the gateway.
- No redirect from HTTP to HTTPS on that name: the WS-30 and WS-50 only speak plain HTTP.
- **Trusted proxies** (Admin page, **Network and retention**) set to the proxy's address or network. DexaFix then takes the scale's address from the proxy, and does not hold the proxy to the gateway's 8 connections per address. The setting is for the whole server, so list only a range that nothing but your proxies can send from.

### Proxy paths and certificate trust {#yow-proxy-trust}

A proxy that routes by path must send only these exact, case-sensitive `POST` paths to the
gateway: `/once`, `/session`, `/measure`, `/v2/screen`, `/v2/summary`, `/v2/weather`, `/v2/event`,
`/v2/measure`, `/v2/feature`, `/cgi-bin/once`, `/cgi-bin/session` and `/cgi-bin/measure`. In
particular, `/` and `/api/` are not gateway paths. Requests on the Sleep mat's host use only the
smaller set in [Withings Sleep mats](13-wsm02-sleep-mats.md#wsm02-reverse-proxy).

**Trusted proxies** controls which proxy may supply the client address and protocol, not which
TLS certificate a device accepts. For a WBS08, `dexafix secrets init` already generates an
Ed25519 server certificate and its model CA under `./secrets/devices/wbs08/`: `fullchain.pem`,
`privkey.pem` and `ca.pem`. Configure the proxy to present `fullchain.pem` and `privkey.pem`
for the WBS08 host. A TLS client that verifies against the generated model CA `ca.pem` checks the
host name against it; the deployment CA `./secrets/ca_cert` is not its trust anchor. This generated
CA is a replacement anchor, not the stock CA compiled into the WBS08: a firmware recipe must
install it in the scale before the stock firmware trusts the proxy. The file stays in
`./secrets/devices`; a copy for the devices is not made in `./secrets/proxy`. By default it carries
the names in `DEXAFIX_YOW_TLS_NAMES`; `DEXAFIX_DEVICE_TLS_NAMES=WBS08=wbs08.example.com` (the
`--device-name` flag of `secrets init`) puts the WBS08's own host name in it instead, and in the
YOW certificate. See [certificates for devices](05-reverse-proxy.md#device-certificates) for the
`server` block and the other models. This was checked by a loopback TLS 1.3 handshake in the tests,
not with a real WBS08. Both WBS08 DexaFix recipes (`3201/df1`, and `3201/df2` with the BLE
owner-host command) clear the server-certificate verifier rather than installing that CA; see
[its firmware](#yow-firmware-verify).

**What was run for the per-device certificates (2026-12-30):** nginx 1.28.3, Caddy 2.10.2 and
Traefik 3.6.2 as plain binaries on Linux arm64 with two self-signed certificates on one name; nginx
and Caddy presented both by what the client offered, Traefik one. Not run: Nginx Proxy Manager, a
real device. See [certificates for devices](05-reverse-proxy.md#device-certificates).

**What was run.** Each recipe ran in Docker on Docker Desktop (Linux, arm64) with Caddy 2.11.9, Traefik 3.8.3 and Nginx Proxy Manager 2.17.1, in front of the Compose deployment with the `yow` profile. It was checked with `dexafix tls-check` and a simulated WBS13 (`tools/yowsim`) over HTTP and HTTPS. ACME ran against [Pebble](https://github.com/letsencrypt/pebble), a test server. **Not run:** real Let's Encrypt, so also not the choice of the short ISRG Root X2 chain; a real scale; publishing the proxy's ports on a host (the test reached the proxy over a Docker network, also port 4443 of [Nginx Proxy Manager's passthrough](#yow-proxy-npm-passthrough)).

### The Compose network {#yow-proxy-network}

Put this in a `docker-compose.override.yaml`. The proxy reaches the gateway on a network of its own, and the gateway no longer publishes ports:

```yaml
services:
  yow:
    ports: !reset []
    networks: [yowproxy]   # added to yow-public and yowlink
  proxy:                   # your proxy: add its image, files and ports 80 and 443
    networks: [yowproxy, public]
networks:
  yowproxy:
    internal: true
    ipam:
      config: [{subnet: 172.31.241.0/24}]
```

Set **Trusted proxies** to `172.31.241.0/24`. Pick another subnet if that one is taken. Traffic on this network is plain HTTP when the proxy ends TLS.

### Caddy {#yow-proxy-caddy}

```text
{
    auto_https disable_redirects
    default_sni yow.example.com
}

yow.example.com {
    tls /certs/yow.crt /certs/yow.key
    reverse_proxy yow:8090
}

http://yow.example.com {
    reverse_proxy yow:8090
}
```

- `default_sni` is needed for a client that sends no server name. Without it the handshake failed with `tls: internal error`. Whether a scale sends one is not known.
- `yow.crt` holds the certificate and its intermediate. A [self-signed one](#yow-certificate) goes in the same place.
- `Host` and `X-Forwarded-For` need no options. Caddy replaces an `X-Forwarded-For` sent by the client.

For a certificate from Let's Encrypt, remove the `tls` line and add to the global block:

```text
    key_type p256
    preferred_chains {
        root_common_name "ISRG Root X2"
    }
```

`p256` is Caddy's default, stated to keep it so. The test added `acme_ca` and `acme_ca_root` to use Pebble.

### Traefik {#yow-proxy-traefik}

Traefik v3 with the file provider. Docker labels were not run. The static file, `traefik.yml`:

```yaml
entryPoints:
  web:
    address: ":80"
  websecure:
    address: ":443"
providers:
  file:
    filename: /cfg/dynamic.yml
```

`dynamic.yml`, with your own certificate:

```yaml
http:
  routers:
    yow-http:
      rule: "Host(`yow.example.com`)"
      entryPoints: [web]
      service: yow
    yow-https:
      rule: "Host(`yow.example.com`)"
      entryPoints: [websecure]
      service: yow
      tls: {}
  services:
    yow:
      loadBalancer:
        servers:
          - url: "http://yow:8090"
tls:
  certificates:
    - certFile: /certs/yow.crt
      keyFile: /certs/yow.key
  stores:
    default:
      defaultCertificate:
        certFile: /certs/yow.crt
        keyFile: /certs/yow.key
```

`defaultCertificate` is needed for a client that sends no server name. Without it Traefik answered with its own RSA certificate, which a scale cannot use.

For Let's Encrypt, add to `traefik.yml`:

```yaml
certificatesResolvers:
  yow:
    acme:
      email: admin@example.com
      storage: /data/acme.json
      keyType: EC256
      preferredChain: "ISRG Root X2"
      httpChallenge:
        entryPoint: web
```

In `dynamic.yml`, use `tls: {certResolver: yow}` on `yow-https`, and replace the whole `tls` block at the end with:

```yaml
tls:
  stores:
    default:
      defaultGeneratedCert:
        resolver: yow
        domain:
          main: yow.example.com
```

The test added `caServer` to use Pebble. Until the first certificate arrives, Traefik logs that it uses its own.

### Nginx Proxy Manager {#yow-proxy-npm}

The settings below were applied through the manager's API; the screens were not clicked through.

**Read this first.** For HTTPS, let the manager [pass the connection through](#yow-proxy-npm-passthrough) instead: that works next to its other sites, on the same address, and keeps DexaFix's own certificate. In the set-up below the manager ends TLS. A Proxy Host then answers only a client that sends the server name: the manager refuses any other handshake (`tls: unrecognized name`). Whether a scale sends it is not known.

Add a **Proxy Host** for `yow.example.com`: scheme `http`, forward host `yow`, port `8090`. Then:

- For HTTPS, choose a certificate, and leave **Force SSL** and **HSTS Enabled** off.
- Add this line to the custom Nginx configuration of the host:

  ```text
  real_ip_header X-Real-IP-Not-Used;
  ```

  Without it, a client on a private network address could send `X-Real-IP` and DexaFix would record that as its address.

**The certificate.** Give this host a **Custom Certificate**, which changes nothing for the manager's other hosts. Make an ECDSA P-256 one as under [The TLS certificate](#yow-certificate), and add its key as the **Certificate Key** and the certificate as the **Certificate**. A scale does not verify it, so a self-signed one is enough for scales. Other clients do verify certificates: whether YOW's own bridge, which connects to this name, accepts a self-signed one was not tried.

To use the certificate of this deployment's own CA, [mount it](05-reverse-proxy.md#proxy-certificates).

If you need a publicly trusted certificate, get an ECDSA P-256 one outside the manager and add it the same way, with its **Intermediate Certificate**. Renewing it is then your job. This was not run with real Let's Encrypt.

**Do not use the manager's Let's Encrypt for this host.** Its **Key Type** `ECDSA 256` produced a **P-384** key, which a scale's handshake fails with. The curve is set in `/etc/letsencrypt.ini`, one file for the whole manager: changing it also changes the certificates of your other hosts.

### TCP passthrough {#yow-proxy-passthrough}

The proxy forwards the TCP connection on 443, so DexaFix uses its own [YOW certificate](#yow-certificate), and its replies reach the scale byte for byte. Use this when that certificate comes from [this deployment's own CA](05-reverse-proxy.md#default-certificate): a bridge that trusts the CA must see that certificate, not one of the proxy's own. (A proxy that ends TLS can also [mount it](05-reverse-proxy.md#proxy-certificates).) A proxy that ends TLS rewrites the response headers instead. Port 80 stays an HTTP proxy, as above.

Without the PROXY protocol every scale appears with the proxy's address, and they share the per-address limits. So turn on **Accept the PROXY protocol from the trusted proxies** and make the proxy send it.

**Traefik.** `dynamic.yml`, with the same `traefik.yml` and no certificates:

```yaml
http:
  routers:
    yow-http:
      rule: "Host(`yow.example.com`)"
      entryPoints: [web]
      service: yow
  services:
    yow:
      loadBalancer:
        servers:
          - url: "http://yow:8090"
tcp:
  routers:
    yow-tls:
      rule: "HostSNI(`*`)"
      entryPoints: [websecure]
      service: yow-tls
      tls:
        passthrough: true
  services:
    yow-tls:
      loadBalancer:
        serversTransport: proxyprotocol
        servers:
          - address: "yow:8443"
  serversTransports:
    proxyprotocol:
      proxyProtocol:
        version: 2
```

``HostSNI(`*`)`` takes every connection on 443, also without a server name. So that port cannot serve other HTTPS sites: give the scales an IP address of their own if you have some.

**Nginx Proxy Manager** has two ways, below.

**nginx** passes TCP with its `stream` module; see [PROXY protocol](05-reverse-proxy.md#proxy-protocol). That recipe and Caddy's layer 4 plugin were not run with scales.

### Nginx Proxy Manager: passthrough {#yow-proxy-npm-passthrough}

The manager can keep ending TLS for your other sites, DexaFix's own pages among them, and pass the YOW name through untouched, all on one IP address. A Stream made on its screens cannot do that, because it has no host name. Nginx can: it reads the server name at the start of the TLS connection, without decrypting anything.

```text
443 -> manager, port 4443 -> yow.example.com, or no name: the gateway, port 8443
                          -> any other name: the manager's own sites
80  -> manager, port 80   -> Proxy Host yow.example.com: the gateway, port 8090
```

The gateway and the manager share a network, as in [The Compose network](#yow-proxy-network). Do the steps in this order: HTTPS for all sites of the manager is down between steps 3 and 4.

1. **DexaFix.** On the Admin page, under **Network and retention**:

   - set **Trusted proxies** to every address the manager connects from. If it reaches the pages over another network than the gateway, list both networks;
   - turn on **Accept the PROXY protocol from the trusted proxies**. Without it the gateway drops the connections of step 3.

   For the certificate, put `DEXAFIX_YOW_TLS_NAMES=yow.example.com` in `.env`, run `docker compose --profile yow up -d`, and turn on **Use the default self-signed certificate** on the **YOW scales** card. Set **Default public origin** there to `https://yow.example.com`.

2. **Port 80.** Add a **Proxy Host** for `yow.example.com`: scheme `http`, forward host `yow`, port `8090`, **no certificate**, **Force SSL** off, and nothing in its custom Nginx configuration.

3. **Port 443.** Make three files in the folder `nginx/custom` of the manager's data volume (`/data/nginx/custom` in the container; make the folder if it is not there).

   `stream.conf` chooses by name:

   ```nginx
   map $ssl_preread_server_name $dexafix_tls {
       yow.example.com  yow:8443;
       ""               yow:8443;        # a client that sends no name
       default          127.0.0.1:443;   # the manager's own sites
   }
   server {
       listen 4443;
       listen [::]:4443;
       resolver 127.0.0.11 valid=10s;    # Docker's DNS
       ssl_preread on;
       proxy_protocol on;
       proxy_pass $dexafix_tls;
   }
   ```

   `http.conf` makes the manager's own port 443 accept the PROXY protocol. Written once, this holds for all its sites:

   ```nginx
   server {
       listen 443 ssl proxy_protocol;
       server_name proxy-protocol.invalid;
       ssl_reject_handshake on;
   }
   ```

   `server_proxy.conf` makes every Proxy Host take the visitor's address from it:

   ```nginx
   set_real_ip_from 127.0.0.1;
   real_ip_header proxy_protocol;
   ```

4. **The port.** In the manager's Compose file, change `"443:443"` to `"443:4443"`, and leave port 80 as it is. Run `docker compose up -d` there, which makes the container again. Then check the files with `nginx -t` in the container.

What to know about it:

- **Do not leave out the last two files.** All visitors of the manager's sites would then have the address `127.0.0.1`, and DexaFix would count everybody's failed sign-ins together.
- **A Proxy Host with a `real_ip_header` line of its own**, such as the one [above](#yow-proxy-npm), must lose that line. Otherwise Nginx refuses the whole configuration (`"real_ip_header" directive is duplicate`).
- **Behind a CDN**, or another proxy in front of the manager, `server_proxy.conf` replaces the manager's own way to find the visitor's address (`X-Real-IP`). That was not tried.
- **Port 80 is not passed on byte for byte.** Plain HTTP names the host only inside the request, so the manager has to read the request, and rewrites its headers. Only an IP address of its own avoids that.
- **If the gateway is down**, the manager still starts and serves its other sites.
- **If the gateway runs on another machine**, use that machine's address and published ports instead of `yow:8443` and `yow:8090`. This was not run.

**With an IP address of its own** for the scales, a Stream made on the screens is enough. The manager's own sites listen on 443, so a Stream with incoming port 443 does not start; the error is only in `/data/logs/fallback_error.log`. Add a **Stream** with **Incoming Port** `8443`, **Forward Host** `yow`, port `8443`, TCP, and map port 443 of that address to the container's 8443 (`"192.0.2.10:443:8443"`). Keep the Proxy Host, without a certificate, for port 80. If the manager publishes `443:443` on every address, you must first limit that to its other address, which needs the container to be recreated.

For the PROXY protocol, put this line in `/data/nginx/custom/server_stream_tcp.conf` and reload Nginx (`nginx -s reload`). It applies to **every** TCP stream made on the screens, so **do not add it if the manager has other streams**:

```nginx
proxy_protocol on;
```

To leave the manager as it is, publish the gateway's port 8443 as port 443 of the separate address yourself (`"192.0.2.10:443:8443"` on the `yow` service), without a Stream. The manager must still not listen on that address. This variant was not run.

### Check the result {#yow-proxy-check}

```bash
dexafix tls-check yow.example.com        # with the server name
dexafix tls-check 192.0.2.10             # the proxy's address: no server name is sent
curl -i -X POST http://yow.example.com/once -d action=get   # 200, not a redirect
```

With [passthrough](#yow-proxy-passthrough) and the default certificate, this shows that the certificate of your own CA arrives (`Verify return code: 0 (ok)`; `ca_cert` is in `./secrets` next to DexaFix's Compose file):

```bash
openssl s_client -connect yow.example.com:443 -servername yow.example.com \
  -CAfile ca_cert -verify_hostname yow.example.com </dev/null
```

Then look at the audit log on the Admin page: a sign-in and a weigh-in must have the address of the browser and the scale, not the proxy's.

Both `tls-check` runs should end with `result:          ok`. Through a proxy with a certificate and intermediate, `chain length` is 2.

## Settings {#yow-settings}

All of these are on the **YOW scales** card of the Admin page, except the device host names, which are on the **Device host names** card below it. They apply within 30 seconds, without a restart.

| Setting | Default | Meaning |
| --- | --- | --- |
| On | off | Accept scale traffic. While off, the scale route answers 404, the bridge and the set-up wizard are disconnected, and no bridge command is accepted. |
| Default host | empty | When set, the `Host` header of a scale request must match it or one of the **Device host names**. A model without a host name of its own uses this host. |
| Bind codes to the client address | off | Ties a one-time login code and a session to the address that asked for it. Turn on only on a fixed network. |
| Default public origin | empty | The address of the YOW listener, such as `https://yow.example.com`, used to [set up a scale with the bridge](#yow-setup): the scale is pointed at it. Its host name must be the **Default host** above or one of the **Device host names**, unless that is empty. |
| Device host names | empty | One host name per device model, such as `WBS13` = `wbs13.example.com`, on the **Device host names** card. Each must be a DNS name of at most 48 ASCII characters, and must differ from each other, from the **Default host** and from the **Sleep mat hostname** (`wsm02_host`). The gateway accepts them in the `Host` header, and the set-up wizard points a scale of that model at its host name. The reverse proxy presents the model's [certificate](05-reverse-proxy.md#device-certificates) on that name. A host name missing from the YOW certificate is flagged on the card. The Sleep mat keeps its own host name on the **Withings Sleep mats** card (`wsm02_host`); the list leaves `WSM02` out. |
| Use the default self-signed certificate | on until a certificate is saved | The HTTPS listener presents the certificate `init` issued. Shown only when there is one. |
| Your own certificate and key | empty | The ECDSA P-256 pair of the HTTPS listener while the default one is off. |

## Setting up a scale with the bridge {#yow-setup}

Owners of a household set up their own scales with **Add a device**, with [fewer choices](../user/07-yow-scales.md#yow-owner-setup). The **Set-up** page (**Admin**, then **Set-up**, or **Add a scale** on **Scales and mats**) takes a scale from its original firmware to a scale that syncs to this server. It drives the [DexaFix bridge](#yow-bridge-program), a small program that runs on a computer with Bluetooth near the scale.

**Not tried against a real scale or Bluetooth hardware yet.** The page was run in a headless browser against a simulated bridge. An automated test walks the wizard's commands with the bridge on simulated scales, without the page itself.

Flashing replaces the scale's firmware. It can leave a scale unusable, and DexaFix cannot undo it. Read [YOW's documentation](https://github.com/tomanthony/YourOwnWeigh) first, use fresh batteries and do not interrupt an update.

Before you start:

- A scale belongs to one [household](#yow-households). In the wizard you choose the household when you pair the bridge. A scale added with **No household** starts unbound: [put it in a household](#yow-bind) afterwards.
- Turn **On** and set the **Default public origin** on the [YOW scales card](#yow-settings). Without both there is no invitation. A scale of a model with a **Device host name** is pointed at that name instead, with the origin's `https` or `http`. After turning it on, wait 30 seconds before pairing: until then the server may still see YOW as off.
- Get the [DexaFix bridge](#yow-bridge-program), and check that it can reach [its address](#yow-bridge-addresses).

The wizard shows one step at a time, with a progress line, **Back** and **Next**, and names only the settings that are still missing. While the bridge works, a dialog covers the page: it says what is happening, with **Cancel** where that is possible (**Stop searching** during a scan, which keeps what was found). When something fails the dialog says why, with **Close** and, when the step can be retried, **Try again**. When the bridge or the server is lost meanwhile, **Stop waiting** gives the page back. A button stays off while the bridge or the scale cannot do what it asks. A step that runs several commands stops at the first failure, names the part, and **Try again** goes on there. The single commands are folded under **Advanced**. After a reload or the two-step code page, the wizard works out the step from what the bridge reports, and opens the earlier one when it cannot tell.

1. **Bridge.** Choose the household the scales are for (or none), choose **Make invitation**, copy it and paste it into the bridge. It is valid for 10 minutes and works once. The status says **Bridge connected** when it worked. Each household has its own pairing: a new one ends your own earlier one for that household, and nothing else. Choosing another household shows that household's pairing. A pairing lasts 7 days; **End the pairing** ends it at once. You can make 10 invitations a day.
2. **Find.** Put the scale in setup mode, choose the kind (Bluetooth LE for most models; the Classic models, WS-30 and WS-50, are under **Advanced**), **Scan**, and when the search has ended **Connect** on the scale in the list. The page connects and probes it. **Advanced** also has **Probe**.
3. **Firmware.** The page shows the model, address and firmware. A scale that already runs YOW firmware can go on with **Continue**. Otherwise choose **Install firmware** to let the [server make the firmware](#yow-bridge-program-firmware). **Advanced** has the firmware recipes for the scale's model, with the default (the one DexaFix pins) or, for a model with no pinned release, the newest version preselected (hidden when the model has only one), and **Or use your own image** with **Send image** (at most 2 MiB; this needs DexaFix over HTTPS in your browser). A Sleep mat preselects its set-up build 105; 129 stays the target and recommended OTA build and can be chosen there. Type the confirmation and choose **Confirm and install**.
   - `FLASH` is asked for an image the bridge knows: a YOW release or stock firmware, including DexaFix recipes and non-default YOW releases. A recipe marked custom or candidate shows a warning: not yet tested on hardware.
   - `FLASH UNKNOWN` is asked for any other image, including your own upload. Its application has not been verified and could leave the scale unable to start.
   - For a Body Scan (WBS08), two recipes are listed and `df2` is preselected: it reports version 3202 and adds the server-address command. Stock and `df1` both report 3201 and have no server-address command, so with either of them the page cannot tell them apart and keeps asking for firmware; install `df2` to set the server over Bluetooth, or use `df1` only when you point the scale by DNS redirection.
   - The update is sent once. The page never repeats it, and waits up to 30 minutes for the answer. It continues on the bridge when you close the page.
   - After it, the page scans, connects and probes again by itself.
4. **Wi-Fi.** A 2.4 GHz WPA2 network. **Connect the scale to Wi-Fi** first sets the server and then joins the network. The password goes through the server to the bridge and is not kept. The server's name and connection come from the public origin and can be changed under **Advanced**, which also has **Set server**, **Read configuration** (the server and Wi-Fi network the scale has, where its firmware can tell) and **Join Wi-Fi only**. The scale always uses port 443 (HTTPS) or 80 (HTTP), so the name has no port. `localhost` and `127.0.0.1` would point the scale at itself. A Body Scan on `df2` (version 3202) sets the server like the other models; stock firmware and `df1` have no set-server step, so the page joins Wi-Fi only and tells you to point the Withings host name at this server in your DNS (see [Supported models](#yow-models)).
5. **Name.** Name and time zone, then **Add and finish**: the page sets the clock (the server computes the clock values), adds the scale and completes the set-up. The server takes the record, with the secret, from the bridge's reply; the browser never sees the secret. A WBS04 or WBS06 then has its [settings copied from Withings](#yow-capture). **Advanced** has **Set the clock**, **Add the scale only** and **Complete setup only**. Then **Disconnect**, [put the scale in a household](#yow-bind) if it has none, and put people on it on its page under [Scales and mats](#yow-slots).

### The two addresses {#yow-bridge-addresses}

A set-up uses two addresses of your server. They are different, and both must work:

| Who connects | To | Set where |
| --- | --- | --- |
| The scale | the YOW listeners (ports 80 and 443) | **Default public origin** on the [YOW scales card](#yow-settings), or the model's **Device host name** on the **Device host names** card |
| The DexaFix bridge, and your browser | DexaFix itself, under `/api/` | **Base URL** under [Network and retention](09-the-admin-page.md#admin-network) |

The **Base URL** must be `https` (`http` only for `localhost` or a loopback address, when the bridge runs on the server's own computer). Without it the page refuses to make the invitation. The computer of the bridge must trust the certificate. YOW must still be **On** with a **Default public origin**, because that is where the scale is pointed when its model has no **Device host name**.

### The DexaFix bridge {#yow-bridge-program}

`dexafix-bridge` is a program with one window. It talks to the scale over Bluetooth and to DexaFix over one WebSocket. You paste the invitation into it; the steps of the set-up stay in the browser.

**Not tried on real hardware or Bluetooth.** It was tested against simulated scales only. The Windows and macOS windows have never been looked at, and the macOS archive has never been built by the release. The Windows and macOS Bluetooth code has never run against a device.

It reaches **Bluetooth LE** scales, and **Bluetooth Classic** scales (a WS-30, a WS-50, or a Body/WBS06 on stock firmware 551) on Linux, Windows and macOS. The Classic radio support is **written but not tried on real hardware**, so a Classic scale may not be reachable yet.

#### Download {#yow-bridge-program-download}

The archives are attached to each [release](https://github.com/trueforge-org/dexafix/releases) that includes the bridge, and listed in its signed `checksums.txt`. A release may lack the macOS file, when it could not be built; then take it from another release that has it.

| System | File | Needs |
| --- | --- | --- |
| Linux, x86-64 or arm64 | `dexafix-bridge_<version>_linux_amd64.tar.gz` or `..._arm64.tar.gz` | BlueZ, a Wayland or X11 desktop with OpenGL (EGL) or Vulkan libraries; built on Ubuntu 24.04, so an older C library may not run it |
| Windows, x86-64 or arm64 | `dexafix-bridge_<version>_windows_amd64.zip` or `..._arm64.zip` | Bluetooth LE |
| macOS 13 or later, Intel or Apple silicon | `dexafix-bridge_<version>_darwin_universal.zip` | Bluetooth LE |

#### First launch {#yow-bridge-program-first-launch}

The program is **not signed** by a certificate, so Windows and macOS warn about it. Check the download against `checksums.txt` first. These steps follow how the systems treat unsigned programs; **they were not tried** with these files.

- **Linux.** Extract into a folder of its own, for example `mkdir dexafix-bridge && tar -xzf dexafix-bridge_<version>_linux_amd64.tar.gz -C dexafix-bridge`, then run `./dexafix-bridge/dexafix-bridge`. The `.desktop` file in the archive expects the program on your `PATH`. If BlueZ asks for a passkey, pair the scale in the system's Bluetooth settings first.
- **Windows.** Extract the zip and start `dexafix-bridge.exe`. If SmartScreen says "Windows protected your PC", choose **More info**, then **Run anyway**.
- **macOS.** Unzip and move **DexaFix Bridge** to Applications. The app is only ad-hoc signed, so the first start is blocked. Open **System Settings**, **Privacy & Security**, and choose **Open Anyway** (on macOS 13 and 14 you can instead Control-click the app and choose **Open**). Then allow it to use Bluetooth.

#### Use {#yow-bridge-program-use}

1. In the wizard, make the invitation and copy it.
2. In the program, choose **Paste** (or paste into the field), then **Connect**. It shows the server, the connection, the scale, what it is doing and a log without secrets.
3. Do the other steps in the browser.

The program keeps the pairing and reconnects with it at the next start. **Forget pairing** removes it from the computer only: the server accepts it until it ends, so also choose **End the pairing** on the scale's set-up page (or an administrator chooses **Revoke**). **Reconnect** appears when the server refused the pairing. The window does not close during a firmware update. The program then also asks the system not to sleep or shut down, and says so in its log when the system refuses. That does not stop closing the lid, the power button or a forced shutdown, so avoid those. This was not tried on a real system.

The pairing is kept in `dexafix-bridge` in your user settings folder: `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows. `--state-dir <folder>` chooses another, for a second copy paired with another household. `--version` prints the version.

If the program ever closes by itself, the same folder has a `crash.log` that says where: include it in a report. It names places in the program and the reason, not what was sent.

#### Firmware with the DexaFix bridge {#yow-bridge-program-firmware}

The bridge never builds an image. When you choose **Generate firmware**, the server sends it the patched image from the [firmware store](#yow-firmware-store). It needs:

- the workers `yow-firmware` and `yow-patch`, unless the image is already stored. `dexafix serve` starts them; in the Compose file they are in the `yow` profile ([Workers](07-workers.md));
- `yow-firmware` able to reach Withings for a stock image that is not stored yet.

A missing image is downloaded and patched while the page waits, up to 5 minutes, and then sent. The bridge checks the image before it installs it. If the page says the server has no firmware yet, look under **Jobs** on the Firmware page and try again.

#### Through a reverse proxy {#yow-bridge-program-proxy}

The DexaFix bridge uses `POST /api/v1/bridge/exchange` and the WebSocket `GET /api/v1/bridge/socket` under the **Base URL**. A proxy in front must:

- send `/api/` to DexaFix (to the api process in a [split deployment](06-split-deployment.md), or to web started with `--api-upstream`);
- pass the WebSocket upgrade on `/api/v1/bridge/socket` (nginx needs `proxy_http_version 1.1` and the `Upgrade` and `Connection` headers) and keep the `Authorization` header;
- not answer with a redirect or ask for a sign-in of its own on those two paths.

Set **Trusted proxies**, so that wrong invitations are counted against the bridge's address and not the proxy's. After 10 in 10 minutes further wrong ones are refused; a right invitation or pairing still works from that address. The bridge was **not tried through a reverse proxy**.

### Bridges of household owners {#yow-owner-bridges}

The server lets every owner of a household pair a bridge of their own for that household, and several can be paired at the same time. A person who owns several households keeps one for each, all connected at once. Each person sees only their own bridges.

One running copy of a bridge pairs once. For a second household, start a second copy with its own `--state-dir`. That has not been tried yet.

On one api process a person has at most 4 bridge connections (2 for one pairing, so that it can reconnect) and 8 open wizard pages (4 for one household), and 10 invitations a day over all households. An owner who is not an administrator:

- enrols scales into the household of their pairing only, at most 5 new scales and 20 attempts a day. A scale of another household, or one without a household, is refused, and the owners of the other household get a notice (at most one a day);
- may only install a patched release that DexaFix knows, and only set the public origin as the scale's server. They cannot flash an unknown image, upload an image or reveal the secret;
- gives a two-step code for risky steps if their account has one. No step asks for the password again.

These limits protect an honest owner from a mistake. Someone with their own computer can do anything to their own scale. The pairing ends when the owner stops being an owner, or YOW is turned off.

**Admin**, then **Scales and mats**, lists the live pairings under **Paired bridges** (folded): the user, the household, whether the bridge is connected, and when it was paired and ends. **Revoke** ends one at once. You do not see what another person's bridge says.

### When something fails {#yow-setup-errors}

| Message | Meaning and what to do |
| --- | --- |
| "Turn YOW scales on first.", "Turn YOW scales on and set the YOW public origin first." | Set both on the Admin page. |
| "The DexaFix bridge connects to DexaFix itself: set the public address (an https one) on the Admin page first." | Set the **Base URL** to an `https` address ([the two addresses](#yow-bridge-addresses)). |
| "FIRMWARE_NOT_READY: …" | The stock or patched image is not there. Look under **Jobs** and check that the workers run, then try again. |
| "FIRMWARE_UNAVAILABLE: …" | The server has no firmware recipe for this model. |
| "A recognised Withings WPP service and characteristic were not found" | The bridge connected, but the scale listed none of the services it knows. Put the scale in setup mode again, close the Withings app on phones nearby, then scan and connect. If it still fails, the DexaFix bridge's log says which services the scale listed: choose **Copy log** and include it in a report. |
| "This is a Withings model … , which is not supported …", "This scale is not supported …" | The scale is of another model than the [supported ones](#yow-models), and cannot be flashed. Its readings can still come in through [Withings](../user/04-withings-and-strength-level.md). The Body Comp (WBS12) is recognised for detection only (see [Supported models](#yow-models)). An older bridge that does not know the Body Scan (WBS08) says the same of it; update the bridge. |
| "The device did not accept the connection." | The scale or Sleep mat refused the Bluetooth link. Put it in setup mode again and retry. If it keeps failing after a reset, the computer may remember a pairing the device forgot: remove the device in the computer's Bluetooth settings (on macOS **Forget This Device**), turn Bluetooth off and on, and scan again. |
| "The bridge is disconnected", "The bridge is not connected." | The bridge stopped or lost the network. Start it again; pair again if the pairing ended. |
| "Reconnect the browser's bridge panel" | The page lost its connection. Reload it. |
| "Too many commands; slow down", "Too many pending commands" | Wait a moment and repeat the step. |
| "No final answer. Check the bridge's terminal." | The page stopped waiting. The bridge may still be working. After a firmware update, probe the scale before anything else: **Install firmware** stays off until then. |
| "The connection to the server was lost." | The page reconnects by itself. A running firmware update continues. |
| "STALE_CONNECTION: …" | The scale disconnected. Scan and connect again. |
| "DEVICE_BUSY: …" | The bridge is doing something else. Wait, or **Cancel** it. |
| "This scale is already registered on this server. Ask its owner or an administrator to remove it first." | The scale is in another household, or unbound and the person is not an administrator. |
| "The server could not add the scale." | The bridge's record was refused (for example a firmware version outside [the table](#yow-models)); the server log says why. |
| "Unknown time zone." | Give an IANA name such as `Europe/Amsterdam`. |
| "Invalid bridge command" | A value was refused before it reached the bridge; check the fields of the step. |
| The bridge reports status 404 when pairing | The server has not picked up the YOW settings yet (up to 30 seconds), YOW is off, or the Base URL points elsewhere. |
| Anything else | The bridge's own message. See its terminal. A firmware update cannot be cancelled once the transfer started. |

## Scale observations {#yow-scale-observations}

Open **Admin → Diagnostics** (tab **Scales seen**, page **Scale observations**) to see successful identity checks from the paired
bridge during setup. Each check creates a row even if the scale is never enrolled
or if it was checked before. The finder is the signed-in account that sent the
probe, not a name supplied by the bridge. The list shows the model, name, MAC,
firmware, hardware, bootloader and rescue versions, Bluetooth transport and the
bridge's support status when reported. Pages show up to 50 rows, newest first.

The inventory does not store passive scan results, failed checks, credentials,
Wi-Fi settings or raw replies. It works independently of the firmware store and
has no automatic expiry. Deleting a finder account removes the association with
that account but keeps the scale observation.

To save the credentials needed for a supported scale to sign in, explicitly enroll
it in the [setup wizard](#yow-setup) or [paste its enrollment record](#yow-enrol).
Enrollment stores the required scale credential separately, encrypted at rest
when the server has an encryption key. The inventory never reads or shows it.

## Scale unsupported calls {#yow-scale-unsupported-calls}

Open **Admin → Diagnostics**, tab **Unsupported calls**, to see scale requests to Withings API
paths or actions this server does not serve yet. Observation is **off by default**.
The page has two switches:

- **Observe unsupported scale calls** turns recording on. When off, the gateway adds
  no parsing, queueing or requests for unknown calls.
- **Include unverified scale calls** is available only with the first switch. When
  off, only a request carrying a valid active scale session is recorded. When on,
  scale-shaped calls without a valid session are recorded too and labelled
  **Unverified**; their model and firmware are only what the scale claims.

Observation is passive. Unknown requests receive the same reply as before, including
**404**, whether recording succeeds or fails; requests are never sent to Withings.
Each row is one aggregated pattern with method, path, action, reply status,
transport, count and first and last seen times. Expand **Request detail** for the
bounded sanitized structure of the query, form and JSON fields and safe protocol
metadata. Raw bodies, unparsed query strings, session ids, login hashes, MAC addresses, credentials,
measurement values and unknown scalar values are not stored.

The table keeps at most 400 verified and 100 unverified patterns, and removes
patterns last seen more than 90 days ago in maintenance. **Clear observations**
removes all patterns. Dropping an observation never delays or changes the reply to
the scale.

## The firmware store {#yow-firmware-store}

The server keeps firmware images, so that a set-up does not depend on the bridge building one: the [DexaFix bridge](#yow-bridge-program-firmware) never builds an image. **Admin**, then **Firmware**, has the images and the jobs: downloads, patches and checks. If you have two-step verification you are asked for a code first.

**Upgrading.** Earlier versions had a switch to turn the store off, which only worked with YOW's bridge. The switch is gone: a saved "off" is ignored and the server always stores and sends the images.

| Setting | Default | Meaning |
| --- | --- | --- |
| Days to keep an image | 90 | Counted from when the image was last stored. `0` keeps images without end. |

When **Generate firmware** is chosen for a model whose images DexaFix has reviewed (pinned) (see [its firmware](#yow-bridge-program-firmware)):

- If the patched image is stored, the server sends it to the bridge.
- If the stock image is missing and the store has room, the server queues a download of it, at most once an hour and 4 times a day for each model and recipe.
- If the patched image is missing and the stock image is stored, the server also queues [building it](#yow-firmware-patch), with the same limit. The set-up waits up to 5 minutes for the image, then sends it.

The store holds at most 64 images and 120 MiB, and an image is at most 40 MiB. A full store refuses new images; it never deletes one to make room.

### Images {#yow-firmware-images}

Each image shows its model, version, kind (stock or patched), where it came from (for example **patched by this server** or **DexaFix recipe**), size, when and by whom it was stored, its last check, and what its bytes were checked against:

- **pinned**: the size and SHA-256 hash that DexaFix knows.
- **sha1**: the SHA-1 hash that Withings sent over HTTPS.
- **none**: shown as **Not verified**.

**Download** saves the file to your computer. **Verify** [checks it](#yow-firmware-verify). **Delete** asks you to confirm. There is no download for owners.

### Fetching firmware {#yow-firmware-fetch}

A fetch needs YOW scales **On** and a running `yow-firmware` worker. The worker downloads from `cdnfw.withings.net` only and, for a lookup, logs in at Withings' scale server (`scalews.withings.net`, or `wbs08-ws.withings.net` for a WBS08). There are these ways:

| Way | What you give | Check |
| --- | --- | --- |
| [Known firmware](#yow-firmware-known) | a device and a version, or **Download all missing** | the known size and SHA-256, where one was published |
| [Upload a file](#yow-firmware-upload) | a scale, its stock firmware version and a file you have | only the file's own SHA-256; shown as **Not verified** |
| Ask Withings what it offers a scale | a model whose lookup settings (MAC address and secret, and its client certificate where the model needs one) are saved | the SHA-1 that Withings sends |

#### Known firmware {#yow-firmware-known}

DexaFix has a list of stock images whose address at Withings is publicly known: the scales above, an older Body (WBS06) and WS-50 version, the Sleep Analyzer (WSM02) and the Aura sleep dock (WSD01). Fetch them while Withings still serves them.

- Choose a device and a version and press **Download**, or press **Download all missing** to queue every image you do not have yet.
- The list is stored with the server. Newer versions are not found by themselves.
- The WS-50 version 1701 has no published hash. It is downloaded over HTTPS only and shown as **Not verified**.
- The addresses of devices other than the scales come from third-party research (see [where the images come from](../developer/33-firmware-download-sources.md)); every image with a pinned hash was downloaded once and verified.
- Only scale images with a recipe can be flashed. The others can be stored and downloaded.
- The days setting applies to these images too. Set it to `0` to keep them.
- The scale images are about 1 MB each. The Aura dock and Home camera images are 21–34 MB, so a few of them fill much of the store's 120 MiB; keep only the ones you need.

#### Uploading a firmware file {#yow-firmware-upload}

Use **Upload firmware** on the **Firmware** page to store a stock image you downloaded yourself. Choose the scale, enter the stock firmware version as a positive whole number, choose the file and press **Upload**. The file is at most 40 MiB, the same limit as one stored image.

The image is stored as stock with origin **uploaded by an administrator** and verified **Not verified**. **Verify** checks it when the model has a recipe, and it can then be patched like any other stored stock image. The Body Scan (WBS08) has no pinned release and its Withings lookup needs a client certificate, so its 3201 stock image is fetched from **Known firmware** or uploaded here to build its `df1` and `df2` recipes.

#### Asking Withings for a scale {#yow-firmware-lookup}

The second way logs in at Withings as a real scale, so it needs the MAC address and secret of a scale of that type, saved in the model's **lookup settings** (below). There is no list of models or versions: the page offers a dropdown of the models whose lookup settings are complete — the MAC address and secret, and the client certificate where the model needs one — and one press asks Withings for that model's firmware.

- Withings may offer nothing, for example when the reported version is current. Whether a lower reported version always gives an offer is not known.
- The WBS13 and the Body Scan (WBS08) need a client certificate from inside the scale. **Models with a recipe** marks a model that needs one; save it in the model's lookup settings.
- A WBS05S cannot be looked up: Withings' form takes model codes of 2 to 4 letters and 2 digits.
- An image of a model without a recipe can be stored and downloaded, not flashed.

The MAC address, secret and certificate are kept sealed with the server and are used only for a lookup of that model; the secret is never shown again. **Jobs** lists the latest downloads, patches and checks with their state and the reason of a failure; reload the page to see a new state.

#### Lookup settings and client certificate {#yow-firmware-client-cert}

The lookup settings of a model are what Withings needs to treat the request as a real scale of that model: the scale's MAC address and secret, and for some models (the WBS13 and the Body Scan WBS08, for example) a TLS client certificate it asks for during the handshake. The certificate and private key belong to one physical device and are kept in its own secure storage, never in a firmware image. **DexaFix ships none, for any model.**

On **Firmware recipes**, each model row has **Add lookup settings** (or **Change lookup settings** when something is saved). The Body Scan (WBS08) is listed there too, so its lookup settings can be saved even though no stock image is pinned for it yet:

- Upload the certificate and private key as files (the certificate as PEM or DER; the key as PEM, PKCS#8 DER, or the 32-byte Ed25519 seed of a scale's DBLIB item `0x12C`), or paste them as PEM (`-----BEGIN CERTIFICATE-----` ... and `-----BEGIN PRIVATE KEY-----` ...). DexaFix refuses a certificate that has no matching key, and a certificate authority (such as the trust anchors a scale uses to verify Withings' server), because neither can stand in for the scale's own client identity.
- Give the scale's MAC address and its secret. The MAC address and secret can be saved without the certificate files; a model that needs a certificate still needs it before a lookup is offered.
- What is left empty keeps what is saved. **Remove lookup settings** clears both the certificate and the scale's MAC address and secret. Saving or clearing is written to the audit log, never the key or the secret.

Obtaining a real scale's client certificate and key is not something this server can derive; it takes access to the scale's own hardware. [Extracting the WBS13 client identity from DBLIB](../research/firmware-analysis/wbs13/1311/12-client-identity-extraction.md) records where the firmware keeps the two items and how to turn them into the PEM pair.

`dexafix serve` starts the worker. A split deployment runs `serve worker --providers yow-firmware` (in the Compose file the `worker-yow-firmware` service, started by the `yow` profile). Storing, sending, fetching, downloading and deleting an image are written to the audit log, and so are patching and checking.

### Patching and checking {#yow-firmware-patch}

The server can build the patched image of a recipe from its stored stock image, with that recipe. It is kept only when its size and SHA-256 hash are the reviewed ones. So a set-up gets the patched image from this server without a bridge that reaches Withings.

**Not tried on a real scale.** Flashing can make a scale unusable. YOW marks some releases as not yet tested on hardware (at present the Body+ WBS05); the page shows **YOW: not yet tested on hardware** beside them, and they are patched like the others. A recipe marked custom shows a warning on the page.

It needs YOW scales **On** and a running `yow-patch` worker. `dexafix serve` starts one. A split deployment runs `serve worker --providers yow-patch` (in the Compose file the `worker-yow-patch` service, in the `yow` profile). This worker [has no way out](07-workers.md#patching-yow-firmware).

| To build | Where |
| --- | --- |
| One recipe's patched image | **Models with a recipe**, **Patch** beside the recipe whose stock image is stored, then **Build patched image** |
| Every missing image | **Patch stored firmware**, then **Patch all** |

The work is queued: follow it under **Jobs** and reload the page. Fetch the stock image [first](#yow-firmware-fetch).

The server also builds patched images by itself: when a reviewed stock image is downloaded, and when a set-up misses one. From a set-up this is at most once an hour and 4 times a day for each model and recipe. Automatic building on stock arrival still builds only the default; other recipes are built when chosen in a set-up, or with **Patch** / **Patch all**. A missing worker or a full store is written to the log and fails nothing. A damaged stored stock image makes the job fail and is not deleted by itself: delete it and fetch it again.

#### Verify {#yow-firmware-verify}

**Verify** appears beside each image of a model with a recipe. It asks for no password. The worker reads the stored image, checks its layout and checksums, and says what it is: a known YOW release, known stock firmware, or neither, with its version. The answer is shown under **Last check**; a failed check says which check failed. **Last check** is taken from the job history, so it goes when the job does.

A check does not say that an image boots on a scale.

#### DexaFix recipes and your own image {#yow-firmware-own}

DexaFix can ship its own recipes, complete or derived, changed only by pull request; the Firmware page lists every recipe of every model, grouped by model and stock version, with its stock and patched image state and **Patch**. A derived recipe shows its base recipe. A recipe marked custom shows a warning. A candidate recipe shows a warning too (the Body Scan's TLS bypass recipe is one).

To put an image built from such a recipe on a scale, choose it in step 4 (**Firmware**) of the [set-up](#yow-setup): the model's recipes are listed there, default preselected, and the bridge asks you to type `FLASH`. An image of a recipe marked custom or candidate shows a warning first.

To put any image you have (or one downloaded from the store) on a scale, choose it under **Or use your own image** in step 4. The bridge asks you to type `FLASH UNKNOWN`, which only administrators may do.

### Overlays {#yow-firmware-overlays}

An overlay changes one thing in the image of a recipe, such as the CA in a device's firmware. **Admin**, then **Overlays**, has a switch for each one, and every switch is off until you turn it on.

| Device | Recipe | Switches |
| --- | --- | --- |
| Body Smart (WBS13) | `yow103` | its CA |
| Body Scan (WBS08) | `df1` | its CA (`df2` is not in this overlay table yet) |
| Sleep mat (WSM02) | `ot105`, `ot129` | its two CAs, `WSM02` and `WUP01`, each on its own |

The CA comes from [`secrets init`](05-reverse-proxy.md#device-certificates), which made one for every device model; the api gets the certificates only, never the private keys, through `--device-cas-file` (set in the Compose file). You need not upload anything. You can add another CA certificate, but it must be a self-signed Ed25519 CA of at most 230 bytes to fit.

- **A switch does not change an image yet.** The page stores your choice; building and installing firmware with it is not finished.
- **An overlay does not make a scale check the server.** It replaces the CA only. The recipes above turn that check off or leave it as it was.
- None of this has been tried on a real device.

## Enrolling a scale by pasting its record {#yow-enrol}

A scale that was set up with YOW's tools has an **enrolment record**: a small JSON text (`YOW-BLE-device-v1`, or `YOW-Classic-device-v1` for the WS-30 and WS-50) of at most 4 KB. It holds the scale's secret, so treat it like a password.

1. Open **Admin**, then **Scales and mats**.
2. Unfold **Paste an enrolment record**, paste the record, give the scale a label and its time zone (an IANA name such as `Europe/Amsterdam`; the label defaults to the model).
3. Choose **Enrol scale**. If you have two-step verification you are asked for a code first, as on every Admin page.
4. [Put the new scale in a household](#yow-bind). A pasted scale is in none, and nobody can be on it until then.

Only administrators can paste a record.

The server checks the record as YOW does: the format matches the model, the advertised name matches the model, the MAC address is valid, the secret is 16 hex digits, the versions are the ones reviewed for the model, and the host the scale was told to use is a valid host name. The secret is sealed in the database and never shown again. Enrolling a scale that is already known (same MAC address) replaces its secret and versions and keeps its household, label, time zone and people.

## Households {#yow-households}

People share scales through a **household**: a group of users with at least one **owner**. A scale belongs to at most one household, and a household has at most 8 active members and 8 scales. Members and owners use their **Households** page, described in [Households](../user/07-yow-scales.md#households).

**Admin**, then **Households**, lists every household with its owners and the number of its scales and Sleep mats. **Open** leads to one household, with its members, scales and Sleep mats; **Create a household** and **Who may create a household** are folded below the list. You can:

- choose who may create one: **Administrators only** (the default) or **Any user**. A user who is not an administrator can make at most 3;
- create a household, naming the first owner by user name or e-mail address, or leaving the field empty to own it yourself;
- add a person at once (**Add now**), invite them, or withdraw an invitation;
- make a member an owner, take the role away, or remove a person;
- rename a household, or delete it.

Changing who is an owner, removing an owner and deleting a household do not ask for your password; an account with two-step verification is asked for a code. Deleting a household removes its scales and Sleep mats; the readings stay with their people. The person added, removed or given a role is told by a notice.

Owners can add [guest and child profiles](../user/07-yow-scales.md#household-profiles) to their household: people who cannot sign in. The page lists them as members marked **Profile, cannot sign in**. They are not accounts: they are not in the user list or the user counts, you cannot set a password, role or anything else for them, and you do not see their readings. A household that loses its last account is removed with its profiles and their readings. An ownerless household keeps its profiles until an owner is set.

A household **without an owner** is flagged on the page. This happens when the account of its last owner is deleted. Nobody is promoted by itself, because owners see body data: make a member an owner. A household with no active member left is removed, and its scales become unbound and disabled.

What a member agrees to by joining, and what owners may do, is in [Members and roles](../user/07-yow-scales.md#household-roles). The server enforces these rules:

- An invitation must be accepted before the person is a member. The inviter gets the same answer whether or not the account exists. One person can send 10 invitations a day, and 20 can wait per household. An unanswered invitation is removed after 30 days, and at once when its sender stops being an owner or leaves. A person who declined cannot be invited again for 30 days.
- An owner sees only the readings taken on the household's scales in the last 90 days, by current members, with weight and fat percentage. Never other sources, DEXA scans, estimates or impedance.
- An owner can move such a reading to another member, with a recent code if they have two-step verification: at most 50 at a time and 200 a day. Both people are told.
- A member can leave. The last owner cannot leave while other members remain.

An owner who has set up a scale knows its secret or could read it from the scale. A removed owner still knows it and it cannot be changed: if you do not trust that person, remove the scale and set it up again.

## Putting a scale in a household {#yow-bind}

An unbound scale (one added by pasting a record, or by the wizard with **No household**) has **None** as its household in **Admin**, then **Scales and mats**, and the Admin overview lists it under **Needs attention**. On its page, choose a household and **Put in household**. Every active member gets a slot, and the weigh-ins that nobody owned are deleted, because they were weighed before the household had the scale.

A scale never changes household. To move one, remove it and add it again: it gets a new identity, so the new household cannot reach old readings.

## Putting people on a scale {#yow-slots}

A scale knows people by a **slot**: a number it echoes back with each weigh-in, a short name of up to three letters or digits that it shows, and, on some models, the screens each person sees. A scale has room for 8 people. Members of the household get a slot by themselves, when there is room.

On the scale's page, fill one row per person: the user name, the slot number (leave it empty to take the next free one), the short name (unique on that scale) and the configuration options the model offers. Only an active member of the scale's household can have a slot. To take someone off a slot, empty their user name; they stay a member of the household.

A model that offers screens has a **Choose screens** editor for each person. Screens have names, can be switched on or off and can be put in display order; the first entry (shown as **Weight + BMI** or **Weight**) is always first. **Use device defaults** removes a custom choice; leaving every optional screen off keeps only the first entry. The saved choice is normalised by the backend before it is stored. Screen choices are sent in the person's `cs` list at the next weigh-in; turning a screen off can also stop the scale taking that measurement. The page warns on models that need one of Body fat, Body water, Bone mass or Muscle mass to keep measuring body composition. On those models a person outside the age, height or reference-weight limits for body composition keeps the basic `2` screen list and their saved choice applies again once they qualify. The models with a screen choice are:

| Model | Screens a person can choose |
| --- | --- |
| Body Cardio (WBS04) | heart rate, pulse wave velocity, weight trend, body fat, body water, bone mass, muscle mass, weather, BMI, steps, vascular age |
| Body+ (WBS05) | weight trend, body fat, body water, bone mass, muscle mass, weather, BMI, steps (from YOW PR 81) |
| Body+ (WBS05S) | the same list as WBS05; not confirmed on this revision's hardware |
| Body Smart (WBS13) | weight trend, body fat, body water, bone mass, muscle mass, visceral fat, heart rate, BMI (research-based; not confirmed on hardware) |
| Body Scan (WBS08) | body fat, heart rate, pulse wave velocity, body water, bone mass, muscle mass, vascular age, nerve health (19), ECG, visceral fat, nerve health (23) |
| WS-50 | weight trend, body fat, weather, heart rate, CO2, umbrella, steps |

The WBS04 and WS-50 lists come from the protocol and research; the Body+ list follows YOW PR 81; the Body Smart and Body Scan entries come from the Withings BLE research and are **not verified on real hardware**. Unknown screen IDs are shown as `Screen N` rather than given an invented name.

On a Body+ and a Body Cardio the page also has a **Body type** per person: **Standard** or **Athlete**, the formula the scale calculates body fat with. **Not set** keeps the value copied from Withings, or standard. The scale gets a change at its next weigh-in and uses it from the one after. A weigh-in records the formula the scale had when it weighed, and that sets the athlete mode of its reading: **Athlete** is athlete mode, **Standard** is not. A reading without a known formula gets the person's default athlete mode, and a mode somebody gave a reading themselves is kept. On a Body Scan the page also has a **Pacemaker setting** per person and a read-only summary of the features DexaFix will send: **ECG** when the ECG screen is selected, **Nerve response (EDA)** when a nerve health screen is selected, **Athlete** for the Athlete body type and **Pacemaker** when the setting is on. This mapping is a best reading of the research and is not verified on hardware. The pacemaker setting does not establish medical safety. Saving a setting only stores it; it does not prove the scale has applied it.

These scales are also sent the setup settings `imt`, `f` and `g` (impedance measurement and local gravity), which a factory reset clears and without which a Body+ stops measuring body composition. A scale with a capture gets its own captured values; if its capture was made by an earlier version of DexaFix, **Recapture settings** records them. Without a capture the scale gets the defaults, with standard gravity, so a scale that was set up with its local gravity may then show a slightly different weight. On a WBS04, WBS05 or WBS05S the scale's page (administrator or household owner) has a **Scale settings** form that saves an override for `imt` (0 or 1), `f` (0 to 2147483647) and `g` (97600 to 98400), or **Reset**s it. An override takes precedence over the captured values and the model default; the page names the source currently used. If a capture exists but lacks one of the three values, none are sent until a complete one is captured or an override is saved. A saved override applies at the scale's next login, not immediately.

The scale recognises people by weight. A new slot starts with the person's latest reading. The weight field sets another one (2 to 500 kg), for example for someone without readings; their next reading from the scale replaces it. It is never shown back. The scale measures body composition only for a person whose profile has a height, a birth date and a sex, and who has a weight. Others are left off the scale, and the page says what is missing.

## Weigh-ins without an owner {#yow-unassigned}

A weigh-in goes to a person only when the scale names exactly one person on it. Otherwise (nobody, two people, a wrong clock, or a day that already has a reading from another source) it is kept as **unassigned**. The people the scale named claim them on their [My devices page](../user/07-yow-scales.md#yow-claim), and an owner assigns or deletes any of them on the scale's page or the household's Overview (see [Households](#yow-households)). They are deleted after 30 days, or as set in **Keep unassigned weigh-ins for (days)** on the [Admin page](09-the-admin-page.md); raise it, or set 0 to keep them, to have more time. A scale keeps at most 500.

## Disabling, recapturing and removing {#yow-manage}

- **The scale may sync** off: the scale's sessions end and its logins are refused, as for an unknown scale. Its data stays.
- **Recapture settings** asks for a new [copy from Withings](#yow-capture). It can be pressed once in 10 minutes per scale, by an administrator or by an owner. Owners have further limits: 3 copies a day for a household and 20 a day for the server. The models that keep their own list of people (WBS13, WBS05, WBS05S) have no such button.
- **Remove this scale** (it asks you to confirm) deletes the scale, its slots, its sessions and its unassigned weigh-ins. The weigh-ins that already belong to people stay with them.

## Copying settings from Withings {#yow-capture}

Some models need what they had at Withings before YOW: their settings and the list of people on them. The `yow-capture` worker logs in to Withings once, with the scale's own secret, reads those, and ends the session. It changes nothing at Withings and talks to `https://scalews.withings.net` only. It is the only YOW part that talks to Withings.

| Model | What is copied | When |
| --- | --- | --- |
| WBS06 | People, time and device settings, screen and summary replies | When added, and on **Recapture settings**. It cannot sync before this. |
| WBS04 | People with their screens, time and device settings | When added, and on **Recapture settings**. It cannot sync before this. |
| WS-30, WS-50 | People | On **Recapture settings** only |
| WBS13, WBS05, WBS05S | Nothing | Never |

The worker must run: `dexafix serve` starts it, a split deployment runs `serve worker --providers yow-capture` (in the Compose file the `worker-yow-capture` service, started by the `yow` profile). Without a worker the state stays `pending`. The states are `pending`, `captured` and `failed`; a failure shows its reason on the scale's page. Retries, time limit and pausing are set on the Workers page, as for any job.

What a later copy changes:

- The list of people is kept from the first successful copy.
- The settings of a WBS06 or WBS04 are taken only while the scale has none.
- A setup-settings override saved on the scale's page keeps precedence over the copied `imt`, `f` and `g` until it is **Reset**.
- The copy is stored sealed. The secret leaves the api process only inside the worker's lease.

The captured people are listed on the scale's page with their number, short name and name. The scale keeps them:

- To give a member the place of a captured person, enter that number as the member's **Slot**. The member's data then replaces the person's.
- A captured person with no slot is sent to the scale as Withings had them.
- A person whose slot is removed from the scale is left out from then on.
- A WBS04 or WBS06 also receives members who are not in the captured list. A WS-50 receives only the captured places, so give each member a captured number. A WS-30 is never sent a list.
- Captured people without a slot count towards the eight places of a WBS04 or WBS06.

Unlike YOW, the server sends the list at every login, not once after a change. It also does not compare the captured device settings with the feature mask the scale reports.

## Security {#yow-security}

- A scale proves it knows its secret with a hash over a one-time code; the secret is stored sealed with the server's key and never leaves the api process.
- Enrolling by pasting a record needs an administrator. Removing a scale needs an administrator or an owner of its household, and a two-step code for an account that has one.
- The Admin pages ask an administrator with two-step verification for a code.
- Failed scale logins are counted over 5 minutes and limited, and the answer for an unknown or disabled scale looks like a wrong hash.
- Scale requests are limited per scale address and share the load limit of the public API.
- Enrolling, changing, recapturing, removing and the slots are written to the audit log (`yow.enroll`, `yow.scale_changed`, `yow.capture`, `yow.scale_deleted`, `yow.scale_bound`, `yow.slots`), as are the changes of households (`household.*`). The log never holds a secret.

## Troubleshooting {#yow-troubleshooting}

| Symptom | What to check |
| --- | --- |
| "Unsupported device enrollment record" | The format, the model and the name in the record must agree (see the table above). |
| "BLE identity is outside the reviewed profile" | The firmware or bootloader version is not one of the versions in the table. |
| "Invalid device capture time" | The record is dated in the future or is empty of a capture time. Export it again. |
| The Admin page refuses the certificate | It must be ECDSA P-256 and small; run `dexafix tls-check` against the listener. |
| A scale never shows **Last seen** | The scale cannot reach the listener on port 80 or 443, the **On** setting is off, or the host name differs from the one set. |
| "A person on a slot must be a member of the scale's household first" | Add the person to the household, or wait until they accept the invitation on their Households page. |
| "Put the scale in a household first." | The scale is unbound: see [Putting a scale in a household](#yow-bind). |
| A WBS04 or WBS06 always gets 503 | Its settings are not copied yet: check the capture state and that the `yow-capture` worker runs; see [Copying settings](#yow-capture). |
