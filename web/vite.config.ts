import { fileURLToPath } from 'node:url'

import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    assetsInlineLimit: 0,
    license: true,
    rolldownOptions: {
      output: {
        strictExecutionOrder: true,
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [
            {
              name: 'react',
              test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/,
              priority: 4,
            },
            // Only scripts take it, which few write.
            {
              name: 'javascript',
              test: /node_modules[\\/]@(codemirror[\\/]lang-javascript|lezer[\\/]javascript)[\\/]/,
              priority: 5,
            },
            {
              name: 'editor',
              test: /node_modules[\\/]@(codemirror|lezer)[\\/]/,
              priority: 3,
              maxSize: 600000,
            },
            { name: 'vendor', test: /node_modules/, priority: 1, maxSize: 400000 },
          ],
        },
      },
    },
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8787',
      '/mcp': 'http://127.0.0.1:8787',
      '/sub': 'http://127.0.0.1:8787',
    },
  },
  test: {
    include: ['src/**/*.test.ts'],
    // For tests that hang. Those with random configs take a while on a small machine.
    testTimeout: 60_000,
  },
})
