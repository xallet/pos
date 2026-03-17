import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  extensionApi: 'chrome',
  manifest: {
    name: 'Xallet Spoke: Presence',
    description: 'Proof of Presence Extension for Xallet',
    permissions: ['geolocation', 'notifications', 'management', 'tabs'],
    // In production, we would restrict this to the Hub's ID
    externally_connectable: {
      matches: ['*://*/*'],
    },
  },
});
