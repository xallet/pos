import { defineConfig } from 'wxt';

export default defineConfig({
  outDir: '../../../../dist/xallet-spoke-nodepod-runtime',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: Nodepod Runtime',
    description: 'A Nodepod-powered Node.js runtime for the Xallet IDE',
    permissions: ['management', 'tabs', 'activeTab'],
    // Nodepod might also require COOP/COEP depending on its implementation
    // For now, we'll include them for consistency with WebContainer
    cross_origin_opener_policy: {
        value: "same-origin"
    },
    cross_origin_embedder_policy: {
        value: "require-corp"
    },
    web_accessible_resources: [
      {
        resources: ['entrypoints/runtime-ui/index.html'],
        matches: ['<all_urls>'],
      },
    ],
  },
});
