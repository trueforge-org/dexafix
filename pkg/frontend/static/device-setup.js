// The scale setup wizard (Admin, Scale setup, and the page of a household for its owners): commands go to the bridge as JSON, its events come
// back on a WebSocket. No Bluetooth and no firmware logic lives here: the bridge's capabilities
// decide what can be done. Everything the bridge says is put on the page as text, never as HTML.
// The handling of commands and their timeouts and of a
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
  var changeId = root.getAttribute("data-change");
  var changing = !!changeId && changeId !== "0";
  var changeModel = root.getAttribute("data-change-model"), changeMAC = root.getAttribute("data-change-mac");
  var changeTransport = root.getAttribute("data-change-transport");
  var checkedLink = null; // a change never trusts identity restored from a snapshot alone
  var originTransport = $("server-transport").value;
  var scaleHost = $("server-host").value, scaleTransport = $("server-transport").value;
  var transportLocked = $("server-transport").disabled;
  var wsm02 = root.getAttribute("data-wsm02") === "true";
  var wsm02Host = root.getAttribute("data-wsm02-host") || "";
  // The host name of each device model that has one of its own on the reverse proxy.
  var deviceHosts = {};
  try { deviceHosts = JSON.parse(root.getAttribute("data-device-hosts") || "{}") || {}; } catch (e) { deviceHosts = {}; }
  var sleepKind = root.getAttribute("data-kind") === "sleep";
  var owner = root.getAttribute("data-owner") === "true";
  var HTTP_ONLY = { WBS02: true, WBS03: true };
  var CHUNK = 32768, MAX_IMAGE = 2 * 1024 * 1024;
  var NAMES = { WSM02: "Sleep Analyzer (WSM02)", WBS06: "Body (WBS06)", WBS03: "WS-30 (WBS03)", WBS02: "WS-50 (WBS02)", WBS13: "Body Smart (WBS13)", WBS04: "Body Cardio (WBS04)", WBS05: "Body+ (WBS05)", WBS05S: "Body+ (WBS05S)", WBS08: "Body Scan (WBS08)" };

  var socket, clientId = "", connected = false, helperId = "", snapshot = {};
  var busy = false, sequence = 0, running = null, artifact = null, retry = null;
  var installUnknown = false; // an update whose outcome is not known: never start another blindly
  var delay = 1000;
  var following = ""; // the firmware update seen running: only its end is news
  var moving = ""; // the server's firmware transfer that another load of the page asked for
  var pending = new Map();
  var sleepMode = sleepKind; // the wizard is working with a Sleep mat (WSM02)
  var step = 1, STEPS = 5;
  var done = { wifi: false, enroll: false, finish: false }; // of the scale of this connection
  var enrollUnknown = false; // as installUnknown, for adding the scale
  var stopCheckIn = null; // ends the wait for a Sleep mat's first check-in
  var CHECKIN_EVERY = 3000, CHECKIN_TRIES = 40; // about two minutes
  var scanned = "WBS06"; // the model of the last scan, to find the scale again
  var autoLabel = ""; // the name this page filled in
  var retryFor; // the connection that "Try again" is about
  var task = "", spoken = ""; // what the dialog is about, and what it says of it
  var parts = [], partAt = 0; // the parts of a step, and the one that runs
  var failed = false; // the last step failed and the dialog still says why

  function uuid() {
    var b = crypto.getRandomValues(new Uint8Array(16)); // randomUUID needs HTTPS
    return Array.from(b, function (x) { return x.toString(16).padStart(2, "0"); }).join("");
  }
  function sleep(ms) { return new Promise(function (done) { setTimeout(done, ms); }); }

  // The dialog covers the page while something runs, so everything is said in both places.
  function say(text) { $("activity").textContent = spoken = text; }
  function complain(text) { $("activity-error").textContent = $("page-error").textContent = text; }
  function bar(value) {
    $("progress").hidden = value === null;
    if (value !== null) { $("progress").value = value; }
  }

  // request calls a route of the wizard, for the bridge of the page's household. A 429 means the
  // request was not taken (the page's own limit or the bridge's), so a command is sent again, a few
  // times.
  async function request(path, data) {
    for (var attempt = 0; ; attempt++) {
      var response;
      try {
        var change = changing && (path === "status" || path === "commands") ? "&change=" + encodeURIComponent(changeId) : "";
        response = await fetch(base + path + of + change, data === undefined ? { headers: { Accept: "application/json" } } : {
          method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(data),
        });
      } catch (e) {
        throw unsure(e.message); // the command may or may not have arrived
      }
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
        var failed = new Error((result && result.error) || "The request failed (" + response.status + ").");
        failed.unknown = result === null || response.status >= 500;
        throw failed;
      }
      return result;
    }
  }

  // unsure is an error that leaves open whether the command was carried out.
  function unsure(message) {
    var e = new Error(message);
    e.unknown = true;
    return e;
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
        entry.settle(unsure("No final answer. Check the bridge's terminal."));
      }, install ? 30 * 60 * 1000 : name === "firmware.generate" ? 10 * 60 * 1000 : 180000); // the server may move the image too
      pending.set(id, entry);
      if (name !== "operation.cancel" && name !== "device.scan.stop" && name !== "sleep.scan.stop") { running = entry; }
      update();
      var body = {
        id: id, operationId: operationId, name: name, parameters: parameters || {}, replyTo: clientId,
        deviceId: snapshot.deviceId === undefined ? null : snapshot.deviceId,
        connectionGeneration: snapshot.connectionGeneration === undefined ? null : snapshot.connectionGeneration,
      };
      request("commands", Object.assign(body, extra || {})).catch(function (error) { entry.settle(error); });
    });
  }

  // action runs one step at a time, under the dialog.
  async function action(label, callback, options) {
    options = options || {};
    if (busy) { return; }
    var mine = ++sequence;
    busy = true;
    failed = false;
    task = label.replace(/\.$/, "");
    if (!options.parts) { parts = []; }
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
        failed = true;
        if (options.resume) {
          retry = options.resume(error);
        } else if (error.retryable && !options.once) {
          retry = function () { action(label, callback, options); };
        }
        retryFor = snapshot.connectionGeneration;
      }
    } finally {
      // A step that ended after the pairing was ended changes nothing.
      if (mine === sequence) {
        busy = false;
        bar(null);
        update();
      }
    }
  }

  // chain runs the parts of a step in order and stops at the first that fails; "Try again" goes on
  // at that part. A part with again false is never offered again, one with again "known" only when
  // its outcome is known.
  function chain(label, list) {
    var at = 0;
    var run = function () {
      if (busy) { return; }
      parts = list;
      partAt = at;
      action(label, async function () {
        var message, mine = sequence;
        for (; at < list.length && mine === sequence; at++) {
          partAt = at;
          if (list[at].say) { say(list[at].say); }
          update();
          try {
            message = (await list[at].run()) || message;
          } catch (error) {
            error.part = list[at];
            error.message = list[at].name + " failed. " + error.message;
            throw error;
          }
        }
        return message;
      }, {
        parts: true,
        resume: function (error) {
          var part = error.part;
          return !part || part.again === false || (part.again === "known" && error.unknown) ? null : run;
        },
      });
    };
    run();
  }

  // HINTS say what to do, or not to do, while a command runs.
  var NEARBY = "Keep the {what} in setup mode and close to this computer.";
  var HINTS = {
    "sleep.change.probe": NEARBY,
    "scan.start": NEARBY, "connect": NEARBY, "probe": NEARBY,
    "firmware.generate": "The server gets the firmware and sends it to the bridge. The first time, this can take a few minutes.",
    "install": "This takes a few minutes. Do not switch off the {what}, the bridge or this computer.",
    "set_server": "The {what} learns which server it sends its measurements to.",
    "wifi.join": "This can take a minute. The {what} tries the network before it keeps it.",
    "connect_wifi": "This can take a minute. The {what} tries the network before it keeps it.",
    "complete": "The {what} ends its setup mode and restarts.",
    "complete_setup": "The {what} ends its setup mode and restarts.",
  };
  function hint(name) {
    var text = HINTS[name] || HINTS[String(name).replace(/^(device|sleep|firmware)\./, "")] || "";
    return text.replace("{what}", isSleep() ? "Sleep mat" : "scale");
  }

  function dismiss() {
    failed = false;
    retry = null;
    update();
  }

  // showWork opens the dialog while something runs, keeps it when that failed and closes it
  // otherwise. following is a firmware update or transfer that this page only watches.
  function showWork(following, scanning) {
    var dialog = $("work"), active = busy || following, op = snapshot.activeOperation || {};
    var name = running ? running.name : following ? op.name : "";
    var title = busy || failed ? task : isUpdateName(op.name) ? "Updating the firmware" : "Preparing the firmware";
    $("work-title").textContent = active ? title : "That did not work";
    $("work-spinner").hidden = !active;
    // The title says it already when nothing more is known.
    $("work-text").textContent = active && spoken !== title + "." ? spoken : "";
    $("work-hint").textContent = active ? hint(name) : "";
    var list = busy || failed ? parts : [];
    $("work-parts").hidden = list.length < 2;
    $("work-parts").replaceChildren.apply($("work-parts"), list.length < 2 ? [] : list.map(function (part, i) {
      var item = document.createElement("li");
      item.textContent = part.name;
      if (i < partAt) { item.classList.add("done"); }
      if (i === partAt) { item.classList.add(active ? "current" : "failed"); }
      return item;
    }));
    $("cancel").hidden = !(active && connected && (running || following));
    $("cancel").textContent = scanning ? "Stop searching" : "Cancel";
    // The bridge or the server is gone: its answer may never come.
    // The wait for a Sleep mat to check in can be given up at any time.
    $("stop-waiting").hidden = !(stopCheckIn || (busy && !connected && pending.size));
    $("work-close").hidden = active;
    $("retry").hidden = active || !retry;
    var open = active || failed;
    if (open && !dialog.open) { dialog.showModal(); }
    if (!open && dialog.open) { dialog.close(); }
  }

  // yowReady is what the bridge says of the firmware: only YOW's can be given a server. A scale or
  // Sleep mat that is not known or not supported is not ready.
  function yowReady(d) {
    var caps = (d && d.capabilities) || {};
    return !!d && d.supported !== false && !!(isSleep() ? caps.serverTarget : caps.serverWrite);
  }
  // firmwareReady says whether the scale may go on to Wi-Fi: firmware that can be given a server.
  function firmwareReady(d) { return yowReady(d); }
  function stepDone(n) {
    if (n === 1) { return connected; }
    if (n === 2) { return linked() && (changing ? changeReady() : !!device()); }
    if (n === 3) { return linked() && firmwareReady(device()); }
    if (n === 4) { return done.wifi; }
    return done.finish;
  }
  function go(n) {
    step = n;
    if (n === 4 && !$("server-host").value) { $("advanced-server").open = true; }
    update();
  }
  // advance goes on from a step that just ended, unless the person has moved away from it.
  function advance(from) { if (step === from && stepDone(from)) { go(changing && from === 2 ? 4 : from + 1); } }

  // derive finds the step after a reload from what the bridge tells; when that does not show that a
  // step was done, the earlier one is opened.
  function derive() {
    if (!connected) { return 1; }
    if (changing) { return done.finish ? 5 : 2; }
    var op = snapshot.activeOperation || {}, result = op.result || {}, complete = op.state === "complete";
    var d = linked() ? device() : null;
    if (isUpdateName(op.name)) {
      if (op.state === "running") { return 3; }
      if (op.state === "failed" && op.error && op.error.code === "OTA_OUTCOME_UNKNOWN") { installUnknown = true; }
    }
    if ((op.name === "device.complete_setup" || op.name === "sleep.complete") && complete) {
      // After a reload it is not known what a mat's check-in has to be newer than.
      if (op.name === "sleep.complete" && !done.finish) { done.checkIn = {}; }
      done.finish = true;
      return 5;
    }
    if (!d) { return 2; }
    if (!firmwareReady(d)) { return 3; }
    if (/^(device\.enroll|sleep\.enroll|sleep\.set_account)$/.test(op.name) && (complete || op.state === "running")) {
      enrollUnknown = true; // the bridge cannot tell whether the server added it
      done.wifi = true;
      return 5;
    }
    if (complete && (op.name === "device.set_time" || (op.name === "device.connect_wifi" && result.joinStatus === "success") ||
      (op.name === "sleep.wifi.join" && result.saved))) {
      done.wifi = true;
      return 5;
    }
    return /set_server$|wifi/.test(op.name || "") ? 4 : 3;
  }

  function isScan(name) { return name === "device.scan.start" || name === "sleep.scan.start"; }
  function isUpdateName(name) { return name === "firmware.install" || name === "sleep.install"; }
  function supportsSleep() { return !!snapshot.sleep && snapshot.sleep.version === 1 && (!changing || snapshot.sleep.change === true); }
  function changeReady() {
    var d = device(), caps = (d && d.capabilities) || {};
    return linked() && checkedLink && checkedLink.helper === helperId && checkedLink.generation === snapshot.connectionGeneration &&
      checkedLink.deviceId === snapshot.deviceId && d && d.model === changeModel && hexMAC(d.mac) === changeMAC && d.supported !== false &&
      (isSleep() ? caps.reboot && (caps.wifi || caps.serverTarget) : caps.completeSetup && (caps.wifiWrite || caps.serverWrite));
  }
  function hasSleep() { return wsm02 && supportsSleep(); }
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
    if (isSleep()) {
      if (!wsm02 || !wsm02Host) { return "Sleep mat setup is not configured. Ask an administrator."; }
      return !changing && sleepKind && admin && !owner ? "Sleep mat enrollment needs a household you own. Choose one you own, also as an administrator." : "";
    }
    if (admin || !d) { return ""; }
    var transports = (d.capabilities && d.capabilities.serverTransports) || [];
    var fits = transports.length ? transports.indexOf(originTransport) >= 0 : !(HTTP_ONLY[d.model] && originTransport === "https");
    return fits ? "" : "This scale cannot use " + originTransport.toUpperCase() + ", the address of this server, so an owner cannot set it up. Ask an administrator.";
  }
  // modelHost is the configured host name of a device model, or "" when it has none.
  function modelHost(model) {
    return model && Object.prototype.hasOwnProperty.call(deviceHosts, model) && typeof deviceHosts[model] === "string" ? deviceHosts[model] : "";
  }
  // syncServerFields shows the server a scale or Sleep mat should use: a scale of a model with a
  // device host of its own goes to that host, with the transport of the origin.
  function syncServerFields() {
    if (isSleep()) {
      $("server-host").value = wsm02Host;
      $("server-transport").value = "https";
    } else {
      var d = device();
      $("server-host").value = (d && modelHost(d.model)) || scaleHost;
      $("server-transport").value = scaleTransport;
    }
  }

  function update() {
    var d = device(), caps = (d && d.capabilities) || {}, supported = !!d && d.supported !== false;
    var sleep = isSleep();
    var updating = !!snapshot.activeOperation && snapshot.activeOperation.state === "running" && isUpdateName(snapshot.activeOperation.name);
    var scanning = !!running && isScan(running.name);
    var generating = serverMoves(snapshot.activeOperation);
    var idle = connected && !busy && !updating && !generating;
    var sleepUnavailable = sleepKind && !supportsSleep();
    var sleepBlocked = sleepKind && (!wsm02 || !changing && !owner);
    var sleepOption = $("scan-model-sleep");
    if (sleepKind) {
      if (sleepOption) { sleepOption.disabled = false; }
    } else if (sleepOption) {
      sleepOption.disabled = !hasSleep();
      if (!hasSleep() && $("scan-model").value === "WSM02") { $("scan-model").value = "WBS06"; }
    }
    if ($("sleep-support")) { $("sleep-support").hidden = !(sleepUnavailable && connected); }
    $("time-form").hidden = sleep;
    if (retry && retryFor !== snapshot.connectionGeneration && !busy) { retry = null; }

    for (var n = 1; n <= STEPS; n++) {
      $("step-" + n).hidden = n !== step;
      var item = $("step-item-" + n);
      item.classList.toggle("current", n === step);
      item.classList.toggle("done", n !== step && stepDone(n));
      if (n === step) { item.setAttribute("aria-current", "step"); } else { item.removeAttribute("aria-current"); }
    }
    $("back").disabled = step === 1;
    $("next").hidden = step === STEPS || changing && step === 4;
    if (changing) {
      var finish = $("finish-change");
      finish.hidden = step !== 4;
      finish.disabled = !idle || !changeReady() || !(done.server || done.wifi);
    }
    $("next").disabled = !stepDone(step);
    $("next").textContent = step === 3 ? "Continue" : "Next";

    $("bridge-status").textContent = !clientId ? "Connecting to the server" : connected ? "Bridge connected" : "Bridge not connected";
    $("bridge-status").classList.toggle("corrected", connected);
    $("connection-warning").hidden = step === 1 || !$("connection-warning").textContent;
    $("invite").disabled = busy || sleepBlocked;
    $("revoke").hidden = !helperId;
    $("scan").disabled = !idle || linked() || sleepUnavailable || sleepBlocked;
    $("scan-model").disabled = sleepKind || !idle || linked();
    $("scan-classic").disabled = sleepKind || !idle || linked();
    $("disconnect").disabled = $("finish-disconnect").disabled = !idle || !linked();
    $("probe").disabled = !idle || !linked();
    $("read-configuration").disabled = !idle || !supported || sleep || !(caps.serverRead || caps.wifiRead);

    var fits = supported && !!artifact && artifact.model === d.model;
    var installable = supported && !!caps.ota && !needsClassic(d) && !installUnknown;
    $("flash-form").hidden = !fits || installUnknown;
    $("generate").disabled = changing || !idle || !installable;
    $("generate").classList.toggle("secondary", fits || yowReady(d));
    if (admin) { $("image").disabled = $("upload").disabled = !idle || !supported; }
    var ready = fits && installable && mayInstall(artifact);
    $("flash").disabled = !idle || !ready || $("flash-word").value !== phrase();
    $("firmware-state").textContent = firmwareState(d, installable);

    var canWriteServer = sleep ? !!caps.serverTarget : !!caps.serverWrite;
    var refusal = changing && !canWriteServer ? "This firmware cannot change the server address." : serverRefusal(d);
    $("server-warning").textContent = refusal;
    $("server-warning").hidden = !refusal;
    var canServer = idle && supported && canWriteServer && !refusal;
    var canJoin = idle && supported && !!(sleep ? caps.wifi : caps.wifiWrite);
    $("set-server").disabled = !canServer || !$("server-host").value || changing && !changeReady();
    $("connect-wifi").disabled = !canJoin || (changing ? !changeReady() : !canServer);
    $("wifi-only").disabled = !canJoin;
    $("wifi-skip").disabled = !idle || !stepDone(3); // the person says the network is set
    var canEnroll = !changing && idle && supported && !enrollUnknown && (sleep || caps.enrollment !== false);
    $("set-time").disabled = !idle || !supported || sleep || caps.setTime === false;
    $("enroll").disabled = !canEnroll || !caps.completeSetup || done.finish;
    $("add-only").disabled = !canEnroll || done.enroll;
    $("complete").disabled = $("complete-known").disabled = !idle || !supported || !caps.completeSetup;
    $("enroll-unknown").hidden = !enrollUnknown || done.finish;
    // A Sleep mat's set-up is not called complete before the mat checked in.
    $("finished").hidden = !done.finish || !!done.checkIn;
    $("checkin-missing").hidden = !done.checkIn || busy;
    $("check-again").hidden = !(done.checkIn && done.checkIn.mac);
    $("checkin-text").textContent = !done.checkIn ? "" : done.checkIn.mac ? notCheckedIn() :
      "This page was reloaded, so it cannot tell whether the Sleep mat has checked in. Look at Last seen in the list of Sleep mats. " + reachHint();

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
    var host = $("server-host").value;
    $("server-summary").textContent = changing ? "The server is only changed when you choose Set server." : host ? "The " + (sleep ? "Sleep mat" : "scale") + " will send its readings to " + $("server-transport").value + "://" + host + "." : "No server is set: enter one under Advanced.";
    Array.from($("candidates").querySelectorAll("button")).forEach(function (b) {
      b.disabled = !idle || linked();
    });
    showWork(connected && (updating || generating), scanning);
  }

  // firmwareState says whether the firmware has to be installed. Only what the bridge reports
  // counts: without it, going on is not suggested.
  function firmwareState(d, installable) {
    var what = isSleep() ? "Sleep mat" : "scale";
    if (!d) { return installUnknown ? "Connect the " + what + " again to check its firmware." : "No " + what + " is identified. Go back to Find."; }
    if (d.supported === false) { return "This " + what + " is not supported."; }
    if (yowReady(d)) {
      if (d.model === "WBS08") { return "The DexaFix firmware is installed (version " + d.firmwareVersion + "): continue."; }
      return "This " + what + " already runs YOW firmware (version " + d.firmwareVersion + "): continue.";
    }
    if (installUnknown) { return "The outcome of the update is not known. Go back to Find and check the " + what + " again before anything else."; }
    return "This " + what + " runs firmware " + d.firmwareVersion + (installable ? ". Install the firmware to use it with DexaFix." : ". It cannot be installed over this connection.");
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

  // showRecipes filters the recipes by the model the scale reports, preselects its set-up build
  // when one is marked, else its default (or the newest version when it has none), and hides the
  // choice when the model has only one recipe.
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
      var preferred = list.find(function (o) { return o.getAttribute("data-setup") === "true"; }) ||
        list.find(function (o) { return o.getAttribute("data-default") === "true"; }) ||
        list.slice().sort(function (a, b) { return Number(b.getAttribute("data-version") || 0) - Number(a.getAttribute("data-version") || 0); })[0];
      if (preferred) { select.value = preferred.value; }
    }
    showRecipe();
  }

  // showRecipe warns about a recipe or an image that was not released; the warning is outside the
  // fold, also when there is nothing to choose.
  function showRecipe() {
    var choice = $("recipe-choice");
    if (!choice) { return; }
    var d = device(), select = $("firmware-recipe"), o = select.options[select.selectedIndex];
    if (!o || o.disabled || !d || o.getAttribute("data-model") !== d.model) { o = null; }
    $("recipe-description").textContent = o && !choice.hidden ? (o.getAttribute("data-description") || "") : "";
    $("recipe-warning").hidden = !(o && o.getAttribute("data-status") !== "released") &&
      !(artifact && artifact.releaseStatus && artifact.releaseStatus !== "released");
  }

  // unreleasedChoice reports whether the model has a recipe that was not released.
  function unreleasedChoice(model) {
    return !!$("firmware-recipe") && Array.from($("firmware-recipe").options).some(function (o) {
      return o.getAttribute("data-model") === model && o.getAttribute("data-status") !== "released";
    });
  }

  // chosenRecipe is the reference of the recipe the person chose, or "" for the model's default.
  function chosenRecipe(model) {
    var choice = $("recipe-choice"), select = $("firmware-recipe");
    if (!select) { return ""; }
    var o = select.options[select.selectedIndex];
    if (!o || o.disabled || o.getAttribute("data-model") !== model) { return ""; }
    // The default needs no reference. A model with one recipe that is not its default still hides
    // the choice, but that recipe must be named.
    if (choice && choice.hidden && o.getAttribute("data-default") === "true") { return ""; }
    return o.value;
  }

  function showIdentity() {
    var d = device(), list = $("identity"), sleep = isSleep();
    list.replaceChildren();
    $("no-identity").hidden = !!d;
    var warning = d && (d.connectionWarning || (needsClassic(d) ? "This Body (WBS06) on firmware 551 needs Bluetooth Classic for a firmware update." : ""));
    if (d && d.supported === false) { warning = sleep ? "This Sleep mat is not supported: it cannot be set up here." : "This scale is not supported: it cannot be set up here."; }
    $("connection-warning").textContent = warning || "";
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
      if (!$("enroll-label").value || $("enroll-label").value === autoLabel) {
        autoLabel = (sleep ? "Sleep mat" : (NAMES[d.model] || "Scale").replace(/ \(.*/, "")) + " " + String(d.mac).slice(-4);
        $("enroll-label").value = autoLabel;
      }
    }
    $("generate").textContent = d && NAMES[d.model] ? "Install firmware for " + NAMES[d.model] : "Install firmware";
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
    showRecipe();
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

  // UPDATING are the stages of a firmware update in plain words.
  var UPDATING = {
    transferring: "Sending the firmware over Bluetooth.",
    transfer_complete: "The firmware was sent. Waiting for the restart.",
  };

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
      say((UPDATING[op.stage] || "Getting ready.") + (total && op.stage === "transferring" ? " " + Math.round(part * 100) + "% done." : ""));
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

  // stage shows how far a command is. The server's own transfers of a firmware image are named; the
  // bridge's own words for its other stages say nothing to a person.
  function stage(p) {
    var share = p.bytesTotal ? (p.bytesDone || 0) / p.bytesTotal : null;
    var percent = share === null ? "" : ", " + Math.round(share * 100) + "%";
    if (p.stage === "Sending the stored image to the bridge") {
      say("The server is sending its stored copy of the image to the bridge" + percent + ".");
    } else if (p.stage === "Waiting for the server to download the stock firmware") {
      say("The server is downloading the stock firmware. This can take a few minutes.");
    } else if (p.stage === "Waiting for the server to patch the firmware") {
      say("The server is patching the firmware. This can take a few minutes.");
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
      if (!changing) {
        if (snapshot.mat) { sleepMode = true; syncServerFields(); }
        else if (data.snapshot && snapshot.device && !sleepKind) { sleepMode = false; syncServerFields(); }
      }
      if (connected) {
        $("invitation").hidden = true;
        $("invitation-text").value = "";
        if (!was && !busy) {
          if (sleepKind && !supportsSleep()) { say(changing ? "Update the DexaFix bridge and pair it again to change a Sleep mat’s settings." : "This bridge does not support Sleep mats. Download the latest DexaFix bridge and pair it again."); }
          else { say(sleepKind ? "The bridge is connected. Scan for the Sleep mat." : "The bridge is connected. Scan for a scale or Sleep mat."); }
        }
      }
      if (!artifact && device()) {
        var mine = (snapshot.artifacts || []).filter(function (a) { return a.model === device().model; }).pop();
        // A WBS13 image does not say its release status: then it is prepared again, with its warning.
        if (mine && !(mine.model === "WBS13" && unreleasedChoice(mine.model))) { showArtifact(mine); }
      }
      showIdentity();
      showCandidates();
      operation(snapshot.activeOperation);
      if (connected && !was && step === 1) { go(derive()); }
      if (was !== connected) { status(); } // every command ends with a message like this one
    } else if (data.kind === "operation") {
      snapshot.activeOperation = data.operation;
      operation(data.operation);
    } else if (data.kind === "candidate" && data.candidate) {
      var list = (snapshot.candidates || []).filter(function (c) { return c.deviceId !== data.candidate.deviceId; });
      list.push(data.candidate);
      snapshot.candidates = list;
      if (running && isScan(running.name)) { say(list.length === 1 ? "1 device found so far." : list.length + " devices found so far."); }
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
        if (!isUpdateName(entry.name)) { entry.settle(unsure("The connection to the server was lost. Wait for it to return before going on.")); }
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
    checkedLink = null;
    if (changing) { done.server = done.wifi = false; }
    var d = sleep && changing ? await command("sleep.change.probe") : await command(sleep ? "sleep.probe" : "device.probe");
    if (sleep) { snapshot.mat = d; snapshot.device = null; } else { snapshot.device = d; snapshot.mat = null; }
    installUnknown = false;
    enrollUnknown = false;
    syncServerFields();
    showIdentity();
    if (changing) {
      if (d.model !== changeModel || hexMAC(d.mac) !== changeMAC) { throw new Error("This is not the selected device. Disconnect and try again."); }
      checkedLink = { helper: helperId, generation: snapshot.connectionGeneration, deviceId: snapshot.deviceId };
      if (!changeReady()) { throw new Error("This firmware does not support changing Wi-Fi or server here."); }
    }
    return sleep ? "The Sleep mat is identified." : "The scale is identified.";
  }

  async function connectTo(candidate) {
    var result = await command(isSleep() ? "sleep.connect" : "device.connect", {}, { deviceId: candidate.deviceId });
    snapshot.deviceId = result.deviceId || candidate.deviceId;
    snapshot.connectionGeneration = result.connectionGeneration;
    snapshot.state = "connected";
    snapshot.device = null;
    snapshot.mat = null;
    done = { wifi: false, enroll: false, finish: false };
    enrollUnknown = false;
    showCandidates();
    showIdentity();
  }

  function connect(candidate) {
    var sleep = candidate.modelCandidate === "WSM02" || sleepMode;
    sleepMode = sleep;
    syncServerFields();
    var what = sleep ? "Sleep mat" : "scale";
    chain("Connecting to the " + what + ".", [
      { name: "Connecting", run: function () { return connectTo(candidate); } },
      { name: "Checking the " + what, say: "Probing the " + what + ".", run: async function () {
        var message = await probe();
        advance(2);
        return message;
      } },
    ]);
  }

  function forget() {
    snapshot.state = "disconnected";
    snapshot.device = null;
    snapshot.mat = null;
    snapshot.candidates = [];
    showIdentity();
    showCandidates();
  }

  async function scan(model) {
    var sleep = model === "WSM02";
    snapshot.candidates = [];
    showCandidates();
    var result = await command(sleep ? "sleep.scan.start" : "device.scan.start", sleep ? { durationSeconds: 15 } : { model: model, durationSeconds: 15 });
    snapshot.candidates = result.candidates || [];
    showCandidates();
    return snapshot.candidates;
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
  if (admin && !changing) {
    $("invite-household").addEventListener("change", function () {
      var next = location.pathname + "?household=" + encodeURIComponent($("invite-household").value);
      if (sleepKind) { next += "&kind=sleep"; }
      location.assign(next);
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
    action("Ending the pairing.", async function () {
      await request("revoke", {});
      Array.from(pending.values()).forEach(function (entry) { entry.settle(new Error("The pairing was ended.")); });
      helperId = "";
      snapshot = {};
      done = { wifi: false, enroll: false, finish: false };
      $("wifi-password").value = "";
      showArtifact(null);
      showIdentity();
      showCandidates();
      await status();
      go(1);
      return "The pairing is ended.";
    });
  });

  $("back").addEventListener("click", function () { if (step > 1) { go(changing && step === 4 ? 2 : step - 1); } });
  $("next").addEventListener("click", function () { if (step < STEPS && stepDone(step)) { advance(step); } });

  $("scan-model").addEventListener("change", function () { $("scan-classic").value = ""; });
  $("scan").addEventListener("click", function () {
    var model = sleepKind ? "WSM02" : ($("scan-classic").value || (changing && changeTransport === "classic" ? changeModel : $("scan-model").value));
    var sleep = sleepKind || model === "WSM02";
    if (sleep && !supportsSleep()) {
      complain(sleepKind ? "This bridge does not support Sleep mats. Download the latest DexaFix bridge, pair it again, or set up a scale instead." : "This bridge does not support Sleep mats. Update the DexaFix bridge.");
      return;
    }
    if (sleep && !hasSleep()) {
      complain("Sleep mat setup is not configured. Ask an administrator.");
      return;
    }
    if (sleepKind && !changing && !owner) {
      complain("Sleep mat enrollment needs a household you own.");
      return;
    }
    sleepMode = sleep;
    scanned = model;
    syncServerFields();
    action(sleep ? "Searching for Sleep mats." : "Searching for scales.", async function () {
      var found = await scan(model);
      if (found.length) { return sleep ? "Choose the Sleep mat and connect." : "Choose the scale and connect."; }
      return sleep ? "No Sleep mat found. Check that it is in setup mode and that the computer may use Bluetooth." : "No scale found. Check that it is in setup mode and that the computer may use Bluetooth.";
    });
  });
  var disconnect = function () {
    var sleep = isSleep();
    action("Disconnecting.", async function () {
      await command(sleep ? "sleep.disconnect" : "device.disconnect");
      $("wifi-password").value = "";
      forget();
      return sleep ? "The Sleep mat is disconnected." : "The scale is disconnected.";
    });
  };
  $("disconnect").addEventListener("click", disconnect);
  $("finish-disconnect").addEventListener("click", disconnect);
  $("probe").addEventListener("click", function () {
    action(isSleep() ? "Probing the Sleep mat." : "Probing the scale.", async function () {
      var message = await probe();
      advance(2);
      return message;
    });
  });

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

  // An image of another recipe is not the one to confirm.
  if ($("firmware-recipe")) {
    $("firmware-recipe").addEventListener("change", function () {
      showArtifact(null);
      showRecipe();
    });
  }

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

  // findAgain are the parts after an update: the scale restarted and lost the link, so it is scanned
  // for, connected and probed again.
  function findAgain(what, expectedVersion) {
    var sleep = isSleep(), id = snapshot.deviceId, found;
    var model = sleep ? "WSM02" : (device().model === "WBS06" ? "WBS06" : scanned);
    return [
      { name: "Finding the " + what + " again", say: "The " + what + " restarts. Scanning for it.", run: async function () {
        if (linked()) {
          try { await command(sleep ? "sleep.disconnect" : "device.disconnect"); } catch (e) { /* the link is gone already */ }
          forget();
        }
        found = (await scan(model)).find(function (c) { return c.deviceId === id; });
        if (!found) { throw new Error("The " + what + " was not found. Put it in setup mode and try again, or connect it under Find."); }
      } },
      { name: "Connecting to the " + what + " again", run: function () { return connectTo(found); } },
      { name: "Checking the " + what, say: "Probing the " + what + ".", run: async function () {
        await probe();
        var runningVersion = device().firmwareVersion;
        if (expectedVersion > 0 && runningVersion !== expectedVersion) {
          throw new Error("The firmware was transferred: expected version " + expectedVersion + ", but the " + what + " reports version " + runningVersion + ".");
        }
        advance(3);
        return expectedVersion > 0 && yowReady(device()) ? "The firmware is installed." : "The firmware was transferred. Check what is said above.";
      } },
    ];
  }

  $("flash-word").addEventListener("input", update);
  submit("flash-form", function () {
    var image = artifact, word = $("flash-word").value, sleep = isSleep();
    if ($("flash").disabled || !image || word !== phrase()) { return; }
    $("flash-word").value = "";
    var what = sleep ? "Sleep mat" : "scale";
    // An update is never sent again by the page.
    var install = { name: "Installing the firmware", again: false, run: async function () {
      try {
        if (sleep) {
          await command("sleep.install", { artifactId: image.artifactId, sha256: image.sha256, confirmation: "FLASH" });
        } else {
          await command("firmware.install", { artifactId: image.artifactId, sha256: image.sha256, confirmation: word });
        }
      } catch (error) {
        installUnknown = !!error.unknown || error.code === "OTA_OUTCOME_UNKNOWN";
        throw error;
      }
      showArtifact(null);
      snapshot.device = null;
      snapshot.mat = null;
      showIdentity();
    } };
    var again = findAgain(what, image.version);
    again[0].say = "The firmware was transferred. When the " + what + " has restarted, it is checked again.";
    chain("Asking the bridge to install the firmware.", [install].concat(again));
  });

  function serverPart() {
    return { name: "Setting the server", say: isSleep() ? "Setting the server on the Sleep mat." : "Setting the server on the scale.", run: async function () {
      var sleep = isSleep(), d = device(), caps = (d && d.capabilities) || {};
      var host = sleep && !changing ? wsm02Host : $("server-host").value.trim(), transport = sleep ? "https" : $("server-transport").value;
      var refusal = serverRefusal(d);
      if (refusal) { throw new Error(refusal); }
      if (!host) { throw new Error("Enter the server under Advanced."); }
      if (!(sleep ? caps.serverTarget : caps.serverWrite)) { throw new Error("This firmware cannot be given a server: install the firmware first."); }
      var r = await command(sleep ? "sleep.set_server" : "device.set_server", { host: host, transport: transport });
      if (changing) {
        done.server = r.readbackMatches === true;
        done.host = host;
        if (!done.server) { throw new Error("The device did not confirm the stored address."); }
      }
      if (sleep) { return "The Sleep mat stored " + (r.transport || "https") + "://" + (r.host || host) + "."; }
      var self = /^(localhost|127\.)/.test(r.host) ? " This address points the scale at itself: use the name or address of the server on your network." : "";
      return "The scale stored " + r.transport + "://" + r.host + "." + self;
    } };
  }

  // wifiPart reads the password only when it sends it, and empties the field.
  function wifiPart() {
    var sleep = isSleep();
    // Not tried again by itself: the password was sent and is gone from the page.
    return { name: "Connecting to Wi-Fi", again: false, say: sleep ? "Connecting the Sleep mat to Wi-Fi. This can take a minute." : "Connecting the scale to Wi-Fi. This can take a minute.", run: async function () {
      var ssid = $("wifi-ssid").value, password = take("wifi-password");
      if (!password) { throw new Error("Enter the password of the network."); }
      if (sleep) {
        var m = await command("sleep.wifi.join", { ssid: ssid, password: password });
        password = "";
        if (!m.saved) { throw new Error("The Sleep mat could not join the network. Check the name and password, and that it is 2.4 GHz WPA2."); }
        done.wifi = true;
        if (!changing) { advance(4); }
        return "The Sleep mat joined the network.";
      }
      var r = await command("device.connect_wifi", { ssid: ssid, password: password });
      password = "";
      if (r.joinStatus !== "success") { throw new Error("The scale could not join the network. Check the name and password, and that it is 2.4 GHz WPA2."); }
      done.wifi = true;
      if (!changing) { advance(4); }
      return r.storedSsidMatches ? "The scale joined the network." : "The scale joined the network, but did not confirm that it stored it.";
    } };
  }

  submit("server-form", function () { chain("Setting the server.", [serverPart()]); });
  submit("wifi-form", function () { chain("Setting up Wi-Fi.", changing ? [wifiPart()] : [serverPart(), wifiPart()]); });
  $("wifi-only").addEventListener("click", function () { chain("Setting up Wi-Fi.", [wifiPart()]); });
  $("wifi-skip").addEventListener("click", function () {
    done.wifi = true;
    advance(4);
    update();
  });

  function clockPart(field) {
    return { name: "Setting the clock", say: "Setting the clock.", run: async function () {
      var zone = $(field).value.trim();
      if (!zone) { throw new Error("Enter a time zone."); }
      checkZone(zone);
      await command("device.set_time", { timeZone: zone });
      return "The clock is set.";
    } };
  }
  function enrollPart() {
    var sleep = isSleep();
    return { name: sleep ? "Adding the Sleep mat" : "Adding the scale", again: "known", say: sleep ? "Adding the Sleep mat." : "Adding the scale.", run: async function () {
      var label = $("enroll-label").value.trim(), zone = $("enroll-zone").value.trim(), d = device();
      if (zone) { checkZone(zone); }
      if (!sleep && d && d.capabilities && d.capabilities.enrollment === false) { throw new Error("This firmware cannot be added to DexaFix."); }
      try {
        await command(sleep ? "sleep.enroll" : "device.enroll", { approved: true, label: label, timeZone: zone });
      } catch (error) {
        enrollUnknown = !!error.unknown;
        throw error;
      }
      done.enroll = true;
      return sleep ? "The Sleep mat is added to DexaFix." : "The scale is added to DexaFix.";
    } };
  }
  function hexMAC(mac) { return String(mac || "").replace(/[^0-9a-f]/gi, "").toUpperCase(); }
  // lastCheckIn is when the server last heard a Sleep mat of the household, by its own clock; 0 never.
  async function lastCheckIn(mac) {
    var s = await request("status");
    var mat = (s.mats || []).find(function (m) { return hexMAC(m.mac) === mac; });
    return (mat && mat.lastSeen) || 0;
  }
  function reachHint() { return "Check that the Sleep mat can reach " + wsm02Host + " from its network."; }
  function notCheckedIn() {
    return (changing ? "The Sleep mat has not checked in to this server since the change. " : "The settings were saved on the Sleep mat and in DexaFix, but the Sleep mat has not checked in yet. ") + reachHint();
  }
  // awaitCheckIn waits until the server heard the completed mat again, or the person stops waiting.
  // It sends nothing to the mat.
  async function awaitCheckIn() {
    var want = done.checkIn, stopped = false, stop;
    var gaveUp = new Promise(function (resolve) { stop = resolve; });
    stopCheckIn = function () { stopped = true; stop(0); };
    say(changing ? "Waiting for the Sleep mat to check in after the change." : "Waiting for the Sleep mat's first check-in. This can take a couple of minutes.");
    update();
    try {
      for (var i = 0; i < CHECKIN_TRIES && !stopped; i++) {
        // A status that cannot be read now is read again.
        var seen = await Promise.race([gaveUp, lastCheckIn(want.mac).catch(function () { return 0; })]);
        if (seen > want.before) {
          done.checkIn = null;
          return changing ? "The change is complete and the Sleep mat has checked in." : "Setup is complete and the Sleep mat has checked in.";
        }
        if (!stopped) { await Promise.race([gaveUp, sleep(CHECKIN_EVERY)]); }
      }
    } finally {
      stopCheckIn = null;
    }
    return notCheckedIn();
  }
  function completePart() {
    var sleep = isSleep();
    return { name: "Completing setup", say: "Completing setup.", run: async function () {
      if (!sleep) {
        await command("device.complete_setup");
        done.finish = true;
        return "Setup is complete. The scale may disconnect and sync over Wi-Fi.";
      }
      // Read before completing: only a check-in newer than this one counts.
      var mac = hexMAC((device() || {}).mac), before = await lastCheckIn(mac);
      await command("sleep.complete");
      done.finish = true;
      done.checkIn = { mac: mac, before: before };
      return awaitCheckIn();
    } };
  }

  submit("time-form", function () { if (!isSleep()) { chain("Setting the clock.", [clockPart("time-zone")]); } });
  submit("enroll-form", function () {
    var caps = (device() && device().capabilities) || {}, parts = [];
    if (!isSleep() && caps.setTime !== false) { parts.push(clockPart("enroll-zone")); }
    if (!done.enroll) { parts.push(enrollPart()); }
    parts.push(completePart());
    chain("Adding to DexaFix.", parts);
  });
  $("add-only").addEventListener("click", function () { chain("Adding to DexaFix.", [enrollPart()]); });
  var complete = function () { chain("Completing setup.", [completePart()]); };
  $("complete").addEventListener("click", complete);
  $("complete-known").addEventListener("click", complete);

  if (changing) {
    $("finish-change").addEventListener("click", function () {
      if (!changeReady() || !(done.server || done.wifi)) { return; }
      action("Finishing the change.", async function () {
        var sleep = isSleep();
        // If the device was moved elsewhere it cannot check in here. Do not treat this as failure.
        var wait = sleep && (!done.server || done.host.toLowerCase() === wsm02Host.toLowerCase());
        var before = wait ? await lastCheckIn(changeMAC) : 0;
        await command(sleep ? "sleep.complete" : "device.complete_setup");
        done.finish = true;
        if (wait) { done.checkIn = { mac: changeMAC, before: before }; }
        go(5);
        return wait ? awaitCheckIn() : "The change is complete.";
      }, { once: true });
    });
    $("server-host").addEventListener("input", update);
  }

  $("check-again").addEventListener("click", function () { action("Waiting for the Sleep mat's first check-in.", awaitCheckIn); });

  $("retry").addEventListener("click", function () { if (retry) { retry(); } });
  $("work-close").addEventListener("click", dismiss);
  $("work").addEventListener("cancel", function (event) { // Escape
    event.preventDefault();
    if (failed && !busy) { dismiss(); }
  });
  $("work").addEventListener("close", function () { update(); }); // a browser may close it anyway
  $("stop-waiting").addEventListener("click", function () {
    if (stopCheckIn) { stopCheckIn(); return; }
    Array.from(pending.values()).forEach(function (entry) {
      entry.settle(unsure("The connection was lost before the bridge answered. Wait for the bridge, then check the device again."));
    });
  });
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
  if (sleepKind && !changing && !owner) { say("Choose a household you own to set up a Sleep mat."); }
  else if (sleepKind && !wsm02) { say("Sleep mat setup is not configured. Ask an administrator."); }
  status();
  open();
})();
