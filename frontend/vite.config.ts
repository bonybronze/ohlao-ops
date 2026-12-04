import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))

const BACKEND_TARGET = process.env.VITE_BACKEND_URL ?? 'http://localhost:8418'

export default defineConfig(({ command }) => ({
  base: process.env.VITE_BASE_PATH ?? (command === 'serve' ? '/' : './'),
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, '.'),
    },
  },
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          const normalized = id.replaceAll('\\', '/')
          if (!normalized.includes('/node_modules/')) return undefined
          if (
            normalized.includes('/.pnpm/@ai-design-system+') ||
            normalized.includes('/node_modules/@ai-design-system/')
          ) {
            return 'vendor-design-system'
          }
          if (
            normalized.includes('/.pnpm/react@') ||
            normalized.includes('/.pnpm/react-dom@') ||
            normalized.includes('/.pnpm/react-router@') ||
            normalized.includes('/.pnpm/react-router-dom@') ||
            normalized.includes('/.pnpm/clsx@') ||
            normalized.includes('/.pnpm/tailwind-merge@') ||
            normalized.includes('/.pnpm/class-variance-authority@')
          ) {
            return 'vendor-react'
          }
          if (
            normalized.includes('/.pnpm/recharts@') ||
            normalized.includes('/.pnpm/victory-vendor@') ||
            normalized.includes('/.pnpm/d3-')
          ) {
            return 'vendor-charts'
          }
          if (normalized.includes('/.pnpm/@radix-ui+')) return 'vendor-radix'
          if (normalized.includes('/.pnpm/lucide-react@')) return 'vendor-icons'
          return undefined
        },
      },
    },
  },
  server: {
    port: 3010,
    strictPort: true,
    proxy: {
      '/api':     { target: BACKEND_TARGET, changeOrigin: true },
      '/healthz': { target: BACKEND_TARGET, changeOrigin: true },
    },
  },
}))
