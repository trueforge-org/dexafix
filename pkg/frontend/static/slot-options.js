(() => {
  'use strict';

  for (const picker of document.querySelectorAll('[data-screen-picker]')) {
    const value = picker.querySelector('[data-screen-value]');
    const controls = picker.querySelector('[data-screen-controls]');
    const defaults = picker.querySelector('[data-screen-defaults]');
    const custom = picker.querySelector('[data-screen-custom]');
    const shown = picker.querySelector('[data-screen-shown]');
    const hidden = picker.querySelector('[data-screen-hidden]');
    const fixed = picker.querySelector('[data-screen-fixed]').dataset.screenFixed;

    function update(writeValue) {
      custom.disabled = defaults.checked;
      for (const list of [shown, hidden]) {
        for (const item of list.children) {
          const active = list === shown;
          item.querySelector('[data-screen-id]').checked = active;
          item.querySelector('[data-screen-up]').hidden = !active;
          item.querySelector('[data-screen-down]').hidden = !active;
          item.querySelector('[data-screen-up]').disabled = !item.previousElementSibling;
          item.querySelector('[data-screen-down]').disabled = !item.nextElementSibling;
        }
      }
      if (writeValue) {
        const ids = [...shown.querySelectorAll('[data-screen-id]')].map(input => input.dataset.screenId);
        value.value = defaults.checked ? '' : [fixed, ...ids].join(',');
      }
    }

    picker.addEventListener('change', event => {
      const input = event.target;
      if (input.matches('[data-screen-id]')) {
        (input.checked ? shown : hidden).append(input.closest('li'));
        input.focus();
      }
      if (input === defaults || input.matches('[data-screen-id]')) update(true);
    });
    picker.addEventListener('click', event => {
      const button = event.target.closest('button');
      if (!button) return;
      const item = button.closest('li');
      if (button.matches('[data-screen-up]') && item.previousElementSibling) {
        shown.insertBefore(item, item.previousElementSibling);
      } else if (button.matches('[data-screen-down]') && item.nextElementSibling) {
        shown.insertBefore(item.nextElementSibling, item);
      } else {
        return;
      }
      update(true);
      (button.disabled ? item.querySelector('[data-screen-id]') : button).focus();
    });
    update(false);
    value.type = 'hidden';
    picker.querySelector('[data-screen-fallback]').hidden = true;
    controls.hidden = false;
  }
})();
