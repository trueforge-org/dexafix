# What could go back to YourOwnWeigh

Which things DexaFix does that are worth offering to [YourOwnWeigh](https://github.com/tomanthony/YourOwnWeigh) (YOW). For DexaFix maintainers who decide what to propose. Sent upstream on 2026-12-24, both awaiting review: [#104](https://github.com/yourownweigh/YourOwnWeigh/pull/104) (candidate 1) and [#105](https://github.com/yourownweigh/YourOwnWeigh/pull/105) (login codes running out). YOW has since moved to `yourownweigh/YourOwnWeigh`.

Checked on 2026-12-24 against YOW at [`ae2e533`](https://github.com/tomanthony/YourOwnWeigh/tree/ae2e533867b6bdecddf050fd435c175dee791e78), by reading its code. All links to YOW point at that commit.

> **Nothing here has been tried on a real scale or with Bluetooth hardware.** Where a candidate depends on how a scale reacts, we do not know how it reacts.

## Before proposing anything

- **Licence.** DexaFix is AGPL-3.0 and YOW is MIT. Code offered to YOW must be offered under MIT, so agree that with its authors first.
- **Process.** YOW's [`CONTRIBUTING.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/CONTRIBUTING.md) asks for an issue before anything beyond a small fix. It accepts AI-written code that the author has checked and understands.
- **Already open upstream.** Look at the [upstream review](17-yow-feature-parity.md#upstream-review-of-2026-12-23) and at YOW's issues and pull requests, so that nothing is proposed twice.
- **Security.** YOW has private vulnerability reporting on GitHub. Use it for the second of the [two points on the scale login](#security-notes-on-the-scale-login). The first is public in #105.

## Ranked candidates

| Rank | Candidate | Kind | Effort for us | Confidence |
| --- | --- | --- | --- | --- |
| 1 | Fix YOW's stale scale check script | Bug | Small fix | High |
| 2 | Simulated Bluetooth scale for the Python bridge | Test tool | Reusable, needs Go | High that it works, medium that YOW wants it |
| 3 | Move a wrongly assigned reading | Feature | Idea, rewrite in TypeScript | High that it is missing |
| 4 | Send the roster again if the reply was lost | Robustness | Small change | Code: high. Effect on a scale: unknown |
| 5 | Do not refuse a whole upload for one bad value | Robustness | Small change | Code: high. Effect on a scale: unknown |
| 6 | Mutated firmware images as test input | Test input | Python, needs adapting | Medium |
| 7 | Check a server certificate before pointing a scale at it | Tool | Runs as it is | Medium |

### 1. The scale check script disagrees with the server

- **YOW today:** [`tools/check_worker_scale_api.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/check_worker_scale_api.py) expects `503` from `/v2/weather`. The server answers `200` with an empty series (`fixture` in [`scale_api.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/scale_api.ts)). [`tools/check_offline.sh`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/tools/check_offline.sh) does not run the script, which would explain why nobody noticed.
- **Ours:** [`check_scale_api.py`](../../tools/yowcheck/check_scale_api.py) works around it and asserts the `200`.
- **Why:** a contributor who runs the script against a correct server sees it fail.
- **Port:** change the expected reply. This is a good first contribution.

### 2. A simulated scale under the real bridge

- **What:** a Bluetooth LE scale that speaks the byte protocol (WPP) over TCP, for five models. It records every frame and can fail on purpose: error frames, wrong replies, a lost link during an update, missing acknowledgments, small MTUs.
- **YOW today:** [`--simulate`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/simulation.py) replaces the session's probe, settings and install methods, so no protocol bytes are exchanged. The bridge's tests under `bridge/tests/` are unit tests.
- **Ours:** [`wppsim`](../../pkg/yow/yowtest/wppsim/serve.go), started with `go run ./tools/yowsim wpp`. `tools/yowcheck` had a `tcp_bridge.py` that put YOW's unchanged bridge on it; it went with the removal of YOW's bridge from DexaFix on 2026-12-28 (design goal 18).
- **Why:** end-to-end tests of probe, settings and firmware update without hardware.
- **Port:** `tcp_bridge.py` was Python. The simulator is Go, so YOW would run it from a DexaFix checkout or rewrite it in Python.
- **Limit:** it was written from how YOW's bridge behaves. It finds regressions, not differences from a real scale.

### 3. Move a reading to the right person

- **YOW today:** a reading can be assigned only while it has no user (`WHERE id=? AND user_id IS NULL` in [`app.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/app.ts)). We found no way to move one that the scale gave to the wrong person.
- **Ours:** [`move.go`](../../pkg/backend/body/move.go) moves readings and can move them back.
- **Why:** households with people of similar weight.
- **Port:** the idea only, as our code is tied to households, consent and our stores. The recognition weight must also be recalculated for both people. [`recognition.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/recognition.ts) only moves it forward in time.

### 4. A lost session reply loses the roster change

- **YOW today:** for models that get the roster once, `newSession` in [`scale_api.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/scale_api.ts) clears `roster_enabled` as it creates the session, before the scale can have read the reply.
- **Ours:** we send a captured roster at every login ([design, section 22](12-yow-design.md#22-compatibility-with-yow-client-software)). [`roster.go`](../../pkg/withings/backend/roster.go) builds it.
- **Why:** if the reply is lost, the scale keeps the old people until the roster is queued again by an edit or by hand.
- **Caveat:** sending once is YOW's choice. Ask first. We do not know whether a real scale minds getting the list every time, so a middle way is to clear the flag on the next request of that session.

### 5. One bad value rejects the whole upload

- **YOW today:** `parseGroups` in [`scale_api.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/scale_api.ts) throws on one invalid group or measure, and `measure` answers `400`. No group of that upload is stored. A short diagnostic is kept.
- **Ours:** we leave out a value that is out of range, store the rest of the group and answer `200` ([`measure.go`](../../pkg/withings/proto/measure.go)).
- **Why:** if a scale resends after a `400`, one bad value could hold back good weigh-ins.
- **Caveat:** we have never seen a scale send such a value, or seen what it does after a `400`. This is a precaution, not a known bug.

### 6. Mutated firmware images

- **What:** a fixed list of changes to stock and patched images (header words, section records, versions, lengths), with and without repaired checksums.
- **YOW today:** `inspect` and `apply` are in [`firmware/__init__.py`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/bridge/src/yow_bridge/firmware/__init__.py), with tests in `bridge/tests/`.
- **Ours:** `mutations` and `repair` in [`compare_firmware.py`](../../tools/yowcheck/compare_firmware.py).
- **Why:** it reaches the checks behind the checksums, which protect a scale from a broken image.
- **Port:** the generator is Python. It has no expected results of its own: it compares YOW with our port. YOW would have to record which images must be refused. The stock images are not in either repository.

### 7. Certificate check

- **YOW today:** [`docker/README.md`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/docker/README.md) explains that an HTTPS scale refuses handshake records over 4096 bytes, and how to keep the chain small.
- **Ours:** `dexafix tls-check <host>` ([`check.go`](../../pkg/shared/tlsutil/check.go)) connects and reports the key type, chain length and record size.
- **Why:** a wrong certificate fails without a trace on the server.
- **Port:** it can be run against any host, but has not been run against a YOW deployment. It expects a P-256 key, which is stricter than YOW's text (RSA-2048 also fits). Suggest it as an idea, or add an `openssl` recipe to their page.

## Security notes on the scale login

Both are in [`scale_api.ts`](https://github.com/tomanthony/YourOwnWeigh/blob/ae2e533867b6bdecddf050fd435c175dee791e78/server/ts/scale_api.ts), found by reading it. Neither has been tested.

1. **Login codes can run out.** The server keeps at most 1024 live codes, 32 for each address, and refuses new ones when full. A few dozen addresses can stop every scale from logging in. Behind a proxy without `YOW_TRUST_PROXY`, all clients share one address and its 32 codes, so one client can use them up and block the scales; YOW's Docker image sets it by default. A fix for the full pool is to drop the oldest code of the busiest address when full. DexaFix does that, and #105 proposes it. Neither helps the proxy case: the limit of 32 for each address stays, so the proxy must be trusted. It also does not stop an attacker with very many addresses.
2. **Response time may show which scales are enrolled.** A known MAC address costs more work to refuse than an unknown one. The severity is low. A fix is to do the same work for both. DexaFix does the same hashing against a dummy secret, but we do not claim that the whole response takes the same time.

## Smaller ideas

- **Names for the WBS13 impedance values.** We name types 177, 178, 189 (impedance), 201 to 203 (phase) and 207 (status) in [`metrics.go`](../../pkg/withings/model/metrics.go). We found no names for them in YOW's server code. Our names are not confirmed by Withings, so offer them as labels to check.
- **A simulated Wi-Fi scale.** [`scalesim`](../../pkg/withings/scalesim/scale.go) plays each model's login and upload order, run with `go run ./tools/yowsim scale`. It could test YOW's server from outside, but it has only been run against DexaFix. YOW already has many TypeScript tests, so the gain is smaller than for candidate 2.

## Not worth offering

| What | Why not |
| --- | --- |
| Households, invitations, several owners, per-person privacy | YOW serves one household with an administrator. This is a different product |
| Accounts, passkeys, two-step codes, tokens, encryption at rest | Tied to our backend. YOW has its own accounts and sign-in |
| Split processes, workers, PostgreSQL, Valkey, mutual TLS | Against YOW's small deployment |
| Server-side patching and the firmware store | A Go port of YOW's own patcher. YOW builds images in the bridge |
| Our Go bridge | A rewrite of YOW's bridge that leaves firmware building to the server |
| DEXA calibration, the Withings model | Not what YOW is for |
| Guest profiles, pounds and stone, setup settings `imt`, `f`, `g`, body type | YOW has them already; most came from there |

## Keeping this current

Repeat the check after moving the pinned commit ([`UPSTREAM.md`](../../pkg/yow/upstream/UPSTREAM.md)). Remove a candidate when YOW has it or declines it.
