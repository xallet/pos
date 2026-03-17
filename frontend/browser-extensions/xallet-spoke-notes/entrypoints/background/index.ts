export default defineBackground(() => {
  console.log('Xallet Notes Spoke Initialized');

  let hubId: string | null = null;
  let notes: Array<{text: string, url: string}> = [];

  async function discoverHub() {
    const extensions = await browser.management.getAll();
    const hub = extensions.find(ext => ext.name === 'Xallet Hub' && ext.enabled);
    if (hub) {
      hubId = hub.id;
      registerWithHub();
    }
  }

  async function registerWithHub() {
    if (!hubId) return;
    try {
      await browser.runtime.sendMessage(hubId, {
        type: 'REGISTER_SPOKE',
        payload: { 
            name: 'Notes',
            initialState: { notes: [] }
        }
      });
    } catch (e) {
      console.error('Registration failed:', e);
    }
  }

  async function updateHubState() {
    if (!hubId) return;
    try {
      await browser.runtime.sendMessage(hubId, {
        type: 'UPDATE_SPOKE_STATE',
        payload: { notes }
      });
    } catch (e) {
       console.error('Failed to update hub state:', e);
    }
  }

  // Handle messages from its own popup
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'ADD_NOTE') {
      notes.push(message.payload);
      console.log('Note added:', message.payload);
      updateHubState();
      sendResponse({ status: 'success' });
    }
    return true;
  });

  discoverHub();
  setInterval(discoverHub, 10000);
});
