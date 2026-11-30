import { element } from './dom.js';
export function histogram(bins) {
  const list = element('div');
  const peak = Math.max(1, ...bins);
  for (let i = 0; i < bins.length; i++) {
    const row = element('div');
    row.className = 'inline';
    const label = element('span', `${i * 16}–${i * 16 + 15}: ${bins[i]}`);
    const bar = element('meter');
    bar.min = 0;
    bar.max = peak;
    bar.value = bins[i];
    bar.setAttribute('aria-label', label.textContent);
    row.append(bar, label);
    list.append(row);
  }
  return list;
}
