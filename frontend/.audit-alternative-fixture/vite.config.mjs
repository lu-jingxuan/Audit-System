import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { join, sep } from 'node:path'
import { tmpdir } from 'node:os'
import { fileURLToPath } from 'node:url'
export default defineConfig({
  cacheDir: join(tmpdir(), 'audit-alternative-vite-cache'),
  optimizeDeps: { entries: ['.audit-alternative-fixture/index.html'] },
  plugins: [vue(), {
    name: 'audit-alternative-fixture', enforce: 'pre',
    resolveId(source) {
      if (source.endsWith('/bindings/audit-system/backend/app/workbench')) return fileURLToPath(new URL('./mock.js', import.meta.url)).split(sep).join('/')
    },
  }],
  server: {host: '127.0.0.1', port: 5174, strictPort: true},
})
