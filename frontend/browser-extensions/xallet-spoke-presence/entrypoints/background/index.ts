export default defineBackground(() => {
  console.log('Xallet Presence Spoke Initialized');

  // We'll need the Hub's extension ID in production.
  // For development, we can try to find it by its name or use a hardcoded dev ID if known.
  // Here, we'll implement a simple "ping" mechanism or assume a known ID for demo purposes.
  const HUB_EXTENSION_ID = 'YOUR_HUB_EXTENSION_ID_HERE'; // In dev, WXT might give a stable ID

  async function registerWithHub() {
    console.log('Attempting to register with Xallet Hub...');
    
    // In a real hub-spoke model, we might broadcast a message or try to send to specific common dev IDs.
    // For this prototype, let's simulate the logic of sending a registration message.
    try {
      // browser.runtime.sendMessage(HUB_EXTENSION_ID, { 
      //   type: 'REGISTER_SPOKE', 
      //   payload: { name: 'Presence' } 
      // });
      console.log('Spoke registration request prepared.');
    } catch (e) {
      console.error('Failed to register with Hub:', e);
    }
  }

  // Handle messages from the Hub
  browser.runtime.onMessageExternal?.addListener((message, sender, sendResponse) => {
    if (message.type === 'SPOKE_PING') {
      sendResponse({ status: 'active', name: 'Presence' });
    }
  });

  registerWithHub();
});
