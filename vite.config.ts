import { defineConfig } from 'vite';
import path from 'node:path';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';

const rendererHtmlEntries = [
    'connected.html',
    'index.html',
    'settings.html',
    'gallery.html',
    'lightbox.html',
    'prompt-app-runner.html',
    'livecoding.html',
    'share.html',
    'notifications.html',
];

// https://vitejs.dev/config/
export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, './src'),
        },
    },
    optimizeDeps: {
        entries: rendererHtmlEntries,
        // streamdown needs Vite's CJS interop shim, but its Shiki dependency
        // creates many hashed dev chunks that can stale during HMR. Keep
        // streamdown optimized while leaving Shiki on stable ESM paths.
        exclude: ['shiki'],
    },
    plugins: [tailwindcss(), react(), Icons({ compiler: 'jsx', jsx: 'react' })],
});
