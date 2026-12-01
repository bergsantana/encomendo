import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

const apiTarget = process.env.API_URL ?? 'http://localhost:8081'
// The API tells stores apart by the request's Host, so the proxy must pass the browser's
// Host (altarpm.localhost:5174) through, not rewrite it to the API's address.
const proxy = Object.fromEntries(['/api', '/auth'].map((path) => [path, { target: apiTarget, changeOrigin: false }]))

export default defineConfig({
  plugins: [vue()],
  // Open http://altarpm.localhost:5174 to see a store; *.localhost resolves to 127.0.0.1.
  server: { host: true, port: 5174, allowedHosts: ['.localhost'], proxy },
  // The Playwright mock specs open altarpm.localhost:4174.
  preview: { port: 4174, allowedHosts: ['.localhost'] },
  test: {
    environment: 'jsdom',
    restoreMocks: true,
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,vue}'],
      exclude: ['src/main.ts', 'src/testing/**'],
      thresholds: { lines: 80, functions: 80, branches: 80, statements: 80 },
    },
  },
})
