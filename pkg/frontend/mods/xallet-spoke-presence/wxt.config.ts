import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-presence',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Presence',
    description: 'Proof of Presence Extension for Xallet',
    permissions: ['geolocation', 'notifications', 'management', 'tabs'],
    externally_connectable: {
      matches: ['*://*/*'],
    },
    web_accessible_resources: [
      {
        resources: ['entrypoints/presence-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
