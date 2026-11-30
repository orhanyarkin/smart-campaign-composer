import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

// The API listens on 8081 (A-31). In production nginx does this proxying (nginx.conf).
const api = 'http://localhost:8081'

export default defineConfig({
  plugins: [vue()],
  build: {
    rolldownOptions: {
      // The customer pages the API serves link /assets/recipient.css (FR-CNT-15), so that
      // one stylesheet keeps its name; everything else is hashed as usual.
      input: { main: 'index.html', recipient: 'src/styles/recipient.css' },
      output: {
        assetFileNames: (asset) =>
          asset.names.includes('recipient.css')
            ? 'assets/recipient.css'
            : 'assets/[name]-[hash][extname]',
      },
    },
  },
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
    // Vitest replaces CSS with an empty string unless css.include matches the id, and
    // that holds for `?raw` imports too. The token and style tests read CSS source with
    // `?raw`, so only those ids are processed; component CSS stays off in tests.
    css: { include: [/[?&]raw(?:&|$)/] },
  },
})
