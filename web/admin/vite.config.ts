/// <reference types="vitest/config" />
import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv, type Plugin } from 'vite'

// Sonner injects its stylesheet with a nonce-less <style> element, which the
// admin CSP blocks. index.css imports sonner/dist/styles.css instead, so the
// runtime injection is removed from the production bundle.
function stripSonnerStyleInjection(): Plugin {
  return {
    name: 'strip-sonner-style-injection',
    apply: 'build',
    transform(code, id) {
      if (!/[\\/]sonner[\\/]dist[\\/]index\.mjs$/.test(id)) return
      const result = code.replace(/^__insertCSS\(/m, 'void (')
      if (result === code) this.error('sonner style injection not found; update the plugin')
      return { code: result, map: null }
    },
  }
}

// Path the Go admin handles: the JSON API.
// In development it is proxied to a running `meting`; see README.
const BACKEND_PREFIXES = ['/admin/api']

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const target = env.ADMIN_BACKEND || 'http://127.0.0.1:3000'
  // The Go admin rejects writes whose Origin differs from its HTTPS public origin.
  const origin = env.ADMIN_ORIGIN
  return {
    base: '/admin/',
    plugins: [react(), tailwindcss(), stripSonnerStyleInjection()],
    resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
    // The Go server replaces this placeholder with a per-request CSP nonce.
    html: { cspNonce: '__CSP_NONCE__' },
    build: {
      outDir: fileURLToPath(new URL('../../internal/nativeadmin/ui/dist', import.meta.url)),
      emptyOutDir: true,
      assetsDir: 'assets',
      rollupOptions: {
        onwarn(warning, warn) {
          if (warning.code === 'INVALID_ANNOTATION' && typeof warning.id === 'string' && /[\\/]node_modules[\\/](?:zod|@zod)[\\/]/.test(warning.id)) {
            return
          }
          warn(warning)
        },
        output: {
          experimentalMinChunkSize: 20_000,
          manualChunks(id) {
            if (!id.includes('node_modules')) return
            if (/[\\/]node_modules[\\/](?:react|react-dom|scheduler|@tanstack[\\/]react-query|@tanstack[\\/]query-core)[\\/]/.test(id)) {
              return 'react-vendor'
            }
            if (/[\\/]node_modules[\\/](?:zod|react-hook-form|@hookform[\\/]resolvers)[\\/]/.test(id)) {
              return 'forms-vendor'
            }
          },
        },
      },
    },
    test: {
      environment: 'jsdom',
      setupFiles: ['./src/test/setup.ts'],
      restoreMocks: true,
    },
    server: {
      proxy: Object.fromEntries(BACKEND_PREFIXES.map(prefix => [prefix, {
        target,
        configure: proxy => {
          proxy.on('proxyReq', request => {
            if (origin) request.setHeader('origin', origin)
          })
        },
      }])),
    },
  }
})
