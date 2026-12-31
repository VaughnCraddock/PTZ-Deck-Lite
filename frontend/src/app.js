'use strict';
let settings = null, models = {}, status = {}, selected = 0, previewVer = 0, cameraTypes = {}, capabilities = {};

const $ = (id) => document.getElementById(id);
const ACTION_LABEL = {
  'page-go': 'Go to page', 'page-next': 'Next page', 'page-prev': 'Previous page',
  'none': 'Nothing', 'preset-recall': 'Recall preset', 'preset-save': 'SAVE preset', 'home': 'Home',
  'move-up': 'Move ▲', 'move-down': 'Move ▼', 'move-left': 'Move ◀', 'move-right': 'Move ▶',
  'move-up-left': 'Move ↖', 'move-up-right': 'Move ↗', 'move-down-left': 'Move ↙', 'move-down-right': 'Move ↘',
  'zoom-in': 'Zoom in', 'zoom-out': 'Zoom out', 'focus-in': 'Focus in', 'focus-out': 'Focus out',
  'nudge-up': 'Nudge ▲', 'nudge-down': 'Nudge ▼', 'nudge-left': 'Nudge ◀', 'nudge-right': 'Nudge ▶',
  'nudge-up-left': 'Nudge ↖', 'nudge-up-right': 'Nudge ↗', 'nudge-down-left': 'Nudge ↙', 'nudge-down-right': 'Nudge ↘',
  'speed-up': 'Speed +', 'speed-down': 'Speed −', 'speed-default': 'Speed default', 'fine-mode': 'Fine mode',
  'position-recall': 'Go to position', 'position-save': 'Capture position', 'osc-custom': 'Custom OSC',
  'video-key': 'Video on key',
  'serial-send': 'Serial cmd',
  'atem-program': 'ATEM Program', 'atem-preview': 'ATEM Preview', 'atem-cut': 'ATEM CUT', 'atem-auto': 'ATEM AUTO',
  'window-show': '🪟 Window FS', 'window-toggle': '🪟 Win Toggle',
  'window-minimize': '🪟 Win Min', 'window-maximize': '🪟 Win Max',
  'app-launch': '🚀 Launch app', 'key-send': '⌨️ Send keys', 'media-key': '⏯ Media key',
};
const QUICK = [
  { label: 'Video on key', symbol: '', color: '#165369', action: { type: 'video-key' }, text: 'Video' },
  { label: '▲ Up', symbol: '▲', color: '#333333', action: { type: 'move-up', panSpeed: 10, tiltSpeed: 10 }, text: 'Up' },
  { label: '▼ Down', symbol: '▼', color: '#333333', action: { type: 'move-down', panSpeed: 10, tiltSpeed: 10 }, text: 'Down' },
  { label: '◀ Left', symbol: '◀', color: '#333333', action: { type: 'move-left', panSpeed: 10, tiltSpeed: 10 }, text: 'Left' },
  { label: '▶ Right', symbol: '▶', color: '#333333', action: { type: 'move-right', panSpeed: 10, tiltSpeed: 10 }, text: 'Right' },
  { label: 'Zoom +', symbol: '+', color: '#333333', action: { type: 'zoom-in', speed: 5 }, text: 'Zoom In' },
  { label: 'Zoom −', symbol: '−', color: '#333333', action: { type: 'zoom-out', speed: 5 }, text: 'Zoom Out' },
  { label: 'Nudge ▲', symbol: '▲', color: '#2b4d3a', action: { type: 'nudge-up' }, text: 'Nudge Up' },
  { label: 'Nudge ▼', symbol: '▼', color: '#2b4d3a', action: { type: 'nudge-down' }, text: 'Nudge Down' },
  { label: 'Nudge ◀', symbol: '◀', color: '#2b4d3a', action: { type: 'nudge-left' }, text: 'Nudge Left' },
  { label: 'Nudge ▶', symbol: '▶', color: '#2b4d3a', action: { type: 'nudge-right' }, text: 'Nudge Right' },
  { label: '🐢 Fine Mode', symbol: '🐢', color: '#555555', action: { type: 'fine-mode' }, text: 'Fine' },
  { label: 'Speed +', symbol: '»', color: '#555555', action: { type: 'speed-up' }, text: 'Speed +' },
  { label: 'Speed −', symbol: '«', color: '#555555', action: { type: 'speed-down' }, text: 'Speed −' },
  { label: '⌂ Home', symbol: '⌂', color: '#555555', action: { type: 'home' }, text: 'Home' },
  { label: 'Preset…', symbol: '', color: '#1f6feb', action: { type: 'preset-recall', preset: 1 }, text: 'Preset 1' },
  { label: '🎤 Stand ▲ Raise', symbol: '▲', color: '#7a4b00', action: { type: 'serial-send', serialDown: 'FWD', serialUp: 'STOP', serialEncoding: 'text', serialEol: 'lf' }, text: 'Mic Up' },
  { label: '🎤 Stand ▼ Lower', symbol: '▼', color: '#7a4b00', action: { type: 'serial-send', serialDown: 'REV', serialUp: 'STOP', serialEncoding: 'text', serialEol: 'lf' }, text: 'Mic Down' },
  { label: '🎤 Stand ■ Stop', symbol: '■', color: '#8b0000', action: { type: 'serial-send', serialDown: 'STOP', serialUp: '', serialEncoding: 'text', serialEol: 'lf' }, text: 'Mic Stop' },
  { label: '🎬 ATEM Input 1 — Camera', symbol: '', color: '#8b1a1a', action: { type: 'atem-program', atemInput: 1 }, text: 'Camera' },
  { label: '🎬 ATEM Input 2 — Media', symbol: '', color: '#1f6feb', action: { type: 'atem-program', atemInput: 2 }, text: 'Media' },
  { label: '🎬 ATEM CUT', symbol: '', color: '#333333', action: { type: 'atem-cut' }, text: 'CUT' },
  { label: '🎬 ATEM AUTO', symbol: '', color: '#333333', action: { type: 'atem-auto' }, text: 'AUTO' },
  { label: '🪟 JW Library Fullscreen', symbol: '🪟', color: '#1f6feb', action: { type: 'window-show', winApp: 'jwlibrary' }, text: 'JW Library' },
  { label: '🪟 Zoom Toggle', symbol: '🪟', color: '#2d8cff', action: { type: 'window-toggle', winApp: 'zoom', winApp2: 'jwlibrary' }, text: 'Zoom' },
  { label: '⏯ Play / Pause', symbol: '⏯', color: '#444444', action: { type: 'media-key', mediaKey: 'play-pause' }, text: 'Play' },
  { label: '🚀 Start an app', symbol: '🚀', color: '#444444', action: { type: 'app-launch', appPath: '' }, text: 'App' },
];

// The controller owns the active page. Never replace camera settings or other
// unsaved form fields when a hardware key changes the live layout.
let pageRequestBusy = false, pagePoll = null;
function pageList() {
  return settings.deckPages?.length ? settings.deckPages : [{id:0,name:'Home'}];
}
function pageOptions() {
  return pageList().map(p => new Option(p.name, String(p.id)));
}
function renderPageBars() {
  const pages = pageList();
  const active = settings.activePage || 0;
  const index = pages.findIndex(p => p.id === active);
  for (const id of ['editPages','dashGrid','btnGrid']) {
    const grid = $(id);
    if (!grid) continue;
    let bar = grid;
    if (id !== 'editPages') {
      bar = $(id+'Pages');
      if (!bar) {
        bar = document.createElement('div');
        bar.id = id+'Pages';
        bar.className = 'deck-pages';
        grid.before(bar);
      }
      if (pages.length === 1) { bar.replaceChildren(); bar.hidden = true; continue; }
      bar.hidden = false;
    }
    const select = document.createElement('select');
    select.setAttribute('aria-label','Active deck page');
    select.append(...pageOptions());
    select.value = String(active);
    select.onchange = () => {
      const to = Number(select.value);
      select.value = String(active);
      changePage('page-go',to);
    };
    const arrow = (label,op,glyph) => {
      const button = document.createElement('button');
      button.type = 'button';
      button.textContent = glyph;
      button.title = label;
      button.setAttribute('aria-label',label);
      button.disabled = pages.length < 2;
      button.onclick = () => changePage(op);
      return button;
    };
    bar.replaceChildren(arrow('Previous page','page-prev','‹'),select,arrow('Next page','page-next','›'),
      document.createTextNode((index+1)+' / '+pages.length));
  }
  $('deletePage').hidden = active === 0;
  const target = $('pageTarget');
  const old = target.value;
  target.replaceChildren(...pageOptions());
  if (pages.some(p => String(p.id) === old)) target.value = old;
}

function acceptPage(data) {
  const recalled = data.deckModel && (data.layoutRevision || 0) !== (settings.layoutRevision || 0);
  const changed = recalled || settings.activePage !== data.activePage;
  if (recalled) {
    for (const key of ['deckModel','layoutRevision','brightness','dials','strip']) settings[key] = data[key];
    $('deckModel').value = settings.deckModel;
    $('otherDeck').hidden = true;
    $('brightness').value = settings.brightness;
    $('brightnessVal').textContent = settings.brightness + '%';
    n4Dirty = false;
    applyDialsToForm();
  }
  settings.deckPages = data.pages;
  settings.activePage = data.activePage;
  renderPageBars();
  if (!changed) return;
  releaseAllKeys();
  settings.buttons = data.buttons || [];
  status.lastPressed = -1;
  previewVer++;
  rotationKeys.clear();
  $('multiRotate').checked = false;
  $('pageForm').hidden = true;
  $('pageMessage').textContent = '';
  selected = 0;
  editKind = 'deck';
  renderGrid(); renderEditor(); renderLiveGrids(); renderNumPadGrid();
}

async function changePage(op,id=0,name='') {
  const from = settings.activePage || 0;
  if (pagePoll) await pagePoll;
  if (pageRequestBusy) return;
  pageRequestBusy = true;
  try {
    const result = await api('/api/pages',{op,id,name,from});
    if (!result.ok) throw new Error(result.error || 'Could not switch pages.');
    acceptPage(result);
    $('pageForm').hidden = true;
    $('pageMessage').textContent = op === 'add' ? 'Page created. Key 1 returns to the first page.' : '';
  } catch (error) {
    $('pageMessage').textContent = error.message;
    $('dashStatus').textContent = error.message;
  } finally { pageRequestBusy = false; }
}

function syncPage() {
  if (!pagePoll) pagePoll = pollPage().finally(() => { pagePoll = null; });
  return pagePoll;
}
async function pollPage() {
  if (!settings || pageRequestBusy || document.hidden) return;
  pageRequestBusy = true;
  try {
    const summary = await api('/api/pages?summary=1');
    if (summary.activePage !== settings.activePage || (summary.layoutRevision || 0) !== (settings.layoutRevision || 0)) {
      const data = await api('/api/pages?layout=1');
      if (data.ok) acceptPage(data);
    } else if (JSON.stringify(summary.pages) !== JSON.stringify(pageList())) {
      settings.deckPages = summary.pages;
      renderPageBars();
    }
  } catch (error) { console.warn('Deck page sync failed',error); }
  finally { pageRequestBusy = false; }
}

function pageForm(op) {
  const current = pageList().find(p => p.id === settings.activePage);
  const form = $('pageForm');
  form.hidden = false;
  form.dataset.op = op;
  $('pageName').value = op === 'add' ? 'Page '+(pageList().length+1) : current.name;
  $('pageName').readOnly = op === 'delete';
  $('confirmPage').textContent = {add:'Create page',rename:'Save name',delete:'Confirm deletion'}[op];
  $('pageMessage').textContent = op === 'delete' ? 'This will delete the page and all its macros.' : '';
  $('pageName').select();
}
$('addPage').onclick = () => pageForm('add');
$('renamePage').onclick = () => pageForm('rename');
$('deletePage').onclick = () => pageForm('delete');
$('cancelPage').onclick = () => { $('pageForm').hidden = true; $('pageMessage').textContent = ''; };
$('pageForm').onsubmit = e => {
  e.preventDefault();
  changePage(e.target.dataset.op,0,$('pageName').value);
};

function getButton(key) {
  let b = settings.buttons.find(x => x.key === key);
  if (!b) { b = { key, label: '', symbol: '', color: '#111111', textColor: '#ffffff', image: '', action: { type: 'none' } }; settings.buttons.push(b); }
  if (!b.action) b.action = { type: 'none' };
  return b;
}

const pendingSettingsWrites = new Set();
const settingsEndpoints = new Set(['settings', 'pages', 'favorites', 'camera', 'switcher', 'serial-device',
  'network-access', 'start-on-login', 'numpad', 'numpad-upload', 'relay', 'universal-deck', 'upload']);
async function api(path, body, signal) {
  const opt = body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal } : { signal };
  const request = fetch(path, opt).then(res => res.json());
  if (!body || !settingsEndpoints.has(path.split('/')[2])) return request;
  pendingSettingsWrites.add(request);
  try {
    return await request;
  } finally {
    pendingSettingsWrites.delete(request);
  }
}

function renderFavorites(data, selectedName = $('favoriteSelect').value) {
  const select = $('favoriteSelect');
  const count = data.favorites.length;
  $('favoriteCount').textContent = count + ' / ' + data.limit;
  $('favoriteActions').hidden = !count;
  $('favoriteAdd').disabled = $('favoriteName').disabled = count >= data.limit;
  select.replaceChildren(...data.favorites.map(f => new Option(
    f.name + ' · ' + (models[f.model]?.name || f.model) + ' · ' + f.pages + (f.pages === 1 ? ' page' : ' pages'), f.name)));
  if (data.favorites.some(f => f.name === selectedName)) select.value = selectedName;
}

async function refreshFavorites() {
  try { renderFavorites(await api('/api/favorites')); }
  catch { $('favoriteMessage').textContent = 'Could not load favorites.'; }
}

async function changeFavorite(op) {
  const message = $('favoriteMessage');
  const name = (op === 'add' ? $('favoriteName') : $('favoriteSelect')).value.trim();
  if (!name) { message.textContent = 'Enter a layout name.'; return; }
  if (op === 'load' && !confirm('Load “' + name + '”? This replaces the current deck layout and unapplied deck edits. Save the current layout as a favorite first if you want to keep it.')) return;
  if (op === 'update' && !confirm('Replace “' + name + '” with the current saved layout?')) return;
  if (op === 'delete' && !confirm('Delete the favorite “' + name + '”? The active layout will stay unchanged.')) return;
  const req = {op, name, from: settings.activePage || 0, revision: settings.layoutRevision || 0,
    model: settings.deckModel, brightness: Number($('brightness').value)};
  $('deckFavorites').inert = true;
  message.textContent = 'Working…';
  try {
    const writes = await Promise.all([dialSave, ...pendingSettingsWrites]);
    if (writes.some(r => r?.ok === false)) throw new Error('A setting failed to save. Please try again.');
    if ((op === 'add' || op === 'update') && (n4Dirty || n4Uploads)) throw new Error('Apply or revert your touch bar edits first.');
    if (op === 'load') releaseAllKeys();
    const result = await api('/api/favorites', req);
    if (!result.ok) throw new Error(result.error || 'Favorite request failed.');
    renderFavorites(result, name);
    if (op === 'add') $('favoriteName').value = '';
    if (op === 'load') acceptPage(await api('/api/pages?layout=1'));
    message.textContent = '“' + name + '” ' + ({add:'saved locally',load:'loaded',update:'updated',delete:'deleted'})[op] + '.';
  } catch (err) {
    message.textContent = err.message;
    await refreshFavorites();
  } finally { $('deckFavorites').inert = false; }
}
$('favoriteForm').onsubmit = e => { e.preventDefault(); changeFavorite('add'); };
for (const op of ['Load','Update','Delete']) $('favorite' + op).onclick = () => changeFavorite(op.toLowerCase());

const rotationKeys = new Set();
let rotationSaving = false;

function updateRotationControls() {
  $('rotationControls').hidden = !$('multiRotate').checked;
  const eligible = [...rotationKeys].filter(key => canRotate(getButton(key))).length;
  $('rotationCount').textContent = eligible === rotationKeys.size
    ? rotationKeys.size + ' selected'
    : rotationKeys.size + ' selected (' + eligible + ' applicable)';
  $('rotateLeft').disabled = $('rotateRight').disabled = !eligible || rotationSaving;
}

$('rotationTarget').onchange = updateRotationControls;

function canRotate(button) {
  switch ($('rotationTarget').value) {
    case 'imageRotation': return Boolean(button.image || button.imageData);
    case 'videoRotation': return button.action.type === 'video-key';
    case 'textRotation': return Boolean(button.label || button.symbol);
  }
  return false;
}

$('multiRotate').onchange = () => {
  resetMove();
  rotationKeys.clear();
  renderGrid();
};

async function rotateSelected(delta) {
  if (rotationSaving || !rotationKeys.size) return;
  rotationSaving = true;
  updateRotationControls();
  try {
    for (const key of rotationKeys) {
      const b = getButton(key);
      if (!canRotate(b)) continue;
      const target = $('rotationTarget').value;
      b[target] = ((b[target] || 0) + delta + 360) % 360;
    }
    await saveAll();
  } catch (err) {
    $('status').textContent = 'Could not save picture rotations: ' + err.message;
  } finally {
    rotationSaving = false;
    updateRotationControls();
  }
}
$('rotateLeft').onclick = () => rotateSelected(-90);
$('rotateRight').onclick = () => rotateSelected(90);

let moveSource = null;
const keyGrid = $('grid');
function resetMove() {
  moveSource = null;
  $('moveKeys').setAttribute('aria-pressed','false');
  $('moveKeys').textContent = 'Move buttons';
  $('moveStatus').textContent = '';
  keyGrid.classList.remove('moving');
  $('movingKeyPreview')?.remove();
  keyGrid.querySelectorAll('.move-source,.move-target').forEach(el => el.classList.remove('move-source','move-target'));
}
$('moveKeys').onclick = () => {
  if ($('moveKeys').getAttribute('aria-pressed') === 'true') return resetMove();
  if ($('multiRotate').checked) {
    $('multiRotate').checked = false;
    $('multiRotate').onchange();
  }
  $('moveKeys').setAttribute('aria-pressed','true');
  $('moveKeys').textContent = 'Cancel move';
  $('moveStatus').textContent = 'Choose the first button, then its destination.';
};

async function swapKeys(a, b) {
  resetMove();
  if (a === b) return;
  const from = settings.activePage || 0, revision = settings.layoutRevision || 0;
  const model = settings.deckModel;
  const message = $('moveStatus');
  const workspace = keyGrid.closest('.button-workspace');
  workspace.inert = true;
  keyGrid.setAttribute('aria-busy','true');
  message.textContent = 'Saving button positions…';
  try {
    if (pagePoll) await pagePoll;
    if (pageRequestBusy || rotationSaving) throw new Error('Wait for the current change to finish, then try again.');
    pageRequestBusy = true;
    try {
      const writes = await Promise.all([dialSave, ...pendingSettingsWrites]);
      if (writes.some(r => r?.ok === false)) throw new Error('A setting failed to save. Please try again.');
      const result = await api('/api/pages', {op:'swap', keys:[a,b], from, revision, model});
      if (!result.ok) throw new Error(result.error || 'Move failed.');
      if (result.activePage !== from || result.layoutRevision !== revision + 1 || settings.activePage !== from) {
        acceptPage(await api('/api/pages?layout=1'));
        return;
      }
      settings.layoutRevision = result.layoutRevision;
      settings.buttons = result.buttons;
      status.lastPressed = -1;
      previewVer++;
      // Keep pending form edits attached to their button without applying them.
      if (editKind === 'deck') {
        if (selected === a) selected = b;
        else if (selected === b) selected = a;
        $('edKey').textContent = '#' + (selected + 1);
        $('bPreview').src = '/api/preview/' + selected + '?v=' + previewVer;
      }
      renderGrid();
      renderLiveGrids();
      message.textContent = result.warning || 'Keys #' + (a+1) + ' and #' + (b+1) + ' saved and sent to the deck.';
    } finally { pageRequestBusy = false; }
  } catch (err) {
    message.textContent = err.message;
  } finally {
    workspace.inert = false;
    keyGrid.removeAttribute('aria-busy');
  }
}

// Pointer capture keeps drags inside the editor even when the Windows
// webview intercepts native image drag and drop.
function setupKeyMove(cell, key) {
  let start, target, preview;
  const destination = e => document.elementFromPoint(e.clientX,e.clientY)?.closest('#grid .layout-key');
  cell.ondragstart = e => e.preventDefault();
  cell.onpointerdown = e => {
    if (e.button !== 0 || !e.isPrimary || e.pointerType === 'touch' || $('moveKeys').getAttribute('aria-pressed') === 'true') return;
    start = {x:e.clientX, y:e.clientY};
    cell.setPointerCapture(e.pointerId);
  };
  cell.onpointermove = e => {
    if (!start || !cell.hasPointerCapture(e.pointerId)) return;
    if (!preview) {
      if (Math.hypot(e.clientX-start.x, e.clientY-start.y) < 6) return;
      preview = cell.querySelector('img').cloneNode();
      preview.id = 'movingKeyPreview';
      document.body.append(preview);
      keyGrid.classList.add('moving');
      cell.classList.add('move-source');
    }
    preview.style.transform = 'translate(' + (e.clientX+10) + 'px,' + (e.clientY+10) + 'px)';
    target?.classList.remove('move-target');
    target = destination(e);
    if (target && target !== cell) target.classList.add('move-target');
  };
  cell.onlostpointercapture = () => {
    start = null;
    if (!preview) return;
    preview = target = null;
    resetMove();
  };
  cell.onpointerup = e => {
    start = null;
    if (!preview) return;
    const dest = destination(e);
    preview = target = null;
    resetMove();
    cell.addEventListener('click', blockClick, {once:true,capture:true});
    function blockClick(event) { event.stopImmediatePropagation(); }
    setTimeout(() => cell.removeEventListener('click',blockClick,true), 0);
    if (dest && dest !== cell) swapKeys(key, Number(dest.dataset.key));
  };
}

function renderGrid() {
  resetMove();
  const model = models[settings.deckModel];
  const grid = $('grid');
  $('layoutModel').textContent = model.name.split(' (')[0];
  grid.style.setProperty('--key-columns', model.columns);
  grid.innerHTML = '';
  const multi = $('multiRotate').checked;
  for (const key of rotationKeys) {
    if (key >= model.keyCount) rotationKeys.delete(key);
  }
  updateRotationControls();
  for (let k = 0; k < model.keyCount; k++) {
    const b = getButton(k);
    const cell = document.createElement('button');
    cell.type = 'button';
    cell.className = 'layout-key';
    cell.dataset.key = k;
    if (!multi) setupKeyMove(cell, k);
    cell.classList.toggle('last-pressed', status.lastPressed === k);
    cell.setAttribute('aria-pressed', String(multi ? rotationKeys.has(k) : editKind === 'deck' && k === selected));
    const a = b.action;
    let action = ACTION_LABEL[a.type] || '';
    if (a.type.startsWith('preset')) action += ' ' + (a.preset ?? '');
    if (a.type === 'atem-program' || a.type === 'atem-preview') action += ' ' + (a.atemInput ?? 1);
    if (a.type === 'position-recall') action += ` (${a.posPan ?? 0},${a.posTilt ?? 0},${a.posZoom ?? 0})`;
    cell.innerHTML = `<span class="key-index">#${k + 1}</span>
      <img src="/api/preview/${k}?v=${previewVer}" alt="">
      <strong>${esc(b.label || 'Blank key')}</strong><span class="key-action">${esc(action)}</span>`;
    cell.onclick = () => {
      if ($('moveKeys').getAttribute('aria-pressed') === 'true') {
        if (moveSource !== null) { swapKeys(moveSource,k); return; }
        moveSource = k;
        cell.classList.add('move-source');
        $('moveStatus').textContent = 'Choose where to put key #' + (k+1) + '. Occupied keys swap places.';
        return;
      }
      if (multi) {
        if (rotationKeys.has(k)) rotationKeys.delete(k);
        else rotationKeys.add(k);
        cell.setAttribute('aria-pressed', String(rotationKeys.has(k)));
        updateRotationControls();
        return;
      }
      selected = k;
      editKind = 'deck';
      for (const key of grid.children) key.setAttribute('aria-pressed', String(key === cell));
      renderNumPadGrid();
      renderEditor();
    };
    grid.appendChild(cell);
  }
}

function renderEditor() {
  const b = currentButton();
  $('edKey').textContent = editKind === 'numpad' ? ('Number pad — ' + NP_KEYS[padSelected].name) : ('#' + (selected + 1));
  $('bLabel').value = b.label || '';
  $('bSymbol').value = b.symbol || '';
  $('bColor').value = b.color || '#111111';
  $('bTextColor').value = b.textColor || '#ffffff';
  $('pictureRotation').hidden = !b.image;
  $('textAngle').value = String(b.textRotation || 0);
  $('videoAngle').value = String(b.videoRotation || 0);
  $('bRotation').value = String(b.imageRotation || 0);
  $('imageName').textContent = b.image ? ('Current picture: ' + b.image) : 'No picture — solid color is used';
  $('bPreview').src = editKind === 'numpad' ? `/api/numpad-preview/${padSelected}?v=${previewVer}` : `/api/preview/${selected}?v=${previewVer}`;
  $('bActionType').value = b.action.type || 'none';
  $('pageTarget').value = String(b.action.pageId || 0);
  for (const option of $('bActionType').options) {
    if (option.value.startsWith('page-')) option.disabled = editKind !== 'deck';
  }
  $('bPreset').value = b.action.preset ?? 1;
  $('bAtemInput').value = b.action.atemInput ?? 1;
  $('bPosPan').value = b.action.posPan ?? 0;
  $('bPosTilt').value = b.action.posTilt ?? 0;
  $('bPosZoom').value = b.action.posZoom ?? 0;
  $('bOscAddress').value = b.action.oscAddress || '';
  $('bOscArgs').value = b.action.oscArgs || '';
  $('bSerialEnc').value = b.action.serialEncoding || 'text';
  $('bSerialEol').value = b.action.serialEol || 'lf';
  setSerialCommand('Down', b.action.serialDown || '', $('bSerialEnc').value);
  setSerialCommand('Up', b.action.serialUp || '', $('bSerialEnc').value);
  updateSerialFormat();
  $('bPanSpeed').value = b.action.panSpeed ?? 10;
  $('bSpeed').value = b.action.speed ?? 5;
  $('bNudge').checked = !!b.action.nudge;
  $('bPulseMs').value = b.action.pulseMs ?? 120;
  $('bAppPath').value = b.action.appPath || '';
  $('bAppArgs').value = b.action.appArgs || '';
  $('bKeys').value = b.action.keys || '';
  $('bMediaKey').value = b.action.mediaKey || 'play-pause';
  $('bWinAppA').value = b.action.winApp || 'jwlibrary';
  $('bWinProcessA').value = b.action.winProcess || '';
  $('bWinTitleA').value = b.action.winTitle || '';
  $('bWinAppB').value = b.action.winApp2 || 'jwlibrary';
  $('bWinProcessB').value = b.action.winProcess2 || '';
  $('bWinTitleB').value = b.action.winTitle2 || '';
  if (b.action.winDisplay != null) $('bWinDisplay').value = String(b.action.winDisplay);
  updateActionRows();
  $('edMsg').textContent = '';
}

function camCaps() { return capabilities[settings.camera.type] || capabilities['ptzoptics-http'] || []; }
function actionAllowed(type) {
  if (type.startsWith('page-')) return editKind === 'deck';
  const caps = camCaps();
  if (type === 'video-key') return true;
  if (type === 'none' || type === 'home' || type === 'serial-send' || type.startsWith('window-') || type.startsWith('atem-')) return true;
  if (type === 'app-launch' || type === 'key-send' || type === 'media-key') return true;
  // v3.2.0 deck-level speed control: the speed and fine-mode buttons drive
  // app state, not the camera, so every camera type allows them; a nudge
  // is a move, so it follows the camera's move capability.
  if (type === 'speed-up' || type === 'speed-down' || type === 'speed-default' || type === 'fine-mode') return true;
  if (type.startsWith('nudge-')) return caps.includes('move');
  if (type.startsWith('move-')) return caps.includes('move');
  if (type.startsWith('zoom-')) return caps.includes('zoom');
  if (type.startsWith('focus-')) return caps.includes('focus');
  return caps.includes(type);
}
function refreshActionOptions() {
  const sel = $('bActionType');
  const cur = sel.value;
  for (const opt of sel.options) opt.disabled = !actionAllowed(opt.value);
  if (cur && !actionAllowed(cur)) sel.value = 'none';
}
function updateActionRows() {
  const t = $('bActionType').value;
  $('rowPage').hidden = t !== 'page-go';
  $('videoAngleRow').style.display = t === 'video-key' ? '' : 'none';
  const backgroundColor = $('bColor');
  backgroundColor.hidden = t === 'video-key';
  backgroundColor.labels[0].style.display = backgroundColor.hidden ? 'none' : '';
  $('rowPreset').style.display = t.startsWith('preset') ? '' : 'none';
  $('rowAtem').style.display = (t === 'atem-program' || t === 'atem-preview') ? '' : 'none';
  $('rowPosition').style.display = t.startsWith('position') ? '' : 'none';
  $('rowOsc').style.display = t === 'osc-custom' ? '' : 'none';
  $('rowSerial').style.display = t === 'serial-send' ? '' : 'none';
  $('rowAppLaunch').style.display = t === 'app-launch' ? '' : 'none';
  $('rowKeys').style.display = t === 'key-send' ? '' : 'none';
  $('rowMedia').style.display = t === 'media-key' ? '' : 'none';
  $('rowWinDisplay').style.display = t.startsWith('window-') ? '' : 'none';
  $('rowWinA').style.display = t.startsWith('window-') ? '' : 'none';
  $('rowWinB').style.display = t === 'window-toggle' ? '' : 'none';
  $('winALabel').textContent = t === 'window-toggle'
    ? 'Toggle: this window takes over the program display on the first press, and parks minimized on the main display on the second.'
    : t === 'window-minimize' ? 'This window is minimized when pressed.'
    : t === 'window-maximize' ? 'This window is maximized, where it already sits, when pressed.'
    : 'This window goes fullscreen on the program display when pressed.';
  $('winCustomA').style.display = $('bWinAppA').value === 'custom' ? '' : 'none';
  $('winCustomB').style.display = $('bWinAppB').value === 'custom' ? '' : 'none';
  $('rowSpeed').style.display = (t.startsWith('move') || t.startsWith('zoom') || t.startsWith('focus')) ? '' : 'none';
  $('rowNudge').style.display = (t.startsWith('move') || t.startsWith('zoom') || t.startsWith('focus')) ? '' : 'none';
  $('saveWarn').hidden = t !== 'preset-save';
  if (t === 'position-save') {
    $('saveWarn').hidden = false;
    $('saveWarn').textContent = 'On press, this captures the camera\'s current position and turns this button into a "go to position" button with those numbers.';
  } else {
    $('saveWarn').textContent = '⚠ SAVE actions overwrite the camera shot stored on that preset number the moment the button is pressed. That\'s why this button is red by default.';
  }
}

function applyEditor(saveNow) {
  const b = currentButton();
  b.label = $('bLabel').value; b.symbol = $('bSymbol').value;
  b.textRotation = Number($('textAngle').value);
  b.videoRotation = Number($('videoAngle').value);
  b.imageRotation = Number($('bRotation').value);
  b.color = $('bColor').value; b.textColor = $('bTextColor').value;
  b.action = { type: $('bActionType').value, preset: parseInt($('bPreset').value || '1', 10), panSpeed: parseInt($('bPanSpeed').value || '10', 10), tiltSpeed: parseInt($('bPanSpeed').value || '10', 10), speed: parseInt($('bSpeed').value || '5', 10),
    posPan: parseInt($('bPosPan').value || '0', 10), posTilt: parseInt($('bPosTilt').value || '0', 10), posZoom: parseInt($('bPosZoom').value || '0', 10),
    oscAddress: $('bOscAddress').value, oscArgs: $('bOscArgs').value,
    serialDown: readSerialCommand('Down', $('bSerialEnc').value), serialUp: readSerialCommand('Up', $('bSerialEnc').value), serialEncoding: $('bSerialEnc').value, serialEol: $('bSerialEol').value };
  if (b.action.type.startsWith('move') || b.action.type.startsWith('zoom') || b.action.type.startsWith('focus')) {
    if ($('bNudge').checked) {
      b.action.nudge = true;
      b.action.pulseMs = parseInt($('bPulseMs').value || '120', 10);
    }
  }
  if (b.action.type.startsWith('atem-')) {
    b.action.atemInput = parseInt($('bAtemInput').value || '1', 10);
  }
  if (b.action.type.startsWith('page-')) {
    if (b.action.type === 'page-go') b.action.pageId = Number($('pageTarget').value);
    if (!b.label) b.label = b.action.type === 'page-go' ? $('pageTarget').selectedOptions[0].text : ACTION_LABEL[b.action.type];
  }
  if (b.action.type === 'app-launch') {
    b.action.appPath = $('bAppPath').value;
    b.action.appArgs = $('bAppArgs').value;
  }
  if (b.action.type === 'key-send') {
    b.action.keys = $('bKeys').value;
  }
  if (b.action.type === 'media-key') {
    b.action.mediaKey = $('bMediaKey').value;
  }
  if (b.action.type.startsWith('window-')) {
    b.action.winApp = $('bWinAppA').value;
    b.action.winProcess = $('bWinProcessA').value;
    b.action.winTitle = $('bWinTitleA').value;
    b.action.winApp2 = $('bWinAppB').value;
    b.action.winProcess2 = $('bWinProcessB').value;
    b.action.winTitle2 = $('bWinTitleB').value;
    const d = parseInt($('bWinDisplay').value || '0', 10);
    if (d > 0) b.action.winDisplay = d;
  }
  if (saveNow) return saveAll();
}

function collectCamera() {
  const c = { ...(settings.camera || {}) };
  c.name = $('camName').value;
  c.type = $('camType').value;
  c.ip = $('camIp').value.trim();
  c.port = parseInt($('camPort').value || '80', 10);
  if (c.type === 'visca-ip') {
    c.ip = $('vipIp').value.trim();
    c.port = parseInt($('vipPort').value || '52381', 10);
  }
  if (c.type === 'onvif') {
    c.ip = $('onfIp').value.trim();
    c.port = parseInt($('onfPort').value || '80', 10);
    c.username = $('onfUser').value; c.password = $('onfPass').value;
  }
  c.previewUrl = $('camPreviewUrl').value.trim();
  c.usbPreview = $('camUsbPreview').checked;
  c.streamUsername = $('camStreamUser').value;
  c.streamPassword = $('camStreamPass').value;
  // Each camera type's own panel wins for its credentials: the ONVIF
  // panel was already read above for onvif; the generic (PTZOptics)
  // panel applies to ptzoptics-http and, as before, to every other
  // type. Unconditionally overwriting here used to silently discard
  // ONVIF credential edits.
  if (c.type !== 'onvif') { c.username = $('camUser').value; c.password = $('camPass').value; }
  c.comPort = $('camComPortCustom').value.trim() || $('camComPort').value || '';
  c.baud = parseInt($('camBaud').value || '9600', 10);
  c.address = parseInt($('camAddress').value || '1', 10);
  c.device = $('camDeviceCustom').value.trim();
  c.oscHost = $('camOscHost').value.trim() || '127.0.0.1';
  c.oscPort = parseInt($('camOscPort').value || '0', 10);
  c.addrPosition = $('camAddrPosition').value; c.addrXY = $('camAddrXY').value; c.addrZoom = $('camAddrZoom').value;
  c.addrCenter = $('camAddrCenter').value; c.addrPos = $('camAddrPos').value; c.addrStore = $('camAddrStore').value;
  if (c.type === 'visca-ip') c.address = parseInt($('vipAddress').value || '1', 10);
  return c;
}
function applyCameraToForm() {
  const c = settings.camera || {};
  $('camName').value = c.name || '';
  $('camType').value = c.type || 'ptzoptics-http';
  $('camIp').value = c.ip || ''; $('camPort').value = c.port || 80;
  $('vipIp').value = c.ip || ''; $('vipPort').value = (c.type === 'visca-ip' && c.port && c.port !== 80) ? c.port : 52381; $('vipAddress').value = c.address || 1;
  $('camUser').value = c.username || ''; $('camPass').value = c.password || '';
  $('camComPortCustom').value = c.comPort || ''; $('camAddress').value = c.address || 1;
  $('camBaud').value = String(c.baud || 9600);
  $('camDeviceCustom').value = c.device || '';
  $('camUsbPreview').checked = !!c.usbPreview;
  syncPreviewFields();
  syncUsbPicker();
  $('camOscHost').value = c.oscHost || '127.0.0.1'; $('camOscPort').value = c.oscPort || '';
  $('camAddrPosition').value = c.addrPosition || '/POSITION'; $('camAddrXY').value = c.addrXY || '/XY';
  $('camAddrZoom').value = c.addrZoom || '/ZOOM'; $('camAddrCenter').value = c.addrCenter || '/CENTER';
  $('camAddrPos').value = c.addrPos || '/POS'; $('camAddrStore').value = c.addrStore || '/STORE';
  $('onfIp').value = c.ip || ''; $('onfPort').value = (c.type === 'onvif' && c.port) ? c.port : 80;
  $('onfUser').value = c.username || ''; $('onfPass').value = c.password || '';
  $('camPreviewUrl').value = c.previewUrl || '';
  $('camStreamUser').value = c.streamUsername || ''; $('camStreamPass').value = c.streamPassword || '';
  renderCamPanel();
  loadOnvifPresets();
}
function renderCamPanel() {
  const type = $('camType').value;
  for (const id of Object.keys(cameraTypes)) {
    const el = $('panel-' + id);
    if (el) el.style.display = id === type ? '' : 'none';
  }
  const scan = $('scanPanel');
  if (scan) scan.style.display = ''; // v2: the protocol-aware scanner serves every camera type
  if (type === 'onvif') loadOnvifPresets();
  $('camStatus').textContent = status.cameraType === type ? (status.cameraStatus?.message || '') : '';
  refreshActionOptions();
}
async function loadPorts() {
  try {
    const r = await api('/api/serial-ports');
    const sel = $('camComPort');
    const cur = settings.camera.comPort || '';
    sel.innerHTML = '<option value="">— pick a port —</option>' + (r.ports || []).map(x => `<option value="${esc(x.path)}">${esc(x.label)}</option>`).join('');
    if (cur && (r.ports || []).some(x => x.path === cur)) { sel.value = cur; $('camComPortCustom').value = ''; }
  } catch (e) { /* serial listing optional */ }
}
let usbDevicesLoaded = false;

function syncUsbPicker() {
  const usb = $('camType').value === 'huddlecam-uvc' || $('camUsbPreview').checked;
  $('usbCameraPicker').hidden = !usb;
  $('camDevice').value = usb ? $('camDeviceCustom').value : '';
  if ($('camDevice').selectedIndex < 0) $('camDevice').selectedIndex = 0;
  if (usb && !usbDevicesLoaded) loadUvcDevices();
}

function syncPreviewFields() {
  const usb = $('camUsbPreview').checked;
  $('networkPreviewFields').hidden = usb;
  $('usbPreviewHelp').hidden = !usb;
}

async function loadUvcDevices() {
  const button = $('findUsbCameras'), select = $('camDevice'), statusLine = $('usbScanStatus');
  $('usbCameraPicker').hidden = false;
  if (button.disabled) return;
  button.disabled = true;
  select.disabled = true;
  statusLine.textContent = 'Looking for cameras on the controller PC…';
  try {
    const r = await api('/api/uvc-devices');
    if (r.error || !Array.isArray(r.devices)) throw new Error(r.error || 'Invalid device list');
    select.replaceChildren(new Option('Choose a camera', ''));
    for (const device of r.devices) {
      const duplicate = r.devices.some(other => other.path !== device.path && other.label === device.label);
      select.add(new Option(duplicate ? `${device.label} (${device.path})` : device.label, device.path));
    }
    const current = $('camType').value === 'huddlecam-uvc' || $('camUsbPreview').checked ? $('camDeviceCustom').value : '';
    select.value = r.devices.some(device => device.path === current) ? current : '';
    select.disabled = !r.devices.length;
    statusLine.textContent = r.devices.length
      ? `Found ${r.devices.length} camera${r.devices.length === 1 ? '' : 's'} on the controller PC.`
      : 'No cameras found. Connect the camera to the controller PC and search again.';
    usbDevicesLoaded = true;
  } catch (err) {
    usbDevicesLoaded = false;
    statusLine.textContent = 'Could not list USB cameras: ' + err.message;
  } finally {
    button.disabled = false;
  }
}

// ---- ATEM switcher form (v2.1.0) ----
function collectSwitcher() {
  const sw = { ...(settings.switcher || {}) };
  sw.enabled = $('swEnabled').checked;
  sw.transport = $('swTransport').value || 'ethernet';
  sw.address = $('swAddress').value.trim();
  sw.port = parseInt($('swPort').value || '9910', 10) || 9910;
  return sw;
}
function applySwitcherToForm() {
  const sw = settings.switcher || {};
  $('swEnabled').checked = !!sw.enabled;
  $('swTransport').value = sw.transport || 'ethernet';
  $('swAddress').value = sw.address || '';
  $('swPort').value = sw.port || 9910;
  syncSwitcherTransportFields();
  const st = (status && status.switcher) || {};
  $('swStatus').textContent = st.connected
    ? `Connected: ${st.productName || 'ATEM'} — on air: input ${st.program} (${st.programName || ''})`
    : ((sw.transport === 'usb' || sw.address) ? 'Not connected right now — Test below proves the ATEM answers.' : '');
}
// USB has no address/port to type — the ATEM is the one plugged
// into this PC — so those fields disable while USB is selected
// and come back for Ethernet.
function syncSwitcherTransportFields() {
  const usb = $('swTransport').value === 'usb';
  $('swAddress').disabled = usb;
  $('swPort').disabled = usb;
}
async function postSwitcherNow() {
  const sent = collectSwitcher();
  const r = await api('/api/switcher', sent);
  if (r.ok) settings.switcher = sent;
  return r;
}

function collectSerialDevice() {
  const d = { ...(settings.serialDevice || {}) };
  d.name = $('sdName').value;
  d.comPort = $('sdPortCustom').value.trim() || $('sdPort').value || d.comPort || 'COM3';
  d.baud = parseInt($('sdBaud').value || '9600', 10);
  d.speedArg = $('sdSpeedArg').checked;
  return d;
}

// ---- Stream Deck + dial assignments (v2.3.0) ----
let dialSave = Promise.resolve();

function updateDialPanel() {
  $('dialPanel').hidden = !['plus', 'vsd-n4'].includes(settings.deckModel);
  const n4 = settings.deckModel === 'vsd-n4';
  $('dialPanel').classList.toggle('n4-mode', n4);
  $('n4Editor').hidden = !n4;
}

const n4Kinds = {
  labels: 'Dial labels', camera: 'Live camera', text: 'Custom text', image: 'Custom image',
  clock: 'Clock', zoom: 'Zoom speed', status: 'Camera test status', program: 'ATEM program',
  preview: 'ATEM preview', date: 'Date', page: 'Current page', blank: 'Blank'
};
let n4Draft, n4Dirty = false, n4Uploads = 0;

function refreshN4Controls() {
  const full = n4Draft.mode === 'full';
  $('n4Wide').hidden = !full;
  const panels = full ? [n4Draft.full] : n4Draft.sections;
  $('n4RotationLabel').hidden = !panels.some(p => p.kind === 'camera');
  const same = panels.every(p => p.kind === panels[0].kind);
  $('n4Summary').textContent = (full ? 'Full width' : 'Four sections') + ' · ' +
    (same ? n4Kinds[panels[0].kind] : panels.map(p => n4Kinds[p.kind]).join(' · ')) + (n4Dirty ? ' • Unsaved' : '');
  document.querySelectorAll('#n4Sections .n4-content').forEach(el => { el.hidden = full; });
}

function n4Changed() {
  n4Dirty = true;
  $('n4Message').textContent = 'Unsaved changes';
  refreshN4Controls();
}

function addN4Action(zone, index, push, current, save) {
  const label = document.createElement('label');
  label.textContent = push ? 'On dial ' + (index + 1) + ' push' : 'On tap';
  const select = document.createElement('select');
  if (!push) select.add(new Option('Use button ' + (11 + index), 'key'));
  select.add(new Option('Toggle dial ' + (index + 1) + ' fine mode', 'press-dial'));
  select.add(new Option('Stop all movement', 'stop-all'));
  select.add(new Option(push ? 'Stop this dial only' : 'Do nothing', 'unused'));
  function group(name, options) {
    const g = document.createElement('optgroup');
    g.label = name;
    for (const [value, text] of options) g.append(new Option(text, value));
    select.append(g);
  }
  group('Camera', [['preset-recall', 'Recall preset'], ['home', 'Camera home']]);
  group('ATEM', [['atem-program', 'Set program'], ['atem-preview', 'Set preview'],
    ['atem-cut', 'Cut'], ['atem-auto', 'Auto transition']]);
  group('Pages', [['page-next', 'Next page'], ['page-prev', 'Previous page'], ['page-go', 'First page']]);
  group('Current page', Array.from({length: 10}, (_, i) => ['button:' + (i+1), 'Run button ' + (i+1)]));
  label.append(select);
  const parameter = document.createElement('label');
  const number = document.createElement('input');
  number.type = 'number';
  number.min = '1';
  number.required = true;
  const limits = {'preset-recall': 255, 'atem-program': 8, 'atem-preview': 8};
  const saved = current || (push ? 'press-dial' : 'key');
  const [kind, arg] = saved.split(':');
  select.value = limits[kind] ? kind : saved;
  function sync(value) {
    const max = limits[select.value];
    parameter.hidden = number.disabled = !max;
    if (max) {
      parameter.textContent = max === 255 ? 'Preset (1–255)' : 'ATEM input (1–8)';
      number.max = String(max);
      number.value = value;
      parameter.append(number);
    }
  }
  function update() {
    if (push && !number.reportValidity()) return;
    save(select.value + (limits[select.value] ? ':' + number.valueAsNumber : ''));
  }
  sync(arg || '1');
  select.onchange = () => { sync('1'); update(); };
  if (push) number.onchange = update;
  else number.oninput = update;
  zone.append(label, parameter);
}

function buildN4Zone(panel, index) {
  const wide = index === -1;
  const zone = document.createElement('div');
  zone.className = 'n4-zone';
  zone.innerHTML = '<strong></strong><div class="n4-content"><label>Display<select></select></label>' +
    '<label>Text<input type="text" maxlength="32" placeholder="Enter a label"></label>' +
    '<label>Image<input type="file" accept="image/png,image/jpeg,image/webp"><img alt="Selected artwork" hidden></label></div>';
  zone.querySelector('strong').textContent = wide ? 'Full width' : 'Section ' + (index+1);
  const kind = zone.querySelector('select');
  for (const [value,label] of Object.entries(n4Kinds)) kind.add(new Option(label,value));
  kind.value = panel.kind;
  const text = zone.querySelector('input[type=text]');
  text.value = panel.text || '';
  text.oninput = () => { panel.text = text.value; n4Changed(); };
  const file = zone.querySelector('input[type=file]');
  const preview = zone.querySelector('img');
  function sync() {
    text.parentElement.hidden = panel.kind !== 'text';
    file.parentElement.hidden = panel.kind !== 'image';
    preview.hidden = !panel.image;
    if (panel.image) preview.src = 'data:image/jpeg;base64,' + panel.image;
  }
  kind.onchange = () => { panel.kind = kind.value; sync(); n4Changed(); };
  file.onchange = async () => {
    const source = file.files[0];
    if (!source) return;
    n4Uploads++;
    $('n4Apply').disabled = true;
    try {
      const bitmap = await createImageBitmap(source);
      const canvas = document.createElement('canvas');
      canvas.width = wide ? 704 : 176;
      canvas.height = 112;
      const scale = Math.min(canvas.width/bitmap.width, canvas.height/bitmap.height);
      const w = bitmap.width*scale, h = bitmap.height*scale;
      canvas.getContext('2d').drawImage(bitmap,(canvas.width-w)/2,(canvas.height-h)/2,w,h);
      bitmap.close();
      panel.image = canvas.toDataURL('image/jpeg',0.92).split(',')[1];
      sync();
      n4Changed();
    } catch {
      $('n4Message').textContent = 'Choose a readable PNG, JPEG or WebP image.';
    } finally {
      $('n4Apply').disabled = --n4Uploads > 0;
    }
  };
  if (!wide) {
    addN4Action(zone, index, false, panel.tap, action => {
      panel.tap = action;
      n4Changed();
    });
  }
  sync();
  return zone;
}

function savedN4Layout() {
  const strip = settings.strip || {};
  return strip.n4?.mode ? structuredClone(strip.n4) : {
    mode: strip.video ? 'full' : 'sections', rotation: strip.videoRotation || 0,
    full: {kind:'camera'}, sections: Array.from({length:4}, () => ({kind:'labels'}))
  };
}

function loadN4Layout() {
  n4Draft = savedN4Layout();
  $('n4Mode').value = n4Draft.mode;
  $('n4Rotation').value = String(n4Draft.rotation);
  $('n4Wide').replaceChildren(buildN4Zone(n4Draft.full,-1));
  $('n4Sections').replaceChildren(...n4Draft.sections.map(buildN4Zone));
  n4Dirty = false;
  $('n4Message').textContent = '';
  refreshN4Controls();
}
$('n4Mode').onchange = e => { n4Draft.mode = e.target.value; n4Changed(); };
$('n4Rotation').onchange = e => { n4Draft.rotation = Number(e.target.value); n4Changed(); };
$('n4Revert').onclick = loadN4Layout;
$('n4Apply').onclick = () => {
  for (const input of $('n4Sections').querySelectorAll('input[type=number]')) {
    if (!input.reportValidity()) return;
  }
  const layout = structuredClone(n4Draft);
  const msg = $('n4Message');
  for (const p of [...layout.sections, layout.full]) {
    if (p.kind === 'image' && !p.image) {
      msg.textContent = p === layout.full ? 'Choose an image in Full width mode.' :
        'Choose an image for section ' + (layout.sections.indexOf(p)+1) + ' in Four sections mode.';
      return;
    }
  }
  $('n4Editor').inert = true;
  msg.textContent = 'Applying…';
  dialSave = dialSave.then(async () => {
    try {
      // A touch bar draft may predate a separately saved dial push.
      layout.sections.forEach((section, i) => {
        section.push = settings.strip.n4?.sections[i].push;
      });
      const result = await api('/api/dials/n4', { layout });
      if (!result.ok) throw new Error(result.error || 'Save failed');
      settings.strip.n4 = layout;
      n4Dirty = false;
      refreshN4Controls();
      msg.textContent = result.warning || 'Layout saved.';
    } catch (e) {
      msg.textContent = 'Could not save layout. ' + e.message;
    } finally {
      $('n4Editor').inert = false;
    }
  });
};

function renderDialPush(index) {
  const zone = $('dialPush' + index);
  zone.replaceChildren();
  addN4Action(zone, index, true, settings.strip?.n4?.sections[index].push, action => {
    zone.inert = true;
    dialSave = dialSave.then(async () => {
      const message = $('dialSaveState');
      message.textContent = 'Saving dial push…';
      try {
        // Use the last saved layout so pending tap and display edits stay local.
        const layout = savedN4Layout();
        layout.sections[index].push = action;
        const result = await api('/api/dials/n4', { layout });
        if (!result.ok) throw new Error(result.error || 'Save failed');
        settings.strip.n4 = layout;
        message.textContent = result.warning || 'Dial push saved.';
      } catch (err) {
        renderDialPush(index);
        message.textContent = 'Could not save dial push. ' + err.message;
      } finally {
        zone.inert = false;
      }
    });
  });
}

function applyDialsToForm() {
  updateDialPanel();
  const dials = settings.dials || [];
  for (let i = 0; i < 4; i++) {
    const sel = $('dialFn' + i);
    if (!sel) continue;
    if (!$('dialPush' + i)) {
      const turn = sel.closest('label');
      const pair = document.createElement('div');
      pair.className = 'dial-pair';
      const push = document.createElement('div');
      push.id = 'dialPush' + i;
      push.className = 'dial-push n4-only';
      turn.before(pair);
      pair.append(turn, push);
    }
    renderDialPush(i);
    const d = dials.find(x => x.index === i) || dials[i];
    sel.value = (d && d.function) || 'unused';
    if (![...sel.options].some(o => o.value === sel.value)) sel.value = 'unused';
  }
  applyStripToForm();
  if (!n4Dirty) loadN4Layout();
  for (const select of $('dialPanel').querySelectorAll('select')) select.dataset.saved = select.value;
  $('dialSaveState').textContent = '';
}

$('dialPanel').addEventListener('change', ({ target }) => {
  if (target.tagName !== 'SELECT' || !target.name) return;
  const action = target.value;
  target.disabled = true;
  dialSave = dialSave.then(async () => {
    const message = $('dialSaveState');
    message.textContent = 'Applying assignment…';
    try {
      const result = await api('/api/dials/' + target.name, { action });
      if (!result.ok) throw new Error(result.error || 'Save failed');
      if (target.name === 'display') settings.strip.video = action === 'camera';
      if (target.name === 'displayRotation') settings.strip.videoRotation = Number(action);
      if (['swipeLeft', 'swipeRight', 'tap', 'longPress'].includes(target.name)) {
        settings.strip[target.name] = action;
      }
      target.dataset.saved = action;
      message.textContent = 'Assignment saved.';
    } catch (err) {
      target.value = target.dataset.saved;
      message.textContent = 'Could not save assignment: ' + err.message;
    } finally {
      target.disabled = false;
    }
  });
});
function applyStripToForm() {
  const s = settings.strip || {};
  const set = (id, v) => {
    const el = $(id); if (!el) return;
    el.value = v || 'unused';
    if (![...el.options].some(o => o.value === el.value)) el.value = 'unused';
  };
  set('stripDisplay', s.video ? 'camera' : 'labels');
  set('stripDisplayRotation', String(s.videoRotation || 0));
  set('stripTap', s.tap);
  set('stripLongPress', s.longPress);
  set('stripSwipeLeft', s.swipeLeft);
  set('stripSwipeRight', s.swipeRight);
}
$('serialPanel').addEventListener('input', () => {
  $('serialSaveStatus').textContent = 'Changes pending confirmation.';
});
$('confirmSerial').onclick = async () => {
  const panel = $('serialPanel');
  const message = $('serialSaveStatus');
  const device = collectSerialDevice();
  if (!Number.isSafeInteger(device.baud) || device.baud <= 0 || !$('sdBaud').checkValidity()) {
    message.textContent = 'Enter a positive whole number for the baud rate.';
    return;
  }
  panel.disabled = true;
  try {
    const result = await api('/api/serial-device', device);
    if (!result.ok) throw new Error(result.error || 'Save failed');
    settings.serialDevice = device;
    message.textContent = 'USB serial changes saved.';
  } catch (err) { message.textContent = 'Could not save changes: ' + err.message; }
  finally { panel.disabled = false; }
};
let serialTestController = null;
$('testSerial').onclick = async () => {
  if (serialTestController) {
    serialTestController.abort();
    return;
  }
  const message = $('serialSaveStatus');
  const device = collectSerialDevice();
  if (!Number.isSafeInteger(device.baud) || device.baud <= 0 || !$('sdBaud').checkValidity()) {
    message.textContent = 'Enter a positive whole number for the baud rate.';
    return;
  }
  const controller = new AbortController();
  serialTestController = controller;
  $('testSerial').textContent = 'Cancel test';
  message.textContent = 'Checking driver and sending safe STOP command…';
  try {
    const result = await api('/api/serial-device-test', device, controller.signal);
    if (!result.ok) throw new Error(result.error || 'Serial test failed');
    message.textContent = result.message;
  } catch (err) {
    message.textContent = err.name === 'AbortError'
      ? 'Test cancelled. STOP may already have been sent if cancellation arrived during the write; opening the port may also have briefly reset the Arduino.'
      : 'Serial test failed: ' + err.message;
  } finally {
    if (serialTestController === controller) serialTestController = null;
    $('testSerial').textContent = 'Test USB serial';
  }
};

async function refreshSerialPorts() {
  try {
    const r = await api('/api/serial-ports');
    const ports = r.ports || [];
    const selectedPort = $('sdPort').value;
    $('sdPort').innerHTML = ports.length ? ports.map(p => `<option value="${esc(p.path)}">${esc(p.path)}${p.manufacturer ? ' — ' + esc(p.manufacturer) : ''}</option>`).join('') : '<option value="">No serial ports found</option>';
    if (selectedPort) {
      if (![...$('sdPort').options].some(o => o.value === selectedPort)) $('sdPort').add(new Option(selectedPort, selectedPort));
      $('sdPort').value = selectedPort;
    }
  } catch (e) { /* optional */ }
}

function applySerialDeviceToForm() {
  $('serialSaveStatus').textContent = '';
  const d = settings.serialDevice || { name: 'Mic Stand (Arduino)', comPort: 'COM3', baud: 9600 };
  $('sdName').value = d.name || '';
  $('sdBaud').value = d.baud || 9600;
  $('sdSpeedArg').checked = !!d.speedArg;
  $('sdPortCustom').value = '';
  const sel = $('sdPort');
  if (![...sel.options].some(o => o.value === d.comPort)) {
    const o = document.createElement('option'); o.value = d.comPort; o.textContent = d.comPort; sel.appendChild(o);
  }
  sel.value = d.comPort;
}

// ---- full settings for the Settings editor (security fix) ----
// /api/bootstrap hands every view a REDACTED settings copy (camera
// passwords blanked). Only the Settings view may see the real values:
// it fetches them from /api/editor-settings when opened, and that
// full copy becomes the base for every save, so a redacted value can
// never overwrite a stored password with a blank.
let editorSettingsLoaded = false;
async function loadEditorSettings() {
  await dialSave;
  const data = await api('/api/editor-settings');
  if (!data || !data.settings) return false;
  settings = data.settings;
  renderPageBars();
  if (activeDeck(status).profileId === 'n4') settings.deckModel = 'vsd-n4';
  editorSettingsLoaded = true;
  refreshFavorites();
  // v2.4.0: show where the settings file lives (Backup box).
  if (data.settingsPath) { const el = $('settingsPathText'); if (el) el.textContent = data.settingsPath; }
  if ($('deckModel').value !== 'other') $('deckModel').value = settings.deckModel;
  // v2.4.0: the start-on-login checkbox is initialised from this
  // editor-settings load (absent field = off).
  const sol = $('startOnLogin');
  if (sol) {
    sol.checked = settings.startOnLogin === true;
    const st = $('startOnLoginState');
    if (st) st.textContent = sol.checked ? 'Currently ON — starts minimized in the tray.' : 'Currently OFF.';
  }
  $('brightness').value = settings.brightness ?? 80; $('brightnessVal').textContent = (settings.brightness ?? 80) + '%';
  const sp = $('startupPreset'); if (sp && sp.options.length) sp.value = String(settings.startupPreset ?? 1);
  applyCameraToForm();
  applySerialDeviceToForm();
  applySwitcherToForm();
  applyDialsToForm();
  // v2.5.0: the Number Pad Mode checkbox + pad grid initialise
  // from this same full-settings load.
  const np = $('npEnabled');
  if (np) np.checked = !!(settings.numPad && settings.numPad.enabled);
  renderNumPadGrid();
  updateNumPadState();
  return true;
}

async function saveAll() {
  if (!editorSettingsLoaded) {
    // Never save from a redacted bootstrap copy: load the full
    // editor settings first, and refuse the save if that fails
    // rather than blanking the stored camera passwords.
    let ok = false;
    try { ok = await loadEditorSettings(); } catch (e) { /* handled below */ }
    if (!ok) { $('status').textContent = 'Save cancelled: the full settings could not be loaded, so nothing was overwritten.'; return; }
  }
  settings.camera = collectCamera();
  settings.switcher = collectSwitcher();
  // Other opens the declaration form. Only selectLayout changes the saved grid.
  settings.brightness = parseInt($('brightness').value, 10);
  settings.startupPreset = parseInt($('startupPreset').value || '1', 10);
  // Dial and strip selections are persisted individually, including edits
  // from other windows. A general save must preserve those live assignments.
  const { dials, strip, serialDevice, deckPages, ...formSettings } = settings;
  const r = await api('/api/settings', formSettings);
  if (!r.ok) {
    $('status').textContent = $('edMsg').textContent = 'Save failed: ' + r.error;
    await syncPage();
    return false;
  }
  previewVer++;
  $('status').textContent = r.ok ? 'Saved ✔ — deck repainted.' : ('Save failed: ' + r.error);
  renderGrid(); renderNumPadGrid(); renderEditor(); renderLiveGrids();
  return true;
}

async function loadWinLists() {
  try {
    const d = await api('/api/displays');
    const sel = $('bWinDisplay');
    const cur = sel.value;
    const list = (d && d.displays) || [];
    sel.innerHTML = list.length
      ? list.map(x => `<option value="${x.index}">Display ${x.index} — ${x.width}×${x.height}${x.primary ? ' (main)' : ''}</option>`).join('')
      : '<option value="">No displays found — first side display is used</option>';
    if (cur) sel.value = cur;
  } catch (e) { /* window control is optional */ }
  try {
    const w = await api('/api/windows');
    const wins = (w && w.windows) || [];
    for (const suffix of ['A', 'B']) {
      const pick = $('bWinPick' + suffix);
      const cur = pick.value;
      pick.innerHTML = '<option value="">— pick an open window —</option>' + wins.map((x, i) =>
        `<option value="${i}">${esc(x.process || '?')} — ${esc((x.title || '').slice(0, 60))}</option>`).join('');
      pick._wins = wins;
      if (cur) pick.value = cur;
    }
  } catch (e) { /* window control is optional */ }
}
function winPickChanged(suffix) {
  const pick = $('bWinPick' + suffix);
  const wins = pick._wins || [];
  const w = wins[parseInt(pick.value || '-1', 10)];
  if (!w) return;
  $('bWinProcess' + suffix).value = w.process || '';
  $('bWinTitle' + suffix).value = '';
}

function updateCamLink() {
  const ip = $('camIp').value.trim();
  const port = parseInt($('camPort').value || '80', 10);
  const href = ip ? `http://${ip}${port && port !== 80 ? ':' + port : ''}/` : '#';
  $('camLink').href = href;
  $('camLink').textContent = ip ? `Camera web page (${ip})` : 'Camera web page';
}

async function postCameraNow() {
  const sent = collectCamera();
  const r = await api('/api/camera', sent);
  if (r.ok) {
    // The response camera is REDACTED (passwords come back only as
    // passwordSet booleans), so do NOT adopt it wholesale — keep the
    // values we just sent, which are the ones now stored.
    settings.camera = sent;
    status.cameraStatus = r.cameraStatus; status.cameraType = sent.type; updateCamLink(); renderCamPanel();
  }
  return r;
}

async function loadSubnets() {
  try {
    const r = await api('/api/subnets');
    const sel = $('scanSubnet');
    sel.innerHTML = (r.subnets || []).map(s => `<option value="${esc(s.subnet)}">${esc(s.cidr)} — this PC is ${esc(s.address)} (${esc(s.interface)})</option>`).join('');
    if (!r.subnets || !r.subnets.length) sel.innerHTML = '<option value="">No subnet detected — type one →</option>';
  } catch (e) { /* scanner info optional */ }
}

function renderScanResults(results) {
  const div = $('scanResults');
  if (!results.length) { div.innerHTML = '<p>No devices answered in that subnet.</p>'; return; }
  div.innerHTML = '';
  const table = document.createElement('table');
  table.innerHTML = '<tr><th>IP</th><th>What it looks like</th><th>Protocols</th><th>Streams found</th><th></th><th></th></tr>';
  results.forEach(r => {
    const tr = document.createElement('tr');
    if (r.likelyPtzOptics) tr.style.background = '#e6ffed';
    const name = r.cameraName || r.switcherName || r.title || r.model || '';
    tr.innerHTML = `<td><b>${esc(r.ip)}</b></td><td>${esc(r.kind)}${name ? ' — ' + esc(name) : ''}</td><td>${esc((r.protocols || []).join(', '))}</td><td>${(r.streamUrls || []).map(u => esc(u)).join('<br>')}</td>`;
    const tdOpen = document.createElement('td');
    tdOpen.innerHTML = r.webUrl ? `<a href="${esc(r.webUrl)}" target="_blank" rel="noopener">Open its web page</a>` : '';
    const tdUse = document.createElement('td');
    if (r.atem) {
      const swBtn = document.createElement('button');
      swBtn.textContent = 'Use this switcher';
      swBtn.onclick = async () => {
        $('swEnabled').checked = true;
        // A scan finds switchers on the NETWORK — using one means
        // the Ethernet transport, whatever was selected before.
        $('swTransport').value = 'ethernet';
        syncSwitcherTransportFields();
        $('swAddress').value = r.ip;
        $('swPort').value = 9910;
        const res = await postSwitcherNow();
        if (res.ok) {
          const t = await api('/api/switcher-test', {});
          $('swTestResult').textContent = t.ok ? `✔ ATEM at ${r.ip} answers — ${t.info || ''}` : ('Switcher set to ' + r.ip + ' but the test failed: ' + (t.error || t.info || ''));
          window.scrollTo({ top: 0, behavior: 'smooth' });
        } else $('swTestResult').textContent = 'Could not set switcher: ' + (res.error || 'unknown');
      };
      tdUse.appendChild(swBtn);
    }
    const btn = document.createElement('button');
    btn.textContent = 'Use this camera';
    if (r.atem && !(r.protocols || []).some(p => p !== 'atem')) btn.style.display = 'none';
    btn.onclick = async () => {
      // Fill the form from the finding, then apply it live.
      const proto = r.protocols || [];
      let type = 'ptzoptics-http';
      if (proto.includes('onvif')) type = 'onvif';
      else if (proto.includes('visca-ip')) type = 'visca-ip';
      $('camType').value = type;
      settings.camera.type = type;
      if (type === 'visca-ip') { $('vipIp').value = r.ip; if (r.viscaPort) $('vipPort').value = r.viscaPort; }
      else if (type === 'onvif') { $('onfIp').value = r.ip; if (r.onvifPort) $('onfPort').value = r.onvifPort; $('camIp').value = r.ip; }
      else { $('camIp').value = r.ip; $('camPort').value = 80; }
      if (r.streamUrls && r.streamUrls.length) $('camPreviewUrl').value = r.streamUrls[r.streamUrls.length - 1];
      renderCamPanel();
      const res = await postCameraNow();
      if (res.ok) {
        // postCameraNow covers ip/port/type; persist the preview URL too.
        settings.camera.previewUrl = $('camPreviewUrl').value.trim();
        await api('/api/camera', { previewUrl: settings.camera.previewUrl });
        $('camTestResult').textContent = `✔ Camera target is now ${r.ip} (${type}) — effective immediately.`;
        window.scrollTo({ top: 0, behavior: 'smooth' });
      } else $('camTestResult').textContent = 'Could not set camera: ' + res.error;
    };
    tdUse.appendChild(btn);
    tr.appendChild(tdOpen); tr.appendChild(tdUse);
    table.appendChild(tr);
  });
  div.appendChild(table);
}

function activeDeck(state) {
  if (state.deck?.connected || !state.streamDock?.connected) return state.deck || {};
  const sd = state.streamDock;
  return { ...sd, keyCount: sd.lcdKeys, modelId: 'dock-' + sd.profileId };
}

function selectLayout(id) {
  if (!models[id]) return;
  settings.deckModel = id;
  if ($('deckModel').value !== 'other') $('deckModel').value = id;
  const previousKey = selected;
  selected = Math.min(selected, models[id].keyCount - 1);
  updateDialPanel();
  renderGrid();
  if (editKind === 'deck' && previousKey !== selected) renderEditor();
  renderLiveGrids();
}

async function refreshStatus() {
  const previousDeck = activeDeck(status);
  status = await api('/api/status');
  renderDash();
  const d = activeDeck(status);
  if (d.connected && (!previousDeck.connected || previousDeck.modelId !== d.modelId || previousDeck.serial !== d.serial)) {
    if (d.profileId === 'n4') selectLayout('vsd-n4');
    else if (status.deck.connected) selectLayout(status.deckModel);
  }
  const deckTxt = d.connected ? `Connected: ${d.model} (${d.keyCount} keys)` : 'No deck detected — web controls still work.';
  $('status').textContent = `${deckTxt} • Camera: ${(status.cameraStatus && status.cameraStatus.message) || ''} ${status.message || ''}`;
  if (status.cameraType === ($('camType') ? $('camType').value : '')) renderCamPanel();
  updateNumPadState();
  renderStreamDockPanel();
}

async function init() {
  const data = await api('/api/bootstrap');
  settings = data.settings; models = data.models; status = data.status;
  renderPageBars();
  editorSettingsLoaded = false; // bootstrap is the redacted copy
  if (data.version) {
    const versionLabel = 'v' + data.version;
    const settingsVersion = $('appVersion');
    const dashboardVersion = $('dashVersion');
    if (settingsVersion) settingsVersion.textContent = versionLabel;
    if (dashboardVersion) dashboardVersion.textContent = versionLabel;
  }
  cameraTypes = data.cameraTypes || {}; capabilities = data.capabilities || {};
  const ct = $('camType');
  ct.innerHTML = Object.entries(cameraTypes).map(([id, label]) => `<option value="${id}">${label}</option>`).join('');
  const sel = $('deckModel');
  sel.innerHTML = Object.values(models).map(m => `<option value="${m.id}">${m.name}</option>`).join('');
  sel.add(new Option('Other', 'other'));
  if (activeDeck(status).profileId === 'n4') settings.deckModel = 'vsd-n4';
  sel.value = settings.deckModel;
  applyDialsToForm();
  applyCameraToForm();
  applySwitcherToForm();
  loadPorts();
  applySerialDeviceToForm();
  await refreshSerialPorts();
  $('sdRefresh').onclick = refreshSerialPorts;
  $('brightness').value = settings.brightness ?? 80; $('brightnessVal').textContent = (settings.brightness ?? 80) + '%';
  const sp = $('startupPreset');
  sp.innerHTML = '<option value="0">None — don\'t move the camera</option>' +
    Array.from({ length: 32 }, (_, i) => `<option value="${i + 1}">Preset ${i + 1}</option>`).join('');
  sp.value = String(settings.startupPreset ?? 1);
  $('quickPick').innerHTML = '';
  QUICK.forEach(q => {
    const btn = document.createElement('button');
    btn.textContent = q.label;
    btn.onclick = () => {
      const b = currentButton();
      let action = JSON.parse(JSON.stringify(q.action));
      if (action.type === 'preset-recall' && !actionAllowed('preset-recall') && actionAllowed('position-recall')) {
        action = { type: 'position-recall', posPan: 0, posTilt: 0, posZoom: 0 };
      }
      b.symbol = q.symbol; b.color = q.color; b.label = q.text; b.action = action;
      renderEditor();
    };
    $('quickPick').appendChild(btn);
  });
  updateCamLink();
  loadWinLists();
  loadSubnets();
  renderGrid(); renderEditor(); refreshStatus();
  setInterval(refreshStatus, 5000);
  setInterval(syncPage, 1000);
  document.addEventListener('visibilitychange',syncPage);
}

$('deckModel').onchange = ({ target }) => {
  const other = target.value === 'other';
  const panel = $('otherDeck');
  panel.hidden = !other;
  panel.open = other;
  if (other) renderStreamDockPanel();
  else selectLayout(target.value);
};
$('brightness').oninput = () => { $('brightnessVal').textContent = $('brightness').value + '%'; };
$('bActionType').onchange = updateActionRows;
$('bSerialDown').onchange = () => updateSerialCustom('Down');
$('bSerialUp').onchange = () => updateSerialCustom('Up');
$('bSerialEnc').onchange = updateSerialFormat;
$('bWinAppA').onchange = updateActionRows;
$('bWinAppB').onchange = updateActionRows;
$('bWinPickA').onchange = () => winPickChanged('A');
$('bWinPickB').onchange = () => winPickChanged('B');
$('winRefresh').onclick = () => loadWinLists();
$('applyBtn').onclick = async () => { if (await applyEditor(true)) $('edMsg').textContent = 'Applied + saved ✔'; };
$('saveTop').onclick = saveAll;
$('repaint').onclick = async () => { await api('/api/repaint', {}); $('status').textContent = 'Deck repainted.'; };
$('clearBtn').onclick = async () => {
  const b = currentButton();
  Object.assign(b, { label: '', symbol: '', color: '#111111', textColor: '#ffffff', image: '', action: { type: 'none' } });
  await saveAll();
};
$('testBtn').onclick = async () => {
  const key = selected, page = settings.activePage;
  if (!await applyEditor(true)) return;
  if (editKind === 'numpad') {
    const r = await api('/api/numpad-test', { index: padSelected });
    // momentary controls also need the UP (stop) half
    await api('/api/numpad-test', { index: padSelected, phase: 'up' });
    $('edMsg').textContent = r.camera && r.camera.ok ? 'Sent to camera ✔' : ('Camera result: ' + JSON.stringify(r.camera || r));
    refreshStatus();
    return;
  }
  const r = await api('/api/test-button', { key, page });
  // momentary controls also need the UP (stop) half
  await api('/api/test-button', { key, page, phase: 'up' });
  if (settings.activePage !== page || getButton(key).action.type.startsWith('page-')) {
    await syncPage();
    return;
  }
  $('edMsg').textContent = r.camera && r.camera.ok ? 'Sent to camera ✔' : ('Camera result: ' + JSON.stringify(r.camera || r));
  refreshStatus();
};
$('camIp').oninput = updateCamLink;
$('camPort').oninput = updateCamLink;
$('useCamNow').onclick = async () => {
  const r = await postCameraNow();
  $('camTestResult').textContent = r.ok ? '✔ Camera updated — effective immediately, no restart. ' + ((r.cameraStatus && r.cameraStatus.message) || '') : ('Could not set camera: ' + r.error);
};
$('findUsbCameras').onclick = loadUvcDevices;
$('camUsbPreview').onchange = () => { syncPreviewFields(); syncUsbPicker(); };
$('camType').onchange = () => { settings.camera.type = $('camType').value; syncUsbPicker(); renderCamPanel(); };
$('camDevice').onchange = () => {
  if (!$('camDevice').value) return;
  $('camDeviceCustom').value = $('camDevice').value;
  // A USB preview can accompany an existing network or serial PTZ connection.
  if (!$('camUsbPreview').checked || ($('camType').value === 'ptzoptics-http' && !$('camIp').value.trim())) {
    $('camType').value = 'huddlecam-uvc';
  }
  $('camType').onchange();
};
$('camDeviceCustom').oninput = syncUsbPicker;
$('refreshPorts').onclick = loadPorts;
$('captureBtn').onclick = async () => {
  await postCameraNow();
  const r = await api('/api/capture-position', {});
  if (r.ok && r.position) {
    $('bPosPan').value = r.position.pan; $('bPosTilt').value = r.position.tilt; $('bPosZoom').value = r.position.zoom;
    const sel = $('bActionType');
    if (sel.value === 'position-save') sel.value = 'position-recall';
    updateActionRows();
    $('edMsg').textContent = `Captured position ✔ pan=${r.position.pan} tilt=${r.position.tilt} zoom=${r.position.zoom} — Apply to save it on this button.`;
  } else $('edMsg').textContent = 'Capture failed: ' + (r.error || 'unknown');
};
$('scanBtn').onclick = async () => {
  const custom = $('scanSubnetCustom').value.trim();
  const subnet = custom || $('scanSubnet').value;
  $('scanStatus').textContent = `Scanning ${subnet}.0/24 — checking .1 to .254, this can take up to about 30 seconds…`;
  $('scanBtn').disabled = true;
  try {
    const r = await api('/api/scan', { subnet });
    if (r.ok) {
      $('scanStatus').textContent = `Done — ${r.results.length} device(s) answered on ${r.subnet}.0/24 in ${Math.round(r.scannedMs / 100) / 10}s. Green rows look like PTZOptics cameras.`;
      renderScanResults(r.results);
    } else $('scanStatus').textContent = 'Scan failed: ' + (r.error || 'unknown');
  } catch (e) { $('scanStatus').textContent = 'Scan failed: ' + e; }
  $('scanBtn').disabled = false;
};
$('swTransport').onchange = () => syncSwitcherTransportFields();
$('useSwNow').onclick = async () => {
  const r = await postSwitcherNow();
  $('swTestResult').textContent = r.ok ? '✔ Switcher updated — effective immediately.' : ('Could not set switcher: ' + (r.error || 'unknown'));
  refreshStatus();
};
$('testSw').onclick = async () => {
  await postSwitcherNow();
  $('swTestResult').textContent = 'Testing — real handshake with the ATEM…';
  const r = await api('/api/switcher-test', {});
  $('swTestResult').textContent = r.ok ? ('Switcher OK ✔ ' + (r.info || '')) : ('No answer: ' + (r.error || r.info || 'unreachable'));
  refreshStatus();
};
$('testCam').onclick = async () => {
  await postCameraNow();
  $('camTestResult').textContent = 'Testing…';
  const r = await api('/api/camera-test', {});
  $('camTestResult').textContent = r.ok ? `Camera OK ✔ ${r.status ? '(HTTP ' + r.status + ')' : ''} ${r.info || ''}` : ('No answer: ' + (r.error || r.info || 'unreachable'));
};
// Dependency check (v3.4.0): render the last run's results —
// the quiet startup run's, or a fresh run from the button.
// Steps, when an item carries them, sit in a <details> so the
// fix is one tap away without filling the page.
function renderDepCheck(rep) {
  const box = $('depCheckResults');
  if (!box) return;
  box.innerHTML = '';
  const when = $('depCheckWhen');
  if (!when) return;
  if (!rep || !rep.ran) { when.textContent = 'Not checked yet this run.'; return; }
  when.textContent = 'Last checked ' + new Date(rep.ranAt).toLocaleTimeString() + '.';
  for (const it of rep.items || []) {
    const row = document.createElement('div');
    row.className = 'depcheck-item';
    const head = document.createElement('p');
    const mark = it.state === 'ready' ? '✔' : (it.state === 'needs-attention' ? '⚠' : '—');
    const label = it.state === 'ready' ? 'Ready' : (it.state === 'needs-attention' ? 'Needs attention' : 'Not used at this hall');
    head.textContent = `${mark} ${it.name} — ${label}: ${it.detail}`;
    row.appendChild(head);
    if (it.steps && it.steps.length) {
      const det = document.createElement('details');
      const sum = document.createElement('summary');
      sum.textContent = 'How to fix it';
      det.appendChild(sum);
      const ol = document.createElement('ol');
      for (const s of it.steps) { const li = document.createElement('li'); li.textContent = s; ol.appendChild(li); }
      det.appendChild(ol);
      if (it.link) {
        const p = document.createElement('p');
        const a = document.createElement('a');
        a.href = it.link; a.target = '_blank'; a.rel = 'noopener'; a.textContent = 'Arduino software page (arduino.cc)';
        p.appendChild(a); det.appendChild(p);
      }
      row.appendChild(det);
    }
    box.appendChild(row);
  }
}
async function loadDepCheck() {
  try { renderDepCheck(await api('/api/dependency-check')); } catch (e) { /* leave the section as-is */ }
}
if ($('depCheckBtn')) $('depCheckBtn').onclick = async () => {
  $('depCheckBtn').disabled = true;
  $('depCheckWhen').textContent = 'Checking…';
  try { renderDepCheck(await api('/api/dependency-check', {})); }
  catch (e) { $('depCheckWhen').textContent = 'Check failed: ' + e; }
  $('depCheckBtn').disabled = false;
};
$('bImageFile').onchange = async (e) => {
  const page = settings.activePage, button = currentButton();
  const file = e.target.files[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = async () => {
    if (settings.activePage !== page || currentButton() !== button) return;
    const data = String(reader.result).split(',')[1];
    const ext = (file.name.split('.').pop() || 'png').toLowerCase().replace(/[^a-z0-9]/g, '');
    const r = editKind === 'numpad'
      ? await api('/api/numpad-upload', { index: padSelected, ext, data })
      : await api('/api/upload', { key: selected, page, ext, data });
    if (settings.activePage !== page || currentButton() !== button) return;
    if (r.ok) { button.image = r.filename; button.imageData = data; await saveAll(); }
    else $('edMsg').textContent = 'Upload failed: ' + r.error;
  };
  reader.readAsDataURL(file);
};
$('removeImage').onclick = async () => { currentButton().image = ''; await saveAll(); };
$('exportBtn').onclick = async () => {
  // Export is POST-only now (so the cross-site request guard covers
  // it); fetch the backup and hand it to the browser as a download.
  $('exportBtn').disabled = true;
  try {
    const writes = await Promise.all([dialSave, ...pendingSettingsWrites]);
    if (writes.some(result => result?.ok === false)) throw new Error('A settings change failed. Save it again before exporting.');
    if ((n4Dirty || n4Uploads) && !confirm('The N4 touch bar has unapplied edits. Export with the last saved layout?')) return;
    const res = await fetch('/api/export', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    if (!res.ok) throw new Error('export answered ' + res.status);
    const blob = await res.blob();
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'ptz-deck-lite-settings.json';
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 5000);
  } catch (e) { alert('Export failed: ' + e.message); }
  finally { $('exportBtn').disabled = false; }
};
$('importFile').onchange = async (e) => {
  const file = e.target.files[0]; if (!file) return;
  // v2.4.0: send the file's RAW text to the dedicated import
  // endpoint, which validates it as a PTZ Deck Lite backup before
  // anything changes (the old flow posted parsed JSON at the
  // generic settings-save endpoint, which accepted any object).
  const text = await file.text();
  try {
    const res = await fetch('/api/import', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: text });
    const r = await res.json().catch(() => null);
    if (res.ok && r && r.ok) location.reload();
    else alert('Import failed: ' + ((r && r.error) || ('the server answered ' + res.status)));
  } catch (err) { alert('Import failed: ' + err.message); }
};
$('openSettingsFolder').onclick = async () => {
  try {
    const r = await api('/api/open-settings-folder', {});
    if (r && !r.ok) alert('Could not open the settings folder: ' + (r.error || 'unknown error'));
  } catch (err) { alert('Could not open the settings folder: ' + err.message); }
};

async function refreshLog() {
  const box = $('logBox');
  if (!box) return;
  try {
    const r = await api('/api/log');
    const events = (r && r.events) || [];
    box.textContent = events.length ? events.map(e => `${e.time}  ${e.text}`).join('\n') : '(no activity yet — press a button or use Test)';
  } catch (e) { /* the log is best-effort; never break the editor over it */ }
}
$('logClear').onclick = async () => { await api('/api/log-clear', {}); refreshLog(); };
setInterval(refreshLog, 1000);

init();
refreshLog();

// ================= v2.0.0: views, live grids, dashboard, preview =================
let currentView = 'dashboard';
const heldKeys = new Set();
const webKeyRequests = new Map();
let hbTimer = null, snapTimer = null, mseObj = null;
let previewAbort = null, previewObjectURL = '', activePreviewKey = null;

function esc(s) { return String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;'); }

const touchSettingsLayout = matchMedia($('touchSettingsRules')?.media || 'not all');
touchSettingsLayout.addEventListener('change', () => {
  if (touchSettingsLayout.matches && currentView === 'settings') showView('dashboard');
});

async function showView(name) {
  if (name === 'settings' && touchSettingsLayout.matches) name = 'dashboard';
  currentView = name;
  for (const v of ['dashboard', 'buttons', 'settings']) {
    $('view-' + v).hidden = v !== name;
  }
  document.querySelectorAll('#viewNav .viewbtn').forEach(b => {
    const selected = b.dataset.view === name;
    b.classList.toggle('active', selected);
    if (selected) b.setAttribute('aria-current', 'page');
    else b.removeAttribute('aria-current');
  });
  if (name === 'dashboard' || name === 'buttons') {
    // Live mirror: refetch the latest settings so the grids always
    // match what Settings saved most recently.
    try {
      const data = await api('/api/bootstrap');
      settings = data.settings; models = data.models; status = data.status;
      renderPageBars();
      editorSettingsLoaded = false; // bootstrap is the redacted copy
      cameraTypes = data.cameraTypes || cameraTypes; capabilities = data.capabilities || capabilities;
    } catch (e) { /* keep what we have */ }
    renderLiveGrids();
    if (name === currentView) {
      if (name === 'dashboard') startPreview(status.preview); else stopPreview();
    }
  } else {
    stopPreview();
    // Settings view: load the FULL settings (passwords included)
    // from the editor-only endpoint before rendering the editor, so
    // the form shows the stored values and saves build on them.
    try { await loadEditorSettings(); } catch (e) { /* keep the redacted copy; saveAll refuses to save from it */ }
    loadDepCheck(); // show the dependency check's last (startup) results
    renderGrid(); renderNumPadGrid(); renderEditor();
  }
}
document.querySelectorAll('#viewNav .viewbtn').forEach(b => { b.onclick = () => showView(b.dataset.view); });
document.querySelectorAll('.deck-settings').forEach(button => {
  button.onclick = () => { showView('settings'); window.scrollTo(0, 0); };
});

// ---- live control grids (dashboard + buttons-only) ----
function startHB() {
  if (hbTimer) return;
  hbTimer = setInterval(() => { heldKeys.forEach(k => api('/api/key-heartbeat', { index: k }).catch(() => {})); }, 500);
}
function stopHB() { if (hbTimer && !heldKeys.size) { clearInterval(hbTimer); hbTimer = null; } }
function sendWebKey(k, down) {
  // Keep a fast release behind its own press, including a serial boot wait.
  // Other keys remain independent.
  const previous = webKeyRequests.get(k) || Promise.resolve();
  const page = settings.activePage;
  const navigation = down && getButton(k).action.type.startsWith('page-');
  const request = previous.catch(() => {}).then(() => api('/api/key', { index: k, down, page }));
  if (navigation) request.then(syncPage, syncPage);
  webKeyRequests.set(k, request);
  request.then(cleanup, cleanup);
  function cleanup() { if (webKeyRequests.get(k) === request) webKeyRequests.delete(k); }
}
function webKeyDown(k) {
  if (heldKeys.has(k)) return;
  heldKeys.add(k);
  sendWebKey(k, true);
  startHB();
  markLiveActive();
}
function webKeyUp(k) {
  if (!heldKeys.delete(k)) return;
  sendWebKey(k, false);
  stopHB();
  markLiveActive();
}
function releaseAllKeys() { [...heldKeys].forEach(webKeyUp); }
window.addEventListener('blur', releaseAllKeys);
window.addEventListener('pagehide', releaseAllKeys);
document.addEventListener('visibilitychange', () => { if (document.hidden) releaseAllKeys(); });

function markLiveActive() {
  const sw = (status && status.switcher) || {};
  document.querySelectorAll('.livecell').forEach(c => {
    const k = parseInt(c.dataset.key, 10);
    c.classList.toggle('held', heldKeys.has(k));
    c.classList.toggle('active', status.lastPressed === k);
    // ATEM tally frames (v2.1.0): red while this button's input is
    // on air, green while it is in preview — same meaning as the
    // frames painted on the physical deck.
    let tallyPgm = false, tallyPvw = false;
    if (sw.connected && settings) {
      const b = settings.buttons.find(x => x.key === k);
      const a = b && b.action;
      if (a && (a.type === 'atem-program' || a.type === 'atem-preview')) {
        const inp = a.atemInput ?? 1;
        tallyPgm = !!sw.program && inp === sw.program;
        tallyPvw = !tallyPgm && !!sw.preview && inp === sw.preview;
      }
    }
    c.classList.toggle('tally-program', tallyPgm);
    c.classList.toggle('tally-preview', tallyPvw);
  });
}
function buildLiveGrid(el) {
  if (!el || !settings || !models[settings.deckModel]) return;
  const model = models[settings.deckModel];
  el.style.setProperty('--deck-columns', model.columns);
  el.innerHTML = '';
  for (let k = 0; k < model.keyCount; k++) {
    const b = getButton(k);
    const cell = document.createElement('div');
    cell.className = 'cell livecell';
    cell.dataset.key = k;
    cell.innerHTML = `<span class="live-art"><img src="/api/preview/${k}?v=${previewVer}" alt=""></span><div>#${k + 1}</div><div>${esc(b.label || '(blank)')}</div><div>${ACTION_LABEL[b.action.type] || ''}</div>`;
    cell.addEventListener('pointerdown', (e) => { e.preventDefault(); cell.setPointerCapture(e.pointerId); webKeyDown(k); });
    const up = (e) => { e.preventDefault(); webKeyUp(k); };
    cell.addEventListener('pointerup', up);
    cell.addEventListener('pointercancel', up);
    cell.addEventListener('lostpointercapture', () => webKeyUp(k));
    cell.addEventListener('contextmenu', (e) => e.preventDefault());
    el.appendChild(cell);
  }
  markLiveActive();
}
function renderLiveGrids() { buildLiveGrid($('dashGrid')); buildLiveGrid($('btnGrid')); }

// ---- dashboard status cards ----
function renderDash() {
  if (!$('dashVersion')) return;
  $('dashVersion').textContent = status.version ? 'v' + status.version : '';
  const fv = $('footVersion'); if (fv) fv.textContent = status.version ? 'Version ' + status.version : '';
  const d = activeDeck(status);
  document.dispatchEvent(new CustomEvent('ptz-status', { detail: { ...status, deck: d } }));
  const deckTxt = d.connected ? `Connected: ${d.model} (${d.keyCount} keys)` : 'No deck detected — web controls still work.';
  $('dashStatus').textContent = `${deckTxt} • Camera: ${(status.cameraStatus && status.cameraStatus.message) || ''}`;
  const localHost = /^(localhost\.?|.*\.localhost\.?|127\..*|0\.0\.0\.0|\[::1\]|\[::\])$/i.test(location.hostname);
  const hosted = document.body.hasAttribute('data-web-ui') && !localHost;
  const remoteURL = hosted ? location.origin + '/' : status.lanURL;
  $('dashNet').textContent = status.allowNetworkAccess
    ? (remoteURL ? 'Open on your phone or tablet: ' + remoteURL : 'No network address detected.')
    : 'Network access OFF ? this PC only.';
  const qrWrap = $('dashQrWrap');
  if (qrWrap) {
    if (status.allowNetworkAccess && remoteURL) {
      const src = '/api/qr.png?' + (hosted ? 'origin=' : 'u=') + encodeURIComponent(remoteURL);
      const img = $('dashQr');
      if (img.getAttribute('src') !== src) img.src = src;
      qrWrap.style.display = '';
    } else {
      qrWrap.style.display = 'none';
    }
  }
  const c = status.camera || {};
  const t = status.cameraTest;
  const camRows = [
    ['Name', c.name], ['Type', (cameraTypes[c.type] || c.type || '')], ['IP', c.ip], ['Port', c.port],
    ['Camera address', c.address], ['COM port', c.comPort], ['Baud', c.baud], ['Device', c.device],
    ['OSC', c.oscPort ? `${c.oscHost}:${c.oscPort}` : ''], ['Username', c.username],
    ['Password', c.passwordSet ? 'Set' : 'Not set'],
    ['Preview URL', c.previewUrl], ['Stream username', c.streamUsername],
    ['Stream password', c.streamPasswordSet ? 'Set' : 'Not set'],
  ].filter(([k, v]) => v !== '' && v !== 0 && v != null)
   .map(([k, v]) => `<div><b>${esc(k)}:</b> ${esc(v)}</div>`).join('');
  const testHtml = t
    ? `<div><b>Connection test:</b> ${t.ok ? '✔ OK' : '✘ FAILED'} — ${esc(t.message)}</div><div class="note">Tested ${esc(t.testedAt || '')}</div>`
    : '<div><b>Connection test:</b> running…</div>';
  const deckHtml = d.connected
    ? `<div><b>Model:</b> ${esc(d.model)}</div><div><b>Keys:</b> ${d.keyCount}</div><div><b>Icon size:</b> ${d.iconSize}px</div><div><b>Last repaint:</b> ${esc(d.lastRepaint || 'never')}${d.lastRepaintError ? ' — ' + esc(d.lastRepaintError) : ''}</div>`
    : '<div>Not detected — running in simulation mode. The web controls on this page still run the camera.</div>';
  const p = status.preview || {};
  const prevHtml = p.kind === 'usb'
    ? (p.configured ? '<div>USB camera on the controller PC.</div>' : '<div>Choose a USB camera in Settings.</div>')
    : p.configured
    ? `<div><b>Stream:</b> ${esc(p.url)}</div><div><b>Gateway:</b> ${esc(p.gateway || '')}</div>`
    : '<div>No preview stream configured — set a Preview stream URL in Settings.</div>';
  if (currentView === 'dashboard' && activePreviewKey !== null && activePreviewKey !== previewKey(p)) startPreview(p);
  const sw = status.switcher || {};
  const swWhere = sw.transport === 'usb' ? 'USB' : `${esc(sw.address)}:${sw.port}`;
  let swHtml;
  if (!sw.address) {
    swHtml = '<div>No ATEM switcher configured — add one in Settings if this hall has one.</div>';
  } else if (sw.connected) {
    const t = sw.test;
    swHtml = `<div><b>${esc(sw.productName || 'ATEM')}</b> at ${swWhere}</div>` +
      `<div><b>On air:</b> input ${sw.program} (${esc(sw.programName || '')})</div>` +
      `<div><b>Preview:</b> input ${sw.preview} (${esc(sw.previewName || '')})</div>` +
      (t ? `<div class="note">Last test ${esc(t.testedAt || '')}: ${t.ok ? '✔ OK' : '✘ ' + esc(t.message)}</div>` : '');
  } else {
    const t = sw.test;
    swHtml = `<div><b>Configured:</b> ${swWhere} — ${sw.enabled ? 'control ON' : 'control OFF'}</div>` +
      (t ? `<div><b>Connection test:</b> ${t.ok ? '✔ OK — ' + esc(t.message) : '✘ FAILED — ' + esc(t.message)}</div><div class="note">Tested ${esc(t.testedAt || '')}</div>` : '<div><b>Connection test:</b> running…</div>');
  }
  if (sw.movedHint) {
    swHtml += `<div class="warn">This ATEM seems to have moved: a switcher named ${esc(sw.movedHint.name)} answered the last scan at ${esc(sw.movedHint.ip)} (it is configured as ${esc(sw.movedHint.configuredAddress)}). <button type="button" id="swMovedBtn">Use ${esc(sw.movedHint.ip)}</button></div>`;
  }
  const ms = status.moveSpeed || {};
  const msHtml = ms.fine
    ? `<div><b>Fine mode:</b> ON — move buttons crawl at speed 2 for careful framing</div>` +
      (ms.override ? `<div><b>Deck speed:</b> pan ${ms.pan} · tilt ${ms.tilt} · zoom ${ms.zoom} (zoom and focus use it; moves are in fine mode)</div>` : '')
    : ms.override
    ? `<div><b>Deck speed:</b> pan ${ms.pan} · tilt ${ms.tilt} · zoom ${ms.zoom} — applies to every move, zoom and focus button</div><div><b>Fine mode:</b> off</div>`
    : '<div>Move buttons use their own speeds. Fine mode is off.</div>';
  $('statusCards').innerHTML =
    `<fieldset><legend>Configured camera</legend>${camRows}</fieldset>` +
    `<fieldset><legend>Camera connection</legend>${testHtml}</fieldset>` +
    `<fieldset><legend>Move speed</legend>${msHtml}</fieldset>` +
    `<fieldset><legend>Stream Deck</legend>${deckHtml}</fieldset>` +
    `<fieldset><legend>Preview</legend>${prevHtml}</fieldset>` +
    `<fieldset><legend>Video switcher (ATEM)</legend>${swHtml}</fieldset>`;
  const mv = $('swMovedBtn');
  if (mv) mv.onclick = async () => {
    const r = await api('/api/switcher', { address: sw.movedHint.ip, enabled: true });
    if (r.ok) { $('dashStatus').textContent = 'Switcher address updated to ' + sw.movedHint.ip + ' — testing…'; await api('/api/switcher-test', {}); refreshStatus(); }
  };
  markLiveActive();
}

// ---- ONVIF preset list (Settings view) ----
async function loadOnvifPresets() {
  const box = $('onvifPresets');
  if (!box) return;
  if (!settings || !settings.camera || settings.camera.type !== 'onvif') { box.textContent = ''; return; }
  box.textContent = 'Loading the camera’s ONVIF preset list…';
  try {
    const r = await api('/api/onvif/presets');
    if (r.ok && r.presets && r.presets.length) {
      box.innerHTML = '<b>Camera presets</b> (button preset N calls row N):<br>' +
        r.presets.map(p => `${p.index}. ${esc(p.name || '(unnamed)')} <span class="note">[${esc(p.token)}]</span>`).join('<br>');
    } else {
      box.textContent = 'No ONVIF presets answered yet' + (r.error ? ': ' + r.error : '') + ' — set the camera above and click "Use this camera now", then this list fills in.';
    }
  } catch (e) { box.textContent = 'Preset list unavailable: ' + e; }
}

// ---- preview: MSE for RTSP, MJPEG passthrough, snapshot fallback ----
function previewFail(reason) {
  const key = activePreviewKey;
  stopPreview();
  activePreviewKey = key;
  $('dashVideo').style.display = 'none';
  $('dashSnap').style.display = 'none';
  $('previewMsg').textContent = 'Preview unavailable — ' + reason;
}
function startSnapPolling() {
  const img = $('dashSnap');
  $('dashVideo').style.display = 'none';
  img.style.display = '';
  const tick = () => { img.src = '/api/preview/snapshot.jpg?t=' + Date.now(); };
  img.onerror = () => { /* keep the last good frame; the status card shows the gateway state */ };
  tick();
  snapTimer = setInterval(tick, 1500);
}
function startMSE(signal) {
  const v = $('dashVideo');
  v.style.display = '';
  $('dashSnap').style.display = 'none';
  if (!('MediaSource' in window) || !MediaSource.isTypeSupported('video/mp4; codecs="avc1.640028"')) {
    startSnapPolling();
    return;
  }
  mseObj = new MediaSource();
  previewObjectURL = URL.createObjectURL(mseObj);
  v.src = previewObjectURL;
  mseObj.addEventListener('sourceopen', async () => {
    if (signal.aborted) return;
    let sb;
    try { sb = mseObj.addSourceBuffer('video/mp4; codecs="avc1.640028"'); }
    catch (e) { previewFail('this browser cannot play the converted stream'); return; }
    try {
      const res = await fetch('/api/preview/stream', { signal });
      if (!res.ok || !res.body) throw new Error('stream answered ' + res.status);
      const reader = res.body.getReader();
      while (true) {
        const { done, value } = await reader.read();
        if (signal.aborted) return;
        if (done) break;
        await new Promise((resolve) => {
          const attempt = () => {
            if (sb.updating) { sb.addEventListener('updateend', attempt, { once: true }); return; }
            try { sb.appendBuffer(value); } catch (err) { /* dropped chunk */ }
            resolve();
          };
          attempt();
        });
        if (v.paused) v.play().catch(() => {});
      }
      if (!signal.aborted) previewFail('the stream ended');
    } catch (e) {
      if (signal.aborted) return;
      // Fall back to snapshots if the camera offers them.
      try {
        const s = await fetch('/api/preview/snapshot.jpg', { signal });
        if (s.ok && !signal.aborted) { startSnapPolling(); return; }
      } catch (e2) { /* fall through */ }
      if (!signal.aborted) previewFail('the stream could not be read (' + e.message + ')');
    }
  });
}
function previewKey(st) { return JSON.stringify([st.kind, st.device, st.url, st.configured]); }

// Request complete frames so embedded webviews that buffer HTTP responses
// can play the same controller feed as remote browsers.
async function playUSBPreview(signal) {
  const img = $('dashSnap');
  $('dashVideo').style.display = 'none';
  $('previewMsg').textContent = 'Opening USB camera…';
  while (!signal.aborted) {
    let delay = 80;
    try {
      const res = await fetch('/api/preview/snapshot.jpg', { signal, cache: 'no-store' });
      if (!res.ok) throw new Error((await res.json()).error || 'Camera unavailable');
      const blob = await res.blob();
      if (signal.aborted) return;
      const previous = previewObjectURL;
      previewObjectURL = URL.createObjectURL(blob);
      img.src = previewObjectURL;
      img.style.display = '';
      if (previous) URL.revokeObjectURL(previous);
      $('previewMsg').textContent = 'Live USB video from the controller PC';
    } catch (err) {
      if (signal.aborted) return;
      img.style.display = 'none';
      $('previewMsg').textContent = 'USB preview unavailable — ' + err.message + '. Retrying…';
      delay = 3000;
    }
    await new Promise(resolve => setTimeout(resolve, delay));
  }
}

function startPreview(st) {
  stopPreview();
  if (!st) return;
  activePreviewKey = previewKey(st);
  previewAbort = new AbortController();
  if (!st.configured) {
    $('dashVideo').style.display = 'none';
    $('previewMsg').textContent = st.kind === 'usb' ? 'Choose a USB camera in Settings.' : 'Choose a USB camera or enter a preview stream URL in Settings.';
    return;
  }
  if (st.kind === 'usb') {
    if (!document.hidden) playUSBPreview(previewAbort.signal);
    return;
  }
  $('previewMsg').textContent = 'Preview: ' + st.url + ' — ' + (st.gateway || '');
  if (st.kind === 'rtsp') startMSE(previewAbort.signal);
  else if (st.kind === 'http') {
    // MJPEG streams play straight in an <img>; a still-image URL gets
    // polled by the same element. Try the stream first.
    const img = $('dashSnap');
    $('dashVideo').style.display = 'none';
    img.style.display = '';
    img.onerror = () => { img.onerror = null; startSnapPolling(); };
    img.src = '/api/preview/stream';
  }
}
function stopPreview() {
  activePreviewKey = null;
  if (previewAbort) { previewAbort.abort(); previewAbort = null; }
  if (snapTimer) { clearInterval(snapTimer); snapTimer = null; }
  if (mseObj) { try { mseObj.endOfStream(); } catch (e) {} mseObj = null; }
  const v = $('dashVideo');
  if (v) { try { v.pause(); } catch (e) {} v.removeAttribute('src'); }
  const img = $('dashSnap');
  if (img) { img.onerror = null; img.removeAttribute('src'); img.style.display = 'none'; }
  if (previewObjectURL) { URL.revokeObjectURL(previewObjectURL); previewObjectURL = ''; }
}

document.addEventListener('visibilitychange', () => {
  if (currentView !== 'dashboard' || !status.preview) return;
  if (document.hidden && status.preview.kind === 'usb') stopPreview();
  if (!document.hidden && (status.preview.kind === 'usb' || activePreviewKey === null)) startPreview(status.preview);
});
window.addEventListener('pagehide', stopPreview);

// ---- network access toggle (Settings view) ----
async function wireNetAccess() {
  const cb = $('netAccess');
  if (!cb) return;
  try {
    const data = await api('/api/bootstrap');
    cb.checked = data.settings.allowNetworkAccess !== false;
  } catch (e) { cb.checked = true; }
  $('netAccessState').textContent = cb.checked ? 'Currently ON.' : 'Currently OFF (this PC only).';
  cb.onchange = async () => {
    const r = await api('/api/network-access', { allow: cb.checked });
    $('netAccessState').textContent = r.ok
      ? (cb.checked ? 'Now ON — the web server restarted on all network addresses.' : 'Now OFF — the web server restarted on this PC only.')
      : ('Change failed: ' + (r.error || 'unknown'));
  };
}

// ---- start on login toggle (Settings view, v2.4.0) ----
// The checkbox is initialised from the editor-settings load (see
// loadEditorSettings); this wires the change. The server applies
// the Windows startup entry FIRST and only then saves the setting,
// so a failure comes back as an error: the checkbox is put back to
// where it was and the message is shown right here, in plain sight.
async function wireStartOnLogin() {
  const cb = $('startOnLogin');
  if (!cb) return;
  const setText = () => { $('startOnLoginState').textContent = cb.checked ? 'Currently ON — starts minimized in the tray.' : 'Currently OFF.'; };
  if (settings) { cb.checked = settings.startOnLogin === true; setText(); }
  cb.onchange = async () => {
    const prev = !cb.checked;
    const r = await api('/api/start-on-login', { enabled: cb.checked });
    if (!r.ok) {
      cb.checked = prev;
      $('startOnLoginState').textContent = 'Change failed: ' + (r.error || 'unknown');
      return;
    }
    if (settings) settings.startOnLogin = cb.checked;
    setText();
  };
}

// ---- PTZ Deck Touch relay settings (Settings view, v3.11.0) ----
// The fields initialise from the editor-settings load; Apply posts
// the whole section to /api/relay, which applies it immediately
// (listeners restart) and answers with the honest relay status —
// enabled is not the same as connected, and the state line says
// which one it is.
function wireRelay() {
  const cb = $('relayEnabled');
  if (!cb) return;
  const r = (settings && settings.relay) || {};
  cb.checked = r.enabled === true;
  $('relayPort').value = r.listenPort || '';
  $('relayTouchHost').value = r.touchHost || '';
  $('relaySerialPort').value = r.serialPort || '';
  $('relaySerialBaud').value = r.serialBaud || '';
  const showState = (st) => {
    if (!st) { $('relayState').textContent = cb.checked ? 'Currently ON.' : 'Currently OFF.'; return; }
    let s = st.enabled ? 'ON' : 'OFF';
    if (st.enabled) {
      s += st.connected ? ' — a Touch input is connected.' : (st.listening ? ' — listening, no Touch connected yet.' : ' — starting…');
      if (st.lastError) s += ' Last problem: ' + st.lastError;
    }
    $('relayState').textContent = 'Currently ' + s;
  };
  showState(status && status.relay);
  $('relayApply').onclick = async () => {
    const body = {
      enabled: cb.checked,
      listenPort: parseInt($('relayPort').value || '0', 10),
      touchHost: $('relayTouchHost').value.trim(),
      serialPort: $('relaySerialPort').value.trim(),
      serialBaud: parseInt($('relaySerialBaud').value || '0', 10),
    };
    const resp = await api('/api/relay', body);
    if (!resp.ok) {
      $('relayApplyResult').textContent = 'Apply failed: ' + (resp.error || 'unknown');
      return;
    }
    if (settings) settings.relay = { ...(settings.relay || {}), ...body };
    if (resp.relay) status.relay = resp.relay;
    showState(resp.relay);
    $('relayApplyResult').textContent = 'Applied.';
  };
}

// ---- Number Pad Mode toggle + assistant button (v2.5.0) ----
// The toggle posts to its own endpoint, which applies it
// IMMEDIATELY (the hook installs/uninstalls at once — it does not
// wait for "Save all settings") and answers with the honest
// capture status, which the state line then shows.
async function wireNumPad() {
  const cb = $('npEnabled');
  if (!cb) return;
  if (settings && settings.numPad) cb.checked = settings.numPad.enabled === true;
  updateNumPadState();
  cb.onchange = async () => {
    const r = await api('/api/numpad', { enabled: cb.checked });
    if (settings && settings.numPad) settings.numPad.enabled = cb.checked;
    if (r && r.numPad) status.numPad = r.numPad;
    if (r && !r.ok) cb.checked = !cb.checked;
    updateNumPadState();
  };
  const btn = $('npAssistantBtn');
  if (btn) btn.onclick = async () => { await api('/api/numpad-assistant', {}); };
}

// v2 boot: once the classic init() has loaded settings, draw the
// live grids, open the dashboard, and wire the network toggle.
(async function v2boot() {
  for (let i = 0; i < 50 && !settings; i++) await new Promise(r => setTimeout(r, 200));
  if (!settings) return;
  const fv = $('footVersion'); if (fv && status.version) fv.textContent = 'Version ' + status.version;
  renderLiveGrids();
  wireNetAccess();
  wireStartOnLogin();
  wireNumPad();
  wireRelay();
  wireUniversalDeck();
  showView('dashboard');
})();

// ---- VSDinside / Mirabox stream docks (v3.9.0) ----
// The connected line, the unknown-deck notice and the built-in
// model list come from /api/status (refreshed every 5 s). The
// declaration form posts to its own endpoint, which saves
// immediately; "Save all settings" never touches declarations.
function hex4(n) { return (n >>> 0).toString(16).toUpperCase().padStart(4, '0'); }

function renderStreamDockPanel() {
  const conn = $('sdockConnected');
  if (!conn) return;
  const sd = status.streamDock || {};
  if (sd.connected) {
    let txt = 'Connected: ' + (sd.model || 'stream dock');
    if (sd.universal) txt += ' (your Universal declaration)';
    else if (sd.verified) txt += ' (built-in profile, bench-verified)';
    else if (sd.profileId) txt += ' (built-in profile from public data, not bench-verified)';
    if (sd.touchStrip) txt += sd.stripDisplay ? ' - touch strip display enabled' : ' - touch strip input only';
    if (sd.needsModeSwitch) txt += ' - note: this model boots into a built-in layer and needs a mode-switch command Lite does not send yet';
    conn.textContent = txt;
  } else {
    conn.textContent = 'No VSDinside / Mirabox deck connected.';
  }
  const unk = $('sdockUnknown');
  if (unk) {
    const list = sd.unknownDecks || [];
    unk.innerHTML = '';
    for (const u of list) {
      const span = document.createElement('span');
      span.textContent = 'Detected an unknown deck (' + u.vid + ':' + u.pid + (u.serial ? ', serial ' + u.serial : '') + ') - no built-in profile and no declaration yet. ';
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.textContent = 'Declare this deck';
      btn.onclick = () => {
        $('udVid').value = u.vid; $('udPid').value = u.pid;
        if (u.serial) $('udSerial').value = u.serial;
        $('udName').focus();
      };
      unk.appendChild(span); unk.appendChild(btn); unk.appendChild(document.createElement('br'));
    }
  }
  const prof = $('sdockProfiles');
  if (prof && !prof.dataset.done && status.streamDockProfiles) {
    prof.dataset.done = '1';
    prof.innerHTML = '';
    for (const pr of status.streamDockProfiles) {
      const div = document.createElement('div');
      div.className = 'note';
      div.textContent = pr.name + ' - ' + pr.lcd + ' picture keys (' + pr.keySize + 'px), ' +
        pr.plain + ' plain, ' + pr.knobs + ' knobs' + (pr.touchStrip ? ', touch strip' : '') +
        (pr.sideScreen ? ', side screen (not painted)' : '') + ' - ' +
        (pr.verified ? 'bench-verified' : 'from public data, not bench-verified') +
        ' - IDs: ' + pr.usbIds.join(', ');
      prof.appendChild(div);
    }
  }
  renderUniversalDeckList();
}

function renderUniversalDeckList() {
  const el = $('udList');
  if (!el || !settings) return;
  const list = settings.universalDecks || [];
  el.innerHTML = '';
  for (const u of list) {
    const div = document.createElement('div');
    div.className = 'note';
    div.textContent = (u.name || 'Universal deck') + ' - ' + hex4(u.vid) + ':' + hex4(u.pid) +
      (u.serial ? ' serial ' + u.serial : '') + ' - picture ' + u.lcdRows + 'x' + u.lcdCols +
      ', plain ' + u.plainRows + 'x' + u.plainCols + ', ' + u.knobs + ' knobs' +
      (u.touch ? ', touch' : '') + ', key size ' + (u.keySize || 64) + 'px. ';
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.textContent = 'Delete';
    btn.onclick = async () => {
      const r = await api('/api/universal-deck', { action: 'delete', profile: { vid: u.vid, pid: u.pid, serial: u.serial || '' } });
      if (r && r.ok) { settings.universalDecks = r.universalDecks || []; renderUniversalDeckList(); }
    };
    div.appendChild(btn);
    el.appendChild(div);
  }
}

function wireUniversalDeck() {
  const btn = $('udSave');
  if (!btn) return;
  renderStreamDockPanel();
  btn.onclick = async () => {
    const vid = parseInt(($('udVid').value || '').trim(), 16);
    const pid = parseInt(($('udPid').value || '').trim(), 16);
    const st = $('udStatus');
    if (!vid || isNaN(pid)) { st.textContent = 'Enter the vendor and product IDs in hex (Device Manager shows them as VID_xxxx and PID_xxxx).'; return; }
    const profile = {
      vid, pid,
      serial: $('udSerial').value.trim(),
      name: $('udName').value.trim(),
      lcdRows: parseInt($('udLcdRows').value || '0', 10),
      lcdCols: parseInt($('udLcdCols').value || '0', 10),
      plainRows: parseInt($('udPlainRows').value || '0', 10),
      plainCols: parseInt($('udPlainCols').value || '0', 10),
      knobs: parseInt($('udKnobs').value || '0', 10),
      keySize: parseInt($('udKeySize').value || '0', 10),
      touch: $('udTouch').checked,
    };
    const r = await api('/api/universal-deck', { action: 'save', profile });
    if (r && r.ok) {
      settings.universalDecks = r.universalDecks || [];
      st.textContent = 'Saved. If the deck is plugged in, Lite picks it up within a few seconds.';
      renderUniversalDeckList();
    } else {
      st.textContent = 'Save failed: ' + ((r && r.error) || 'unknown error');
    }
  };
}
