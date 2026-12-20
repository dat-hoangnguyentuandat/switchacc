import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: '../ui/webui/dist',
    emptyOutDir: true,
    assetsInlineLimit: 100000,
  },
});
