import { XalletSpokeSDK } from '@xallet/browser-ext-sdk';

export default defineBackground(() => {
  console.log('Xallet Notes Spoke Initialized');

  const sdk = new XalletSpokeSDK('Notes', { notes: [] });
  let notes: Array<{text: string, url: string}> = [];

  // Handle messages from its own popup
  browser.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'ADD_NOTE') {
      notes.push(message.payload);
      console.log('Note added:', message.payload);
      sdk.updateState({ notes });
      sendResponse({ status: 'success' });
    }
    return true;
  });
});
