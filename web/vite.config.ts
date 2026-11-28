import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

// The API listens on 8081 (A-31). In production nginx does this proxying (nginx.conf).
const api = 'http://localhost:8081'

export default defineConfig({
  plugins: [vue()],
  server: {
    proxy: {
      '/api': api,
      '/r/': api,
    },
  },
  test: {
    environment: 'jsdom',
    // Playwright specs live in web/e2e and must not be picked up by vitest.
    include: ['src/**/*.test.ts'],
  },
})
