import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Hub',
    description: 'The Hub for Xallet Extensions - An IDE for everyday life',
    permissions: ['storage', 'tabs', 'activeTab', 'scripting', 'runtime'],
    host_permissions: ['<all_urls>'],
    action: {
      default_title: 'Xallet Hub',
    },
  },
});
