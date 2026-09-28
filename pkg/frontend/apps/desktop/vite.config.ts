import { resolve } from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: resolve(__dirname, '../../../..', 'dist', 'desktop', 'web'),
    emptyOutDir: true,
  },
  server: {
    strictPort: true,
    port: 5190,
  },
});
