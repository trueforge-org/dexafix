# TLS setup and what it verifies

## What is present

`wifi.bin`'s string table contains a TLS library's own OID and cipher-suite
name tables (observed):

```text
id-md5
id-sha1
id-sha224
id-sha256
id-sha384
id-sha512
SHA-1 / SHA1 / SHA-224 / SHA224 / SHA-256 / SHA-384 / SHA-512
TLS-RSA-WITH-AES-128-CBC-SHA
TLS-RSA-WITH-AES-128-CBC-SHA256
TLS-RSA-WITH-AES-256-CBC-SHA
TLS-RSA-WITH-AES-256-CBC-SHA256
```

This is a small, RSA-only cipher-suite set (no ECDHE, no AEAD/GCM suites),
consistent with an embedded TLS library of this era (roughly mbed TLS/
PolarSSL vintage circa 2013–2015) built with a minimal feature set for a
constrained MCU. No certificate bytes (`-----BEGIN CERTIFICATE-----` or
similar PEM/DER markers) were found as printable strings in any section —
expected, since certificates are binary/DER and would not appear in a
printable-string scan; locating an embedded certificate or public key would
need a targeted binary search or Ghidra data-type recovery, which this pass
did not do (**unknown**, not absence-confirmed, per the brief's own caution
about string scans).

## Whether/where it is actually used

This is the central open question for this page, and it is **not
resolved**:

- `pkg/withings/model/models.go` and `pkg/yow/profile/profile.go` document
  WS-30 as a **"classic"** model using plain HTTP for its Withings cloud
  sync (`Classic` transport, `ClassicGates: true`; `// Classic reports
  whether the model uses the classic transport (plain HTTP, MD5)`), and the
  firmware-CDN URL for this model in `pkg/yow/profile/firmware.go` is
  plain HTTP (`http://cdnfw.withings.net/wbs03/…`).
  This matches the brief's own framing of WS-30 as "HTTP-only".
- Yet the TLS cipher-suite/OID strings above are present in this exact
  image's Wi-Fi-adjacent code, and an `https://%s/%s` URL-builder format
  string sits right next to the `http://%s/%s` one (see
  [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)).

Two explanations are both plausible and neither was confirmed in this pass:

1. **Dead/shared code**: the TLS library and the HTTPS URL builder are
   linked in from a common SDK/build shared with later, HTTPS-capable
   models (WBS04/05/06/13), but never actually invoked by WS-30's own call
   paths. Supported by: the format-string evidence alone does not prove a
   call site exists; `grep`-ing the decompiled pseudocode for `DAT_`-style
   literal-pool loads near these strings was not done (would require
   per-string xref queries this pass's budget did not cover).
2. **A narrower, real use**: TLS is used for something other than the main
   measurement-sync path — e.g. an Apple iAP data-session negotiation (see
   [`07-bluetooth.md`](07-bluetooth.md)'s `[iAP] CloseDataSessionForProtocol
   while DoAuth`), a firmware-update integrity channel, or a specific "weather"/
   third-party service call (the `method=sha` challenge noted in
   [`08-withings-cloud-protocol.md`](08-withings-cloud-protocol.md)).

**What this means for the WS-30 threat model, stated conservatively**: this
pass did **not** find evidence that the scale's *measurement upload* path
(the `action=new`/`action=store`/`action=batchstore` CGI calls) uses TLS —
that path's own strings only show the plain-`http://%s/%s` builder and the
MD5-hash login scheme documented elsewhere in this repository. The TLS
library's presence is real but its caller(s) are **unidentified**.

## Related document

`docs/developer/31-stock-tls-verification.md` is named in the brief as a
lead for TLS verification behaviour; it was not read in this pass (out of
scope for this image, which — per the above — may not use TLS on its main
sync path at all). A future pass investigating TLS usage on this specific
model should start there and then locate the actual call site with
`find_xrefs_to_name` on the cipher-suite strings above.
