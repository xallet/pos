import { defineConfig } from 'wxt';

export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-provisioner',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Provisioner',
    description: 'Agentic automation for account creation and management',
    permissions: ['management', 'tabs', 'activeTab', 'scripting', 'storage'],
    host_permissions: ['<all_urls>'],
    web_accessible_resources: [
      {
        resources: ['entrypoints/provisioner-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
