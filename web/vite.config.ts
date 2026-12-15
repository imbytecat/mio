import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react()],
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
            { name: 'antd', test: /node_modules[\\/]antd[\\/]/, priority: 3, maxSize: 600000 },
            {
              name: 'controls',
              test: /node_modules[\\/]@(ant-design|rc-component)[\\/]/,
              priority: 2,
              maxSize: 600000,
            },
            {
              name: 'editor',
              test: /node_modules[\\/]@(codemirror|lezer|uiw)[\\/]/,
              priority: 2,
              maxSize: 500000,
            },
            { name: 'vendor', test: /node_modules/, priority: 1 },
          ],
        },
      },
    },
  },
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
