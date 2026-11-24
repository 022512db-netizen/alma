import fs from 'node:fs';
import path from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';

const repoRoot = path.resolve(__dirname, '..');
const { version } = JSON.parse(fs.readFileSync(path.join(repoRoot, 'package.json'), 'utf8')) as { version: string };

// The renderer's @font-face rules point at /fonts/*; everything else under
// public/ is imported through Vite. Copy the fonts and the tab icon only.
function copyPublicAssets() {
    return {
        name: 'alma-web-copy-public',
        closeBundle() {
            const dist = path.resolve(__dirname, 'dist');
            const fonts = path.join(dist, 'fonts');
            fs.mkdirSync(fonts, { recursive: true });
            for (const f of fs.readdirSync(path.join(repoRoot, 'public/fonts'))) fs.copyFileSync(path.join(repoRoot, 'public/fonts', f), path.join(fonts, f));
            fs.copyFileSync(path.join(repoRoot, 'public/AppIcons/alma.png'), path.join(dist, 'favicon.png'));
        },
    };
}

// The browser client of `alma-server`: the desktop renderer, served by the
// headless server itself (resources/web) and talking to it same-origin.
export default defineConfig({
    root: __dirname,
    // The PWA manifest and home-screen icons, at the root beside the shell.
    publicDir: 'pwa',
    define: { __ALMA_VERSION__: JSON.stringify(version) },
    plugins: [react(), tailwindcss(), Icons({ compiler: 'jsx', jsx: 'react' }), copyPublicAssets()],
    resolve: {
        alias: { '@': path.resolve(repoRoot, 'src') },
        dedupe: ['react', 'react-dom', '@codemirror/state', '@codemirror/view', '@codemirror/language'],
    },
    build: {
        outDir: 'dist',
        emptyOutDir: true,
        sourcemap: false,
        chunkSizeWarningLimit: 20_000,
    },
    optimizeDeps: {
        include: ['@codemirror/state', '@codemirror/view', '@codemirror/language'],
        exclude: ['shiki'],
    },
    // `pnpm dev:web` against a running `alma-server` (default port 23001).
    server: {
        port: 5373,
        strictPort: true,
        proxy: {
            '/api': { target: process.env.ALMA_API_URL || 'http://127.0.0.1:23001', changeOrigin: true },
            '/ws': { target: (process.env.ALMA_API_URL || 'http://127.0.0.1:23001').replace(/^http/, 'ws'), ws: true },
        },
    },
});
