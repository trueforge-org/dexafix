"""Run YOW's tools/check_worker_scale_api.py, unchanged, against DexaFix.

The script was written for YOW's own Worker with a database seeded by SQL. Three things of it are
replaced here, in the loaded module only (the file is not edited):

1. Its first dummy scale has the secret "private-device-secret". No real scale or enrolment record
   can have that (a secret is 16 hex digits), so DexaFix holds --secret for it and the login hash
   the script computes is computed with that.
2. YOW sends a WBS06 its captured users once after a change, and the script asserts that the second
   login has none. DexaFix sends them at every login, on purpose (docs/developer/12-yow-design.md,
   section 22, "One-shot roster"). The repeated list is compared with the first one and, only when
   it is equal, taken out of the reply before the script sees it.
3. The script expects 503 from /v2/weather. YOW's own server at the pinned commit
   (server/ts/scale_api.ts, fixture) answers 200 with an empty series, as DexaFix does: the script
   is behind its own server. Exactly that reply is turned into the 503 it asks for.
"""

import argparse
import hashlib
import importlib.util
import json
import sys
from types import SimpleNamespace


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--script", required=True, help="YOW's check_worker_scale_api.py")
    parser.add_argument("--url", required=True)
    parser.add_argument("--secret", required=True, help="the secret DexaFix holds for the first scale")
    args = parser.parse_args()

    spec = importlib.util.spec_from_file_location("yow_check_worker_scale_api", args.script)
    yow = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(yow)

    theirs, ours = b":private-device-secret:", f":{args.secret}:".encode()
    yow.hashlib = SimpleNamespace(md5=hashlib.md5, sha256=lambda data: hashlib.sha256(data.replace(theirs, ours)))

    rosters, post = {}, yow.post

    def one_shot(base, path, values):
        status, body = post(base, path, values)
        print(f"    {path} {values.get('action')}: {status} {json.dumps(body)[:200]}", flush=True)
        reply = body.get("body")
        if path == "/session" and values.get("action") == "new" and status == 200 and "sp" in (reply or {}):
            first = rosters.setdefault(values["auth"], reply["sp"])
            if first is not reply["sp"]:
                assert first == reply["sp"], "the repeated roster differs from the first one"
                del reply["sp"]
                print("adapted: DexaFix repeated the same roster at the second login")
        if path == "/v2/weather":
            assert (status, body) == (200, {"status": 0, "body": {"series": []}}), "weather is not as YOW's server answers it"
            print("adapted: the empty weather forecast of YOW's server, which the script predates")
            return 503, {"status": 503}
        return status, body

    yow.post = one_shot
    sys.argv = [args.script, "--url", args.url]
    yow.main()


if __name__ == "__main__":
    main()
