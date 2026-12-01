import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The production build is written into the Go server's embed directory,
// so `go build` produces a single binary that serves the UI.
export default defineConfig({
  plugins: [vue()],
  build: {
    outDir: '../server/webdist',
    emptyOutDir: true,
  },
  server: {
    // During `npm run dev`, forward API calls to the running Go server.
    // ws: true lets the LSP WebSocket (/api/lsp) pass through the dev proxy.
    proxy: { '/api': { target: 'http://127.0.0.1:8765', ws: true } },
  },
})
