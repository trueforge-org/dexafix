// The "Known firmware" form of the firmware page: the version list shows the versions of the chosen
// device only. Without JavaScript every version is listed with its device, and the server refuses a
// pair that does not exist.
(function () {
  var device = document.querySelector("[data-firmware-device]");
  var version = document.querySelector("[data-firmware-version]");
  if (!device || !version) return;
  var all = Array.from(version.options);
  all.forEach(function (o) {
    if (o.dataset.short) o.textContent = o.dataset.short;
  });
  function filter() {
    var shown = all.filter(function (o) {
      return o.value !== "" && o.dataset.device === device.value;
    });
    version.replaceChildren.apply(version, [all[0]].concat(shown));
    version.value = shown.length ? shown[0].value : "";
  }
  device.addEventListener("change", filter);
  filter();
})();
