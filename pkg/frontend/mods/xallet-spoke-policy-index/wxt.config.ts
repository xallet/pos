import { defineConfig } from 'wxt';

export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-policy-index',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Policy Index',
    description: 'Indexes visited sites and tracks privacy, terms, and cookie policy pages for Xallet.',
    permissions: ['storage', 'tabs', 'activeTab', 'scripting', 'management'],
    host_permissions: ['<all_urls>'],
    action: {
      default_title: 'Xallet Policy Index',
    },
    web_accessible_resources: [
      {
        resources: ['entrypoints/policy-index-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
