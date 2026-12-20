'use strict';

// The mic stand commands are text. In hex mode, send their ASCII bytes.
const SERIAL_PRESET_HEX = { FWD: '46 57 44', REV: '52 45 56', STOP: '53 54 4F 50' };

function serialCommandControls(phase) {
  const id = 'bSerial' + phase;
  return {
    select: document.getElementById(id),
    custom: document.getElementById(id + 'Custom'),
    label: document.getElementById(id + 'CustomLabel'),
  };
}

function updateSerialCustom(phase) {
  const { select, label } = serialCommandControls(phase);
  label.hidden = select.value !== 'custom';
}

function setSerialCommand(phase, value, encoding) {
  const { select, custom } = serialCommandControls(phase);
  const command = Object.keys(SERIAL_PRESET_HEX).find(key =>
    value === (encoding === 'hex' ? SERIAL_PRESET_HEX[key] : key));
  select.value = !value ? '' : (command || 'custom');
  custom.value = select.value === 'custom' ? value : '';
  updateSerialCustom(phase);
}

function readSerialCommand(phase, encoding) {
  const { select, custom } = serialCommandControls(phase);
  if (select.value === 'custom') return custom.value;
  return encoding === 'hex' ? (SERIAL_PRESET_HEX[select.value] || '') : select.value;
}

function updateSerialFormat() {
  document.getElementById('bSerialEol').disabled = document.getElementById('bSerialEnc').value === 'hex';
}
