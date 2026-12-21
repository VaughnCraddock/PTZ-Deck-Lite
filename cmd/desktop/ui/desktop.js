const byId = id => document.getElementById(id);

byId('restartApp').onclick = async function () {
  this.disabled = true;
  this.textContent = 'Restarting...';
  try {
    const response = await fetch('/desktop/restart', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    if (!response.ok) throw new Error();
  } catch {
    this.disabled = false;
    this.textContent = 'Restart app';
    window.alert('Could not restart PTZ Deck Lite. Please try again.');
  }
};

function setConnection(id, description, state) {
  const element = byId(id);
  element.textContent = description;
  element.dataset.state = state;
}

document.addEventListener('ptz-status', ({ detail: status }) => {
  const { deck, camera, cameraTest, switcher } = status;
  byId('deckMode').textContent = deck.connected ? 'Hardware connected' : 'Simulation mode';
  byId('cameraName').textContent = camera.name || '';
  setConnection('cameraConnection', cameraTest ? (cameraTest.ok ? 'Connected' : 'No response') : 'Checking…',
    cameraTest ? (cameraTest.ok ? 'ready' : 'warning') : 'idle');
  setConnection('deckConnection', deck.connected ? deck.model : 'No device detected', deck.connected ? 'ready' : 'idle');
  const switcherState = switcher.connected ? (switcher.productName || 'Connected')
    : !switcher.address ? 'Unconfigured' : switcher.enabled ? 'Disconnected' : 'Disabled';
  setConnection('switcherConnection', switcherState, switcher.connected ? 'ready' : 'idle');
});

byId('expandDeck').addEventListener('click', () => document.querySelector('[data-view="buttons"]').click());
