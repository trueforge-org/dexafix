// Runs static/measure.js against a tiny fake form and checks the suggestions, above all for a weight
// typed in stone and pounds. Usage: node measure_harness.js measure.js
"use strict";
const fs = require("fs");
const vm = require("vm");

const source = fs.readFileSync(process.argv[2], "utf8");
let failures = 0;
function check(cond, what) {
  if (!cond) { failures++; console.log("FAIL: " + what); }
}

// type builds a form with the named inputs, types the values, fires "input" and then "submit".
function type(names, values) {
  const listeners = [];
  const document = { addEventListener: (event, f) => listeners.push({ event, f }) };
  vm.runInContext(source, vm.createContext({ document, window: {} }));
  const form = { elements: {}, hasAttribute: (a) => a === "data-calc", getAttribute: () => null };
  names.forEach((name) => { form.elements[name] = { name, value: values[name] || "", placeholder: "", form }; });
  const fire = (event, target) => listeners.filter((l) => l.event === event).forEach((l) => l.f({ target }));
  fire("input", { form });
  const placeholders = {};
  names.forEach((name) => { placeholders[name] = form.elements[name].placeholder; });
  fire("submit", form);
  const sent = {};
  names.forEach((name) => { sent[name] = form.elements[name].value; });
  return { placeholders, sent };
}

const metric = ["weight_kg", "fat_ratio_pct", "fat_mass_kg", "fat_free_mass_kg"];
const stone = ["weight_st", "weight_lb", "fat_ratio_pct", "fat_mass_kg", "fat_free_mass_kg"];

let r = type(metric, { weight_kg: "80,5", fat_ratio_pct: "20" });
check(r.sent.fat_mass_kg === "16.1" && r.sent.fat_free_mass_kg === "64.4", "a decimal comma: " + JSON.stringify(r.sent));

r = type(stone, { weight_st: "12", weight_lb: "12", fat_ratio_pct: "20" });
check(r.sent.fat_mass_kg === "36" && r.sent.fat_free_mass_kg === "144", "stone and pounds are added up: " + JSON.stringify(r.sent));
check(r.sent.weight_st === "12" && r.sent.weight_lb === "12", "typed values are never replaced");

r = type(stone, { weight_st: "10", fat_ratio_pct: "10" });
check(r.sent.fat_mass_kg === "14" && r.sent.weight_lb === "", "an empty pounds field counts as 0: " + JSON.stringify(r.sent));

r = type(stone, { weight_lb: "200", fat_ratio_pct: "10" });
check(r.sent.fat_mass_kg === "20" && r.sent.weight_st === "", "an empty stone field counts as 0: " + JSON.stringify(r.sent));

// A suggested weight is written back in two parts, and never as 14 pounds.
r = type(stone, { fat_mass_kg: "35.99", fat_free_mass_kg: "131.99" });
check(r.placeholders.weight_st === "12" && r.placeholders.weight_lb === "0", "167.98 lb is 12 st 0: " + JSON.stringify(r.placeholders));
check(r.sent.weight_st === "12" && r.sent.weight_lb === "0", "the suggestion is sent: " + JSON.stringify(r.sent));

r = type(stone, {});
check(r.sent.weight_st === "" && r.sent.weight_lb === "", "nothing typed, nothing suggested");

console.log(failures ? failures + " checks failed" : "all checks passed");
process.exit(failures ? 1 : 0);
