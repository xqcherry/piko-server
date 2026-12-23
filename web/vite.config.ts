import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
export default defineConfig({
  plugins: [vue()],
  publicDir: false,
  build: { outDir: 'public/dist', emptyOutDir: true },
  server: {
    host: '127.0.0.1',
    proxy: { '/admin': 'http://127.0.0.1:9527', '/logo.svg': 'http://127.0.0.1:9527' },
  },
})
