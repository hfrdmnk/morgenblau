import path from 'node:path';
import { fileURLToPath } from 'node:url';
import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { defineConfig } from 'vite';
import { VitePWA } from 'vite-plugin-pwa';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
    plugins: [
        laravel({
            input: ['resources/js/app.tsx'],
            assets: ['resources/js/assets/fonts/geist/geist-latin-wght-normal.woff2'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        react(),
        tailwindcss(),
        VitePWA({
            registerType: 'autoUpdate',
            injectRegister: false,
            outDir: 'public',
            base: '/',
            scope: '/',
            manifest: false,
            workbox: {
                globDirectory: 'public',
                globPatterns: [
                    'build/**/*.{js,wasm,css,webp}',
                    'favicon.{ico,svg}',
                    'apple-touch-icon.png',
                    'manifest.webmanifest',
                ],
                directoryIndex: null,
                navigateFallback: null,
                runtimeCaching: [
                    {
                        urlPattern: ({ sameOrigin, url }) =>
                            sameOrigin &&
                            /^\/api\/(entries\/[^/]+\/images?$|favicon$|avatars\/|newsletter-assets\/)/.test(
                                url.pathname,
                            ),
                        handler: 'CacheFirst',
                        options: {
                            cacheName: 'morgenblau-offline-images',
                            expiration: { maxEntries: 300, maxAgeSeconds: 30 * 24 * 60 * 60 },
                            cacheableResponse: { statuses: [200] },
                        },
                    },
                ],
            },
        }),
    ],
    resolve: {
        alias: {
            '@': path.resolve(__dirname, './resources/js'),
        },
    },
    server: {
        host: '127.0.0.1',
        allowedHosts: process.env.AMP_ORB ? true : undefined,
        watch: { ignored: ['**/storage/**'] },
    },
    build: {
        rolldownOptions: {
            output: {
                codeSplitting: {
                    groups: [{ name: 'vendor', test: /node_modules/ }],
                },
            },
        },
    },
});
