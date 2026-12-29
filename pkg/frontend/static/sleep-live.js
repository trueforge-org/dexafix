// The Sleep mat live view of a person's own mat. The socket is same-origin and carries only live
// frames; no mat secret is in the page or in the socket. Everything the server says is put on the
// page as text, never as HTML.
(function () {
  "use strict";
  var box = document.getElementById("sleep-live");
  if (!box || !("WebSocket" in window)) { return; }
  var $ = function (id) { return document.getElementById(id); };
  var state = $("sleep-live-state");
  var statusEl = $("sleep-live-status");
  var presence = $("sleep-live-presence");
  var hr = $("sleep-live-hr");
  var breathing = $("sleep-live-breathing");
  var label = $("sleep-live-label");
  var at = $("sleep-live-at");
  var socket = null, left = false;

  function say(text, stateText) {
    if (statusEl) { statusEl.textContent = text; }
    if (state) { state.textContent = stateText || ""; }
  }

  function connect() {
    var scheme = location.protocol === "https:" ? "wss://" : "ws://";
    try {
      socket = new WebSocket(scheme + location.host + box.getAttribute("data-socket"));
    } catch (e) {
      say("Could not open the live view.", "Closed");
      return;
    }
    socket.addEventListener("open", function () {
      say("Waiting for live frames from your Sleep mat…", "Connected");
    });
    socket.addEventListener("message", function (event) {
      var m;
      try { m = JSON.parse(event.data); } catch (e) { return; }
      if (!m || typeof m !== "object") { return; }
      if (m.type === "ready") {
        var mats = m.mats || [];
        say("Waiting for live frames from " + (mats.length ? mats.join(", ") : "your Sleep mat") + "…", "Connected");
        return;
      }
      if (m.type === "error") {
        say(m.message || "The live view stopped.", "Closed");
        return;
      }
      if (m.type !== "frame") { return; }
      if (label) { label.textContent = m.label || "–"; }
      if (presence) { presence.textContent = m.in_bed ? "In bed" : "Away"; }
      if (hr) { hr.textContent = m.hr2 > 0 ? String(m.hr2) : "–"; }
      if (breathing) { breathing.textContent = typeof m.dp_norm === "number" ? String(m.dp_norm) : "–"; }
      if (at) {
        var when = new Date(m.at);
        at.textContent = isNaN(when.getTime()) ? "–" : when.toLocaleTimeString();
      }
      say("Live frames are arriving.", "Live");
    });
    socket.addEventListener("error", function () {
      say("The live view connection failed.", "Closed");
    });
    socket.addEventListener("close", function () {
      say("Live view closed.", "Closed");
    });
  }

  function leave() {
    if (left) { return; }
    left = true;
    if (socket && socket.readyState <= 1) { socket.close(1000, "page closed"); }
  }
  window.addEventListener("pagehide", leave);
  window.addEventListener("beforeunload", leave);

  connect();
})();
