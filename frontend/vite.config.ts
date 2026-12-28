import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  base: './',
  cacheDir: process.env.WAILS_VITE_PORT ? 'node_modules/.vite-wails' : 'node_modules/.vite',
  plugins: [vue()],
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 5173,
    strictPort: true,
  },
})

