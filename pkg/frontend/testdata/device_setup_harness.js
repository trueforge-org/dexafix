// Runs static/device-setup.js against a tiny fake page, server and bridge. The page is the one the
// web process renders. Usage:
// node device_setup_harness.js device-setup.js admin.html owner.html sleep-admin.html sleep-owner.html
"use strict";
const fs = require("fs");
const vm = require("vm");
const { webcrypto } = require("crypto");

const [script, adminPage, ownerPage, sleepAdminPage, sleepOwnerPage] = process.argv.slice(2).map((f) => fs.readFileSync(f, "utf8"));
let failures = 0;
let scenario = "";
function check(cond, what) {
  if (!cond) { failures++; console.log("FAIL: " + scenario + ": " + what); }
}

const unescape = (s) => s.replace(/&#(\d+);/g, (_, n) => String.fromCharCode(n)).replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&");

class Element {
  constructor(tag, attrs) {
    this.tagName = tag;
    this.attrs = attrs;
    this.listeners = {};
    this.children = [];
    this.textContent = "";
    this.hidden = "hidden" in attrs;
    this.disabled = "disabled" in attrs;
    this.open = false;
    this.files = [];
    this.value = attrs.value || "";
    const classes = new Set((attrs.class || "").split(" ").filter(Boolean));
    this.classList = {
      contains: (c) => classes.has(c),
      add: (c) => classes.add(c),
      remove: (c) => classes.delete(c),
      toggle: (c, on) => { if (on === undefined ? !classes.has(c) : on) { classes.add(c); } else { classes.delete(c); } },
    };
  }
  getAttribute(n) { return n in this.attrs ? this.attrs[n] : null; }
  setAttribute(n, v) { this.attrs[n] = String(v); }
  removeAttribute(n) { delete this.attrs[n]; }
  addEventListener(type, f) { (this.listeners[type] = this.listeners[type] || []).push(f); }
  dispatch(type) { (this.listeners[type] || []).forEach((f) => f({ preventDefault() {} })); }
  get selectedIndex() { return this.options.findIndex((o) => o.value === this.value); }
  replaceChildren(...c) { this.children = c; }
  append(...c) { this.children.push(...c); }
  querySelectorAll() { const out = []; const walk = (e) => { if (e.tagName === "button") { out.push(e); } e.children.forEach(walk); }; this.children.forEach(walk); return out; }
  insertRow() { const row = new Element("tr", {}); row.insertCell = () => { const c = new Element("td", {}); row.children.push(c); return c; }; this.children.push(row); return row; }
  select() {}
}

// parse makes an element for each tag with an id, and the options of each select.
function parse(html) {
  const ids = {};
  const attributes = (text) => Object.fromEntries([...text.matchAll(/([\w-]+)(?:="([^"]*)")?/g)].map((m) => [m[1], unescape(m[2] || "")]));
  for (const m of html.matchAll(/<([a-z0-9]+)((?:\s+[\w-]+(?:="[^"]*")?)*)\s*>/g)) {
    const attrs = attributes(m[2]);
    if (!attrs.id) { continue; }
    const e = ids[attrs.id] = new Element(m[1], attrs);
    if (m[1] === "select") {
      const inner = html.slice(m.index, html.indexOf("</select>", m.index));
      e.options = [...inner.matchAll(/<option([^>]*)>/g)].map((o) => {
        const a = attributes(o[1]);
        return a.id && ids[a.id] ? ids[a.id] : Object.assign(new Element("option", a), { selected: "selected" in a });
      });
      const chosen = e.options.find((o) => "selected" in o.attrs) || e.options[0];
      e.value = chosen ? chosen.value : "";
    }
  }
  // An option with an id is the same element in its select.
  for (const e of Object.values(ids)) {
    if (e.tagName === "select") { e.options = e.options.map((o) => (o.attrs.id ? ids[o.attrs.id] : o)); }
  }
  if (ids.candidates) { ids.candidates.tBodies = [new Element("tbody", {})]; ids.candidates.children = ids.candidates.tBodies; }
  return ids;
}

const settle = async () => { for (let i = 0; i < 200; i++) { await new Promise(setImmediate); } };

const SCALE = { model: "WBS13", name: "Body Smart", mac: "02:00:00:00:00:01", secret: "s", firmwareVersion: 1311, bootloaderVersion: 2, transport: "ble", supported: true };
const caps = (yow) => ({ ota: true, serverRead: yow, serverWrite: yow, serverTransports: yow ? ["http", "https"] : [], wifiWrite: yow, wifiRead: yow && "ssid-only", completeSetup: yow, setTime: yow, enrollment: yow });
const MAT = { model: "WSM02", name: "WSM02", mac: "02:00:00:00:00:02", firmwareVersion: 6201, bootloaderVersion: 6, transport: "ble", supported: true };
const matCaps = (patched) => ({ ota: true, serverTarget: patched, wifi: true, completeSetup: true });

// load runs the script on a page with a fake server and bridge.
function load(page, options = {}) {
  const ids = parse(page);
  const bridge = { sent: [], flashed: false, state: "disconnected", generation: 0, sleep: false, answers: {}, lost: {}, assigned: [] };
  let socket;
  const identity = () => bridge.sleep ? { ...MAT, firmwareVersion: bridge.flashed ? 129 : 6201, capabilities: matCaps(bridge.flashed) } :
    { ...SCALE, firmwareVersion: bridge.flashed ? 103 : 1311, capabilities: caps(bridge.flashed) };
  bridge.identity = identity;
  const emit = (m) => socket.onmessage({ data: JSON.stringify(m) });
  bridge.emit = emit;
  const answer = (c) => {
    switch (c.name) {
    case "device.scan.start": case "sleep.scan.start":
      bridge.sleep = c.name.startsWith("sleep.");
      return { candidates: [{ deviceId: "dev1", name: bridge.sleep ? "WSM02" : "Body Smart", rssi: -40, modelCandidate: bridge.sleep ? "WSM02" : "WBS13" }] };
    case "device.connect": case "sleep.connect":
      bridge.state = "connected";
      return { deviceId: "dev1", connectionGeneration: ++bridge.generation };
    case "device.disconnect": case "sleep.disconnect": bridge.state = "disconnected"; return {};
    case "device.probe": case "sleep.probe": return identity();
    case "firmware.generate": return { artifactId: "a1", model: c.parameters.model, filename: "f.bin", version: 103, size: 1000, sha256: "ab", classification: options.classification || "known_release", releaseStatus: null };
    case "firmware.install": case "sleep.install": bridge.flashed = true; return { transferred: true };
    case "device.set_server": case "sleep.set_server": return { host: c.parameters.host, transport: c.parameters.transport };
    case "device.connect_wifi": return { joinStatus: "success", storedSsidMatches: true };
    case "sleep.wifi.join": return { saved: true };
    default: return {};
    }
  };
  const fetch = async (url, init) => {
    const path = url.split("?")[0].replace("/bridge/", "");
    const reply = (body) => ({ ok: true, status: 200, redirected: false, json: async () => body });
    if (path !== "commands") { return reply({}); }
    const c = JSON.parse(init.body);
    bridge.sent.push(c);
    if (bridge.lost[c.name]) { bridge.lost[c.name]--; throw new Error("network"); }
    setImmediate(() => {
      const failed = bridge.answers[c.name];
      if (failed && failed.length) {
        emit({ kind: "error", id: c.id, name: c.name, operationId: c.operationId, error: failed.shift() });
      } else {
        emit({ kind: "result", id: c.id, name: c.name, operationId: c.operationId, result: answer(c) });
      }
    });
    return reply({ accepted: true });
  };
  const context = {
    document: { getElementById: (id) => ids[id] || null, createElement: (tag) => new Element(tag, {}) },
    location: { protocol: "https:", host: "x", pathname: "/p", assign: (u) => bridge.assigned.push(u) },
    WebSocket: function () { socket = this; bridge.socket = this; },
    setTimeout: () => 0, clearTimeout: () => {},
    fetch, crypto: webcrypto, navigator: {}, Intl, btoa,
  };
  vm.runInContext(script, vm.createContext(context));

  const page_ = {
    ids, bridge,
    names: () => bridge.sent.map((c) => c.name),
    since(mark) { return this.names().slice(mark).join(" "); },
    step: () => [1, 2, 3, 4, 5].filter((n) => !ids["step-" + n].hidden).join(),
    async click(id) {
      check(!ids[id].disabled && !ids[id].hidden, id + " cannot be clicked");
      if (!ids[id].disabled) { ids[id].dispatch("click"); }
      await settle();
    },
    async submit(form, button) {
      check(!ids[button].disabled, button + " is disabled");
      ids[form].dispatch("submit");
      await settle();
    },
    async hello(snapshot = {}) {
      await settle();
      emit({ kind: "ready", clientId: "c1", connected: true, helperId: "h", snapshot: { sleep: { version: 1 }, ...snapshot } });
      await settle();
    },
    async connect(kind = "WBS06") {
      ids["scan-model"].value = kind;
      await this.click("scan");
      const row = ids.candidates.tBodies[0].children[0];
      const button = row.querySelectorAll()[0] || row.children[3].children[0];
      button.dispatch("click");
      await settle();
    },
    async install() {
      await this.click("generate");
      check(!ids["flash-form"].hidden && ids.flash.disabled, "the confirmation waits for the word");
      ids["flash-word"].value = "FLASH";
      ids["flash-word"].dispatch("input");
      await this.submit("flash-form", "flash");
    },
    wifi(password = "secret-password") {
      ids["wifi-ssid"].value = "Home";
      ids["wifi-password"].value = password;
      return this.submit("wifi-form", "connect-wifi");
    },
    finish() { return this.submit("enroll-form", "enroll"); },
  };
  return page_;
}

async function main() {
  scenario = "a scale";
  let p = load(adminPage);
  await settle();
  check(p.step() === "1" && p.ids.next.disabled, "starts at the bridge: " + p.step());
  await p.hello();
  check(p.step() === "2", "moves on when the bridge is connected: " + p.step());
  await p.connect();
  check(p.step() === "3" && p.ids.next.disabled, "stock firmware may not be skipped: " + p.step());
  check(p.ids["server-host"].value === "wbs13.example.com", "the configured device host is suggested: " + p.ids["server-host"].value);
  check(p.ids["server-summary"].textContent === "The scale will send its readings to https://wbs13.example.com.",
    "destination: " + p.ids["server-summary"].textContent);
  await p.install();
  check(p.step() === "4", "after the update: " + p.step() + " " + p.ids["activity-error"].textContent);
  await p.wifi();
  check(p.ids["wifi-password"].value === "", "the password is cleared");
  check(p.step() === "5", "after Wi-Fi: " + p.step());
  await p.finish();
  check(p.since(0) === "device.scan.start device.connect device.probe firmware.generate firmware.install device.disconnect device.scan.start device.connect device.probe " +
    "device.set_server device.connect_wifi device.set_time device.enroll device.complete_setup", "order: " + p.since(0));
  const install = p.bridge.sent.find((c) => c.name === "firmware.install");
  check(install.parameters.confirmation === "FLASH" && install.parameters.sha256 === "ab", "install parameters");
  const setServer = p.bridge.sent.find((c) => c.name === "device.set_server");
  check(setServer && setServer.parameters.host === "wbs13.example.com" && setServer.parameters.transport === "https",
    "device server " + JSON.stringify(setServer && setServer.parameters));
  check(!p.ids.finished.hidden, "finished");

  scenario = "a Sleep mat";
  p = load(adminPage);
  await p.hello();
  await p.connect("WSM02");
  check(p.step() === "3", "step " + p.step());
  await p.install();
  await p.wifi();
  await p.finish();
  check(p.since(0) === "sleep.scan.start sleep.connect sleep.probe firmware.generate sleep.install sleep.disconnect sleep.scan.start sleep.connect sleep.probe " +
    "sleep.set_server sleep.wifi.join sleep.enroll sleep.complete", "order: " + p.since(0));

  scenario = "a scale already on Wi-Fi";
  p = load(adminPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  await p.click("next");
  await p.click("wifi-skip");
  check(p.step() === "5" && !p.names().includes("device.connect_wifi"), "skips Wi-Fi: step " + p.step());

  scenario = "resume at the failing part";
  p = load(adminPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  check(!p.ids.next.disabled, "YOW firmware can be continued");
  await p.click("next");
  p.bridge.answers["device.connect_wifi"] = [{ code: "X", message: "no network", retryable: false }];
  let mark = p.bridge.sent.length;
  await p.wifi();
  check(p.step() === "4" && p.since(mark) === "device.set_server device.connect_wifi", "stops: " + p.since(mark));
  check(p.ids["activity-error"].textContent.startsWith("Connecting to Wi-Fi failed. no network"), "names the part: " + p.ids["activity-error"].textContent);
  mark = p.bridge.sent.length;
  p.ids["wifi-password"].value = "again";
  await p.click("retry");
  check(p.since(mark) === "device.connect_wifi", "resumes at Wi-Fi: " + p.since(mark));
  p.bridge.answers["device.complete_setup"] = [{ code: "X", message: "busy", retryable: true }];
  mark = p.bridge.sent.length;
  await p.finish();
  await p.click("retry");
  check(p.since(mark) === "device.set_time device.enroll device.complete_setup device.complete_setup", "enrolled once: " + p.since(mark));

  scenario = "the explicit Sleep mat wizard";
  p = load(sleepAdminPage);
  await p.hello();
  check(p.step() === "2", "step " + p.step());
  check(p.ids.activity.textContent === "The bridge is connected. Scan for the Sleep mat.", "spoken: " + p.ids.activity.textContent);
  check(p.ids["scan-model"].value === "WSM02" && p.ids["scan-model"].disabled, "fixed to the Sleep mat choice");
  check(p.ids["sleep-support"].hidden, "the bridge supports Sleep mats");
  await p.connect("WSM02");
  check(p.ids.activity.textContent === "The Sleep mat is identified.", "spoken: " + p.ids.activity.textContent);
  await p.install();
  await p.wifi();
  check(p.ids["server-summary"].textContent === "The Sleep mat will send its readings to https://mat.example.", "destination: " + p.ids["server-summary"].textContent);
  await p.finish();
  check(p.since(0) === "sleep.scan.start sleep.connect sleep.probe firmware.generate sleep.install sleep.disconnect sleep.scan.start sleep.connect sleep.probe " +
    "sleep.set_server sleep.wifi.join sleep.enroll sleep.complete", "Sleep mat order: " + p.since(0));
  check(p.ids.activity.textContent === "Setup is complete. The Sleep mat may disconnect and sync over Wi-Fi.", "spoken: " + p.ids.activity.textContent);
  check(!p.ids.finished.hidden, "the Sleep mat destination is shown");
  p.ids["invite-household"].value = "0";
  p.ids["invite-household"].dispatch("change");
  check(p.bridge.assigned[0] === "/p?household=0&kind=sleep", "selector keeps the kind: " + p.bridge.assigned[0]);

  scenario = "an explicit owner Sleep mat wizard";
  p = load(sleepOwnerPage);
  await p.hello();
  check(p.ids.activity.textContent === "The bridge is connected. Scan for the Sleep mat.", "spoken: " + p.ids.activity.textContent);
  await p.connect("WSM02");
  await p.install();
  await p.wifi();
  await p.finish();
  check(!p.ids.finished.hidden, "the owner Sleep mat destination is shown");
  check(p.since(0).startsWith("sleep.scan.start sleep.connect sleep.probe") && !p.since(0).includes("device."), "owner Sleep mat order: " + p.since(0));

  scenario = "an explicit Sleep mat wizard with an outdated bridge";
  p = load(sleepAdminPage);
  await p.hello({ sleep: null });
  check(!p.ids["sleep-support"].hidden, "the outdated bridge warning is shown");
  check(p.ids["scan-model"].value === "WSM02", "the scan does not fall back to scales");
  check(p.ids.scan.disabled, "scan waits for a bridge with Sleep support");
  check(p.ids.activity.textContent === "This bridge does not support Sleep mats. Download the latest DexaFix bridge and pair it again.",
    "spoken: " + p.ids.activity.textContent);
  p.ids.scan.dispatch("click");
  await settle();
  check(p.names().length === 0, "nothing was scanned: " + p.since(0));

  scenario = "the password waits for its turn";
  p = load(adminPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  await p.click("next");
  p.bridge.answers["device.set_server"] = [{ code: "X", message: "no", retryable: false }];
  await p.wifi();
  check(p.ids["wifi-password"].value === "secret-password" && !p.names().includes("device.connect_wifi"), "not read before it is sent");

  scenario = "install with an unknown outcome";
  p = load(adminPage);
  await p.hello();
  await p.connect();
  p.bridge.lost["firmware.install"] = 1;
  await p.install();
  check(p.ids.retry.hidden && p.ids.generate.disabled && p.ids["flash-form"].hidden, "no second update");
  check(p.names().filter((n) => n === "firmware.install").length === 1 && p.names().slice(-1)[0] === "firmware.install", "nothing after it: " + p.since(0));

  scenario = "the scale is not found after the update";
  p = load(adminPage);
  await p.hello();
  await p.connect();
  p.bridge.answers["device.scan.start"] = [{ code: "X", message: "no Bluetooth", retryable: false }];
  await p.install();
  check(p.ids["activity-error"].textContent.startsWith("Finding the scale again failed."), "names the part: " + p.ids["activity-error"].textContent);
  let from = p.bridge.sent.length;
  await p.click("retry");
  check(p.since(from) === "device.scan.start device.connect device.probe" && p.step() === "4", "resumes without installing: " + p.since(from));

  scenario = "enrol with an unknown outcome";
  p = load(adminPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  await p.click("next");
  await p.wifi();
  p.bridge.lost["device.enroll"] = 1;
  await p.finish();
  check(p.ids.retry.hidden && p.ids.enroll.disabled && p.ids["add-only"].disabled && !p.ids["enroll-unknown"].hidden, "not offered again");
  check(p.names().filter((n) => n === "device.enroll").length === 1 && !p.names().includes("device.complete_setup"), "sent once: " + p.since(0));

  scenario = "reload";
  const at = async (snapshot) => { const q = load(adminPage); q.bridge.flashed = true; await q.hello(snapshot); return q; };
  const linked = (yow, activeOperation) => ({ state: "connected", deviceId: "dev1", connectionGeneration: 1, device: { ...SCALE, firmwareVersion: yow ? 103 : 1311, capabilities: caps(yow) }, activeOperation });
  const op = (name, result) => ({ operationId: "o", name, state: "complete", result });
  for (const [what, snapshot, want] of [
    ["nothing connected", {}, "2"],
    ["stock firmware", linked(false), "3"],
    ["new firmware", linked(true, op("device.probe")), "3"],
    ["server set", linked(true, op("device.set_server")), "4"],
    ["Wi-Fi joined", linked(true, op("device.connect_wifi", { joinStatus: "success" })), "5"],
    ["Wi-Fi refused", linked(true, op("device.connect_wifi", { joinStatus: "failed" })), "4"],
    ["finished", { state: "disconnected", activeOperation: op("device.complete_setup") }, "5"],
  ]) {
    p = await at(snapshot);
    check(p.step() === want, what + " opens step " + p.step() + ", not " + want);
    check(p.names().length === 0, what + " sends " + p.since(0));
  }
  p = await at(linked(true, op("device.enroll")));
  check(p.step() === "5" && p.ids.enroll.disabled && !p.ids["enroll-unknown"].hidden, "an enrolment before the reload is not repeated");

  scenario = "an owner";
  p = load(ownerPage, { classification: "unknown" });
  await p.hello();
  check(!p.ids.upload && !p.ids["invite-household"], "no upload and no household");
  await p.connect();
  await p.click("generate");
  p.ids["flash-word"].value = "FLASH UNKNOWN";
  p.ids["flash-word"].dispatch("input");
  check(!p.ids["artifact-warning"].hidden && p.ids.flash.disabled, "no unknown image");
  p.ids["flash-word"].value = "FLASH";
  p.ids["flash-word"].dispatch("input");
  check(p.ids.flash.disabled, "no unknown image with FLASH either");
  p = load(ownerPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  await p.click("next");
  check(p.ids["server-transport"].disabled && "readonly" in p.ids["server-host"].attrs, "the server is fixed");
  await p.wifi();
  const server = p.bridge.sent.find((c) => c.name === "device.set_server").parameters;
  check(server.host === "yow.example.com" && server.transport === "https", "server " + JSON.stringify(server));

  console.log(failures ? failures + " checks failed" : "all checks passed");
  process.exit(failures ? 1 : 0);
}
main().catch((e) => { console.log("FAIL: " + scenario + ": " + e.stack); process.exit(1); });
