import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react()],
  build: { assetsInlineLimit: 0 },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8787',
      '/subscriptions': 'http://127.0.0.1:8787',
      '/providers': 'http://127.0.0.1:8787',
      '/rules': 'http://127.0.0.1:8787',
      '/templates': 'http://127.0.0.1:8787',
      '/mcp': 'http://127.0.0.1:8787',
    },
  },
})
