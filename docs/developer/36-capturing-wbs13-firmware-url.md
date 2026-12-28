# Capturing a WBS13 firmware URL

**Status: static analysis of stock firmware 1311; not tried on a real scale.**
The trace below establishes which request the scale makes and what it requires
of the server. It does not establish whether Withings currently offers an
`http` or an `https` address, or whether a unit can be made to receive an offer.

A current firmware URL contains a random suffix that Withings gives only to a
genuine scale of that model
([download sources](33-firmware-download-sources.md)). We do not need the
image, only the URL the scale tries to fetch. This page traces whether
rerouting the download host can reveal it.

## What the WBS13 firmware does

The stock image is `wbs13_1311_stock.bin`. Addresses below are application
virtual addresses, base `0x08008000`; the full analysis is in
[the WBS13 boot and update notes](../research/firmware-analysis/wbs13/1311/04-boot-and-firmware-update.md).

1. The session reply can contain `syp.blc` and `syp.sha1`. The unindexed reply
   handlers at `0x08047a90` and `0x08047a68` duplicate those values into the
   session object (URL at `+0x204`, SHA-1 at `+0x208`). When the session ends,
   the handler `FUN_08047568` reaches block `0x080476ba`, which calls
   `FUN_08048048(url, sha1)` and then frees and zeroes `+0x204..+0x20B`.
2. The URL is handed to the HTTP client unchanged. The client's URL parser
   (`0x0802c338`) accepts the lowercase schemes `http` and `https` only, chooses
   port 80 or 443 when the URL gives none, and rejects anything else with `Bad
   protocol`. It does not force HTTPS.
3. That choice reaches the connection setup (`0x0805e670`). For `http` it uses
   a plain socket. For `https` it installs the stock TLS callbacks: the WBS13
   model-CA verifier and the scale's factory client certificate.
4. The same HTTP client builds the request, including its path and query. A
   complete request line therefore reaches the target host only after a URL has
   passed this parser, and for HTTPS only after the TLS connection succeeds.

The TLS details matter to a capture. Stock HTTPS is TLS 1.3 with Ed25519 server
keys and verifies the server chain against the WBS13 CA compiled into the
firmware. It **skips** the chain walker's optional hostname/SAN comparison,
because the verifier is installed with a null name context
([stock TLS verification](31-stock-tls-verification.md)). It presents the
scale's factory client certificate too. A certificate not signed by that
built-in CA is rejected before the HTTP request is sent.

## What this means for interception

The scheme in `syp.blc` decides whether the request is visible:

| Offered URL | Stock WBS13 | What a redirection reveals |
| --- | --- | --- |
| `http://…` | Cleartext, port 80 | The whole request target |
| `https://…`, WBS13 CA cert | TLS first, then request | Host and SNI only |
| Self-signed `https://…` | TLS check fails | Attempted connection only |
| No offer | Nothing fetched | Nothing |

DNS does not change the scheme. A redirection of the download host therefore
works for the first row only. There is no fallback from HTTPS to HTTP in this
path: the parser sets the scheme once and connection setup follows it. Moving a
vendor-issued HTTPS URL to HTTP would require changing the offer in the
Withings session reply, which needs access to that authenticated reply. Once
there, reading the URL directly would be simpler than rewriting it.

A self-signed certificate is enough only when the verifier is off. YOW's
owner-server patch disables the verifier and client identity, but it also
discards vendor update offers once an owner server is configured. On stock 1311
the verifier stays installed, so a self-signed leaf fails before the request.
If a certificate signed by the WBS13 CA were available, any hostname would pass,
because stock passes a null name to the walker and skips the optional
hostname/SAN comparison; the CA's private key is not available.

## Trying the HTTP case

This is the test with no firmware change. Its prerequisites are not small: a
working WBS13, an update Withings is willing to offer it, and control of the DNS
answer it uses. A spare scale is preferable because getting an offer can require
an older firmware version.

1. Put the scale on a test network whose DHCP hands out a DNS resolver we
   control. Forward ordinary queries normally so the scale can still reach the
   Withings session host and complete its real login.
2. Override only the expected firmware download host, `cdnfw.withings.net`, to
   a capture machine on the same network. If the offer uses another host, the
   resolver's query log names it; the URL itself is not visible at that point.
3. Run a listener on port 80 that records the first request bytes and the
   `Host` header. It need not be a working web server. After reading the request
   it can answer `404` or close the connection. Do not serve an image.
4. Leave the Withings session host untouched. The scale must obtain the offer
   from Withings; our own offer would contain our own URL, not the vendor URL we
   want to observe.
5. If the scale reports a current firmware version and makes no request,
   Withings sent no offer. The login is authenticated, so its version report
   cannot simply be edited in transit. An older stock image can be restored on
   a spare unit with the bridge, but that changes the unit and is a separate
   risk.

The first bytes distinguish the cases. An HTTP request starts with a method
such as `HEAD` or `GET` and contains the path immediately. A TLS ClientHello
starts with binary record bytes (`16 03` for TLS), and only the hostname can be
read from SNI. Record the complete request target without truncating its query,
the method, the destination address and the first bytes of the connection. Never
record the scale's login secret or factory certificate: this capture does not
need them.

Failing the transfer is safe for the observation. With no image, or an
incomplete one, the scale cannot satisfy the SHA-1 it was offered and should not
schedule a flash. It may retry the download, so remove the DNS override after
the first request.

## When the offer is HTTPS

There are three ways to continue, in increasing order of change to the scale:

- **Report the received URL from the scale.** A diagnostic build can expose the
  value stored in the session object when the reply is parsed, before any
  download starts. This leaves the authenticated Withings TLS connection, its
  verifier and its client certificate untouched, and works whichever scheme the
  server chose. It needs a firmware change and a flash on a test unit.
- **Terminate TLS locally.** To reach the request, the server must satisfy the
  same verifier and protocol limits as Withings: a certificate signed by the
  WBS13 CA, TLS 1.3, Ed25519, inside the record-size limits. A self-signed
  certificate does not satisfy that on stock firmware. A modified build could
  accept a second trust anchor or skip verification for the download host, but
  it must keep verification and the client identity working for the Withings
  session itself.
- **Use a build with verification disabled.** The YOW owner-server path accepts
  a self-signed HTTPS server; a local server then sees the URL in the request.
  However, that patch currently suppresses the vendor offer. Keeping the offer
  requires another firmware change, so this is not a shorter route than
  reporting the URL.

The second option needs the most care: accepting any certificate for the whole
connection would remove the authenticated Withings session that produced the
URL. The first option avoids changing that part of the firmware at all.

## Limits

- The offer is bound to the authenticated unit and model. A WBS13 can reveal a
  WBS13 URL only; it is not a way to ask for a WBS08 image.
- A URL is sufficient; an accepted image is not. The scale can fail the transfer
  after sending the request.
- Static code shows the scheme and TLS checks for this image. Whether Withings
  currently issues an `http` URL, and how it chooses to issue an offer, must be
  observed on the live system.
- No capture has been run with this procedure. The tables describe the code
  paths, not a hardware result.

## Related pages

- [Where the stock firmware images come from](33-firmware-download-sources.md)
- [Pushing firmware updates to YOW scales](20-ota-firmware-plan.md)
- [Stock firmware TLS verification](31-stock-tls-verification.md)
- [WBS13 boot and firmware update notes](../research/firmware-analysis/wbs13/1311/04-boot-and-firmware-update.md)
- [WBS13 TLS notes](../research/firmware-analysis/wbs13/1311/09-tls.md)
