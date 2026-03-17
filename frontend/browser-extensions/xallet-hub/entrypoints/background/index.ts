export default defineBackground(() => {
  console.log('Xallet Hub Background Initialized');

  // Spoke Registry: In-memory store of registered spokes
  const spokeRegistry = new Map<string, { name: string; id: string }>();

  // Identity: Mock for now
  const xalletIdentity = {
    username: 'XalletUser',
    id: 'x-12345',
  };

  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'REGISTER_SPOKE') {
      const spokeId = sender.id;
      if (spokeId) {
        spokeRegistry.set(spokeId, {
          id: spokeId,
          name: message.payload.name,
        });
        console.log(`Spoke registered: ${message.payload.name} (${spokeId})`);
        sendResponse({ status: 'success', identity: xalletIdentity });
      }
    }

    if (message.type === 'GET_IDENTITY') {
      sendResponse(xalletIdentity);
    }

    return true; // Keep message channel open for async response
  });
});
