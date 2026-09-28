import { defineConfig } from 'wxt';

export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-browser-use',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Browser Use',
    description: 'Browser automation capability host for Xallet services',
    permissions: ['management', 'tabs', 'activeTab', 'scripting'],
    host_permissions: ['<all_urls>'],
    externally_connectable: {
      matches: ['*://*/*'],
    },
    web_accessible_resources: [
      {
        resources: ['entrypoints/browser-use-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
