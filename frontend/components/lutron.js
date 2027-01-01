'use strict';

class LutronPanel {
  labels = { 'lutron-toggle': 'Lutron · Toggle', 'lutron-on': 'Lutron · Turn on', 'lutron-off': 'Lutron · Turn off' };
  enabled = false;
  lights = [];
  busy = false;

  constructor() {
    const el = id => document.getElementById(id);
    el('lutronEnabled').onchange = e => this.send('enable', { enabled: e.target.checked });
    el('lutronFind').onclick = () => this.send('find');
    el('lutronPair').onclick = () => this.send('pair', { address: el('lutronIP').value.trim() });
    for (const mode of ['On', 'Off']) {
      el('lutron' + mode).onclick = () => this.send('test', {
        zone: el('lutronTestZone').value, action: 'lutron-' + mode.toLowerCase()
      });
    }
  }

  async send(operation, params = {}) {
    if (this.busy) return;
    this.busy = true;
    const result = $('lutronResult');
    result.textContent = operation === 'find' ? 'Searching the local network…' : '';
    $('lutronEnabled').disabled = true;
    try {
      const r = await api('/api/lutron', { operation, ...params });
      if (!r.ok) throw new Error(r.error);
      status.lutron = r.status;
      this.update(r.status);
      if (operation === 'find') {
        const ips = r.addresses || [];
        $('lutronHubs').replaceChildren(...ips.map(ip => new Option(ip, ip)));
        $('lutronIP').value = ips.length === 1 ? ips[0] : '';
        result.textContent = ips.length === 0 ? 'No hub found. Enter its IP address manually.'
          : ips.length === 1 ? 'Hub found. Click Pair hub to continue.' : 'Select a hub from the IP list.';
      }
      if (operation === 'test') result.textContent = 'Command sent.';
    } catch (e) {
      result.textContent = e.message;
    } finally {
      this.busy = false;
      $('lutronEnabled').checked = this.enabled;
      $('lutronEnabled').disabled = false;
    }
  }

  fill(select, id, test = false) {
    const options = this.lights.map(l => new Option(l.name + (test && l.on != null ? (l.on ? ' · On' : ' · Off') : ''), l.id));
    if (id && !this.lights.some(l => l.id === id)) options.push(new Option('Unavailable · Zone ' + id, id));
    if (!test) options.unshift(new Option(this.lights.length ? 'Select a light' : 'Pair a hub to load lights', ''));
    select.replaceChildren(...options);
    if (id) select.value = id;
  }

  update(s = {}) {
    if (this.last === JSON.stringify(s)) return;
    this.last = JSON.stringify(s);
    const changed = this.enabled !== !!s.enabled;
    this.enabled = !!s.enabled;
    this.lights = s.lights || [];
    $('lutronEnabled').checked = this.enabled;
    $('lutronControls').hidden = !this.enabled;
    $('lutronStatus').textContent = s.message || '';
    if (!$('lutronIP').value && s.address) $('lutronIP').value = s.address;
    $('lutronPair').disabled = $('lutronFind').disabled = !!s.pairing;
    $('lutronTests').hidden = !s.connected || !this.lights.length;
    const test = $('lutronTestZone');
    this.fill(test, this.lights.some(l => l.id === test.value) ? test.value : '', true);
    const select = $('bActionType');
    if (changed) {
      const wasLight = !!this.labels[select.value];
      if (this.enabled) {
        for (const [type, label] of Object.entries(this.labels)) select.add(new Option(label, type));
      } else {
        for (const opt of [...select.options]) if (this.labels[opt.value]) opt.remove();
      }
      if (wasLight || this.labels[currentButton().action.type]) this.load(currentButton().action);
      this.rows();
    }
    this.fill($('bLutronZone'), $('bLutronZone').value);
    // Refresh images in place so a held virtual key keeps pointer capture.
    for (const img of document.querySelectorAll('img[src^="/api/preview/"]')) {
      const key = Number(img.getAttribute('src').split('/').pop().split('?')[0]);
      if (this.labels[settings.buttons.find(b => b.key === key)?.action?.type]) {
        img.src = '/api/preview/' + key + '?v=' + (++previewVer);
      }
    }
  }

  load(action) {
    $('bActionType').value = action.type || 'none';
    this.fill($('bLutronZone'), action.lutronZone);
  }

  rows() {
    $('rowLutron').hidden = !this.enabled || !this.labels[$('bActionType').value];
  }

  validate() {
    const type = $('bActionType').value;
    if (!type || (this.labels[type] && !$('bLutronZone').value)) {
      $('edMsg').textContent = type ? 'Select a Lutron light first.' : 'Enable Lutron or choose another action.';
      return false;
    }
    return true;
  }
}

const lutron = new LutronPanel();
