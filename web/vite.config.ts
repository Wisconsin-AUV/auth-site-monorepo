/// <reference types="vitest/config" />
import { readdir, readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { promisify } from 'node:util'
import { brotliCompress, gzip } from 'node:zlib'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

const api = process.env.AUTH_API_URL ?? 'http://localhost:8080'

// The API tells the auth and id sites apart by the Host header, so the proxy
// has to pass it on unchanged. A path starting with ^ is a regular expression.
const apiPaths = [
  '/wisconsinauv.auth.v1.',
  '/auth/',
  '/api/',
  '/test-accounts',
  '^/sign-in(?:[/?]|$)',
  '/.well-known/',
  '/authorize',
  '/oauth/',
  '/userinfo',
  '/keys',
  '/revoke',
  '/end_session',
]

// Leaves .br and .gz copies for the API to serve, so it never compresses while
// someone waits.
function compress(): Plugin {
  return {
    name: 'compress',
    apply: 'build',
    async writeBundle({ dir = 'dist' }) {
      const files = await readdir(dir, { recursive: true })
      await Promise.all(
        files
          .filter((f) => /\.(js|css|svg)$/.test(f))
          .map(async (f) => {
            const file = join(dir, f)
            const content = await readFile(file)
            const [br, gz] = await Promise.all([
              promisify(brotliCompress)(content),
              promisify(gzip)(content, { level: 9 }),
            ])
            await Promise.all([writeFile(`${file}.br`, br), writeFile(`${file}.gz`, gz)])
          }),
      )
    },
  }
}

// Browsers only find fonts once the stylesheet is in, which shows the page in
// another font first.
function preloadFont(name: string): Plugin {
  return {
    name: 'preload-font',
    apply: 'build',
    transformIndexHtml: {
      order: 'post',
      handler(_, { bundle }) {
        const file = Object.keys(bundle ?? {}).find((f) => f.includes(name))
        if (!file) throw new Error(`${name} isn't in the build`)
        const attrs = {
          rel: 'preload',
          href: `/${file}`,
          as: 'font',
          type: 'font/woff2',
          crossorigin: '',
        }
        return [{ tag: 'link', attrs, injectTo: 'head' }]
      },
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), compress(), preloadFont('InterVariable-subset')],
  resolve: {
    alias: { '@': new URL('./src', import.meta.url).pathname },
  },
  server: {
    port: 5173,
    proxy: Object.fromEntries(apiPaths.map((path) => [path, { target: api, changeOrigin: false }])),
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
  },
})
