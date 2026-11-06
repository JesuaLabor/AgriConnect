import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { VitePWA } from 'vite-plugin-pwa'
import { fileURLToPath } from 'node:url'

// https://vite.dev/config/
export default defineConfig({
  resolve: {
    // code shared with the phone app (types, helpers, design tokens)
    alias: { '@agri/shared': fileURLToPath(new URL('../packages/shared/src', import.meta.url)) },
  },
  plugins: [
    react(),
    VitePWA({
      registerType: 'autoUpdate',
      includeAssets: ['favicon-rounded.png', 'AgriConnect.png', 'pwa-192x192.png', 'pwa-512x512.png'],
      manifest: {
        name: 'AgriConnect — Farmers, Buyers & Agricultural Community',
        short_name: 'AgriConnect',
        description: 'Connecting Filipino farmers, buyers, suppliers, and local government units with real-time market prices, crop listings, and agricultural programs.',
        theme_color: '#0E4A27',
        background_color: '#FAF8F5',
        display: 'standalone',
        orientation: 'portrait-primary',
        scope: '/',
        start_url: '/',
        icons: [
          {
            src: '/pwa-192x192.png',
            sizes: '192x192',
            type: 'image/png',
            purpose: 'any',
          },
          {
            src: '/pwa-512x512.png',
            sizes: '512x512',
            type: 'image/png',
            purpose: 'any',
          },
          {
            src: '/pwa-maskable-512x512.png',
            sizes: '512x512',
            type: 'image/png',
            purpose: 'maskable',
          },
        ],
      },
      workbox: {
        maximumFileSizeToCacheInBytes: 4 * 1024 * 1024,
        globPatterns: ['**/*.{js,css,html,ico,png,svg,webp,jpg}'],
        // No runtime cache for /api/: authenticated answers (personal data, beneficiary lists) must not sit in Cache Storage where the
        // next person on a shared computer could read them. Only the app's own files are precached.
      },
    }),
  ],
  server: {
    fs: { allow: ['..'] }, // the shared package sits next to web/
    host: true, // Listen on all network addresses (Wi-Fi / LAN)
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      '/uploads': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
    },
  },
})
