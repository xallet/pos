import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-notes',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Notes',
    description: 'Personal Notes Spoke for Xallet',
    permissions: ['storage', 'management', 'tabs', 'activeTab'],
    action: {
      default_title: 'Add Xallet Note',
    },
  },
});
