export default defineBackground(() => {
  console.log('Xallet Hub Background Initialized');

  // Spoke Registry: In-memory store of registered spokes
  const spokeRegistry = new Map<string, { name: string; id: string; state: any }>();

  // Identity: Mock for now
  const xalletIdentity = {
    username: 'XalletUser',
    id: 'x-12345',
  };

  // 1. Handle Internal Messages (from Sidebar UI)
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'GET_IDENTITY') {
      sendResponse(xalletIdentity);
    }
    if (message.type === 'GET_ACTIVE_SPOKES') {
      sendResponse(Array.from(spokeRegistry.values()));
    }
    return true;
  });

  // 2. Handle External Messages (from Spoke Extensions)
  browser.runtime.onMessageExternal?.addListener((message, sender, sendResponse) => {
    const spokeId = sender.id;
    if (!spokeId) return;

    if (message.type === 'REGISTER_SPOKE') {
      spokeRegistry.set(spokeId, {
        id: spokeId,
        name: message.payload.name,
        state: message.payload.initialState || {},
      });
      console.log(`Spoke registered: ${message.payload.name} (${spokeId})`);
      sendResponse({ status: 'success', identity: xalletIdentity });
      
      // Notify Sidebar to refresh its list
      browser.tabs.query({}).then(tabs => {
        tabs.forEach(tab => {
          if (tab.id) browser.tabs.sendMessage(tab.id, { type: 'SPOKES_UPDATED' }).catch(() => {});
        });
      });
    }

    if (message.type === 'UPDATE_SPOKE_STATE') {
      const spoke = spokeRegistry.get(spokeId);
      if (spoke) {
        spoke.state = { ...spoke.state, ...message.payload };
        console.log(`State updated for ${spoke.name}:`, spoke.state);
        
        // Notify Sidebar
        browser.tabs.query({}).then(tabs => {
          tabs.forEach(tab => {
             if (tab.id) browser.tabs.sendMessage(tab.id, { type: 'SPOKE_STATE_CHANGED', spokeId, state: spoke.state }).catch(() => {});
          });
        });
        sendResponse({ status: 'success' });
      }
    }

    return true;
  });
});
