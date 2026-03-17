import { XalletHubSDK } from '../../../sdk/src';

export default defineBackground(() => {
  console.log('Xallet Hub Background Initialized');

  // Initialize Hub SDK
  const hub = new XalletHubSDK({
    username: 'XalletUser',
    id: 'x-12345',
  });
});
