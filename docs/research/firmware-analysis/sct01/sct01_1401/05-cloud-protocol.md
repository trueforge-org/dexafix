# Withings cloud protocol — `sct01_1401_stock`

The Thermo talks to the Withings cloud over HTTPS using the same session-based
protocol family as the scales. All strings **observed** in
`sections/application.bin` (`strings.md`); field semantics **inferred** from the
templates.

## Host and transport (observed)

- Backend host: **`ws.withings.net`** (observed string). DNS safety check:
  `DNS response for wrong host name`, `HPE_INVALID_HOST`.
- Requests are plain HTTP/1.1 over a TLS socket: `GET %s HTTP/1.1`, `Host: %s`,
  `HTTP/1.0 %d`, `invalid HTTP version`. See `06-tls.md` for the TLS layer.
- A connection manager chooses the bearer: `[CNLIB] Try to connect via wifi`,
  `[CNLIB] Connect BT OK/FAILED`, `[CNLIB] Connect wifi OK` — i.e. the cloud
  session can run over Wi-Fi **or** be relayed over BT/iAP2 through a paired phone
  app.

## Session / login (observed templates)

- Session start / "once" nonce: `[WS] In StartSession, once <%s>`,
  `[CM] Start Session Failed`. The `once` value is the server-issued nonce used
  to authenticate the session (**inferred**, same role as the scales' `/once`).
- A keyed challenge request:
  `action=get&mac_address=%s&service=%s&challenge=%s&method=sha&keyonly=1` —
  a SHA-based challenge/response keyed to the device MAC and a named service
  (**inferred**: this fetches a per-service key or proves possession of the
  device secret).
- Identity material referenced: `accountid`, `accountids`, `account_secret`,
  `sensor_id=%s`, and the per-unit `mfgid`.

## Data/session actions (observed)

Query-string templates, all `&sessionid=%s`:

| Template | Inferred purpose |
| --- | --- |
| `action=create&sessionid=%s&sessionidaccount=%s` | open an upload session for an account |
| `action=store&sessionid=%s&source=%d&type=%d&format=%s&data=` | store one measurement record |
| `action=batchstore&sessionid=%s&macaddress=%s` | batch-upload buffered records |
| `action=fire&sessionid=%s` | commit / finalize the session |
| `action=delete&sessionid=%s` | drop a session |
| `action=getforthermo&sessionid=%s` | **Thermo-specific** pull (settings/user roster for the thermometer) |

The connection manager (`[CM]`) buffers records in DBLIB and uploads them:
`[CM] AM stored !`, `Battery stored !`, `Bkp stored !`, `Boot trace stored !`,
`RamBkp stored !`, `[CNLIB] New measures !`, `[CNLIB] No measure stored don't
connect...`. So the device stores measurements locally and only connects when it
has something to send or an update to check.

## Relation to DexaFix

DexaFix's scale support targets the scale models (WBS/WS families); **SCT01 is a
thermometer and is not a DexaFix-supported model** (`04-...`/`01-container.md`).
The cloud protocol shape is the same family (`once`, `sessionid`, create/store/
fire), but the `getforthermo` action and the temperature record types are
product-specific. This image is useful to DexaFix only as a **reference for the
shared Withings cloud/container conventions**, not as a flashable target.

## Unknowns

- The exact construction of the `once`/`challenge` hash (inputs, salt) — named,
  not traced.
- Record `type`/`format`/`source` code values for temperature measurements.
- Whether `getforthermo` carries a user/household roster (plausible by analogy to
  the scales, but **unknown** here).
