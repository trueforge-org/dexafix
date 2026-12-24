"""Drive DexaFix with YourOwnWeigh's own tools. It runs inside the container that run.sh makes.

It starts DexaFix as separate processes (body, api, web and the YOW gateway) with new secrets, sets
YOW up through the pages as an administrator and a household owner would, runs YOW's scale check
against the gateway and then pairs YOW's Python bridge (--simulate) and walks the set-up wizard with
it, as static/device-setup.js does. It then turns the firmware store on and flashes with two more
bridges: the server reads the image one of them made, and sends it to the other. Before that it
walks the wizard with a bridge that is not simulated (tcp_bridge.py), against a simulated scale of
every Bluetooth LE model that speaks the Bluetooth byte protocol (yowsim wpp), and checks what the
scale received. Everything listens on the loopback only. The one part the driver plays itself is the
yow-capture worker, which would otherwise ask Withings.
"""

import argparse
import datetime
import hashlib
import http.cookiejar
import json
import re
import signal
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from pathlib import Path

from websockets.sync.client import connect

WEB = "http://127.0.0.1:8080"
INTERNAL = "http://127.0.0.1:8081"
# The address of the gateway, as a scale has it: a host and the fixed port 80.
YOW = "http://127.0.0.1"
PASSWORD = "yowcheck-password-1"
ZONE = "Europe/Berlin"
# The scales of YOW's check script. Its first one has a secret no real scale can have, so another
# one stands in for it (check_scale_api.py).
WBS06_MAC, WBS06_SECRET = "24E42F123456", "0123456789abcde6"
WS30_MAC, WS30_SECRET = "001122334466", "0123456789abcdef"
# The models of `yowsim wpp`: all that a bridge reaches over Bluetooth LE.
LE_MODELS = ("WBS13", "WBS05", "WBS05S", "WBS04", "WBS06")
# What the server tells the wizard while its firmware store moves an image.
SENDING, SAVING = "Sending the stored image to the bridge", "Saving a copy"


def check(ok, what):
    if not ok:
        raise AssertionError(what)


def step(what):
    print(f"--- {what}", flush=True)


class Stack:
    """The DexaFix processes, with their logs."""

    def __init__(self, binary, state):
        self.binary, self.state, self.processes, self.logs = binary, state, [], []
        state.mkdir(mode=0o700, parents=True)

    def secret(self, name, *command):
        path = self.state / name
        path.touch(mode=0o600)
        path.write_bytes(subprocess.check_output([self.binary, "secrets", *command]))
        return str(path)

    def start(self, name, program, env=None):
        log = self.state / f"{name}.log"
        with log.open("wb") as out:
            process = subprocess.Popen(program, stdin=subprocess.PIPE, stdout=out, stderr=subprocess.STDOUT,
                                       cwd=self.state, env=env or {"HOME": str(self.state)})
        self.processes.append(process)
        self.logs.append(log)
        return process

    def serve(self, name, *flags):
        return self.start(name, [self.binary, "serve", name, *flags])

    def stop(self):
        for process in reversed(self.processes):
            process.terminate()
            try:
                process.wait(10)
            except subprocess.TimeoutExpired:
                process.kill()

    def tail(self):
        for log in self.logs:
            print(f"===== {log.name} (end)")
            print("\n".join(log.read_text(errors="replace").splitlines()[-40:]))


def wait_for(what, ready, timeout=60):
    end = time.monotonic() + timeout
    while True:
        try:
            value = ready()
            if value:
                return value
        except (OSError, urllib.error.URLError):
            pass
        check(time.monotonic() < end, f"timed out waiting for {what}")
        time.sleep(0.2)


def request(opener, url, data=None, headers=None):
    req = urllib.request.Request(url, data=data, headers=headers or {})
    try:
        response = opener.open(req, timeout=30)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.geturl(), response.read().decode()


class Person:
    """A browser: one cookie jar, on the web process."""

    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        self.id = 0

    def get(self, path):
        status, _, body = request(self.opener, WEB + path)
        check(status == 200, f"GET {path}: {status}")
        return body

    def form(self, path, **fields):
        status, url, body = request(self.opener, WEB + path, urllib.parse.urlencode(fields).encode())
        check(status == 200, f"POST {path}: {status} {body[:300]}")
        message = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)
        if message:
            print(f"    {path}: {' '.join(v for values in message.values() for v in values)}")
        return url, body

    def api(self, path, data=None):
        headers = {"Content-Type": "application/json", "Accept": "application/json"}
        status, _, body = request(self.opener, WEB + path, None if data is None else json.dumps(data).encode(), headers)
        check(status in (200, 202), f"{path}: {status} {body[:300]}")
        return json.loads(body)

    def cookies(self):
        return "; ".join(f"{c.name}={c.value}" for c in self.jar)

    def signup(self, name):
        """The first account of a new server, which is its administrator."""
        self.signed_in("/signup", username=name, email=f"{name}@yowcheck.invalid", password=PASSWORD, confirm=PASSWORD)

    def login(self, name):
        self.signed_in("/login", email=f"{name}@yowcheck.invalid", password=PASSWORD)

    def signed_in(self, path, **fields):
        url, body = self.form(path, **fields)
        found = re.search(r"/u/(\d+)", url) or re.search(r'href="/u/(\d+)', body)
        check(found, f"{path} did not sign in: {url}")
        self.id = int(found.group(1))


def scale_ids(admin):
    """The scales of the administrator's page, as {MAC without separators: id}."""
    found = re.findall(r'id="scale-(\d+)">\s*<h2>.*?<small>[^<]*, ([^<]*)</small>', admin.get("/admin/scales"))
    return {mac.upper().replace(":", ""): int(number) for number, mac in found}


def record(model, name, mac, secret, form, bootloader, firmware, hardware):
    return json.dumps({"format": form, "model": model, "name": name, "mac": mac, "session_secret": secret,
                       "hardware_version": hardware, "bootloader_version": bootloader, "firmware_version": firmware,
                       "rescue_version": 0, "captured_at": int(time.time()) - 60})


def capture(worker_secret):
    """Play the yow-capture worker once: lease the job and answer with what Withings would have sent."""
    opener = urllib.request.build_opener()
    headers = {"X-Dexafix-Worker": worker_secret, "Content-Type": "application/json"}

    def call(path, data, extra=None):
        status, _, body = request(opener, INTERNAL + "/internal/v1/worker" + path, json.dumps(data).encode(), {**headers, **(extra or {})})
        check(status in (200, 204), f"worker {path}: {status} {body[:300]}")
        return json.loads(body) if body else None

    call("/register", {"id": "yowcheck", "version": "yowcheck", "kinds": ["yow.capture"]})
    lease = call("/lease", {"worker": "yowcheck", "kinds": ["yow.capture"], "wait_seconds": 20})
    check(lease, "no capture job was queued")
    payload = lease["job"]["payload"]
    check(payload["secret"] == WBS06_SECRET, "the capture job does not carry the scale's secret")
    result = {
        # What YOW's check script expects of a WBS06: these settings and this one person. The time
        # settings are never sent: the scale has a time zone of its own.
        "ctp": {"goff": 3600, "dst": int(time.time()) + 86400, "ngoff": 7200},
        "ind": {"stp": 0, "fm": 7, "ws": 0, "tmp": 13, "w": 14},
        "users": [{"id": 17, "sn": "TST", "fn": "Test", "ht": 1.81, "agt": 40, "sx": 0, "wt": 73.25,
                   "cr": 123, "fm": 3, "att": 0, "cs": "2"}],
        "screen": {"status": 0, "body": {"device": [], "user": []}},
        "summary": {"status": 0, "body": []},
        "captured_at": datetime.datetime.now(datetime.UTC).isoformat().replace("+00:00", "Z"),
    }
    call(f"/jobs/{lease['job']['id']}/complete", {"outcome": "ok", "result": result}, {"X-Dexafix-Lease": lease["token"]})


class Panel:
    """The wizard of the set-up page: commands over HTTP, events on the socket."""

    def __init__(self, person, household):
        self.of = f"?household={household}"
        self.stages = set()  # what the server said it was doing during the last command
        self.person, self.snapshot, self.connected, self.client = person, {}, False, ""
        self.socket = connect(WEB.replace("http:", "ws:") + "/bridge/ui-socket" + self.of, origin=WEB,
                              additional_headers={"Cookie": person.cookies()}, open_timeout=20, max_size=1 << 20)
        self.until(lambda m: self.connected, "the bridge to connect")

    def until(self, done, what, timeout=60):
        end = time.monotonic() + timeout
        while True:
            left = end - time.monotonic()
            check(left > 0, f"timed out waiting for {what}")
            message = json.loads(self.socket.recv(timeout=left))
            if message["kind"] == "ready":
                self.client = message["clientId"]
            if message["kind"] in ("ready", "connection"):
                self.connected = message["connected"]
                self.snapshot = message.get("snapshot") or self.snapshot
            if done(message):
                return message

    def command(self, name, parameters=None, current=None, timeout=60):
        ident = uuid.uuid4().hex
        body = {"id": ident, "operationId": uuid.uuid4().hex, "name": name, "parameters": parameters or {},
                "replyTo": self.client, "deviceId": self.snapshot.get("deviceId"),
                "connectionGeneration": self.snapshot.get("connectionGeneration")}
        if current is not None:
            body["current"] = current
        self.stages = set()
        self.person.api("/bridge/commands" + self.of, body)

        def ended(message):
            if message.get("id") != ident:
                return False
            self.stages.add((message.get("progress") or {}).get("stage"))
            return message["kind"] in ("result", "error")

        reply = self.until(ended, name, timeout)
        check(reply["kind"] == "result", f"{name}: {reply.get('error')}")
        print(f"    {name}: ok", flush=True)
        return reply.get("result") or {}

    def lost(self):
        """Wait until the bridge says that it lost the scale."""
        if self.snapshot.get("state") != "disconnected":
            self.until(lambda m: self.snapshot.get("state") == "disconnected", "the scale to disconnect")


def flash(panel):
    """Connect to the simulated scale and install the firmware, the first steps of the wizard. It
    returns the image and what the server did to get it."""
    check(panel.command("bridge.describe")["simulated"], "the bridge is not the simulated one")
    scan = panel.command("device.scan.start", {"model": "WBS13", "durationSeconds": 1})
    device = scan["candidates"][0]["deviceId"]
    panel.snapshot.update(deviceId=device)
    connection = panel.command("device.connect")
    panel.snapshot.update(deviceId=connection["deviceId"], connectionGeneration=connection["connectionGeneration"])
    probe = panel.command("device.probe")
    check(probe["firmwareVersion"] == 1311, f"the demo scale has firmware {probe['firmwareVersion']}")
    panel.command("device.read_configuration")
    image = panel.command("firmware.generate", {"model": "WBS13"}, timeout=180)
    stages = panel.stages
    check(image["classification"] == "known_release", f"the generated image is {image['classification']}")
    # An owner installs only an image whose hash DexaFix pins: this is YOW's output against our pins.
    panel.command("firmware.install", {"artifactId": image["artifactId"], "sha256": image["sha256"],
                                       "confirmation": "FLASH"}, current=PASSWORD, timeout=180)
    probe = panel.command("device.probe")
    check(probe["firmwareVersion"] == 103, f"after the update the scale has firmware {probe['firmwareVersion']}")
    return image, stages


def wizard(owner, household):
    panel = Panel(owner, household)
    _, stages = flash(panel)
    check(not stages & {SENDING, SAVING}, f"the store is off, but the server said: {stages}")
    # The server the page suggests to an owner: the host of the public origin.
    page = owner.get(f"/u/{owner.id}/households/{household}/setup")
    host = re.search(r'id="server-host"[^>]*value="([^"]*)"', page).group(1)
    stored = panel.command("device.set_server", {"host": host, "transport": "http"}, current=PASSWORD)
    check(stored["readbackMatches"], "the scale did not store the server")
    check(panel.command("device.connect_wifi", {"ssid": "Home", "password": "wifi-password"})["joinStatus"] == "success", "no Wi-Fi")
    panel.command("device.set_time", {"timeZone": ZONE})
    enrolled = panel.command("device.enroll", {"approved": True, "label": "Bridge scale", "timeZone": ZONE}, current=PASSWORD)
    check("session_secret" not in enrolled["device"], "the scale's secret reached the browser")
    check(panel.command("device.complete_setup")["acknowledged"], "the set-up was not completed")
    panel.command("device.disconnect")
    panel.socket.close()


def yow_simulated(args, cache):
    """YOW's bridge with its own simulated scale."""
    return ([sys.executable, "-B", "-m", "yow_bridge", "--simulate", "--state-dir", str(cache)],
            {"PYTHONPATH": str(args.yow / "bridge/src")})


def yow_tcp(args, cache):
    """YOW's bridge on the TCP link to a simulated scale."""
    return ([sys.executable, "-B", str(args.driver / "tcp_bridge.py"), "--state-dir", str(cache)],
            {"PYTHONPATH": str(args.yow / "bridge/src")})


# The bridge programs that walk the wizard against the simulated scales. Each takes the invitation
# on its standard input and the simulator's address in DEXAFIX_WPPSIM. Our own bridge goes here.
BRIDGES = {"yow": yow_tcp}


def pair(args, stack, owner, household, name, stock, program=yow_simulated, env=None):
    """Start a bridge and pair it, with or without the stock images it patches."""
    invitation = owner.api("/bridge/invitations", {"household_id": household, "current": PASSWORD})
    cache = stack.state / name
    (cache / "firmware" / "stock").mkdir(parents=True)
    for image in args.stock.iterdir() if stock else ():
        (cache / "firmware" / "stock" / image.name).write_bytes(image.read_bytes())
    command, extra = program(args, cache)
    bridge = stack.start(name, command, env={"HOME": str(stack.state), **extra, **(env or {})})
    bridge.stdin.write((json.dumps(invitation) + "\n").encode())
    bridge.stdin.close()
    wait_for("the bridge to pair", lambda: owner.api(f"/bridge/status?household={household}").get("connected") or check(bridge.poll() is None, "the bridge stopped"))
    return bridge


def unpair(owner, household, bridge):
    owner.api(f"/bridge/revoke?household={household}", {})
    check(bridge.wait(60) is not None, "the bridge did not stop after its pairing ended")


def stored_images(admin):
    """The list of stored images on the administrator's Firmware page."""
    return admin.get("/admin/firmware").partition('id="images"')[2].partition('id="models"')[0]


def firmware_store(args, stack, admin, owner, household):
    """The server keeps the image that a bridge made, and gives it to a bridge that cannot make it."""
    check("No image is stored." in stored_images(admin), "an image was stored while the store was off")
    admin.form("/admin/firmware/settings", store="1", days="90")

    step("the firmware store takes the image from the bridge")
    bridge = pair(args, stack, owner, household, "bridge-save", stock=True)
    panel = Panel(owner, household)
    image, stages = flash(panel)
    check(SAVING in stages and SENDING not in stages, f"the server did not read the image back: {stages}")
    panel.socket.close()
    unpair(owner, household, bridge)
    rows = [row for row in stored_images(admin).split("<tr>") if image["sha256"] in row]
    check(len(rows) == 1 and "<td>bridge" in rows[0] and "<td>pinned</td>" in rows[0],
          f"the image of the bridge is not in the store: {stored_images(admin)[:2000]}")

    step("the firmware store sends the image to a bridge")
    # This bridge has no stock image and there is no network, so it cannot make the image itself.
    bridge = pair(args, stack, owner, household, "bridge-send", stock=False)
    panel = Panel(owner, household)
    sent, stages = flash(panel)
    check(SENDING in stages and SAVING not in stages, f"the server did not send its image: {stages}")
    check(sent["sha256"] == image["sha256"], f"the bridge got another image: {sent['sha256']}")
    panel.socket.close()
    unpair(owner, household, bridge)


def weigh_in(mac, secret, name, grams):
    """One session of the enrolled scale: it logs in with what the bridge enrolled and uploads."""
    opener = urllib.request.build_opener()
    address = ":".join(mac[i:i + 2] for i in range(0, 12, 2))

    def post(path, **fields):
        status, _, body = request(opener, YOW + path, urllib.parse.urlencode(fields).encode())
        reply = json.loads(body)
        check(status == 200 and reply["status"] == 0, f"{path}: {status} {body[:200]}")
        return reply.get("body")

    once = post("/once", action="get")["once"]
    session = post("/session", action="new", auth=address, hashmethod="sha256",
                   hash=hashlib.sha256(f"{address}:{secret}:{once}".encode()).hexdigest())
    users = session["sp"]["users"]
    check([u["fn"] for u in users] == [name], f"the scale's people are {users}")
    user = users[0]["id"]
    groups = {"measuregrps": [{"meastime": int(time.time()) - 30, "measures": [{"value": grams, "type": 1, "unit": -3}]}]}
    post("/measure", action="batchstore", sessionid=session["sessionid"], macaddress=address, userid=str(user),
         devtype="1", category="1", attribstatus="0", measuregrps=json.dumps(groups))
    post("/session", action="delete", sessionid=session["sessionid"])


def connect_scale(panel, model):
    """Scan, connect and probe. It returns the identity."""
    scan = panel.command("device.scan.start", {"model": model, "durationSeconds": 1})
    panel.snapshot.update(deviceId=scan["candidates"][0]["deviceId"])
    connection = panel.command("device.connect")
    panel.snapshot.update(deviceId=connection["deviceId"], connectionGeneration=connection["connectionGeneration"])
    return panel.command("device.probe")


def walk(owner, household, model, recipe):
    """The whole wizard with a scale on stock firmware. It returns what each step answered, which is
    the same for every bridge but for ids and times."""
    panel = Panel(owner, household)
    check(not panel.command("bridge.describe")["simulated"], "the bridge is simulated")
    seen = {}
    probe = seen["probe"] = connect_scale(panel, model)
    check(probe["model"] == model and probe["supported"], f"probed {probe}")
    check(probe["firmwareVersion"] == recipe["stockVersion"], f"the scale has firmware {probe['firmwareVersion']}")
    panel.command("device.disconnect")
    connect_scale(panel, model)
    seen["stock_configuration"] = panel.command("device.read_configuration")
    image = seen["image"] = panel.command("firmware.generate", {"model": model}, timeout=180)
    check(image["sha256"] == recipe["outputSha256"], f"the generated image is {image['sha256']}")
    panel.command("firmware.install", {"artifactId": image["artifactId"], "sha256": image["sha256"],
                                       "confirmation": "FLASH"}, current=PASSWORD, timeout=600)
    panel.lost()  # the scale restarts
    probe = seen["updated"] = connect_scale(panel, model)
    check(probe["firmwareVersion"] == recipe["version"], f"after the update the scale has firmware {probe['firmwareVersion']}")
    page = owner.get(f"/u/{owner.id}/households/{household}/setup")
    host = re.search(r'id="server-host"[^>]*value="([^"]*)"', page).group(1)
    seen["server"] = panel.command("device.set_server", {"host": host, "transport": "http"}, current=PASSWORD)
    check(seen["server"]["readbackMatches"], "the scale did not store the server")
    seen["wifi"] = panel.command("device.connect_wifi", {"ssid": "Home", "password": "wifi-password"})
    check(seen["wifi"]["joinStatus"] == "success" and seen["wifi"]["storedSsidMatches"], f"no Wi-Fi: {seen['wifi']}")
    panel.command("device.set_time", {"timeZone": ZONE})
    seen["configuration"] = panel.command("device.read_configuration")
    check(seen["configuration"]["server"].get("host") == host, f"the scale reads back {seen['configuration']}")
    seen["enrolled"] = panel.command("device.enroll", {"approved": True, "label": f"{model} scale", "timeZone": ZONE}, current=PASSWORD)
    check("session_secret" not in seen["enrolled"]["device"], "the scale's secret reached the browser")
    seen["completed"] = panel.command("device.complete_setup")
    check(seen["completed"]["acknowledged"], "the set-up was not completed")
    panel.lost()  # the scale leaves set-up mode
    panel.socket.close()
    return host, seen


def check_record(record, recipe, host):
    """What the simulated scale received."""
    events = {}
    for entry in record:
        events.setdefault(entry["event"], []).append(entry)
    check("refused" not in events, f"the scale refused commands: {events.get('refused')}")
    image = [(e["size"], e["sha256"], e["firmware"]) for e in events.get("ota", [])]
    check(image == [(recipe["outputSize"], recipe["outputSha256"], recipe["version"])], f"the scale was updated with {image}")
    stored = [(e["host"], e["transport"]) for e in events.get("server", [])]
    check(stored == [(host, "http")], f"the scale's server: {stored}")
    wifi = [(e["ssid"], e["password"]) for e in events.get("wifi", [])]
    check(wifi == [("Home", "wifi-password")], f"the scale's Wi-Fi: {wifi}")
    clock = events.get("time", [])
    check(len(clock) == 1 and abs(clock[0]["utc"] - time.time()) < 3600, f"the scale's clock: {clock}")
    check(len(events.get("setup_complete", [])) == 1, "the scale was not told that set-up is complete")


def wpp_walks(args, stack, admin):
    """Every bridge program sets up a simulated scale of every model."""
    for number, (kind, program) in enumerate(BRIDGES.items()):
        # A household of its own for each program: a person may add only a few new scales a day,
        # and the programs do not see each other's scales.
        owner, household = make_household(admin, f"walker-{kind}", f"Walks of {kind}")
        for index, model in enumerate(LE_MODELS):
            step(f"the {kind} bridge sets up a simulated {model}")
            recipe = json.loads((args.yow / f"bridge/src/yow_bridge/firmware/recipes/{model}.json").read_text())
            mac = f"0200001{number}{index:04X}"
            secret = f"5ca1e0000000{number:02x}{index:02x}"
            record = stack.state / f"{kind}-{model}.jsonl"
            sim = stack.start(f"scale-{kind}-{model}", [args.yowsim, "wpp", "--model", model, "--record", str(record),
                              "--mac", ":".join(mac[i:i + 2] for i in range(0, 12, 2))],
                              env={"HOME": str(stack.state), "YOWSIM_SECRET": secret})
            log = stack.logs[-1]
            address = wait_for("the simulated scale", lambda: re.search(r"listening on (\S+)", log.read_text())).group(1)
            bridge = pair(args, stack, owner, household, f"bridge-{kind}-{model}", stock=True,
                          program=program, env={"DEXAFIX_WPPSIM": address})
            host, seen = walk(owner, household, model, recipe)
            unpair(owner, household, bridge)
            sim.send_signal(signal.SIGINT)
            check(sim.wait(30) == 0, "the simulated scale failed")
            check_record([json.loads(line) for line in record.read_text().splitlines()], recipe, host)
            (stack.state / f"{kind}-{model}.seen.json").write_text(json.dumps(seen, indent=2))

            step(f"DexaFix has the {model}")
            check(mac in scale_ids(admin), f"the {model} is not on the page: {scale_ids(admin)}")
            # The server answers a Body (WBS06) and a Body Cardio (WBS04) only after their settings
            # were copied from Withings, which this walk does not do.
            if model not in ("WBS06", "WBS04"):
                grams = 80000 + 1000 * number + 100 * index
                weigh_in(mac, secret, f"walker-{kind}", grams)
                check(f"{grams / 1000:.1f}" in owner.get(f"/u/{owner.id}/scale"), f"the reading of the {model} is not on the owner's page")


def make_household(admin, username, name):
    """A new account that owns a new household. A scale is told only about a person with a height,
    birth date and weight."""
    admin.form("/admin/users", username=username, email=f"{username}@yowcheck.invalid", password=PASSWORD)
    owner = Person()
    owner.login(username)
    # The reading is days old, so that a weigh-in of the walk is the only one of its day.
    owner.form(f"/u/{owner.id}/profile", username=username, email=f"{username}@yowcheck.invalid", height_cm="180",
               birth_date="1990-01-01", sex="male")
    earlier = datetime.datetime.now() - datetime.timedelta(days=3)
    owner.form(f"/u/{owner.id}/scale", measured_at=earlier.strftime("%Y-%m-%dT%H:%M"), method="scale", weight_kg="81")
    before = set(re.findall(r"/admin/households/(\d+)", admin.get("/admin/households")))
    admin.form("/admin/households", name=name, first_owner=username)
    (household,) = set(re.findall(r"/admin/households/(\d+)", admin.get("/admin/households"))) - before
    return owner, int(household)


def run(args, stack):
    step("start DexaFix: body, api and web")
    service = stack.secret("service.secret", "service-secret")
    yow = stack.secret("yow.secret", "service-secret")
    worker = stack.secret("worker.secret", "worker-secret")
    body = stack.secret("body.secret", "body-secret")
    token = stack.secret("body-token.key", "body-token-key")
    public = stack.secret("body-token.pub", "body-token-public", "--key-file", token)
    state = stack.state
    stack.serve("body", "--listen", "127.0.0.1:8082", "--dsn", f"file:{state}/body.db", "--encryption-key-file", f"{state}/body.key",
                "--body-secret-file", body, "--body-token-public-key-file", public)
    stack.serve("api", "--listen", "127.0.0.1:8083", "--internal-listen", "127.0.0.1:8081", "--dsn", f"file:{state}/api.db",
                "--encryption-key-file", f"{state}/api.key", "--service-secret-file", service, "--worker-secret-file", worker,
                "--yow-secret-file", yow, "--body-url", "http://127.0.0.1:8082", "--body-secret-file", body,
                "--body-token-key-file", token, "--without-body")
    stack.serve("web", "--listen", "127.0.0.1:8080", "--backend-url", INTERNAL, "--service-secret-file", service)
    opener = urllib.request.build_opener()
    wait_for("the web process", lambda: request(opener, WEB + "/healthz")[0] == 200)
    wait_for("the api process", lambda: request(opener, "http://127.0.0.1:8083/api/v1/")[0])

    step("turn YOW scales on and make a household")
    admin = Person()
    admin.signup("admin")
    admin.form("/admin/yow", yow_enabled="1", yow_host="127.0.0.1", yow_public_origin=YOW)
    # The firmware store is on by default; YOW's bridge makes the firmware itself until the store is
    # turned on below.
    admin.form("/admin/firmware/settings", days="90")
    owner, household = make_household(admin, "owner", "Home")

    # Started now, so that its first pull of the settings has them.
    stack.serve("yow", "--backend-url", INTERNAL, "--yow-secret-file", yow, "--yow-listen", "127.0.0.1:80")
    wait_for("the gateway", lambda: request(opener, YOW + "/once", b"action=get")[0] == 200)

    step("enrol the two scales of YOW's check script")
    for text in (record("WBS06", "Body", WBS06_MAC, WBS06_SECRET, "YOW-BLE-device-v1", 4, 127, 0xFFFFFF),
                 record("WBS03", "WS-30", WS30_MAC, WS30_SECRET, "YOW-Classic-device-v1", 15, 101, 0)):
        admin.form("/admin/scales/enroll", record=text, label=json.loads(text)["name"], time_zone=ZONE, current=PASSWORD)
    scales = scale_ids(admin)
    check({WBS06_MAC, WS30_MAC} <= set(scales), f"the scales are not on the page: {scales}")
    for number in (scales[WBS06_MAC], scales[WS30_MAC]):
        admin.form(f"/admin/scales/{number}/household", household=household)
    # The members of a household get places on its scales by themselves. YOW's script expects the
    # captured person only, so they are taken off the WBS06 again (an empty list of people).
    admin.form(f"/admin/scales/{scales[WBS06_MAC]}/slots")
    admin.form(f"/admin/scales/{scales[WBS06_MAC]}/capture")
    capture(Path(worker).read_text().strip())
    wait_for("the capture to be stored", lambda: "<td>captured" in admin.get("/admin/scales"))

    step("YOW's tools/check_worker_scale_api.py against the gateway")
    subprocess.run([sys.executable, "-I", str(args.driver / "check_scale_api.py"), "--script",
                    str(args.yow / "tools/check_worker_scale_api.py"), "--url", YOW, "--secret", WBS06_SECRET],
                   check=True, cwd=stack.state, env={}, timeout=120)
    # Both scales uploaded 73.25 kg for a person number nobody has here: it waits for an owner.
    for mac in (WBS06_MAC, WS30_MAC):
        page = owner.get(f"/u/{owner.id}/scales/{scales[mac]}")
        waiting = page.partition('id="unassigned"')[2]
        check("73.2" in waiting or "73.3" in waiting, f"the weigh-in of {mac} is not among the unassigned ones")

    step("pair YOW's bridge (--simulate)")
    bridge = pair(args, stack, owner, household, "bridge", stock=True)

    step("the set-up wizard with the simulated scale")
    wizard(owner, household)

    step("DexaFix has the scale and takes its reading")
    scales = scale_ids(admin)
    check("020000000013" in scales, f"the scale the bridge enrolled is not on the page: {scales}")
    weigh_in("020000000013", "0123456789abcdef", "owner", 81400)
    check("81.4" in owner.get(f"/u/{owner.id}/scale"), "the reading is not on the owner's page")

    unpair(owner, household, bridge)

    wpp_walks(args, stack, admin)

    firmware_store(args, stack, admin, owner, household)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dexafix", required=True, help="the dexafix binary")
    parser.add_argument("--yowsim", required=True, help="the yowsim binary")
    parser.add_argument("--yow", type=Path, required=True, help="YOW's sources at the pinned commit")
    parser.add_argument("--stock", type=Path, required=True, help="stock images for the bridge's cache, named <sha256>.bin")
    parser.add_argument("--state", type=Path, default=Path("/tmp/yowcheck"))
    args = parser.parse_args()
    args.driver = Path(__file__).resolve().parent
    stack = Stack(args.dexafix, args.state)
    try:
        run(args, stack)
    except BaseException:
        stack.tail()
        raise
    finally:
        stack.stop()
    print("PASS: DexaFix works with YOW's scale check, its simulated bridge (firmware store included) and its bridge on simulated scales.")


if __name__ == "__main__":
    main()
