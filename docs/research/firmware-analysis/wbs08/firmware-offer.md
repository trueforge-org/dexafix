# WBS08 firmware offer

Obtained with `tools/probe_withings_firmware.py --model WBS13 --host
wbs08-ws.withings.net`, using this unit's own MAC, DBLIB-derived `mfgid`
(item `0x0B`, see `bluetooth-debug-dump.md`), and its device client
certificate/key ([`certificates/device-client/`](../../../../certificates/device-client/README.md)). `--insecure` was used (no server
certificate verification), so the server identity itself was not
cryptographically confirmed; the URL matches the firmware-path pattern
predicted in `bluetooth-debug-dump.md` (`wbs08/wbs08_3201_<suffix>.bin`).

- Firmware URL: `https://wbs08-fw.withings.net/wbs08/wbs08_3201_xtPZbO.bin`
- SHA-1 (from the offer): `4b33ae0d60f9339a5a9582f41cb3ba85bb08ee5b`
- Reported firmware version requested: 1311 (WBS13 form); offer is for 3201
- Status: both `/once` and `/session` calls returned Withings status 0

## Download

Fetched with `curl -k` (TLS verification off; same untrusted factory chain as
the API host, so this is not independently confirmed to be Withings' server)
into `dump/wbs08_3201_xtPZbO.bin` (gitignored, see
`../.gitignore`'s `*/dump` pattern). Intake fields per the checklist above:

- File size: 1,325,892 bytes
- SHA-1: `4b33ae0d60f9339a5a9582f41cb3ba85bb08ee5b` — matches the offer exactly
- SHA-256: `35eb494c028cb98df81d72a12e0df1f00890d1807287b41e36993829e4e1b784`
- `file`: reports plain `data` (no recognized container signature)

The SHA-1 match confirms the downloaded bytes are identical to what the
offer named; it does not independently confirm the file is genuine, since
both came from the same unverified TLS connection.
