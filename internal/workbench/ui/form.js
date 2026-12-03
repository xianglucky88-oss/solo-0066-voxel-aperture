import { element, labeled } from './dom.js';
import { fields } from './fields.js';
import { getPath } from './path.js';
export function mount(form, update) {
  const toggles = [];
  const group = fields.filter(f => f.optional).map(f => f.key);
  const controls = fields.map(field => {
    const {
      key,
      label,
      options,
      min,
      max,
      step,
      optional
    } = field;
    const control = element(options ? 'select' : 'input');
    if (options) {
      for (const [value, name] of options) {
        const option = element('option', name);
        option.value = value;
        control.append(option);
      }
    } else {
      Object.assign(control, {
        type: 'number',
        min,
        max,
        step: step ?? 1,
        required: !optional
      });
    }
    control.addEventListener('change', () => {
      if (control.checkValidity()) update(key, options ? control.value : control.valueAsNumber);
    });
    if (!optional) {
      form.append(labeled(label, control));
      return [key, control];
    }
    const row = element('div');
    row.className = 'inline';
    const toggle = element('input');
    toggle.type = 'checkbox';
    const name = element('span', label);
    row.append(toggle, name, control);
    const sync = () => {
      control.disabled = !toggle.checked;
      if (toggle.checked && control.value === '') control.value = control.min || 0;
      if (!toggle.checked) control.value = '';
    };
    toggle.addEventListener('change', () => {
      // The four calibration fields act as one switch.
      for (const other of toggles) {
        other.toggle.checked = toggle.checked;
        other.sync();
      }
      sync();
      if (toggle.checked) {
        for (const other of toggles) {
          if (other.control.checkValidity()) update(other.key, other.control.valueAsNumber);
        }
      } else {
        for (const other of toggles) update(other.key, null);
      }
    });
    form.append(row);
    toggles.push({
      key,
      toggle,
      control,
      sync
    });
    return [key, control];
  });
  return input => {
    const active = group.some(key => getPath(input, key) != null);
    for (const entry of controls) {
      const [key, control] = entry;
      const value = getPath(input, key);
      const state = toggles.find(t => t.key === key);
      if (!state) {
        control.value = value ?? '';
        continue;
      }
      state.toggle.checked = active;
      control.disabled = !active;
      control.value = active ? value ?? '' : '';
    }
  };
}
