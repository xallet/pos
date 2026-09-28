import { defineConfig } from 'wxt';

export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-content-blocker',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Content Blocker',
    description: 'uBlock Origin-powered content and tracker blocking with custom controls',
    permissions: [
      'management',
      'tabs',
      'activeTab',
      'storage',
      'webRequest',
      'declarativeNetRequest',
      'declarativeNetRequestWithHostAccess',
    ],
    host_permissions: ['<all_urls>'],
    web_accessible_resources: [
      {
        resources: ['entrypoints/blocker-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
