# The ECG result and signal upload, traced

This page is a deep trace of the two requests a Body Scan (WBS08) makes
for one ECG: the classification result (`/measure action=store`) and
the raw signal (`/v2/signal action=store`). It replaces guesswork in
[measurement, ECG and BIA](10-measurement-ecg-bia.md) and
[network endpoints](15-network-endpoints.md) with addressed function
traces. Everything here is static analysis of `application.bin`
(application link base `0x4000`, see [memory and boot](02-memory-and-boot.md));
no device was contacted and nothing was executed. The trace was done
twice, independently, by two passes over the same decompiled functions;
where the passes agree the confidence is marked high, and the one place
they still disagree is called out as open.

## Where an ECG is produced: `FUN_00025688`

`FUN_00025688` is the combined ECG/PWV acquisition and classification
routine (called from the measurement dispatcher `FUN_000128B8`'s
`MEAS_CARDIO` path, see [measurement](10-measurement-ecg-bia.md) and the
[function map](14-function-map.md)). It selects between two detector
algorithms at runtime and produces, per completed acquisition, both the
classification fields later sent with `/measure action=store` and the
raw signal later sent with `/v2/signal action=store`.

### Two algorithm versions

| Algorithm | `algo` value sent | Selection | Evidence |
| --- | --- | --- | --- |
| older (feature 27 off) | `0x01060300` (17171200) | feature 4 on | `FUN_00025688` |
| newer (feature 4 on) | `0x01020401` (16909313) | feature 4 wins when both are on | `FUN_00025688`, `0x2caac` |

`algo_params["1"]` is the person's stored "classification region"
setting (persistent key `0x11F`, also named in
[measurement](10-measurement-ecg-bia.md)): `-1` if the setting cannot be
read, and always `1` on the older algorithm.

### Result codes (type 130)

| Algorithm | Observed codes | Where |
| --- | --- | --- |
| older (`0x01060300`) | `0` normal at 50–100 bpm; `1` atrial fibrillation; `5` noise; `8` inconclusive, or a rate outside the range; `-2` processing error (still stored) | `FUN_0002cf5c` |
| newer (`0x01020401`) | `6` HR below 50; `7` HR above 150; `9`/`10` label 0 at 50–99/100–150 bpm; `11`/`12` label 1 at the same rates; `2` inconclusive; `5` unreadable | `FUN_000694ec`, table at `0xB17EE` |

For the older algorithm, "AFib = 1" is well supported: the firmware's
own "AFIB weight" adjustment is applied specifically to class `1`. That
"normal" and "noise" are the right English names for the other codes is
inferred from context, not from a string. For the newer algorithm,
reading label `0` as sinus and label `1` as AFib is a medium-to-high
confidence inference from the HR-band pairing (`9`/`10` vs `11`/`12`);
the screen that shows this result to the person was not traced, so the
mapping from code to on-screen wording is not confirmed. **Store the
code, `algo` and region as sent; do not reduce them to a boolean.**

### Heart rate and intervals

- Type `11` (heart rate) is left out of the upload entirely when its
  value is `0`.
- The intervals (QT = type `137`, QTc = `138`, PR = `136`, QRS = `135`,
  all in milliseconds per the family convention, see
  [API notes](../../../../developer/09-withings-api-notes.md)) are sent
  only by the older algorithm, and only when at least one of the four is
  non-zero; a `0` in one of them means "not available", not a measured
  zero.

## Request 1: the result (`/measure action=store`)

Traced to `FUN_0004fdd8` (the signal-recording loop's per-record
upload step) calling the request builder `FUN_0004fba4`.

- **Method and framing.** `POST` to the path `measure`, chunked,
  form-encoded, same transport primitives as every other endpoint
  ([network endpoints](15-network-endpoints.md)). The query suffix
  `?appliver=3201&appname=WBS08&apppfm=device` is appended the same way
  as on every request (`FUN_0004d278`).
- **Form fields, in the order the firmware writes them:**
  `action=store`, `sessionid`, `getcreatedmeasgrps=1`, `userid`,
  `devtype=1`, `category=1`, `attribstatus`, `meastime`, `measures=`
  followed by a JSON object `{"measures":[...]}`.
- **`attribstatus`:** `9` when the person has both feature `4` and
  feature `12` set, else `0` (`FUN_0002caac`; see the feature IDs listed
  in [measurement](10-measurement-ecg-bia.md)).
- **One measure entry per classification field**, each
  `{"value":V,"type":T,"unit":U,"algo":A,"algo_params":{"1":R}}`: type
  `130` (classification) always; type `11` (heart rate) when non-zero;
  types `135`–`138` (intervals) as a group when any is non-zero and the
  older algorithm ran. `algo` and `algo_params` are the values from the
  table above on every entry of one upload.

Synthetic example (not a captured request; the values are invented to
show the shape):

```text
POST measure?appliver=3201&appname=WBS08&apppfm=device HTTP/1.1
Content-Type: application/x-www-form-urlencoded; charset=utf-8
Transfer-Encoding: chunked

action=store&sessionid=SYNTH&getcreatedmeasgrps=1&userid=12345&devtype=1&category=1&attribstatus=0&meastime=1766000000&measures={"measures":[{"value":9,"type":130,"unit":0,"algo":17171200,"algo_params":{"1":0}},{"value":64,"type":11,"unit":0,"algo":17171200,"algo_params":{"1":0}}]}
```

### The required reply (high confidence, both passes)

The response parser's field table (around `0x929f4`–`0x92a54`, read by
`FUN_0004fdd8`/`FUN_0004d4e0`) defines only `status` at the top level
and `body.measuregrps[].grpid` underneath it — **not** a bare
`body.grpid`. The type of `grpid` is JSON integer (parser type 5): a
quoted string is not accepted. If several groups are present, the last
one read wins; in practice one group is all the firmware ever asks for
here.

```json
{"status":0,"body":{"measuregrps":[{"grpid":987654321}]}}
```

Accepted `status` values and their effect on the stored `grpid`
(`FUN_0004fe84`):

| `status` | Effect |
| --- | --- |
| `0` or `520` | `grpid` is taken from the reply |
| `214` | `grpid` is cleared to `0` |
| anything else | the reply is not parsed for `grpid` at all; whatever was already in memory stays |

The reply buffer is 256 bytes (`FUN_0004fe08`); overflowing it empties
the buffer and the parse fails, so a reply must stay at or under 255
bytes.

### What happens to the recording (high confidence, both passes)

The per-record loop (`FUN_000275f0`) does, for each stored recording in
order: read its 0x58-byte header, `POST measure` as above
(`FUN_0004ff08` → `FUN_0004fdd8`), then `POST /v2/signal`
(`FUN_00050032`, see below), then **delete the record** — regardless of
how either POST went.

- **`grpid` comes back `0`:** the record is kept and retried once, in
  the same pass. On a **second** consecutive `0` (or a reply whose
  `status` the parser does not recognise, which leaves the old value in
  place), the record is deleted anyway (`FUN_000500a2`–`AC`). There is
  no backoff, and the retry re-sends the same measures, so a server must
  make this request idempotent for the same `(device, userid, meastime)`
  — a second identical request must not create a second result.
- **The `grpid` slot is never initialised** before a record's first
  read (the header read at `FUN_0007fe30` ends exactly before it in
  memory). After a transport failure, an unparsable or empty reply, or
  any `status` outside `{0,520,214}`, whatever was already in that
  memory slot — stack garbage on the very first recording of a session,
  or the previous recording's `grpid` afterward — is what the firmware
  then sends to `/v2/signal`, and the record is still deleted. **A
  server cannot assume a `grpid` on an incoming `/v2/signal` request
  actually belongs to the result it looks like it belongs to**; it must
  check it against a result it has itself issued for the same device,
  user and time, not trust the number alone.

## Request 2: the signal (`/v2/signal action=store`)

Traced to `FUN_0004fec4` (the upload loop) and its chunk callback
`FUN_00085792` (this function has no saved decompilation; it was read
from a raw Thumb disassembly of the same image, see
[functions](functions.md) for the decompiled-set boundary).

- **Method and framing.** `POST /v2/signal`, chunked. The
  `Content-Type` header is still `application/x-www-form-urlencoded`
  (`FUN_0002fd14`–`86`) even though the body is raw binary: **the
  content type on this request is not a reliable guide to how the body
  should be parsed.** A `Binary-Param: signal` header names the binary
  field, but there is no form parser applied to the body at all — it is
  sent (and must be read back) as a flat byte stream, not as
  `multipart/form-data` or a URL-encoded value.
- **Query parameters**, all in the query string, not the body:
  `sessionid`, `userid`, `timestamp`, `signaltype`, `metafreq`,
  `metaformat`, `metasize`, `metaresolution`, `metachannel`,
  `metaoffset`, `metagain`, `metaqfix`, `metatotalsize`, `metaduration`,
  `metafilterbank`, `metapreprocessing`, `fw`, `grpid`, followed by the
  same `appliver`/`appname`/`apppfm` suffix every request carries.
- **Fixed values observed for this device's ECG stream**, from the
  setup call at `FUN_00025852`–`82`, the recording tracker `FUN_0002c98c`
  and the initial-data block at `0xccb38`:

  | Field | Value | Meaning |
  | --- | --- | --- |
  | `signaltype` | `8` | observed constant; not named in the firmware's own text |
  | `metafreq` | `500` | samples per second, per channel |
  | `metaformat` | `0` | observed constant; not named |
  | `metasize` | `2` | bytes per sample |
  | `metaresolution` | `16` | bits per sample |
  | `metachannel` | `4` | channel **count**, not an index |
  | `metaoffset`, `metaqfix`, `metafilterbank` | `0` | — |
  | `metagain` | `621` | see "Gain" below |
  | `metapreprocessing` | `1` | — |
  | `metaduration` | `30` | nominal only; not recalculated from the actual sample count |
  | `metatotalsize` | (scalar samples written) × `2`, at most `120000` | the real byte length of the body |

  `metatotalsize / 8 / 500` gives the true recording length in seconds
  more reliably than `metaduration`, because the latter is a constant.

### Body layout (high confidence, both passes)

The body is raw bytes, chunked in pieces of at most 256 bytes by the
send callback (chunk boundaries carry no meaning). Each **frame is 8
bytes**: four signed 16-bit little-endian samples, one per channel,
interleaved. At 500 Hz and 4 channels this is `500 × 4 × 2 = 4000`
bytes per second of recording, and the firmware's own 120,000-byte cap
is exactly 30 seconds of that. A truncated flash read is reported as
ordinary end-of-data (`FUN_0008579a`), so a short upload can look
complete to a naive reader — **the body length must be checked against
`metatotalsize`, not merely accepted**.

Example frame (channel values 100, −20, −50, 40): `64 00 ec ff ce ff
28 00`.

### Which two physical signals are in the four channels

The acquisition (`FUN_000049f0`, flush loop at `0x258ec`–`3c`) produces
two underlying electrode signals, **each sent both raw and filtered**:
not four independent leads.

| Index | Content |
| --- | --- |
| 0 | first signal, raw, delayed to align with the filtered copies |
| 1 | first signal, filtered |
| 2 | second signal, raw, delayed |
| 3 | filtered(first) minus filtered(first − second); approximately the filtered second signal |

The debug console's own CSV header for this acquisition (already noted
in [measurement](10-measurement-ecg-bia.md)) names the two raw columns
`la_diff` and `ra_diff`. A later helper, `FUN_0008a362`, derives six
values from the two filtered inputs in a shape that matches the
standard derivation of leads I, II, III, aVR, aVL and aVF from two
electrode differences, and lead I (first minus second) is the same
quantity in both readings.

**Open disagreement between the two passes — not yet resolved:** one
pass read the four channels as "lead II raw, lead II filtered, lead III
raw, lead III filtered", reasoning from how `FUN_0008a362`'s derivation
treats its two inputs. The other pass read the same evidence as `la_diff`
and `ra_diff` directly (the debug header's own names), without applying
the lead-derivation step, and declined to label indices 2 and 3 as "III"
on that basis. Both agree on lead I = index 0/1 minus index 2/3-derived.
**Do not label the four uploaded channels as clinical leads II and III
without further evidence**; store them as four raw channels and leave
any lead derivation for later, clearly marked as inferred.

- **Sign:** signed (`ldrsh`, i.e. a signed halfword load, at the read
  site `0x4af8`). The filtered values are truncated to their low 16
  bits with no saturation check, so an extreme filtered value could in
  principle wrap rather than clip.
- **Gain:** `621` is a fixed constant (`0x1fff06a8`); no other writer of
  it was found. The firmware itself scales raw counts by `× 289 / 621`
  in one place (`0x4bbe`–`c6`). Reading `621` as "counts per millivolt"
  is a plausible but **unconfirmed** interpretation; store the raw
  counts and the gain value together rather than converting to a
  physical unit.
- **Electrode wiring and polarity** (which physical electrode is `la_diff`
  versus `ra_diff`, and the sign convention of each) were not traced.

### Acquisition and storage, for context

- The device stabilises for about 2 seconds, then records for 30
  seconds.
- A lead-off condition or an aborted run discards the recording before
  it is ever queued for upload; only complete recordings reach the
  upload loop described above.
- The combined IPG/BCG/ECG console command named in
  [measurement](10-measurement-ecg-bia.md) is a diagnostic tool; IPG and
  BCG samples were not found in this upload stream.

### What happens on any outcome (high confidence, both passes)

The `/v2/signal` POST's result — success, an HTTP error status
(including `503`), or a transport failure — is only OR-ed into a return
code that is never itself checked by the caller before the delete step
above runs. No code path was found that inspects the HTTP status code
of this request; only a transport-level failure or an unparsable JSON
reply changes the OR-ed value, and even that does not stop the delete.
**A server gets, in effect, one chance to receive and durably store an
ECG signal.** A `{"status":0}` reply under roughly 128 bytes is enough
to satisfy the parser; nothing in the traced code reads anything back
out of this particular reply. Store the signal **before** sending the
reply, because a reply the firmware accepts always leads to deletion.

## Summary table

| Item | Confidence | Both passes agree? |
| --- | --- | --- |
| Result reply must be `body.measuregrps[].grpid`, integer, non-zero | high | yes |
| Result `grpid=0` twice in a row deletes the recording | high | yes |
| Stale/garbage `grpid` can reach `/v2/signal` after a failed result exchange | high | yes |
| Signal body is 8-byte frames of 4×int16 little-endian, interleaved | high | yes |
| Recording is deleted after `/v2/signal` regardless of outcome, including a `503` | high | yes |
| `signaltype=8`, `metafreq=500`, `metaformat=0`, `metasize=2`, `metaresolution=16`, `metachannel=4` for this stream | high | yes |
| Classification codes per algorithm version (the two tables above) | medium–high | yes, with the English names for some codes inferred |
| Four channels are two signals each raw+filtered, not four leads | high | yes |
| Which two channels (if any) are clinical leads II/III | low | **no — open, see above** |
| Gain `621` means counts per millivolt | low | n/a, flagged unconfirmed by both |
| Electrode polarity and physical wiring | none | not traced |

## What this means for DexaFix

See [the server-side implementation](../../../../developer/13-yow-protocol.md)
(once written) for how `pkg/withings/proto`/`pkg/withings/backend`
apply these facts. In short: the current reply shape in
`scaleproto.StoreReply` must change to match the `measuregrps[].grpid`
shape above; attribution of an ECG result must be decided once, when
the result is first received, and never recomputed when the later
signal arrives, because a real device may re-deliver a signal under a
`grpid` that no longer matches the roster state that produced it;
and raw signal bytes should be kept as given — unconverted, unlabelled
by lead — until the open disagreement above is resolved by a real
captured upload.

[Back to the 3201 entry](README.md).
