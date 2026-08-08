import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  outDir: '../../../dist/browser-extension',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet',
    description: 'Xallet browser extension - control and command center for digital accounts',
    permissions: ['storage', 'tabs', 'activeTab', 'scripting', 'runtime'],
    host_permissions: ['<all_urls>'],
    action: {
      default_title: 'Xallet',
    },
  },
});
