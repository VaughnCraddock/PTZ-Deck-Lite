'use strict';

// Control uses one network endpoint or UVC device. USB video is optional
// and shares the device field with UVC only when UVC control is selected.
class CameraPicker {
  protocols = {
    'ptzoptics-http': ['camIp', 'camPort', 80, 'HTTP'],
    'visca-ip': ['vipIp', 'vipPort', 52381, 'VISCA'],
    'onvif': ['onfIp', 'onfPort', 80, 'ONVIF']
  };
  found = [];
  usb = [];
  loaded = false;
  saved = null;

  bind() {
    $('findNetworkCameras').onclick = () => {
      $('scanPanel').scrollIntoView({ block: 'center' });
      $('scanBtn').focus({ preventScroll: true });
    };
    $('findUsbCameras').onclick = () => this.findUSB();
    $('camUsbPreview').onchange = () => this.sync();
    $('followCamera').onclick = () => {
      this.follow();
      this.sync();
      $('camTestResult').textContent = 'Click Use this camera now to apply the preview.';
    };
    $('camType').onchange = () => {
      settings.camera.type = $('camType').value;
      this.follow();
      this.sync();
      renderCamPanel();
    };
    $('camDevice').onchange = () => {
      const target = this.targets.get($('camDevice').value);
      if (target) this.choose(target);
    };
    $('camPreviewDevice').onchange = () => {
      $('camDeviceCustom').value = $('camPreviewDevice').value;
      this.sync();
    };
    for (const id of ['camDeviceCustom','camIp','camPort','vipIp','vipPort','onfIp','onfPort']) {
      $(id).oninput = () => {
        if (id !== 'camDeviceCustom') this.follow();
        this.sync();
      };
    }
  }

  // A main-camera selection owns both control and video. An explicit
  // preview override can still be made afterwards without changing PTZ.
  follow() {
    const type = $('camType').value;
    if (type === 'huddlecam-uvc') {
      $('camUsbPreview').checked = true;
      return;
    }
    if (!this.protocols[type]) return;
    $('camUsbPreview').checked = false;
    const [address, port, fallback] = this.protocols[type];
    const ip = $(address).value.trim();
    const target = this.found.find(c => c.ip === ip && c.type === type);
    const httpPort = Number($(port).value) || fallback;
    const snapshot = 'http://' + ip + (httpPort === 80 ? '' : ':' + httpPort) + '/snapshot.jpg';
    const defaultURL = type === 'ptzoptics-http' ? snapshot : 'rtsp://' + ip + ':554/live/av1';
    $('camPreviewUrl').value = ip ? target?.preview || defaultURL : '';
  }

  remember(camera) {
    if (this.protocols[camera.type]) {
      this.saved = { type: camera.type, ip: camera.ip, port: camera.port, name: camera.name };
    }
    this.sync();
  }

  // A web page alone doesn't identify a PTZ camera. Keep generic web
  // devices in the full scan table for manual selection.
  fromScan(r) {
    const protocols = r.protocols || [];
    const types = [];
    if (protocols.includes('onvif')) types.push('onvif');
    if (protocols.includes('visca-ip')) types.push('visca-ip');
    if (r.likelyPtzOptics || (protocols.includes('rtsp') && protocols.includes('http'))) types.push('ptzoptics-http');
    return types.map(type => ({
      type, ip: r.ip, name: r.cameraName || r.model || r.title,
      port: (type === 'visca-ip' ? r.viscaPort : type === 'onvif' ? r.onvifPort : 80) || this.protocols[type][2],
      preview: type === 'ptzoptics-http' && r.likelyPtzOptics ? ''
        : r.streamUrls?.find(url => url.endsWith('/live/av1')) || r.streamUrls?.[0]
    }));
  }

  scanned(results) {
    this.found = results.flatMap(r => this.fromScan(r));
    this.sync();
  }

  choose(target) {
    if (target === this.saved && target.ip === settings.camera.ip && target.ip !== $('camIp').value.trim()) {
      // Restore the saved login and stream when cancelling a pending host change.
      for (const id of ['camUser','onfUser']) $(id).value = settings.camera.username || '';
      for (const id of ['camPass','onfPass']) $(id).value = settings.camera.password || '';
      $('camStreamUser').value = settings.camera.streamUsername || '';
      $('camStreamPass').value = settings.camera.streamPassword || '';
      $('camPreviewUrl').value = settings.camera.previewUrl || '';
      $('camIp').value = target.ip;
    }
    if (target.type === 'huddlecam-uvc') {
      $('camDeviceCustom').value = target.path;
      $('camName').value = target.label || '';
    } else {
      const [, port, defaultPort] = this.protocols[target.type];
      if (target.ip !== $('camIp').value.trim()) {
        // Never forward the previous camera's login to a newly selected host.
        for (const id of ['camUser','camPass','onfUser','onfPass','camStreamUser','camStreamPass']) $(id).value = '';
        $('camPreviewUrl').value = '';
      }
      for (const [field] of Object.values(this.protocols)) $(field).value = target.ip;
      $(port).value = target.port || defaultPort;
      $('camName').value = target.name || target.ip;
    }
    $('camType').value = target.type;
    $('camType').onchange();
    $('camTestResult').textContent = 'Click Use this camera now to apply the selection.';
  }

  sync() {
    const type = $('camType').value;
    const uvc = type === 'huddlecam-uvc';
    const video = $('camUsbPreview').checked;
    $('networkPreviewFields').hidden = video;
    $('usbPreviewHelp').hidden = !video;
    $('usbPreviewPicker').hidden = uvc;
    $('followCamera').hidden = !uvc && !this.protocols[type];
    updateCamLink();

    const picker = $('camDevice');
    const preview = $('camPreviewDevice');
    const network = document.createElement('optgroup');
    network.label = 'Network cameras';
    const usb = document.createElement('optgroup');
    usb.label = 'USB cameras';
    this.targets = new Map();
    const addNetwork = camera => {
      if (!camera?.ip || !this.protocols[camera.type]) return '';
      const [, , fallback, protocol] = this.protocols[camera.type];
      const endpoint = camera.ip + ':' + (camera.port || fallback);
      const key = camera.type + '/' + endpoint;
      if (!this.targets.has(key)) {
        this.targets.set(key, camera);
        const name = camera.name && camera.name !== camera.ip ? camera.name + ' · ' : '';
        network.append(new Option(name + endpoint + ' (' + protocol + ')', key));
      }
      return key;
    };
    addNetwork(this.saved);
    this.found.forEach(addNetwork);
    let selected = '';
    if (this.protocols[type]) {
      const [ip, port] = this.protocols[type];
      selected = addNetwork({ type, ip: $(ip).value.trim(), port: Number($(port).value), name: $('camName').value });
    }
    const path = $('camDeviceCustom').value.trim();
    preview.replaceChildren(new Option('Choose a USB camera', ''));
    const devices = [...this.usb];
    if (path && !devices.some(d => d.path === path)) devices.push({ path, label: 'Saved USB device · ' + path });
    for (const device of devices) {
      const duplicate = devices.some(other => other.path !== device.path && other.label === device.label);
      const label = duplicate ? device.label + ' (' + device.path + ')' : device.label;
      const key = 'usb/' + device.path;
      this.targets.set(key, { ...device, type: 'huddlecam-uvc' });
      usb.append(new Option(label, key));
      preview.add(new Option(label, device.path));
      if (uvc && path === device.path) selected = key;
    }
    preview.value = path;
    const manual = new Option('Manual setup', '');
    manual.disabled = true;
    picker.replaceChildren(manual);
    if (network.childElementCount) picker.append(network);
    if (usb.childElementCount) picker.append(usb);
    picker.value = selected;
    if ((uvc || video) && !this.loaded) this.findUSB();
  }

  async findUSB() {
    const button = $('findUsbCameras'), message = $('usbScanStatus');
    if (button.disabled) return;
    button.disabled = true;
    message.textContent = 'Looking for USB cameras…';
    try {
      const r = await api('/api/uvc-devices');
      if (r.error || !Array.isArray(r.devices)) throw new Error(r.error || 'Invalid device list');
      this.usb = r.devices;
      this.loaded = true;
      this.sync();
      message.textContent = this.usb.length ? 'USB cameras found: ' + this.usb.length : 'No USB cameras found.';
    } catch (err) {
      message.textContent = 'Could not list USB cameras: ' + err.message;
    } finally {
      button.disabled = false;
    }
  }
}

const cameraPicker = new CameraPicker();
