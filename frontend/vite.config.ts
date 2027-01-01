import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath } from 'node:url'
import type { Connect, Plugin } from 'vite'
import { configDefaults, defineConfig } from 'vitest/config'

const path = (file: string) => fileURLToPath(new URL(file, import.meta.url))

// nginx serves /chat and /demo in production; do the same in dev and preview.
const rewrite: Connect.NextHandleFunction = (request, _response, next) => {
  request.url = request.url?.replace(/^\/(chat|demo)(?=$|\?)/, '/$1.html')
  next()
}
const cleanUrls: Plugin = {
  name: 'clean-urls',
  configureServer: (server) => void server.middlewares.use(rewrite),
  configurePreviewServer: (server) => void server.middlewares.use(rewrite),
}

export default defineConfig({
  plugins: [react(), tailwindcss(), cleanUrls],
  resolve: {
    alias: { '@': path('./src') },
  },
  build: {
    rolldownOptions: {
      // Two separate pages: the agent inbox and the customer chat.
      input: { main: path('./index.html'), chat: path('./chat.html') },
      output: {
        // Split React into its own file: it changes rarely, so the browser can cache it for a long time.
        codeSplitting: {
          groups: [{ name: 'react', test: /node_modules[\\/](react|react-dom|react-router|scheduler)[\\/]/ }],
        },
      },
    },
  },
  server: {
    // In dev, proxy /api to the backend so the cookie has the same origin as in production.
    // Use the object form to keep the Host header as is: the string form turns on changeOrigin, and then
    // the server sees an Origin that differs from Host and rejects the WebSocket.
    proxy: { '/api': { target: 'http://localhost:8080', ws: true } },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test/setup.ts',
    // The browser tests in e2e/ are run by Playwright.
    exclude: [...configDefaults.exclude, 'e2e/**'],
  },
})
