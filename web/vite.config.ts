/// <reference types="vitest/config" />
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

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

export default defineConfig({
  plugins: [react(), tailwindcss()],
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
