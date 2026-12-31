import react from '@vitejs/plugin-react'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

const themeSource = 'src/shell/theme-init.js'

/**
 * Loads the theme script in the head, as a classic script of its own with a
 * hash in its name: the server lets a browser keep /assets/ forever.
 */
function themeScript(): Plugin {
  return {
    name: 'orbit:theme-script',
    buildStart() {
      if (this.environment.mode === 'build') {
        this.emitFile({ type: 'chunk', id: themeSource, name: 'theme' })
      }
    },
    transformIndexHtml: {
      order: 'post',
      handler(_html, context) {
        let src = `/${themeSource}`
        if (context.bundle) {
          const chunk = Object.values(context.bundle).find(
            (output) => output.type === 'chunk' && output.facadeModuleId?.endsWith(themeSource),
          )
          if (!chunk) {
            throw new Error('The theme script is missing from the build')
          }
          src = `/${chunk.fileName}`
        }
        return [{ tag: 'script', attrs: { src }, injectTo: 'head' }]
      },
    },
  }
}

export default defineConfig({
  plugins: [react(), themeScript()],
  // The content security policy allows no data: addresses, so no file is inlined.
  build: { assetsInlineLimit: 0 },
  server: {
    // In development Vite serves the page and the Go server the API.
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
  test: {
    environment: 'jsdom',
    setupFiles: './src/test-setup.ts',
    // The design tests read the stylesheets; without this their text is empty.
    css: true,
  },
})
