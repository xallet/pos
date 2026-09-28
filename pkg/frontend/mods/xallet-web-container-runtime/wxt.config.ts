import { defineConfig } from 'wxt';

// See https://wxt.dev/api/config.html
export default defineConfig({
  outDir: '../../../../dist/xallet-web-container-runtime',
  extensionApi: 'chrome',
  modules: ['@wxt-dev/module-react'],
  manifest: {
    name: 'Xallet Spoke: WebContainer Runtime',
    description: 'A WebContainer-powered Node.js runtime for the Xallet IDE',
    permissions: ['management', 'tabs', 'activeTab'],
    
    // 1. Mandatory CSP for WebContainers (Wasm + Eval)
    content_security_policy: {
        extension_pages: "script-src 'self' 'wasm-unsafe-eval'; object-src 'self'"
    },

    // 2. Enable Cross-Origin Isolation for SharedArrayBuffer
    // This allows the extension page to become a "cross-origin isolated" context
    cross_origin_opener_policy: {
        value: "same-origin"
    },
    cross_origin_embedder_policy: {
        value: "require-corp"
    },

    web_accessible_resources: [
      {
        resources: ['entrypoints/runtime-ui/index.html'],
        matches: ['<all_urls>'], // Allows Hub to embed the UI
      },
    ],
  },
});
