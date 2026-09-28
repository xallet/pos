import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  outDir: '../../../../dist/browser-extension',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet',
    description: 'Xallet browser extension - control and command center for digital accounts',
    // `runtime` is an API namespace, not a manifest permission. Firefox rejects
    // it outright and Chrome does not require it for browser.runtime messaging.
    permissions: ['storage', 'tabs', 'activeTab', 'scripting'],
    host_permissions: ['<all_urls>'],
    action: {
      default_title: 'Xallet',
    },
  },
});
