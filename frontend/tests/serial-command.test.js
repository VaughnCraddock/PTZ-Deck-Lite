'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const component = fs.readFileSync(path.join(__dirname, '../components/serial-command.js'), 'utf8');

function editor() {
  const elements = {};
  for (const phase of ['Down', 'Up']) {
    for (const suffix of ['', 'Custom', 'CustomLabel']) elements['bSerial' + phase + suffix] = { value: '', hidden: false };
  }
  elements.bSerialEnc = { value: 'text' };
  elements.bSerialEol = { value: 'lf', disabled: false };
  const context = vm.createContext({ document: { getElementById: id => elements[id] } });
  vm.runInContext(component, context);
  return { elements, context };
}

test('text presets and one-shot releases round trip', () => {
  const { elements, context } = editor();
  context.setSerialCommand('Down', 'REV', 'text');
  context.setSerialCommand('Up', 'STOP', 'text');
  assert.equal(elements.bSerialDown.value, 'REV');
  assert.equal(elements.bSerialDownCustomLabel.hidden, true);
  assert.equal(context.readSerialCommand('Down', 'text'), 'REV');
  assert.equal(context.readSerialCommand('Up', 'text'), 'STOP');
  context.setSerialCommand('Up', '', 'text');
  assert.equal(elements.bSerialUp.value, '');
  assert.equal(context.readSerialCommand('Up', 'text'), '');
});

test('custom commands and existing hex values are preserved', () => {
  const { elements, context } = editor();
  context.setSerialCommand('Down', '81 01 ff', 'hex');
  assert.equal(elements.bSerialDown.value, 'custom');
  assert.equal(elements.bSerialDownCustomLabel.hidden, false);
  assert.equal(context.readSerialCommand('Down', 'hex'), '81 01 ff');
  context.setSerialCommand('Up', 'custom', 'text');
  assert.equal(context.readSerialCommand('Up', 'text'), 'custom');
  elements.bSerialUp.value = 'FWD';
  context.updateSerialCustom('Up');
  assert.equal(elements.bSerialUpCustomLabel.hidden, true);
});

test('hex presets use ASCII bytes and disable line endings', () => {
  const { elements, context } = editor();
  context.setSerialCommand('Down', '46 57 44', 'hex');
  assert.equal(elements.bSerialDown.value, 'FWD');
  assert.equal(context.readSerialCommand('Down', 'hex'), '46 57 44');
  elements.bSerialUp.value = 'STOP';
  assert.equal(context.readSerialCommand('Up', 'hex'), '53 54 4F 50');
  elements.bSerialEnc.value = 'hex';
  context.updateSerialFormat();
  assert.equal(elements.bSerialEol.disabled, true);
  elements.bSerialEnc.value = 'text';
  context.updateSerialFormat();
  assert.equal(elements.bSerialEol.disabled, false);
  assert.equal(context.readSerialCommand('Down', 'text'), 'FWD');
});
