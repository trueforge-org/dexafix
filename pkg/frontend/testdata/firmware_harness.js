// Runs static/firmware.js against a tiny fake form and checks which versions it offers. Usage:
// node firmware_harness.js firmware.js
"use strict";
const fs = require("fs");
const vm = require("vm");

const source = fs.readFileSync(process.argv[2], "utf8");
let failures = 0;
function check(cond, what) {
  if (!cond) { failures++; console.log("FAIL: " + what); }
}

const option = (value, device, short) => ({ value, dataset: { device, short }, textContent: "long " + value });
const version = {
  value: "",
  options: [option(""), option("1", "A", "1, stored"), option("2", "B", "2"), option("3", "A", "3")],
  replaceChildren(...o) { this.options = o; },
};
let change;
const device = { value: "", addEventListener: (event, f) => { change = f; } };
const document = { querySelector: (s) => (s === "[data-firmware-device]" ? device : version) };
vm.runInContext(source, vm.createContext({ document }));

const shown = () => version.options.map((o) => o.value).join();
check(shown() === "" && version.value === "", "no device, no version: " + shown());
device.value = "A";
change();
check(shown() === ",1,3" && version.value === "1", "the versions of A: " + shown());
check(version.options[1].textContent === "1, stored", "without the device name: " + version.options[1].textContent);
device.value = "B";
change();
check(shown() === ",2" && version.value === "2", "the versions of B: " + shown());

// A page without the form is left alone.
vm.runInContext(source, vm.createContext({ document: { querySelector: () => null } }));

console.log(failures ? failures + " checks failed" : "all checks passed");
process.exit(failures ? 1 : 0);
