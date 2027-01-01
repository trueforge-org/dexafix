// Runs static/device-setup.js against a tiny fake page, server and bridge. The page is the one the
// web process renders. Usage:
// node device_setup_harness.js device-setup.js admin.html owner.html sleep-admin.html sleep-owner.html change-mat.html change-scale.html commands.json
"use strict";
const fs = require("fs");
const vm = require("vm");
const { createHash, webcrypto } = require("crypto");

const [script, adminPage, ownerPage, sleepAdminPage, sleepOwnerPage, changeMat, changeScale] = process.argv.slice(2, 9).map((f) => fs.readFileSync(f, "utf8"));
const output = process.argv[9];
const commands = new Set();
const commandNames = new Set();
const uuid = /^[0-9a-f]{32}$/;

function recordCommand(c) {
  // The fake bridge already uses fixed client and device IDs. Keep absent/null members as sent,
  // and normalize only generated IDs and the positive counter of the fake bridge's connections.
  const normalized = { ...c };
  if (typeof c.id === "string" && uuid.test(c.id)) { normalized.id = "1".repeat(32); }
  if (typeof c.operationId === "string" && uuid.test(c.operationId)) { normalized.operationId = "2".repeat(32); }
  if (c.name === "operation.cancel" && typeof c.parameters?.operationId === "string" && uuid.test(c.parameters.operationId)) {
    normalized.parameters = { ...c.parameters, operationId: "3".repeat(32) };
  }
  if (Number.isSafeInteger(c.connectionGeneration) && c.connectionGeneration > 0) { normalized.connectionGeneration = 1; }
  commandNames.add(c.name);
  commands.add(JSON.stringify(normalized));
}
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
  showModal() { if (this.open) { throw new Error("the dialog is open already"); } this.open = true; }
  close() { this.open = false; this.dispatch("close"); }
}
// The buttons of the dialog; the rest of the page cannot be used while it is open.
const DIALOG = ["cancel", "stop-waiting", "work-close", "retry"];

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
const caps08 = (patched) => ({ ota: true, serverRead: patched, serverWrite: patched, serverTransports: patched ? ["http", "https"] : [],
  hostnameMaxBytes: patched ? 48 : 0, wifiWrite: true, wifiRead: "ssid-only",
  wifiConnectionResult: "device-reported", completeSetup: true, setTime: true, enrollment: true, vendorFirmwareOfferRead: false });
const MAT = { model: "WSM02", name: "WSM02", mac: "02:00:00:00:00:02", firmwareVersion: 6201, bootloaderVersion: 6, transport: "ble", supported: true };
const matCaps = (patched) => ({ ota: true, serverTarget: patched, wifi: true, completeSetup: true, reboot: true });
const SCALE_SHA = "ab".repeat(32);
const MAT_SHA = "610f675c303960472bb55ebfb856723ba08389a0d88cc12446f74831c5a6a45a";

// load runs the script on a page with a fake server and bridge.
function load(page, options = {}) {
  const ids = parse(page);
  const bridge = { sent: [], flashed: false, state: "disconnected", generation: 0, sleep: false, wbs08: !!options.wbs08, answers: {}, held: new Set(), lost: {}, assigned: [],
    // The server's last check-in of the mat, whether it checks in after its set-up, and the waits of the page.
    lastSeen: 100, checksIn: true, timers: [] };
  let upload;
  let socket;
  const identity = () => bridge.sleep ? { ...MAT, firmwareVersion: bridge.flashed ? 129 : 6201, capabilities: matCaps(bridge.flashed) } :
    bridge.wbs08 ? { ...SCALE, model: "WBS08", name: "Body Scan", firmwareVersion: bridge.flashed ? 102 : 3201, capabilities: caps08(bridge.flashed) } :
    { ...SCALE, firmwareVersion: bridge.flashed ? (options.runningVersion ?? 103) : 1311, capabilities: caps(bridge.flashed) };
  bridge.identity = identity;
  const emit = (m) => socket.onmessage({ data: JSON.stringify(m) });
  bridge.emit = emit;
  const answer = (c) => {
    switch (c.name) {
    case "device.scan.start": case "sleep.scan.start":
      bridge.sleep = c.name.startsWith("sleep.");
      return { candidates: [{ deviceId: "dev1", name: bridge.sleep ? "WSM02" : bridge.wbs08 ? "Body Scan" : "Body Smart", rssi: -40,
        modelCandidate: bridge.sleep ? "WSM02" : bridge.wbs08 ? "WBS08" : "WBS13" }] };
    case "device.connect": case "sleep.connect":
      bridge.state = "connected";
      return { deviceId: "dev1", connectionGeneration: ++bridge.generation };
    case "device.disconnect": case "sleep.disconnect": bridge.state = "disconnected"; return {};
    case "device.probe": case "sleep.probe": case "sleep.change.probe": return identity();
    case "firmware.generate": {
      const model = c.parameters.model, mat = model === "WSM02";
      return { artifactId: "a1", model, filename: "f.bin", version: model === "WBS08" ? (c.parameters.recipe === "3201/df2" ? 102 : 101) : mat ? 129 : 103, size: 1000, sha256: mat ? MAT_SHA : SCALE_SHA,
        classification: options.classification || "known_release", releaseStatus: null };
    }
    case "artifact.begin": upload = c.parameters; return { transferId: "t1" };
    case "artifact.finish": return { ...upload, artifactId: "a2", version: 103, classification: "unknown" };
    case "firmware.install": case "sleep.install": bridge.flashed = true; return { transferred: true };
    case "device.set_server": case "sleep.set_server": return { host: c.parameters.host, transport: c.parameters.transport, readbackMatches: true };
    case "device.connect_wifi": return { joinStatus: "success", storedSsidMatches: true };
    case "sleep.wifi.join": return { saved: true };
    case "sleep.complete": if (bridge.checksIn) { bridge.lastSeen += 100; } return {};
    default: return {};
    }
  };
  const fetch = async (url, init) => {
    const path = url.split("?")[0].replace("/bridge/", "");
    const reply = (body) => ({ ok: true, status: 200, redirected: false, json: async () => body });
    if (path === "status") { return reply({ mats: [{ mac: MAT.mac.replaceAll(":", ""), lastSeen: bridge.lastSeen }] }); }
    if (path !== "commands") { return reply({}); }
    const c = JSON.parse(init.body);
    check(init.method === "POST", "the wizard POSTs commands");
    if (options.change) { check(url.includes("&change=" + options.change), "the POST names the selected registered device"); }
    bridge.sent.push(c);
    recordCommand(c);
    if (bridge.lost[c.name]) { bridge.lost[c.name]--; throw new Error("network"); }
    if (bridge.held.has(c.name)) { return reply({ accepted: true }); }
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
    // Only the waits between two looks for a check-in can be let to pass; no other timer fires.
    setTimeout: (f, ms) => { if (ms === 3000) { bridge.timers.push(f); } return 0; }, clearTimeout: () => {},
    fetch, crypto: {
      getRandomValues: webcrypto.getRandomValues.bind(webcrypto),
      // Resolve the real digest in a microtask instead of racing settle() against a worker thread.
      subtle: { digest: async (algorithm, data) => Uint8Array.from(createHash(algorithm).update(data).digest()).buffer },
    }, navigator: {}, Intl, btoa,
  };
  vm.runInContext(script, vm.createContext(context));

  const page_ = {
    ids, bridge,
    names: () => bridge.sent.map((c) => c.name),
    since(mark) { return this.names().slice(mark).join(" "); },
    step: () => [1, 2, 3, 4, 5].filter((n) => !ids["step-" + n].hidden).join(),
    async click(id) {
      check(!ids[id].disabled && !ids[id].hidden, id + " cannot be clicked");
      check(ids.work.open === DIALOG.includes(id), id + " is clicked while the dialog is " + (ids.work.open ? "open" : "closed"));
      if (!ids[id].disabled) { ids[id].dispatch("click"); }
      await settle();
    },
    async submit(form, button) {
      check(!ids[button].disabled, button + " is disabled");
      check(!ids.work.open, form + " is sent under the dialog");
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
    async tick() {
      bridge.timers.splice(0).forEach((f) => f());
      await settle();
    },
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
  check(install.parameters.confirmation === "FLASH" && install.parameters.sha256 === SCALE_SHA, "install parameters");
  const setServer = p.bridge.sent.find((c) => c.name === "device.set_server");
  check(setServer && setServer.parameters.host === "wbs13.example.com" && setServer.parameters.transport === "https",
    "device server " + JSON.stringify(setServer && setServer.parameters));
  check(!p.ids.finished.hidden, "finished");

  scenario = "a Body Scan";
  p = load(adminPage, { wbs08: true });
  await p.hello();
  await p.connect();
  check(p.step() === "3" && p.ids.next.disabled, "a stock Body Scan must be updated first: " + p.step());
  check(p.ids["firmware-state"].textContent.includes("runs firmware 3201") && p.ids["firmware-state"].textContent.includes("Install the firmware"),
    "firmware: " + p.ids["firmware-state"].textContent);
  check(!p.ids["recipe-choice"].hidden && p.ids["firmware-recipe"].value === "3201/df2",
    "the Body Scan offers both recipes and preselects df2: " + p.ids["firmware-recipe"].value);
  let mark08 = p.bridge.sent.length;
  await p.install();
  check(p.step() === "4", "after the update: " + p.step() + " " + p.ids["activity-error"].textContent);
  const generate08 = p.bridge.sent.slice(mark08).find((c) => c.name === "firmware.generate");
  check(generate08?.parameters.model === "WBS08" && generate08.parameters.recipe === "3201/df2", "generates the Body Scan owner-host recipe: " + JSON.stringify(generate08?.parameters));
  check(p.ids["firmware-state"].textContent.startsWith("The DexaFix firmware is installed (version 102)"), "says it was installed: " + p.ids["firmware-state"].textContent);
  check(p.ids["server-summary"].textContent.startsWith("The scale will send its readings to "),
    "shows the server destination: " + p.ids["server-summary"].textContent);
  check(!p.ids["connect-wifi"].disabled, "Wi-Fi and the server can now be set");
  mark08 = p.bridge.sent.length;
  await p.wifi();
  check(p.since(mark08) === "device.set_server device.connect_wifi", "sets the server and joins Wi-Fi: " + p.since(mark08));
  check(p.step() === "5", "after Wi-Fi: " + p.step());
  await p.finish();
  check(p.since(mark08) === "device.set_server device.connect_wifi device.set_time device.enroll device.complete_setup", "Body Scan order: " + p.since(mark08));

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
  check(p.ids.work.open && p.ids["work-title"].textContent === "That did not work" && p.ids["work-spinner"].hidden, "the dialog says that it failed");
  check(p.ids.retry.hidden, "the password is gone, so Wi-Fi is not tried again from the dialog");
  await p.click("work-close");
  check(p.ids["page-error"].textContent.startsWith("Connecting to Wi-Fi failed."), "the page keeps the reason");
  mark = p.bridge.sent.length;
  await p.wifi("again");
  check(p.since(mark) === "device.set_server device.connect_wifi" && p.step() === "5", "Wi-Fi again: " + p.since(mark));
  p.bridge.answers["device.complete_setup"] = [{ code: "X", message: "busy", retryable: true }];
  mark = p.bridge.sent.length;
  await p.finish();
  await p.click("retry");
  check(p.since(mark) === "device.set_time device.enroll device.complete_setup device.complete_setup", "enrolled once: " + p.since(mark));

  scenario = "the explicit Sleep mat wizard preselects the setup build";
  p = load(sleepAdminPage);
  await p.hello();
  await p.connect("WSM02");
  check(!p.ids["recipe-choice"].hidden, "the mat has a recipe choice");
  check(p.ids["firmware-recipe"].value === "6201/ot105", "preselects the setup build: " + p.ids["firmware-recipe"].value);
  await p.install();
  const setupGenerate = p.bridge.sent.find((c) => c.name === "firmware.generate");
  check(setupGenerate?.parameters.model === "WSM02" && setupGenerate.parameters.recipe === "6201/ot105", "generates the setup mat recipe: " + JSON.stringify(setupGenerate?.parameters));

  scenario = "the explicit Sleep mat wizard";
  p = load(sleepAdminPage);
  await p.hello();
  check(p.step() === "2", "step " + p.step());
  check(p.ids.activity.textContent === "The bridge is connected. Scan for the Sleep mat.", "spoken: " + p.ids.activity.textContent);
  check(p.ids["scan-model"].value === "WSM02" && p.ids["scan-model"].disabled, "fixed to the Sleep mat choice");
  check(p.ids["sleep-support"].hidden, "the bridge supports Sleep mats");
  await p.connect("WSM02");
  check(p.ids.activity.textContent === "The Sleep mat is identified.", "spoken: " + p.ids.activity.textContent);
  check(!p.ids["recipe-choice"].hidden, "the mat has a recipe choice");
  p.ids["firmware-recipe"].value = "6201/ot129";
  p.ids["firmware-recipe"].dispatch("change");
  await p.install();
  const generate = p.bridge.sent.find((c) => c.name === "firmware.generate");
  check(generate?.parameters.model === "WSM02" && generate.parameters.recipe === "6201/ot129", "generates the chosen mat recipe");
  const sleepInstall = p.bridge.sent.find((c) => c.name === "sleep.install");
  check(sleepInstall?.parameters.confirmation === "FLASH" && sleepInstall.parameters.sha256 === MAT_SHA, "mat install parameters");
  await p.wifi();
  check(p.ids["server-summary"].textContent === "The Sleep mat will send its readings to https://mat.example.", "destination: " + p.ids["server-summary"].textContent);
  await p.finish();
  check(p.since(0) === "sleep.scan.start sleep.connect sleep.probe firmware.generate sleep.install sleep.disconnect sleep.scan.start sleep.connect sleep.probe " +
    "sleep.set_server sleep.wifi.join sleep.enroll sleep.complete", "Sleep mat order: " + p.since(0));
  check(p.ids.activity.textContent === "Setup is complete and the Sleep mat has checked in.", "spoken: " + p.ids.activity.textContent);
  check(!p.ids.finished.hidden && p.ids["checkin-missing"].hidden, "the Sleep mat destination is shown");
  p.ids["invite-household"].value = "0";
  p.ids["invite-household"].dispatch("change");
  check(p.bridge.assigned[0] === "/p?household=0&kind=sleep", "selector keeps the kind: " + p.bridge.assigned[0]);

  const NOT_YET = "The settings were saved on the Sleep mat and in DexaFix, but the Sleep mat has not checked in yet. " +
    "Check that the Sleep mat can reach mat.example from its network.";
  const completedSilently = async () => {
    const q = load(sleepOwnerPage);
    q.bridge.flashed = true;
    q.bridge.checksIn = false;
    await q.hello();
    await q.connect("WSM02");
    await q.click("next");
    await q.wifi();
    await q.finish();
    check(q.ids.work.open && !q.ids["stop-waiting"].hidden && q.ids.cancel.hidden, "the wait can be stopped");
    check(q.ids["work-text"].textContent.startsWith("Waiting for the Sleep mat's first check-in."), "waits: " + q.ids["work-text"].textContent);
    check(q.ids.finished.hidden && q.ids["checkin-missing"].hidden, "nothing is claimed while waiting");
    return q;
  };
  const completions = (q) => q.names().filter((n) => n === "sleep.complete").length;
  const unconfirmed = (q, what) => {
    check(!q.ids.work.open && q.ids.activity.textContent === NOT_YET && q.ids["activity-error"].textContent === "", what + ": " + q.ids.activity.textContent);
    check(q.ids.finished.hidden && !q.ids["checkin-missing"].hidden && q.ids["checkin-text"].textContent === NOT_YET, what + ": the page says so too");
    check(!q.ids["check-again"].hidden && !q.ids.back.disabled, what + ": the step can be left");
  };

  scenario = "a Sleep mat that checks in later";
  p = await completedSilently();
  await p.tick();
  check(p.ids.work.open, "still waiting");
  p.bridge.lastSeen++;
  await p.tick();
  check(!p.ids.work.open && p.ids.activity.textContent === "Setup is complete and the Sleep mat has checked in.", "spoken: " + p.ids.activity.textContent);
  check(!p.ids.finished.hidden && p.ids["checkin-missing"].hidden, "complete");

  scenario = "a Sleep mat that does not check in";
  p = await completedSilently();
  let waits = 0;
  while (p.ids.work.open && waits < 100) { waits++; await p.tick(); }
  check(waits === 40, "waits about two minutes: " + waits);
  unconfirmed(p, "after the wait");
  p.bridge.lastSeen++;
  await p.click("check-again");
  check(!p.ids.work.open && !p.ids.finished.hidden && p.ids["checkin-missing"].hidden, "checked in on a second look");
  check(completions(p) === 1, "completed once: " + p.since(0));

  scenario = "stop waiting for a Sleep mat";
  p = await completedSilently();
  await p.click("stop-waiting");
  unconfirmed(p, "stopped");
  await p.click("check-again");
  check(p.ids.work.open && !p.ids["stop-waiting"].hidden, "waits again");
  await p.click("stop-waiting");
  unconfirmed(p, "stopped again");
  check(completions(p) === 1, "completed once: " + p.since(0));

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
  const defaultGenerate = p.bridge.sent.find((c) => c.name === "firmware.generate");
  check(defaultGenerate?.parameters.model === "WSM02" && !("recipe" in defaultGenerate.parameters), "generates the mat firmware without a recipe choice");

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

  scenario = "transfer completes but the scale reports a different version";
  p = load(adminPage, { runningVersion: 102 });
  await p.hello();
  await p.connect();
  await p.install();
  check(p.step() === "3" && p.ids["activity-error"].textContent.includes("expected version 103, but the scale reports version 102"),
    "the transfer is not confirmed as installed: " + p.ids["activity-error"].textContent);
  check(p.names().filter((n) => n === "firmware.install").length === 1, "no automatic retry");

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
  p = await at({ state: "disconnected", activeOperation: op("sleep.complete") });
  check(p.step() === "5" && p.ids.finished.hidden && !p.ids["checkin-missing"].hidden && p.ids["check-again"].hidden &&
    p.ids["checkin-text"].textContent.startsWith("This page was reloaded"), "a Sleep mat is not said to be set up: " + p.ids["checkin-text"].textContent);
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

  scenario = "upload an image";
  p = load(adminPage);
  await p.hello();
  await p.connect();
  const image = new Uint8Array(100).fill(0x5a);
  p.ids.image.files = [{ name: "custom.bin", size: image.length, arrayBuffer: async () => image.buffer }];
  mark = p.bridge.sent.length;
  await p.submit("upload-form", "upload");
  check(p.since(mark) === "artifact.begin artifact.chunk artifact.finish", "upload order: " + p.since(mark));
  check(!p.ids["artifact-warning"].hidden && p.ids.artifact.textContent.startsWith("custom.bin"), "the uploaded image is shown as unknown");

  for (const [model, prefix] of [["WBS06", "device"], ["WSM02", "sleep"]]) {
    scenario = "cancel a " + prefix + " scan";
    p = load(adminPage);
    p.bridge.held.add(prefix + ".scan.start");
    await p.hello();
    p.ids["scan-model"].value = model;
    await p.click("scan");
    await p.click("cancel");
    check(p.since(0) === prefix + ".scan.start " + prefix + ".scan.stop", "scan cancellation: " + p.since(0));
  }

  scenario = "the dialog covers a scan and its connection";
  p = load(sleepAdminPage);
  await p.hello();
  check(!p.ids.work.open, "nothing runs, no dialog");
  p.bridge.held.add("sleep.scan.start");
  await p.click("scan");
  check(p.ids.work.open && p.ids["work-title"].textContent === "Searching for Sleep mats", "title: " + p.ids["work-title"].textContent);
  check(p.ids.cancel.textContent === "Stop searching" && !p.ids["work-spinner"].hidden && p.ids["work-close"].hidden, "a scan can be stopped");
  check(p.ids["work-hint"].textContent.includes("Sleep mat in setup mode"), "hint: " + p.ids["work-hint"].textContent);
  const scanCommand = p.bridge.sent[0];
  const sayStage = (stage) => p.bridge.emit({ kind: "accepted", id: scanCommand.id, name: scanCommand.name, operationId: scanCommand.operationId, progress: { operationId: scanCommand.operationId, name: scanCommand.name, state: "running", stage } });
  sayStage("accepted");
  sayStage("something_new");
  check(!/accepted|Working|something/.test(p.ids.activity.textContent + p.ids["work-text"].textContent), "no words of the bridge: " + p.ids.activity.textContent);
  const seen = (id) => ({ deviceId: id, name: "WSM02", rssi: -40, modelCandidate: "WSM02" });
  p.bridge.emit({ kind: "candidate", candidate: seen("dev1") });
  check(p.ids["work-text"].textContent === "1 device found so far.", "count: " + p.ids["work-text"].textContent);
  p.bridge.emit({ kind: "candidate", candidate: seen("dev2") });
  check(p.ids["work-text"].textContent === "2 devices found so far.", "count: " + p.ids["work-text"].textContent);
  const candidateButton = () => p.ids.candidates.tBodies[0].children[0].children[3].children[0];
  check(candidateButton().disabled, "no device can be chosen during the scan");
  candidateButton().dispatch("click");
  await settle();
  check(p.since(0) === "sleep.scan.start", "a click during the scan sends nothing: " + p.since(0));
  await p.click("cancel");
  p.bridge.emit({ kind: "result", id: scanCommand.id, name: scanCommand.name, operationId: scanCommand.operationId, result: { candidates: [seen("dev1"), seen("dev2")] } });
  await settle();
  check(!p.ids.work.open && p.ids.candidates.tBodies[0].children.length === 2 && !candidateButton().disabled, "the devices found are kept");
  p.bridge.sleep = true;
  p.bridge.held.add("sleep.connect");
  const connectButton = candidateButton();
  for (let i = 0; i < 4; i++) { connectButton.dispatch("click"); }
  await settle();
  check(p.names().filter((n) => n === "sleep.connect").length === 1, "one connection: " + p.since(0));
  check(p.ids["work-parts"].children.length === 2 && p.ids["work-parts"].children[0].classList.contains("current"), "the parts are listed");

  scenario = "a lost connection does not trap the page";
  p.ids.work.dispatch("cancel");
  check(p.ids.work.open, "Escape does not close it while it runs");
  p.ids.work.close();
  check(p.ids.work.open, "nor does a browser that closes it anyway");
  check(p.ids["stop-waiting"].hidden, "the bridge is there");
  p.bridge.emit({ kind: "connection", connected: false, helperId: "h" });
  await settle();
  check(p.ids.work.open && !p.ids["stop-waiting"].hidden && p.ids.cancel.hidden, "waiting can be given up");
  await p.click("stop-waiting");
  check(p.ids.work.open && !p.ids["work-close"].hidden && p.ids["activity-error"].textContent.includes("connection was lost"), "says why: " + p.ids["activity-error"].textContent);
  p.ids.work.dispatch("cancel");
  check(!p.ids.work.open, "Escape closes what failed");

  scenario = "an update that runs after a reload";
  p = load(adminPage);
  await p.hello({ state: "connected", deviceId: "dev1", connectionGeneration: 1,
    activeOperation: { operationId: "o", name: "sleep.install", state: "running", stage: "transferring", bytesDone: 1, bytesTotal: 4 } });
  check(p.ids.work.open && p.ids["work-title"].textContent === "Updating the firmware", "title: " + p.ids["work-title"].textContent);
  check(p.ids["work-text"].textContent === "Sending the firmware over Bluetooth. 25% done." && p.ids.progress.value === 0.25, "text: " + p.ids["work-text"].textContent);
  check(p.ids["work-hint"].textContent.startsWith("This takes a few minutes. Do not switch off"), "hint: " + p.ids["work-hint"].textContent);
  p.bridge.emit({ kind: "operation", operation: { operationId: "o", name: "sleep.install", state: "complete", result: {} } });
  check(!p.ids.work.open, "closes when it ends");

  scenario = "cancel reading the scale configuration";
  p = load(adminPage);
  p.bridge.flashed = true;
  await p.hello();
  await p.connect();
  mark = p.bridge.sent.length;
  p.bridge.held.add("device.read_configuration");
  await p.click("read-configuration");
  await p.click("cancel");
  check(p.since(mark) === "device.read_configuration operation.cancel", "operation cancellation: " + p.since(mark));
  check(p.bridge.sent[mark + 1]?.parameters.operationId === p.bridge.sent[mark]?.operationId, "cancels the running operation");

  scenario = "changing a registered mat needs a current bridge";
  p = load(changeMat, { change: 17 });
  await p.hello();
  check(p.ids.scan.disabled && !p.ids["sleep-support"].hidden, "old bridge is refused with update guidance");

  scenario = "changing a registered mat's server without changing Wi-Fi";
  p = load(changeMat, { change: 17 });
  p.bridge.flashed = true;
  await p.hello({ sleep: { version: 1, change: true } });
  await p.connect("WSM02");
  check(p.step() === "4" && p.ids["step-3"].hidden, "skip firmware after authenticated probe");
  check(p.ids["finish-change"].disabled, "cannot finish without a write");
  await p.submit("server-form", "set-server");
  await p.click("finish-change");
  check(p.since(0) === "sleep.scan.start sleep.connect sleep.change.probe sleep.set_server sleep.complete", "change order: " + p.since(0));
  check(p.step() === "5" && !p.ids.finished.hidden, "change finishes without enrolment");

  scenario = "changing Wi-Fi on a registered Body Scan on 3201";
  p = load(changeScale, { change: 19, wbs08: true });
  await p.hello();
  await p.connect();
  check(p.step() === "4" && p.ids["set-server"].disabled, "3201 cannot be given a server address");
  await p.wifi();
  await p.click("finish-change");
  check(p.since(0) === "device.scan.start device.connect device.probe device.connect_wifi device.complete_setup", "change order: " + p.since(0));
  check(p.step() === "5" && !p.ids.finished.hidden, "change finishes without enrolment");

  scenario = "wizard command coverage";
  // Every call needs a scenario, including both branches of a conditional name. Fail on unfamiliar
  // call syntax rather than silently losing coverage if the wizard starts computing a name.
  for (const call of script.matchAll(/\b(function\s+)?command\s*\(/g)) {
    if (call[1]) { continue; } // the declaration
    const args = script.slice(call.index + call[0].length);
    const names = args.match(/^\s*(?:[\w()]+\s*\?\s*)?(["'])([^"']+)\1(?:\s*:\s*(["'])([^"']+)\3)?\s*[,)]/);
    check(!!names, "cannot check command coverage for " + args.split("\n", 1)[0]);
    if (!names) { continue; }
    check(commandNames.has(names[2]), "no POST for " + names[2]);
    if (names[4]) { check(commandNames.has(names[4]), "no POST for " + names[4]); }
  }
  if (!failures) {
    const distinct = [...commands].sort().map((c) => JSON.parse(c));
    fs.writeFileSync(output, JSON.stringify(distinct, null, 2) + "\n");
  }
  console.log(failures ? failures + " checks failed" : "all checks passed");
  process.exit(failures ? 1 : 0);
}
main().catch((e) => { console.log("FAIL: " + scenario + ": " + e.stack); process.exit(1); });
