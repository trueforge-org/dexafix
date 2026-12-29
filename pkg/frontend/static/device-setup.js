// The scale setup wizard (Admin, Scale setup, and the page of a household for its owners): commands go to the bridge as JSON, its events come
// back on a WebSocket. No Bluetooth and no firmware logic lives here: the bridge's capabilities
// decide what can be done. Everything the bridge says is put on the page as text, never as HTML.
// The handling of commands and their timeouts, of a scan that is interrupted to connect and of a
// lost connection during a firmware update is adapted from YourOwnWeigh's
// server/static/firmware.js (MIT).
(function () {
  "use strict";
  var root = document.getElementById("device-setup");
  if (!root) { return; }
  var $ = function (id) { return document.getElementById(id); };

  var base = "/bridge/";
  // An owner's page has no image upload and no choice of server or household; the server refuses
  // what an owner may not do, whatever the page shows.
  var admin = root.getAttribute("data-admin") === "true";
  var household = Number(root.getAttribute("data-household")) || 0;
  var of = "?household=" + household;
  var originTransport = $("server-transport").value;
  var scaleHost = $("server-host").value, scaleTransport = $("server-transport").value;
  var transportLocked = $("server-transport").disabled;
  var wsm02 = root.getAttribute("data-wsm02") === "true";
  var wsm02Host = root.getAttribute("data-wsm02-host") || "";
  var HTTP_ONLY = { WBS02: true, WBS03: true };
  var CHUNK = 32768, MAX_IMAGE = 2 * 1024 * 1024;
  var NAMES = { WSM02: "Sleep Analyzer (WSM02)", WBS06: "Body (WBS06)", WBS03: "WS-30 (WBS03)", WBS02: "WS-50 (WBS02)", WBS13: "Body Smart (WBS13)", WBS04: "Body Cardio (WBS04)", WBS05: "Body+ (WBS05)", WBS05S: "Body+ (WBS05S)" };

  var socket, clientId = "", connected = false, helperId = "", snapshot = {};
  var busy = false, sequence = 0, running = null, artifact = null, retry = null;
  var installUnknown = false; // an update whose outcome is not known: never start another blindly
  var delay = 1000;
  var following = ""; // the firmware update seen running: only its end is news
  var moving = ""; // the server's firmware transfer that another load of the page asked for
  var pending = new Map();
  var sleepMode = false; // the wizard is working with a Sleep mat (WSM02)

  function uuid() {
    var b = crypto.getRandomValues(new Uint8Array(16)); // randomUUID needs HTTPS
    return Array.from(b, function (x) { return x.toString(16).padStart(2, "0"); }).join("");
  }
  function sleep(ms) { return new Promise(function (done) { setTimeout(done, ms); }); }

  function say(text) { $("activity").textContent = text; }
  function complain(text) { $("activity-error").textContent = text; }
  function mark(step, done) { $("done-" + step).textContent = done ? "Done" : ""; }
  function bar(value) {
    $("progress").hidden = value === null;
    if (value !== null) { $("progress").value = value; }
  }

  // request calls a route of the wizard, for the bridge of the page's household. A 429 means the
  // request was not taken (the page's own limit or the bridge's), so a command is sent again, a few
  // times.
  async function request(path, data) {
    for (var attempt = 0; ; attempt++) {
      var response = await fetch(base + path + of, data === undefined ? { headers: { Accept: "application/json" } } : {
        method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(data),
      });
      if (response.status === 429 && path === "commands" && attempt < 20) {
        await sleep(500);
        continue;
      }
      if (response.redirected) { throw new Error("Your sign-in expired. Reload this page."); }
      var result = null;
      try { result = await response.json(); } catch (e) { /* not JSON: an error page */ }
      if (result && result.code === "step_up_required") {
        // The two-step code has its own page; it leads back here.
        location.assign(root.getAttribute("data-verify"));
        throw new Error("Enter your two-step code, then try again.");
      }
      if (!response.ok || result === null) {
        throw new Error((result && result.error) || "The request failed (" + response.status + ").");
      }
      return result;
    }
  }

  function failure(error) {
    var e = new Error((error && error.message) || "The bridge reported an error.");
    e.code = error && error.code;
    e.retryable = !!(error && error.retryable);
    return e;
  }

  // command sends one command and resolves with its result. extra members join the top level of the
  // envelope: deviceId and connectionGeneration of the scale to connect to, for example.
  function command(name, parameters, extra) {
    if (!clientId || !connected) { return Promise.reject(new Error("The bridge is not connected.")); }
    var id = uuid(), operationId = uuid(), install = isUpdateName(name);
    return new Promise(function (resolve, reject) {
      var entry = { name: name, operationId: operationId };
      entry.settle = function (error, result) {
        if (!pending.delete(id)) { return; }
        clearTimeout(entry.timer);
        if (running === entry) { running = null; }
        if (error) { reject(error); } else { resolve(result); }
        update();
      };
      // The page stops waiting; the bridge goes on. Nothing is sent again.
      entry.timer = setTimeout(function () {
        var e = new Error("No final answer. Check the bridge's terminal.");
        e.unknown = true;
        entry.settle(e);
      }, install ? 30 * 60 * 1000 : name === "firmware.generate" ? 10 * 60 * 1000 : 180000); // the server may move the image too
      pending.set(id, entry);
      if (name !== "operation.cancel" && name !== "device.scan.stop") { running = entry; }
      update();
      var body = {
        id: id, operationId: operationId, name: name, parameters: parameters || {}, replyTo: clientId,
        deviceId: snapshot.deviceId === undefined ? null : snapshot.deviceId,
        connectionGeneration: snapshot.connectionGeneration === undefined ? null : snapshot.connectionGeneration,
      };
      request("commands", Object.assign(body, extra || {})).catch(function (error) { entry.settle(error); });
    });
  }

  // action runs one step at a time. A scan may be interrupted to connect.
  async function action(label, callback, options) {
    options = options || {};
    if (busy && !(options.interrupt && running && running.name === "device.scan.start")) { return; }
    var mine = ++sequence;
    busy = true;
    retry = null;
    complain("");
    bar(null);
    say(label);
    update();
    try {
      var done = await callback();
      if (mine === sequence) { say(done || "Done."); }
    } catch (error) {
      if (mine === sequence) {
        say("Stopped.");
        complain(error.message);
        if (error.retryable && !options.once) { retry = function () { action(label, callback, options); }; }
      }
    } finally {
      // A scan that was interrupted ends while the next step runs: it changes nothing.
      if (mine === sequence) {
        busy = false;
        bar(null);
        update();
      }
    }
  }

  function isUpdateName(name) { return name === "firmware.install" || name === "sleep.install"; }
  function hasSleep() { return wsm02 && !!snapshot.sleep && snapshot.sleep.version === 1; }
  function device() { return snapshot.device || snapshot.mat || null; }
  function isSleep() { return sleepMode || !!snapshot.mat; }
  function linked() { return snapshot.state === "connected" || snapshot.state === "identification_required"; }
  function needsClassic(d) { return !!d && d.model === "WBS06" && d.firmwareVersion === 551 && d.transport !== "classic"; }
  function unknownImage(a) { return a.classification !== "known_release" && a.classification !== "known_stock"; }
  function phrase() {
    if (isSleep()) { return "FLASH"; }
    return admin && artifact && unknownImage(artifact) ? "FLASH UNKNOWN" : "FLASH";
  }
  // An owner installs a patched release only.
  function mayInstall(a) { return admin || a.classification === "known_release"; }
  // serverRefusal says why an owner cannot point this scale at this server, or "".
  function serverRefusal(d) {
    if (isSleep()) { return wsm02Host ? "" : "Sleep mat setup is not configured. Ask an administrator."; }
    if (admin || !d) { return ""; }
    var transports = (d.capabilities && d.capabilities.serverTransports) || [];
    var fits = transports.length ? transports.indexOf(originTransport) >= 0 : !(HTTP_ONLY[d.model] && originTransport === "https");
    return fits ? "" : "This scale cannot use " + originTransport.toUpperCase() + ", the address of this server, so an owner cannot set it up. Ask an administrator.";
  }
  // syncServerFields shows the server a scale or Sleep mat should use.
  function syncServerFields() {
    if (isSleep()) {
      $("server-host").value = wsm02Host;
      $("server-transport").value = "https";
    } else {
      $("server-host").value = scaleHost;
      $("server-transport").value = scaleTransport;
    }
  }

  function update() {
    var d = device(), caps = (d && d.capabilities) || {}, supported = !!d && d.supported !== false;
    var sleep = isSleep();
    var updating = !!snapshot.activeOperation && snapshot.activeOperation.state === "running" && isUpdateName(snapshot.activeOperation.name);
    var scanning = !!running && (running.name === "device.scan.start" || running.name === "sleep.scan.start");
    var generating = serverMoves(snapshot.activeOperation);
    var idle = connected && !busy && !updating && !generating;
    var sleepOption = $("scan-model-sleep");
    if (sleepOption) {
      sleepOption.disabled = !hasSleep();
      if (!hasSleep() && $("scan-model").value === "WSM02") { $("scan-model").value = "WBS06"; }
    }
    if ($("clock-card")) { $("clock-card").hidden = sleep; }

    $("bridge-status").textContent = !clientId ? "Connecting to the server" : connected ? "Bridge connected" : "Bridge not connected";
    $("bridge-status").classList.toggle("corrected", connected);
    $("invite").disabled = busy;
    $("revoke").hidden = !helperId;
    $("scan").disabled = !idle || linked();
    $("scan-model").disabled = !idle || linked();
    $("disconnect").disabled = $("finish-disconnect").disabled = !idle || !linked();
    $("probe").disabled = !idle || !linked();
    $("read-configuration").disabled = !idle || !supported || sleep || !(caps.serverRead || caps.wifiRead);
    $("generate").disabled = !idle || !supported;
    if (admin) { $("image").disabled = $("upload").disabled = !idle || !supported; }
    var ready = supported && !!artifact && artifact.model === d.model && !!caps.ota && !needsClassic(d) && !installUnknown && mayInstall(artifact);
    $("flash").disabled = !idle || !ready || $("flash-word").value !== phrase();
    var refusal = serverRefusal(d);
    $("server-warning").textContent = refusal;
    $("server-warning").hidden = !refusal;
    var canWriteServer = sleep ? !!caps.serverTarget : !!caps.serverWrite;
    $("set-server").disabled = !idle || !supported || !canWriteServer || !!refusal || !$("server-host").value;
    $("connect-wifi").disabled = !idle || !supported || !(sleep ? caps.wifi : caps.wifiWrite);
    $("set-time").disabled = !idle || !supported || sleep || caps.setTime === false;
    $("enroll").disabled = !idle || !supported || (!sleep && caps.enrollment === false);
    $("complete").disabled = !idle || !supported || !caps.completeSetup;

    var transports = caps.serverTransports;
    if (sleep) {
      $("server-transport").value = "https";
      $("server-transport").disabled = true;
    } else {
      $("server-transport").disabled = transportLocked;
      if (admin && transports && transports.length) {
        Array.from($("server-transport").options).forEach(function (o) { o.disabled = transports.indexOf(o.value) < 0; });
        if (transports.indexOf($("server-transport").value) < 0) { $("server-transport").value = transports[0]; }
      }
    }
    Array.from($("candidates").querySelectorAll("button")).forEach(function (b) {
      b.disabled = !connected || linked() || updating || generating || (busy && !scanning);
    });
    $("cancel").hidden = !(connected && (running || updating || generating));
    $("retry").hidden = !retry || busy;
  }

  function showCandidates() {
    var body = $("candidates").tBodies[0], list = linked() ? [] : snapshot.candidates || [];
    body.replaceChildren();
    list.forEach(function (c) {
      var row = body.insertRow();
      [c.name, c.deviceId, c.rssi === null || c.rssi === undefined ? "unknown" : c.rssi + " dBm"].forEach(function (v) {
        row.insertCell().textContent = v;
      });
      var button = document.createElement("button");
      button.type = "button";
      button.textContent = "Connect";
      button.setAttribute("aria-label", "Connect to " + c.name);
      button.addEventListener("click", function () { connect(c); });
      row.insertCell().append(button);
    });
    $("candidates").hidden = !list.length;
    update();
  }

  // showRecipes filters the recipes by the model the scale reports, preselects its default and
  // hides the choice when the model has only one recipe.
  function showRecipes() {
    var choice = $("recipe-choice");
    if (!choice) { return; }
    var d = device(), model = d && d.model, select = $("firmware-recipe");
    var list = Array.from(select.options).filter(function (o) { return o.getAttribute("data-model") === model; });
    Array.from(select.options).forEach(function (o) {
      var match = list.indexOf(o) >= 0;
      o.hidden = !match;
      o.disabled = !match;
    });
    choice.hidden = list.length <= 1;
    var chosen = select.options[select.selectedIndex];
    if (!chosen || chosen.disabled) {
      var preferred = list.find(function (o) { return o.getAttribute("data-default") === "true"; }) || list[0];
      if (preferred) { select.value = preferred.value; }
    }
    showRecipe();
  }

  function showRecipe() {
    var choice = $("recipe-choice");
    if (!choice) { return; }
    var select = $("firmware-recipe"), o = choice.hidden ? null : select.options[select.selectedIndex];
    $("recipe-description").textContent = o ? (o.getAttribute("data-description") || "") : "";
    $("recipe-warning").hidden = !o || o.getAttribute("data-status") === "released";
  }

  // chosenRecipe is the reference of the recipe the person chose, or "" for the model's default.
  function chosenRecipe(model) {
    var choice = $("recipe-choice");
    if (!choice || choice.hidden) { return ""; }
    var select = $("firmware-recipe"), o = select.options[select.selectedIndex];
    return o && !o.disabled && o.getAttribute("data-model") === model ? o.value : "";
  }

  function showIdentity() {
    var d = device(), list = $("identity"), sleep = isSleep();
    list.replaceChildren();
    $("no-identity").hidden = !!d;
    var warning = d && (d.connectionWarning || (needsClassic(d) ? "This Body (WBS06) on firmware 551 needs Bluetooth Classic for a firmware update." : ""));
    if (d && d.supported === false) { warning = sleep ? "This Sleep mat is not supported: it cannot be set up here." : "This scale is not supported: it cannot be set up here."; }
    $("connection-warning").textContent = warning || "";
    $("connection-warning").hidden = !warning;
    if (d) {
      var rows = [["Model", NAMES[d.model] || d.name], ["Address", d.mac]];
      if (!sleep && d.secret !== undefined) { rows.push(["Secret", d.secret]); }
      rows.push(["Firmware", d.firmwareVersion], ["Bootloader", d.bootloaderVersion],
        ["Connection", d.transport === "classic" ? "Bluetooth Classic" : "Bluetooth LE"]);
      rows.forEach(function (pair) {
        var term = document.createElement("dt"), value = document.createElement("dd");
        term.textContent = pair[0];
        value.textContent = pair[1];
        list.append(term, value);
      });
      if (!$("enroll-label").value) {
        $("enroll-label").value = (sleep ? "Sleep mat" : (NAMES[d.model] || "Scale").replace(/ \(.*/, "")) + " " + String(d.mac).slice(-4);
      }
    }
    $("generate").textContent = d && NAMES[d.model] ? "Generate firmware for " + NAMES[d.model] : "Generate firmware";
    showRecipes();
    update();
  }

  function showArtifact(a) {
    artifact = a;
    $("artifact").hidden = !a;
    $("artifact-warning").hidden = !a || !unknownImage(a);
    $("artifact").textContent = a ? a.filename + ", version " + a.version + ", " + a.size + " bytes, " +
      (unknownImage(a) ? "unknown firmware" : "known firmware") + ". SHA-256: " + a.sha256 : "";
    $("flash-prompt").textContent = "Type " + phrase() + " to confirm";
    $("flash-word").value = "";
    update();
  }

  // serverMoves reports whether the server still gets a firmware image ready for the bridge.
  function serverMoves(op) { return !!op && op.state === "running" && op.name === "firmware.generate"; }
  function waiting(operationId) {
    return Array.from(pending.values()).find(function (e) { return e.operationId === operationId; });
  }

  // transferred ends a transfer that was followed without a command of this page.
  function transferred(data) {
    moving = "";
    bar(null);
    if (data.kind === "result") {
      showArtifact(data.result || {});
      say("The firmware is ready to install.");
    } else {
      say("Stopped.");
      complain(failure(data.error).message);
    }
  }

  // operation shows a firmware update, which the bridge reports to every open page.
  function operation(op) {
    if (serverMoves(op) && !waiting(op.operationId)) {
      moving = op.operationId;
      stage(op);
    }
    if (!op || !isUpdateName(op.name)) { return; }
    var total = op.bytesTotal, done = op.bytesDone || 0;
    if (op.state === "running") {
      following = op.operationId;
      var part = total ? done / total : null;
      say("Updating the firmware: " + String(op.stage || "starting").replace(/_/g, " ") + (total ? ", " + Math.round(part * 100) + "%" : "") + ". Do not switch off the scale, Sleep mat or bridge.");
      bar(part);
      return;
    }
    var mine = waiting(op.operationId);
    if (!mine && following !== op.operationId) { return; }
    following = "";
    bar(null);
    if (op.state === "complete") {
      if (mine) { mine.settle(null, op.result || {}); } else if (!busy) { say("The firmware was transferred. Probe the device again to check the version."); }
    } else if (mine) {
      mine.settle(failure(op.error));
    } else if (!busy) {
      complain((op.error && op.error.message) || "The firmware update did not finish.");
    }
  }

  // stage shows how far a command is. The server's own transfers of a firmware image are named.
  function stage(p) {
    var share = p.bytesTotal ? (p.bytesDone || 0) / p.bytesTotal : null;
    var percent = share === null ? "" : ", " + Math.round(share * 100) + "%";
    if (p.stage === "Sending the stored image to the bridge") {
      say("The server is sending its stored copy of the image to the bridge" + percent + ".");
    } else if (p.stage === "Waiting for the server to download the stock firmware") {
      say("The server is downloading the stock firmware. This can take a few minutes.");
    } else if (p.stage === "Waiting for the server to patch the firmware") {
      say("The server is patching the firmware. This can take a few minutes.");
    } else if (p.stage) {
      say("Working: " + String(p.stage).replace(/_/g, " "));
    }
    bar(share);
  }

  function receive(data) {
    if (data.kind === "ready") {
      clientId = data.clientId;
      delay = 1000;
    }
    if (data.kind === "ready" || data.kind === "connection") {
      var was = connected;
      connected = data.connected;
      if (data.helperId && helperId && data.helperId !== helperId) { snapshot = {}; }
      if (data.snapshot) { snapshot = data.snapshot; }
      if (data.helperId) { helperId = data.helperId; }
      if (snapshot.mat) { sleepMode = true; syncServerFields(); }
      if (connected) {
        $("invitation").hidden = true;
        $("invitation-text").value = "";
        if (!was && !busy) { say("The bridge is connected. Scan for a scale or Sleep mat."); }
      }
      if (!artifact && device()) {
        var mine = (snapshot.artifacts || []).filter(function (a) { return a.model === device().model; }).pop();
        if (mine) { showArtifact(mine); }
      }
      showIdentity();
      showCandidates();
      operation(snapshot.activeOperation);
      if (was !== connected) { status(); } // every command ends with a message like this one
    } else if (data.kind === "operation") {
      snapshot.activeOperation = data.operation;
      operation(data.operation);
    } else if (data.kind === "candidate" && data.candidate) {
      var list = (snapshot.candidates || []).filter(function (c) { return c.deviceId !== data.candidate.deviceId; });
      list.push(data.candidate);
      snapshot.candidates = list;
      showCandidates();
    } else if ((data.kind === "progress" || data.kind === "accepted") && !isUpdateName(data.name) && data.progress && (running || data.operationId === moving)) {
      stage(data.progress);
    }
    // A transfer that ended is not active, also when no snapshot without it came.
    var op = snapshot.activeOperation;
    if ((data.kind === "result" || data.kind === "error") && serverMoves(op) && data.operationId === op.operationId) { delete snapshot.activeOperation; }
    var entry = pending.get(data.id);
    if (entry && data.kind === "result") { entry.settle(null, data.result || {}); }
    if (entry && data.kind === "error") { entry.settle(failure(data.error)); }
    if (!entry && moving && data.operationId === moving && (data.kind === "result" || data.kind === "error")) { transferred(data); }
    update();
  }

  function open() {
    socket = new WebSocket((location.protocol === "https:" ? "wss://" : "ws://") + location.host + base + "ui-socket" + of);
    socket.onmessage = function (event) {
      var data;
      try { data = JSON.parse(event.data); } catch (e) { return; }
      receive(data);
    };
    socket.onclose = function () {
      clientId = "";
      connected = false;
      // The answers go to this page's socket. An update is followed on the next one.
      Array.from(pending.values()).forEach(function (entry) {
        if (!isUpdateName(entry.name)) { entry.settle(new Error("The connection to the server was lost. Wait for it to return before going on.")); }
      });
      say("The connection to the server was lost. Trying again.");
      update();
      setTimeout(open, delay);
      delay = Math.min(delay * 2, 30000);
    };
  }

  async function status() {
    try {
      var s = await request("status");
      helperId = s.helperId || "";
      var time = function (t) { return new Date(t * 1000).toLocaleString(); };
      $("bridge-detail").textContent = (helperId ? "Paired. " + (s.lastPing ? "Last heard " + time(s.lastPing) + ". " : "") +
        (s.expiresAt ? "The pairing ends " + time(s.expiresAt) + "." : "") : "No bridge is paired.") + others(s.paired);
      update();
    } catch (error) {
      $("bridge-detail").textContent = error.message;
    }
  }

  // others names the other households the person has a bridge paired for.
  function others(list) {
    var names = (list || []).filter(function (p) { return (p.householdId || 0) !== household; }).map(function (p) {
      return (p.householdId ? p.household || "a household" : "no household") + (p.connected ? " (connected)" : "");
    });
    return names.length ? " You also have a bridge paired for: " + names.join(", ") + "." : "";
  }

  async function probe() {
    var sleep = isSleep();
    var d = await command(sleep ? "sleep.probe" : "device.probe");
    if (sleep) { snapshot.mat = d; snapshot.device = null; } else { snapshot.device = d; snapshot.mat = null; }
    installUnknown = false;
    mark("probe", true);
    showIdentity();
    return sleep ? "The Sleep mat is identified." : "The scale is identified.";
  }

  function connect(candidate) {
    var sleep = candidate.modelCandidate === "WSM02" || sleepMode;
    sleepMode = sleep;
    syncServerFields();
    action(sleep ? "Connecting to the Sleep mat." : "Connecting to the scale.", async function () {
      var result = await command(sleep ? "sleep.connect" : "device.connect", {}, { deviceId: candidate.deviceId });
      snapshot.deviceId = result.deviceId || candidate.deviceId;
      snapshot.connectionGeneration = result.connectionGeneration;
      snapshot.state = "connected";
      snapshot.device = null;
      snapshot.mat = null;
      mark("connect", true);
      showCandidates();
      showIdentity();
      return probe();
    }, { interrupt: true });
  }

  function submit(id, handler) {
    $(id).addEventListener("submit", function (event) {
      event.preventDefault();
      handler();
    });
  }
  // checkZone refuses a time zone the browser does not know, before the server has to.
  function checkZone(zone) {
    try {
      new Intl.DateTimeFormat("en", { timeZone: zone });
    } catch (e) {
      throw new Error("Unknown time zone. Use a name such as Europe/Amsterdam.");
    }
  }
  // take reads a password field and empties it: no password stays on the page.
  function take(id) {
    var value = $(id).value;
    $(id).value = "";
    return value;
  }

  submit("invite-form", function () {
        action("Making an invitation.", async function () {
      var invitation = await request("invitations", { household_id: household });
      $("invitation-text").value = JSON.stringify(invitation);
      $("invitation").hidden = false;
      return "Paste the invitation into the bridge.";
    });
  });
  // An administrator's wizard is about one household at a time: choosing another opens its own.
  if (admin) {
    $("invite-household").addEventListener("change", function () {
      location.assign(location.pathname + "?household=" + encodeURIComponent($("invite-household").value));
    });
  }
  $("copy").addEventListener("click", function () {
    var fallback = function () {
      $("invitation-text").select();
      say("Copy the selected invitation yourself.");
    };
    if (!navigator.clipboard) { fallback(); return; }
    navigator.clipboard.writeText($("invitation-text").value).then(function () { say("The invitation is copied."); }, fallback);
  });
  $("revoke").addEventListener("click", function () {
    busy = false; // ending the pairing is always possible
    action("Ending the pairing.", async function () {
      await request("revoke", {});
      Array.from(pending.values()).forEach(function (entry) { entry.settle(new Error("The pairing was ended.")); });
      helperId = "";
      snapshot = {};
      showArtifact(null);
      showIdentity();
      showCandidates();
      await status();
      return "The pairing is ended.";
    });
  });

  $("scan").addEventListener("click", function () {
    var model = $("scan-model").value, sleep = model === "WSM02";
    if (sleep && !hasSleep()) {
      complain("This bridge does not support Sleep mats. Update the DexaFix bridge.");
      return;
    }
    sleepMode = sleep;
    syncServerFields();
    action("Scanning for 15 seconds.", async function () {
      snapshot.candidates = [];
      showCandidates();
      var result = await command(sleep ? "sleep.scan.start" : "device.scan.start", sleep ? { durationSeconds: 15 } : { model: model, durationSeconds: 15 });
      snapshot.candidates = result.candidates || [];
      showCandidates();
      if (snapshot.candidates.length) { return sleep ? "Choose the Sleep mat and connect." : "Choose the scale and connect."; }
      return sleep ? "No Sleep mat found. Check that it is in setup mode and that the computer may use Bluetooth." : "No scale found. Check that it is in setup mode and that the computer may use Bluetooth.";
    });
  });
  var disconnect = function () {
    var sleep = isSleep();
    action("Disconnecting.", async function () {
      await command(sleep ? "sleep.disconnect" : "device.disconnect");
      snapshot.state = "disconnected";
      snapshot.device = null;
      snapshot.mat = null;
      snapshot.candidates = [];
      showIdentity();
      showCandidates();
      return sleep ? "The Sleep mat is disconnected." : "The scale is disconnected.";
    });
  };
  $("disconnect").addEventListener("click", disconnect);
  $("finish-disconnect").addEventListener("click", disconnect);
  $("probe").addEventListener("click", function () { action(isSleep() ? "Probing the Sleep mat." : "Probing the scale.", probe); });

  $("read-configuration").addEventListener("click", function () {
    action("Reading the configuration.", async function () {
      var r = await command("device.read_configuration"), found = [];
      var server = r.server || {}, wifi = r.wifi || {};
      if (server.available === false) {
        found.push("Server: " + (server.error || "the read failed") + ".");
      } else if (!server.supported) {
        found.push("This firmware cannot tell its server.");
      } else if (server.unset) {
        found.push("No server is set on the scale.");
      } else {
        found.push("Server on the scale: " + server.host + " (" + server.transport + ").");
      }
      if (wifi.available === false) {
        found.push("Wi-Fi: " + (wifi.error || "the read failed") + ".");
      } else if (!wifi.supported) {
        found.push("This firmware cannot tell its Wi-Fi network.");
      } else if (wifi.ssid) {
        found.push("Wi-Fi network on the scale: " + wifi.ssid + ".");
        if (!$("wifi-ssid").value) { $("wifi-ssid").value = wifi.ssid; }
      } else {
        found.push("No Wi-Fi network is set on the scale.");
      }
      $("configuration").textContent = found.join(" ");
      return "The configuration was read.";
    });
  });

  if ($("firmware-recipe")) { $("firmware-recipe").addEventListener("change", showRecipe); }

  $("generate").addEventListener("click", function () {
    var model = device().model, recipe = chosenRecipe(model);
    var params = { model: model };
    if (recipe) { params.recipe = recipe; }
    action("Preparing the firmware.", async function () {
      showArtifact(null);
      showArtifact(await command("firmware.generate", params));
      return "The firmware is ready to install.";
    });
  });

  function upload() {
    var file = $("image").files[0];
    if (!file) { complain("Choose an image first."); return; }
    $("image").value = "";
    var model = device().model;
    action("Sending the image to the bridge.", async function () {
      showArtifact(null); // a refused image must not leave another one ready to install
      if (file.size < 100 || file.size > MAX_IMAGE) { throw new Error("A firmware image is between 100 bytes and 2 MiB."); }
      if (!crypto.subtle) { throw new Error("Sending your own image needs DexaFix over HTTPS."); }
      var data = new Uint8Array(await file.arrayBuffer());
      var sha = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", data)), function (x) { return x.toString(16).padStart(2, "0"); }).join("");
      var begun = await command("artifact.begin", { model: model, size: data.length, sha256: sha, filename: file.name });
      for (var offset = 0; offset < data.length; offset += CHUNK) {
        var chunk = data.subarray(offset, offset + CHUNK);
        await command("artifact.chunk", { transferId: begun.transferId, offset: offset, dataBase64: btoa(String.fromCharCode.apply(null, chunk)) });
        say("Sending the image to the bridge: " + Math.round((offset + chunk.length) / data.length * 100) + "%.");
        bar((offset + chunk.length) / data.length);
      }
      showArtifact(await command("artifact.finish", { transferId: begun.transferId }));
      return "The bridge checked the image.";
    }, { once: true });
  }
  if (admin) { submit("upload-form", upload); }

  $("flash-word").addEventListener("input", update);
  submit("flash-form", function () {
    var image = artifact, word = $("flash-word").value, sleep = isSleep();
    if ($("flash").disabled || !image || word !== phrase()) { return; }
    $("flash-word").value = "";
    action("Asking the bridge to install the firmware.", async function () {
      try {
        if (sleep) {
          await command("sleep.install", { artifactId: image.artifactId, sha256: image.sha256, confirmation: "FLASH" });
        } else {
          await command("firmware.install", { artifactId: image.artifactId, sha256: image.sha256, confirmation: word });
        }
      } catch (error) {
        installUnknown = !!error.unknown;
        throw error;
      }
      snapshot.device = null;
      snapshot.mat = null;
      mark("firmware", true);
      showIdentity();
      return sleep ? "The firmware was transferred. When the Sleep mat has restarted, probe it again (or scan and connect) to check the version." :
        "The firmware was transferred. When the scale has restarted, probe it again (or scan and connect) to check the version.";
    }, { once: true }); // an update is never sent again by the page
  });

  submit("server-form", function () {
    var sleep = isSleep(), host = sleep ? wsm02Host : $("server-host").value.trim(), transport = sleep ? "https" : $("server-transport").value;
    action(sleep ? "Setting the server on the Sleep mat." : "Setting the server on the scale.", async function () {
      var r = await command(sleep ? "sleep.set_server" : "device.set_server", { host: host, transport: transport });
      mark("server", true);
      if (sleep) { return "The Sleep mat stored " + (r.transport || "https") + "://" + (r.host || host) + "."; }
      var self = /^(localhost|127\.)/.test(r.host) ? " This address points the scale at itself: use the name or address of the server on your network." : "";
      return "The scale stored " + r.transport + "://" + r.host + "." + self;
    }, { once: true });
  });

  submit("wifi-form", function () {
    var sleep = isSleep(), ssid = $("wifi-ssid").value, password = take("wifi-password");
    action(sleep ? "Connecting the Sleep mat to Wi-Fi. This can take a minute." : "Connecting the scale to Wi-Fi. This can take a minute.", async function () {
      if (!password) { throw new Error("Enter the password of the network."); }
      if (sleep) {
        var m = await command("sleep.wifi.join", { ssid: ssid, password: password });
        password = "";
        if (!m.saved) { throw new Error("The Sleep mat could not join the network. Check the name and password, and that it is 2.4 GHz WPA2."); }
        mark("wifi", true);
        return "The Sleep mat joined the network.";
      }
      var r = await command("device.connect_wifi", { ssid: ssid, password: password });
      password = "";
      if (r.joinStatus !== "success") { throw new Error("The scale could not join the network. Check the name and password, and that it is 2.4 GHz WPA2."); }
      mark("wifi", true);
      return r.storedSsidMatches ? "The scale joined the network." : "The scale joined the network, but did not confirm that it stored it.";
    });
  });

  submit("time-form", function () {
    if (isSleep()) { return; }
    var zone = $("time-zone").value.trim();
    action("Setting the clock.", async function () {
      checkZone(zone);
      await command("device.set_time", { timeZone: zone });
      mark("time", true);
      return "The clock is set.";
    });
  });

  submit("enroll-form", function () {
    var sleep = isSleep(), label = $("enroll-label").value.trim(), zone = $("enroll-zone").value.trim();
    action(sleep ? "Adding the Sleep mat." : "Adding the scale.", async function () {
      if (zone) { checkZone(zone); }
      await command(sleep ? "sleep.enroll" : "device.enroll", { approved: true, label: label, timeZone: zone });
      mark("enroll", true);
      return sleep ? "The Sleep mat is added to DexaFix." : "The scale is added to DexaFix.";
    }, { once: true });
  });

  $("complete").addEventListener("click", function () {
    var sleep = isSleep();
    action("Completing setup.", async function () {
      await command(sleep ? "sleep.complete" : "device.complete_setup");
      mark("finish", true);
      return sleep ? "Setup is complete. The Sleep mat may disconnect and sync over Wi-Fi." : "Setup is complete. The scale may disconnect and sync over Wi-Fi.";
    });
  });

  $("retry").addEventListener("click", function () { if (retry) { retry(); } });
  $("cancel").addEventListener("click", async function () {
    var target = running || snapshot.activeOperation;
    if (!target) { return; }
    try {
      if (target.name === "device.scan.start") {
        await command("device.scan.stop");
      } else if (target.name === "sleep.scan.start") {
        await command("sleep.scan.stop");
      } else {
        await command("operation.cancel", { operationId: target.operationId });
      }
    } catch (error) {
      complain(error.message);
    }
  });

  update();
  if (root.getAttribute("data-enabled") !== "true") {
    // The server refuses the socket while YOW scales are off.
    $("invite").disabled = true;
    $("bridge-status").textContent = "YOW scales are off";
    say("Turn YOW scales on to start.");
    return;
  }
  status();
  open();
})();
