'use strict';

// ---- Number Pad Mode (v2.5.0) ----
// The button editor below is SHARED: it edits either the selected
// deck button (editKind 'deck') or the selected number-pad key
// (editKind 'numpad'). NP_KEYS mirrors the Go padKeys table —
// physical grid order, with the same row/column spans.
let editKind = 'deck', padSelected = 0;
const NP_KEYS = [
  { name: 'NumLock', short: 'Num Lock', row: 0, col: 0, rowSpan: 1, colSpan: 1 },
  { name: 'Divide', short: '/', row: 0, col: 1, rowSpan: 1, colSpan: 1 },
  { name: 'Multiply', short: '*', row: 0, col: 2, rowSpan: 1, colSpan: 1 },
  { name: 'Subtract', short: '−', row: 0, col: 3, rowSpan: 1, colSpan: 1 },
  { name: 'Num7', short: '7', row: 1, col: 0, rowSpan: 1, colSpan: 1 },
  { name: 'Num8', short: '8', row: 1, col: 1, rowSpan: 1, colSpan: 1 },
  { name: 'Num9', short: '9', row: 1, col: 2, rowSpan: 1, colSpan: 1 },
  { name: 'Add', short: '+', row: 1, col: 3, rowSpan: 2, colSpan: 1 },
  { name: 'Num4', short: '4', row: 2, col: 0, rowSpan: 1, colSpan: 1 },
  { name: 'Num5', short: '5', row: 2, col: 1, rowSpan: 1, colSpan: 1 },
  { name: 'Num6', short: '6', row: 2, col: 2, rowSpan: 1, colSpan: 1 },
  { name: 'Num1', short: '1', row: 3, col: 0, rowSpan: 1, colSpan: 1 },
  { name: 'Num2', short: '2', row: 3, col: 1, rowSpan: 1, colSpan: 1 },
  { name: 'Num3', short: '3', row: 3, col: 2, rowSpan: 1, colSpan: 1 },
  { name: 'Enter', short: 'Enter', row: 3, col: 3, rowSpan: 2, colSpan: 1 },
  { name: 'Num0', short: '0', row: 4, col: 0, rowSpan: 1, colSpan: 2 },
  { name: 'Decimal', short: '.', row: 4, col: 2, rowSpan: 1, colSpan: 1 },
];
function getPadButton(i) {
  if (!settings.numPad) settings.numPad = { enabled: false, keys: [] };
  if (!Array.isArray(settings.numPad.keys)) settings.numPad.keys = [];
  while (settings.numPad.keys.length < NP_KEYS.length) settings.numPad.keys.push(null);
  let b = settings.numPad.keys[i];
  if (!b) { b = { key: i, label: '', symbol: '', color: '#111111', textColor: '#ffffff', image: '', action: { type: 'none' } }; settings.numPad.keys[i] = b; }
  if (!b.action) b.action = { type: 'none' };
  return b;
}
function padAssigned(i) {
  const keys = (settings && settings.numPad && settings.numPad.keys) || [];
  const b = keys[i];
  return !!(b && b.action && b.action.type && b.action.type !== 'none');
}
function currentButton() { return editKind === 'numpad' ? getPadButton(padSelected) : getButton(selected); }
function renderNumPadGrid() {
  const grid = $('npGrid');
  if (!grid || !settings) return;
  grid.innerHTML = '';
  NP_KEYS.forEach((k, i) => {
    const b = padAssigned(i) ? getPadButton(i) : null;
    const cell = document.createElement('div');
    cell.className = 'cell npcell' + (editKind === 'numpad' && padSelected === i ? ' selected' : '');
    cell.style.gridRow = `${k.row + 1} / span ${k.rowSpan}`;
    cell.style.gridColumn = `${k.col + 1} / span ${k.colSpan}`;
    cell.innerHTML = b
      ? `<img src="/api/numpad-preview/${i}?v=${previewVer}" alt=""><div>${esc(k.name)}</div><div>${esc(b.label || '(blank)')}</div><div>${ACTION_LABEL[b.action.type] || ''}</div>`
      : `<div style="font-size:20px;margin-top:10px">${esc(k.short)}</div><div>${esc(k.name)}</div><div>Not set</div>`;
    cell.onclick = () => { editKind = 'numpad'; padSelected = i; renderNumPadGrid(); renderGrid(); renderEditor(); };
    grid.appendChild(cell);
  });
}
function updateNumPadState() {
  const el = $('npState');
  if (!el) return;
  const np = (status && status.numPad) || {};
  if (!np.enabled) { el.textContent = 'Currently OFF — the keyboard is untouched.'; return; }
  if (np.active) { el.textContent = 'Currently ON — pad keys with assignments are captured.'; return; }
  el.textContent = 'ON in settings but capture is NOT running' + (np.error ? ': ' + np.error : '') + ' — try turning it off and on again.';
}
