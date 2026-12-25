"""Drive DexaFix with YourOwnWeigh's own tools. It runs inside the container that run.sh makes.

It starts DexaFix as separate processes (body, api, web and the YOW gateway) with new secrets, sets
YOW up through the pages as an administrator and a household owner would, runs YOW's scale check
against the gateway and then pairs YOW's Python bridge (--simulate) and walks the set-up wizard with
it, as static/device-setup.js does. It then turns the firmware store on and flashes with two more
bridges: the server reads the image one of them made, and sends it to the other. Before that it
walks the wizard with a bridge that is not simulated (tcp_bridge.py), against a simulated scale of
every Bluetooth LE and Classic model that speaks the Bluetooth byte protocol (yowsim wpp), and checks
what the scale received. A Body on stock firmware 551 is only updated over Classic, so its walk ends
after the update.

The walks against the simulated scales are made twice against the same server, with YOW's bridge and
with DexaFix's own (tools/yowbridge), for every model, once as they should go and once for every fault
of the simulator. What the scale received, what the panel got and what the server holds afterwards
must be the same for both, but for what parity.py lists with its reason. Everything listens on the
loopback only. The parts the driver plays itself are the yow-capture and yow-firmware workers, which
would otherwise ask Withings.
"""

import argparse
import base64
import concurrent.futures
import datetime
import functools
import hashlib
import http.cookiejar
import json
import re
import signal
import subprocess
import sys
import threading
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request
import uuid
from pathlib import Path

from websockets.sync.client import connect

sys.path.insert(0, str(Path(__file__).resolve().parent))  # python -I does not add it
import parity  # noqa: E402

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
# The models of `yowsim wpp` over Bluetooth LE, and over Classic: the WS-30 (WBS03), the WS-50
# (WBS02) and the Body on stock firmware 551, which is not a model of its own.
LE_MODELS = ("WBS13", "WBS05", "WBS05S", "WBS04", "WBS06")
BODY_551 = "WBS06-551"
CLASSIC_MODELS = ("WBS03", "WBS02", BODY_551)
MODELS = LE_MODELS + CLASSIC_MODELS
# What the server calls the Classic models.
OUR_NAMES = {"WS30": "WBS03", "WS50": "WBS02"}
# The faults of the simulator, as flags of `yowsim wpp`. Each walk has one.
COMMANDS = {"probe": 0x101, "mtu": 0x155, "server": 0x170, "read-wifi": 0x104, "join-wifi": 0x103,
            "time": 0x501, "complete": 0x113, "ota-start": 0x401}
FAULTS = {
    **{f"error at {name}": ["--error", str(number)] for name, number in COMMANDS.items()},
    **{f"wrong reply to {name}": ["--wrong-reply", str(number)] for name, number in COMMANDS.items()},
    "wrong update acknowledgment": ["--wrong-reply", str(0x402)],
    "wrong update completion": ["--wrong-reply", str(0x403)],
    "link lost at the first byte": ["--disconnect-after", "1"],
    "link lost mid-update": ["--disconnect-after", "100000"],
    "first acknowledgment missing": ["--drop-ack", "1"],
    "fifth acknowledgment missing": ["--drop-ack", "5"],
    "fragmented notifications": ["--fragment", "7"],
    "unsupported identity": ["--unsupported"],
    "smallest MTU": ["--mtu", "23"],
    "small MTU": ["--mtu", "100"],
}
# The faults that come after the firmware update. Their walks start with a scale that has been
# updated, so that the image is not sent again for each.
AFTER_UPDATE = {f"{kind} {name}" for kind in ("error at", "wrong reply to")
                for name in ("server", "read-wifi", "join-wifi", "time", "complete")}
# The faults of a Classic link: it has no MTU exchange, and no ATT MTU.
CLASSIC_FAULTS = {
    **{name: flags for name, flags in FAULTS.items()
       if name.split()[-1] not in ("mtu", "MTU") and "--mtu" not in flags},
    "no reset echo": ["--no-reset-echo"],
    "first probe unanswered": ["--drop-first-probe"],
    # Below the 512 bytes of a Body's packets and below the 252 of the others, with the framing.
    "small write limit": ["--max-write", "255"],
}
# A Body on 551 is asked for nothing but its identity and the update.
BODY_551_FAULTS = {name: flags for name, flags in CLASSIC_FAULTS.items()
                   if not name.startswith(("error at", "wrong reply to")) or name.endswith(("probe", "ota-start"))}
# An update takes the time of its windows: a larger MTU makes the walks that are not about the MTU
# shorter. The walks without a fault keep the usual one.
FAULT_MTU = "515"
# The faults a bridge is expected to get through.
HARMLESS = {"fragmented notifications", "small MTU", "no reset echo", "first probe unanswered"}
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

    def start(self, name, program, env=None, quiet=False):
        """Run a program. The end of a quiet one's log is not printed when the check fails."""
        log = self.state / f"{name}.log"
        with log.open("wb") as out:
            process = subprocess.Popen(program, stdin=subprocess.PIPE, stdout=out, stderr=subprocess.STDOUT,
                                       cwd=self.state, env=env or {"HOME": str(self.state)})
        self.processes.append(process)
        if not quiet:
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
    for _ in range(60):
        asked = req.full_url
        try:
            response = opener.open(req, timeout=30)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            status, final, body = response.status, response.geturl(), response.read().decode()
        # The web process limits the rate of an address, and all of this comes from one.
        if status != 429 or not url.startswith(WEB):
            break
        time.sleep(1)
        if final != asked:  # the form was taken, and the page it redirects to was refused
            req = urllib.request.Request(final, headers=headers or {})
    return status, final, body


class Person:
    """A browser: one cookie jar, on the web process."""

    count = 0

    def __init__(self):
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.jar))
        # An address of its own, which the server believes of the loopback (its trusted proxy): it
        # limits the requests of one address, and the walks side by side are many.
        Person.count += 1
        self.address = f"192.0.2.{Person.count}"
        self.opener.addheaders.append(("X-Forwarded-For", self.address))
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


def download_firmware(args, worker_secret, stop, done):
    """Play the yow-firmware worker: answer a download of a stock image with the image run.sh fetched."""
    call = worker_api(worker_secret)
    call("/register", {"id": "yowcheck-firmware", "version": "yowcheck", "kinds": ["yow.firmware"]})
    while not stop.is_set():
        lease = call("/lease", {"worker": "yowcheck-firmware", "kinds": ["yow.firmware"], "wait_seconds": 2})
        if not lease:
            continue
        payload = lease["job"]["payload"]
        check(payload["mode"] == "pinned", f"the server asked for another download: {payload}")
        recipe = args.recipes[OUR_NAMES.get(payload["model"], payload["model"])]
        image = (args.stock / f"{recipe['sourceSha256']}.bin").read_bytes()
        result = {"offered": True, "model": payload["model"], "version": recipe["stockVersion"],
                  "source_url": recipe["url"].replace("http:", "https:", 1), "sha256": recipe["sourceSha256"],
                  "size": len(image), "image": base64.b64encode(image).decode()}
        call(f"/jobs/{lease['job']['id']}/complete", {"outcome": "ok", "result": result}, {"X-Dexafix-Lease": lease["token"]})
        done.append(payload["model"])


def scale_ids(admin):
    """The scales of the administrator's page, as {MAC without separators: id}."""
    found = re.findall(r'id="scale-(\d+)">\s*<h2>.*?<small>[^<]*, ([^<]*)</small>', admin.get("/admin/scales"))
    return {mac.upper().replace(":", ""): int(number) for number, mac in found}


def record(model, name, mac, secret, form, bootloader, firmware, hardware):
    return json.dumps({"format": form, "model": model, "name": name, "mac": mac, "session_secret": secret,
                       "hardware_version": hardware, "bootloader_version": bootloader, "firmware_version": firmware,
                       "rescue_version": 0, "captured_at": int(time.time()) - 60})


def worker_api(worker_secret):
    """Call the worker API as a worker does."""
    opener = urllib.request.build_opener()
    headers = {"X-Dexafix-Worker": worker_secret, "Content-Type": "application/json"}

    def call(path, data, extra=None):
        status, _, body = request(opener, INTERNAL + "/internal/v1/worker" + path, json.dumps(data).encode(), {**headers, **(extra or {})})
        check(status in (200, 204), f"worker {path}: {status} {body[:300]}")
        return json.loads(body) if body else None

    return call


def capture(worker_secret):
    """Play the yow-capture worker once: lease the job and answer with what Withings would have sent."""
    call = worker_api(worker_secret)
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
        self.messages = []  # what it sent about that command
        self.person, self.snapshot, self.connected, self.client = person, {}, False, ""
        self.socket = connect(WEB.replace("http:", "ws:") + "/bridge/ui-socket" + self.of, origin=WEB,
                              additional_headers={"Cookie": person.cookies(), "X-Forwarded-For": person.address}, open_timeout=20, max_size=1 << 20)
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
        reply = self.ask(name, parameters, current, timeout)
        check(reply["kind"] == "result", f"{name}: {reply.get('error')}")
        print(f"    {name}: ok", flush=True)
        return reply.get("result") or {}

    def ask(self, name, parameters=None, current=None, timeout=60):
        """Send a command and return its result or its error."""
        ident = uuid.uuid4().hex
        body = {"id": ident, "operationId": uuid.uuid4().hex, "name": name, "parameters": parameters or {},
                "replyTo": self.client, "deviceId": self.snapshot.get("deviceId"),
                "connectionGeneration": self.snapshot.get("connectionGeneration")}
        if current is not None:
            body["current"] = current
        self.stages, self.messages = set(), []
        self.person.api("/bridge/commands" + self.of, body)

        def ended(message):
            if message.get("id") != ident:
                return False
            self.stages.add((message.get("progress") or {}).get("stage"))
            self.messages.append(message)
            return message["kind"] in ("result", "error")

        return self.until(ended, name, timeout)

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


def own_tcp(args, cache):
    """DexaFix's bridge on the TCP link to a simulated scale."""
    return ([str(args.yowbridge), "--scale", args.scale, "--state-dir", str(cache)], {})


# The bridge programs that walk the wizard against the simulated scales. Each takes the invitation
# on its standard input and the simulator's address in DEXAFIX_WPPSIM or in args.scale.
BRIDGES = {"yow": yow_tcp, "dexafix": own_tcp}


def pair(args, stack, owner, household, name, stock, program=yow_simulated, env=None, kind="yow"):
    """Start a bridge and pair it, with or without the stock images it patches."""
    invitation = owner.api("/bridge/invitations", {"household_id": household, "current": PASSWORD, "kind": kind})
    cache = stack.state / name
    (cache / "firmware" / "stock").mkdir(parents=True)
    for image in args.stock.iterdir() if stock else ():
        (cache / "firmware" / "stock" / image.name).write_bytes(image.read_bytes())
    command, extra = program(args, cache)
    bridge = stack.start(name, command, env={"HOME": str(stack.state), **extra, **(env or {})})
    bridge.stdin.write((json.dumps(invitation) + "\n").encode())
    bridge.stdin.close()
    wait_for("the bridge to pair", lambda: owner.api(f"/bridge/status?household={household}").get("connected") or check(bridge.poll() is None, "the bridge stopped: "
                                                                                          + (stack.state / f"{name}.log").read_text()[-500:]))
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


def weigh_in(mac, secret, name, grams, classic=False):
    """One session of the enrolled scale: it logs in with what the bridge enrolled and uploads. A
    WS-30 or WS-50 (classic) proves itself with MD5 and names no hash method, and without a roster
    captured from Withings it is told no people: it uploads for a number nobody has."""
    opener = urllib.request.build_opener()
    address = ":".join(mac[i:i + 2] for i in range(0, 12, 2))

    def post(path, **fields):
        status, _, body = request(opener, YOW + path, urllib.parse.urlencode(fields).encode())
        reply = json.loads(body)
        check(status == 200 and reply["status"] == 0, f"{path}: {status} {body[:200]}")
        return reply.get("body")

    once = post("/once", action="get")["once"]
    digest, method = (hashlib.md5, {}) if classic else (hashlib.sha256, {"hashmethod": "sha256"})
    session = post("/session", action="new", auth=address, **method,
                   hash=digest(f"{address}:{secret}:{once}".encode()).hexdigest())
    if classic:
        check("sp" not in session, f"the scale was told of people: {session}")
        user = 4242  # no place on the scale has this number
    else:
        users = session["sp"]["users"]
        check([u["fn"] for u in users] == [name], f"the scale's people are {users}")
        user = users[0]["id"]
    groups = {"measuregrps": [{"meastime": int(time.time()) - 30, "measures": [{"value": grams, "type": 1, "unit": -3}]}]}
    post("/measure", action="batchstore", sessionid=session["sessionid"], macaddress=address, userid=str(user),
         devtype="1", category="1", attribstatus="0", measuregrps=json.dumps(groups))
    post("/session", action="delete", sessionid=session["sessionid"])


class Failed(Exception):
    """A command of a walk was answered with an error."""


class Walk:
    """One walk of the wizard, and what the panel got at each step."""

    def __init__(self, panel):
        self.panel, self.steps = panel, []

    def do(self, name, parameters=None, current=None, timeout=200, step=None):
        reply = self.panel.ask(name, parameters, current, timeout)
        ok = reply["kind"] == "result"
        self.steps.append((step or name, parity.panel_events(self.panel.messages, ok)))
        if not ok:
            raise Failed(f"{name}: {reply.get('error')}")
        return reply.get("result") or {}

    def connect(self, model):
        """Scan, connect and probe. It returns the identity."""
        # The wizard scans for a Body on 551 over Classic as for a WS-30.
        scan = self.do("device.scan.start", {"model": "WBS03" if model == BODY_551 else model, "durationSeconds": 1})
        self.panel.snapshot.update(deviceId=scan["candidates"][0]["deviceId"])
        connection = self.do("device.connect")
        self.panel.snapshot.update(deviceId=connection["deviceId"], connectionGeneration=connection["connectionGeneration"])
        return self.do("device.probe")

    def state(self):
        """What the bridge says of itself and of its scale after a step."""
        time.sleep(0.5)  # a link the scale closed is noticed a moment later
        snapshot = self.do("bridge.describe", step="state")
        # The count of connections and the list of images grow with the walks before this one.
        self.steps[-1][1][-1]["result"] = {key: snapshot.get(key) for key in ("state", "device", "activeOperation")}
        operation = snapshot.get("activeOperation") or {}
        for key in ("bytesDone", "operationId"):
            operation.pop(key, None)
        return snapshot


def walk(walking, owner, household, model, recipe, updated=False):
    """The whole wizard with a scale on stock firmware (updated: with one that has the new firmware
    already, so that nothing is installed). It returns the server it gave the scale and
    what each step answered, which is the same for every bridge but for ids and times."""
    seen = {}
    check(not walking.do("bridge.describe")["simulated"], "the bridge is simulated")
    probe = seen["probe"] = walking.connect(model)
    check(probe["model"] == model.removesuffix("-551") and probe["supported"], f"probed {probe}")
    running = recipe["version"] if updated else recipe["stockVersion"]
    check(probe["firmwareVersion"] == running, f"the scale has firmware {probe['firmwareVersion']}")
    walking.do("device.disconnect")
    walking.connect(model)
    seen["stock_configuration"] = walking.do("device.read_configuration")
    if not updated:
        update(walking, model, recipe, seen)
    if model == BODY_551:
        return None, after_551(walking, owner, household, seen)
    host = suggested_host(owner, household)
    seen["server"] = walking.do("device.set_server", {"host": host, "transport": "http"}, current=PASSWORD)
    check(seen["server"]["readbackMatches"], "the scale did not store the server")
    seen["wifi"] = walking.do("device.connect_wifi", {"ssid": "Home", "password": "wifi-password"})
    check(seen["wifi"]["joinStatus"] == "success" and seen["wifi"]["storedSsidMatches"], f"no Wi-Fi: {seen['wifi']}")
    walking.do("device.set_time", {"timeZone": ZONE})
    seen["configuration"] = walking.do("device.read_configuration")
    check(seen["configuration"]["server"].get("host") == host, f"the scale reads back {seen['configuration']}")
    seen["enrolled"] = walking.do("device.enroll", {"approved": True, "label": f"{model} scale", "timeZone": ZONE}, current=PASSWORD)
    check("session_secret" not in seen["enrolled"]["device"], "the scale's secret reached the browser")
    seen["completed"] = walking.do("device.complete_setup")
    check(seen["completed"]["acknowledged"], "the set-up was not completed")
    walking.panel.lost()  # the scale leaves set-up mode
    walking.state()
    return host, seen


def suggested_host(owner, household):
    """The server the set-up page suggests to an owner: the host of the public origin."""
    page = owner.get(f"/u/{owner.id}/households/{household}/setup")
    return re.search(r'id="server-host"[^>]*value="([^"]*)"', page).group(1)


def after_551(walking, owner, household, seen):
    """Over Classic the new firmware gets no settings: the bridge refuses them and says to use
    Bluetooth LE."""
    probe = seen["updated"]
    check(probe["transport"] == "classic" and not any(probe["capabilities"].values())
          and "Scan BLE" in (probe["connectionWarning"] or ""), f"after the update {probe}")
    seen["configuration"] = walking.do("device.read_configuration")
    try:  # the only server that the web process passes on to the bridge
        walking.do("device.set_server", {"host": suggested_host(owner, household), "transport": "http"}, current=PASSWORD)
    except Failed as error:
        seen["refused"] = str(error)
    check("refused" in seen, "the server of a Body was set over Classic")
    walking.do("device.disconnect")
    walking.state()
    return seen


def update(walking, model, recipe, seen):
    """Install the firmware and connect to the scale again."""
    image = seen["image"] = walking.do("firmware.generate", {"model": model.removesuffix("-551")})
    check(image["sha256"] == recipe["outputSha256"], f"the generated image is {image['sha256']}")
    walking.do("firmware.install", {"artifactId": image["artifactId"], "sha256": image["sha256"],
                                    "confirmation": "FLASH"}, current=PASSWORD, timeout=600)
    walking.panel.lost()  # the scale restarts
    probe = seen["updated"] = walking.connect(model)
    check(probe["firmwareVersion"] == recipe["version"], f"after the update the scale has firmware {probe['firmwareVersion']}")


def fault_walk(walking, owner, household, model, recipe, updated=False):
    """The wizard until a step fails, then what a person does next: look, connect and probe again.
    It returns what failed, or None."""
    failure = None
    try:
        walk(walking, owner, household, model, recipe, updated)
    except Failed as error:
        failure = str(error)
    except (AssertionError, KeyError) as error:  # a step that did not answer as a good scale would
        failure = f"{type(error).__name__}: {error}"
        walking.steps.append(("stopped", [{"kind": "stopped"}]))
    try:
        if walking.state()["state"] == "connected":
            walking.do("device.disconnect")
        walking.connect(model)
    except (Failed, IndexError) as error:
        walking.steps.append(("recovery stopped", [{"kind": "stopped", "why": type(error).__name__}]))
    if walking.state()["state"] == "connected":
        try:
            walking.do("device.disconnect")
        except Failed:
            pass
    return failure


def check_record(record, recipe, host):
    """What the simulated scale received. With no host only the update was expected."""
    events = {}
    for entry in record:
        events.setdefault(entry["event"], []).append(entry)
    check("refused" not in events, f"the scale refused commands: {events.get('refused')}")
    image = [(e["size"], e["sha256"], e["firmware"]) for e in events.get("ota", [])]
    check(image == [(recipe["outputSize"], recipe["outputSha256"], recipe["version"])], f"the scale was updated with {image}")
    if host is None:
        check(not {"server", "wifi", "time", "setup_complete"} & set(events), f"the scale was set up: {list(events)}")
        return
    stored = [(e["host"], e["transport"]) for e in events.get("server", [])]
    check(stored == [(host, "http")], f"the scale's server: {stored}")
    wifi = [(e["ssid"], e["password"]) for e in events.get("wifi", [])]
    check(wifi == [("Home", "wifi-password")], f"the scale's Wi-Fi: {wifi}")
    clock = events.get("time", [])
    check(len(clock) == 1 and abs(clock[0]["utc"] - time.time()) < 3600, f"the scale's clock: {clock}")
    check(len(events.get("setup_complete", [])) == 1, "the scale was not told that set-up is complete")


ADMIN = threading.Lock()


def server_state(admin, owner, mac):
    """What the server holds of a scale: its part of the administrator's page and the owner's page."""
    with ADMIN:
        number = scale_ids(admin).get(mac)
        if number is None:
            return ["no such scale"]
        page = admin.get("/admin/scales")
    block = page.partition(f'id="scale-{number}">')[2].split('id="scale-')[0]
    block = re.split(r'<footer|<section\b', block)[0]  # the last scale's part ends where the next card begins
    out = []
    for name, part in (("administrator", block), ("owner", owner.get(f"/u/{owner.id}/scales/{number}").partition("<main")[2].split("<footer")[0])):
        part = re.sub(r"<(script|svg|style|select|datalist)\b.*?</\1>|<input type=\"hidden\"[^>]*>", " ", part, flags=re.S)
        part = re.sub(r"<[^>]*>", "\n", part)
        for line in part.splitlines():
            line = " ".join(line.split())
            line = re.sub(r"\d{4}-\d\d-\d\d[ T]?(\d\d:\d\d(:\d\d)?)?|\d\d?:\d\d(:\d\d)?|\d+ (second|minute|hour)s? ago|just now", "<time>", line)
            if line:
                out.append(f"{name}: {line}")
    return out


class Rig:
    """One bridge of one kind, paired by an owner of its own, and the scales it walks to. It is not
    revoked at the end: a revoked bridge tries once more, which counts against its address at the
    server's door, and soon none could pair."""

    def __init__(self, args, stack, admin, kind, name, mac, port):
        self.args, self.stack, self.admin, self.kind, self.name, self.mac = args, stack, admin, kind, name, mac
        self.secret, self.listen = "5ca1e0" + mac[-10:].lower(), f"127.0.0.1:{port}"
        self.owner, self.household = make_household(admin, f"walker-{name}", f"Walks of {name}")

    def start(self):
        args = argparse.Namespace(**{**vars(self.args), "scale": self.listen})
        self.bridge = pair(args, self.stack, self.owner, self.household, f"bridge-{self.name}", stock=True,
                           program=BRIDGES[self.kind], env={"DEXAFIX_WPPSIM": self.listen}, kind=self.kind)
        self.panel = Panel(self.owner, self.household)

    def close(self):
        self.panel.socket.close()
        self.bridge.terminate()
        self.bridge.wait(60)

    def run(self, case, model, flags, walking):
        """Walk to a new simulated scale with these faults. It returns what walking returned and
        what was observed: the panel, the scale's record and the server."""
        record = self.stack.state / f"{self.name}-{case}.jsonl"
        simulated = ["WBS06", "--classic"] if model == BODY_551 else [model]
        program = [self.args.yowsim, "wpp", "--listen", self.listen, "--model", *simulated, "--record", str(record),
                   "--mac", ":".join(self.mac[i:i + 2] for i in range(0, 12, 2)), *flags]
        sim = self.stack.start(f"scale-{self.name}-{case}", program,
                               env={"HOME": str(self.stack.state), "YOWSIM_SECRET": self.secret}, quiet=True)
        log = self.stack.state / f"scale-{self.name}-{case}.log"
        wait_for("the simulated scale", lambda: "listening on" in log.read_text() or check(sim.poll() is None, log.read_text()))
        walked = Walk(self.panel)
        result = walking(walked, self.owner, self.household, model, self.args.recipes[model])
        sim.send_signal(signal.SIGINT)
        check(sim.wait(30) == 0, "the simulated scale failed")
        entries = [json.loads(line) for line in record.read_text().splitlines()]
        names = {":".join(self.mac[i:i + 2] for i in range(0, 12, 2)): "<mac>", self.mac: "<mac>",
                 self.secret: "<secret>", self.owner.names[0]: "<owner>", self.owner.names[1]: "<household>"}
        observed = {"panel": parity.scrub(walked.steps, names), "scale": parity.received(entries, names),
                    "server": parity.scrub(server_state(self.admin, self.owner, self.mac), names)}
        (self.stack.state / f"{self.name}-{case}.seen.json").write_text(json.dumps(observed, indent=2))
        return result, entries, observed


def side_by_side(rigs, walking):
    """Pair the rigs' bridges, one after another (the server limits the rate of an address), and run
    walking(key, rig) for all of them at once. It returns their results by key."""
    for rig in rigs.values():
        rig.start()
        time.sleep(1)

    def run(key):
        try:
            return walking(key, rigs[key])
        except BaseException:
            # The others run to their end first: say now which one stopped.
            print(f"--- {key}: stopped\n{traceback.format_exc()}", flush=True)
            raise

    with concurrent.futures.ThreadPoolExecutor(len(rigs)) as pool:
        out = dict(zip(rigs, pool.map(run, rigs)))
    for rig in rigs.values():
        rig.close()
    return out


def happy_walks(args, stack, admin, kind):
    """A bridge sets up a simulated scale of every model. It returns what was observed, by model."""
    number = list(BRIDGES).index(kind)
    step(f"the {kind} bridge sets up a simulated scale of every model")
    # A household for each: a person may add only a few new scales a day. The names are short: a
    # scale is told sixteen characters of one.
    rigs = {model: Rig(args, stack, admin, kind, f"{kind}-{index}", f"0200001{number}{index:04X}",
                       9000 + 10 * number + index)
            for index, model in enumerate(MODELS)}

    def walking(model, rig):
        (host, _), entries, observed = rig.run(model, model, [], walk)
        check_happy(args, admin, rig, model, entries, host, 80000 + 1000 * number + 100 * MODELS.index(model))
        return observed

    return side_by_side(rigs, walking)


def check_happy(args, admin, rig, model, entries, host, grams):
    """The scale was set up, and DexaFix has it and takes its reading."""
    owner = rig.owner
    recipe = args.recipes[model]
    check_record(entries, recipe, host)
    if model == BODY_551:
        return  # it has no server yet: it is set up over Bluetooth LE

    step(f"DexaFix has the {model}")
    check(rig.mac in scale_ids(admin), f"the {model} is not on the page: {scale_ids(admin)}")
    # The server answers a Body (WBS06) and a Body Cardio (WBS04) only after their settings
    # were copied from Withings, which this walk does not do.
    if model not in ("WBS06", "WBS04"):
        classic = model in CLASSIC_MODELS
        weigh_in(rig.mac, rig.secret, owner.names[0], grams, classic)
        if classic:  # nobody's yet: it waits on the scale's page for the owner
            page = owner.get(f"/u/{owner.id}/scales/{scale_ids(admin)[rig.mac]}").partition('id="unassigned"')[2]
        else:
            page = owner.get(f"/u/{owner.id}/scale")
        check(f"{grams / 1000:.1f}" in page, f"the reading of the {model} is not on the owner's page")


def faults_of(model):
    if model in LE_MODELS:
        return FAULTS
    return BODY_551_FAULTS if model == BODY_551 else CLASSIC_FAULTS


def fault_walks(args, stack, admin):
    """Every bridge walks into every fault of every model. It returns what was observed, by
    (kind, model, fault). The bridges, the models and two halves of the faults run side by side: the
    waits for a silent scale are long. The Bluetooth LE models go first and the Classic ones after
    them: the server holds only so many bridge sockets at once."""
    halves = {model: [list(faults_of(model))[0::2], list(faults_of(model))[1::2]] for model in MODELS}

    def rig(number, kind, model, half):
        index = MODELS.index(model)
        return Rig(args, stack, admin, kind, f"{kind}-faults-{index}-{half}",
                   f"020000{2 + half}{number}{index:04X}", 9100 + 100 * half + 10 * number + index)

    def walking(key, rig):
        (kind, model, half), out = key, {}
        for number, fault in enumerate(halves[model][half]):
            flags, updated = list(faults_of(model)[fault]), fault in AFTER_UPDATE
            if model in LE_MODELS and "--mtu" not in flags:
                flags += ["--mtu", FAULT_MTU]
            if updated:
                flags += ["--firmware", str(args.recipes[model]["version"])]
            started = time.monotonic()
            failure, _, observed = rig.run(f"{model}-{number}", model, flags, functools.partial(fault_walk, updated=updated))
            out[kind, model, fault] = failure, observed
            print(f"--- {kind}, {model}, {fault}: {failure[:200] if failure else 'the wizard finished'} "
                  f"({time.monotonic() - started:.0f} s)", flush=True)
        return out

    out = {}
    for models in (LE_MODELS, CLASSIC_MODELS):
        # One paired bridge and one scale for all the faults of a half.
        rigs = {(kind, model, half): rig(number, kind, model, half)
                for number, kind in enumerate(BRIDGES) for model in models for half in range(2)}
        for part in side_by_side(rigs, walking).values():
            out.update(part)
    return out


def compare(cases):
    """cases is [(name, what YOW's bridge showed, what DexaFix's showed)]."""
    bad = []
    for name, yow, own in cases:
        diff = parity.differences(name, yow, own)
        if diff:
            bad.append(name)
            print("\n".join(diff[:60]), flush=True)
    check(not bad, f"{len(bad)} of {len(cases)} walks differ between the bridges: {', '.join(bad)}")
    print(f"--- {len(cases)} walks are the same with both bridges, but for:")
    for reason, _ in parity.INTENDED:
        print(f"    {reason}")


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
    owner.names = (username, name)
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
    stack.serve("web", "--listen", "127.0.0.1:8080", "--backend-url", INTERNAL, "--service-secret-file", service,
                "--api-upstream", "http://127.0.0.1:8083")
    opener = urllib.request.build_opener()
    wait_for("the web process", lambda: request(opener, WEB + "/healthz")[0] == 200)
    wait_for("the api process", lambda: request(opener, "http://127.0.0.1:8083/api/v1/")[0])

    step("turn YOW scales on and make a household")
    admin = Person()
    admin.signup("admin")
    admin.form("/admin/yow", yow_enabled="1", yow_host="127.0.0.1", yow_public_origin=YOW)
    # The base URL is where DexaFix's bridge connects. All of this comes from one address, more bridges
    # at a time than the gateway takes sockets from one: as a trusted proxy it is not held to that.
    admin.form("/admin/server", base_url=WEB, trusted_proxies="loopback")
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

    args.recipes = {m: json.loads((args.yow / f"bridge/src/yow_bridge/firmware/recipes/{m}.json").read_text())
                    for m in LE_MODELS + ("WBS03", "WBS02")}
    # The same image as over Bluetooth LE, onto the older stock firmware.
    args.recipes[BODY_551] = {**args.recipes["WBS06"], "stockVersion": 551}
    # YOW's bridge patches the firmware itself while the store is off.
    yow_walks = happy_walks(args, stack, admin, "yow")

    firmware_store(args, stack, admin, owner, household)

    step("DexaFix's bridge, which gets its firmware from the server")
    # The server has the stock image of no model but WBS13: it asks for each, and patches it.
    stack.start("worker", [args.dexafix, "serve", "worker", "--backend-url", INTERNAL, "--worker-secret-file", worker,
                           "--providers", "yow-patch"])
    stop, downloaded = threading.Event(), []
    with concurrent.futures.ThreadPoolExecutor(1) as pool:
        downloads = pool.submit(download_firmware, args, Path(worker).read_text().strip(), stop, downloaded)
        try:
            own_walks = happy_walks(args, stack, admin, "dexafix")
        finally:
            stop.set()
            if downloads.done() or downloads.exception(30):
                print(f"    the download worker: {downloads.exception() or 'done'}", flush=True)
        downloads.result()
    check(len(downloaded) >= len(MODELS) - 2, f"the server asked for the stock images of {downloaded} only")
    compare_later = [(f"{m}", yow_walks[m], own_walks[m]) for m in MODELS]

    step("both bridges walk into every fault")
    faults = fault_walks(args, stack, admin)
    for (kind, model, fault), (failure, _) in faults.items():
        check(fault in HARMLESS or failure or fault.startswith("fifth"), f"{kind}, {model}: the {fault} went unnoticed")
        check(fault not in HARMLESS or not failure, f"{kind}, {model}: {fault}: {failure}")
    compare_later += [(f"{m}, {fault}", faults["yow", m, fault][1], faults["dexafix", m, fault][1])
                      for m in MODELS for fault in faults_of(m)]
    compare(compare_later)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dexafix", required=True, help="the dexafix binary")
    parser.add_argument("--yowsim", required=True, help="the yowsim binary")
    parser.add_argument("--yowbridge", required=True, help="the yowbridge binary, DexaFix's bridge")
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
    print("PASS: DexaFix works with YOW's scale check, its simulated bridge (firmware store included) and its bridge on "
          "simulated scales, and DexaFix's bridge does as YOW's does there.")


if __name__ == "__main__":
    main()
