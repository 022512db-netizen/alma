import { readdirSync, rmSync } from 'node:fs';
import path from 'node:path';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';

// public/ holds the Electron app's static files. The page imports the ones
// it shows (icons, capture backgrounds, the badge), so hashed copies land in
// assets/; only fonts/ is loaded by path, from src/index.css's @font-face
// rules. Vite still copies public/ whole, so drop the rest afterwards (~10 MB
// of dead files in Resources/renderer). Pruning after the copy keeps
// Vite's rewrite of /fonts/... to ../fonts/... in the CSS.
const PUBLIC_KEEP = new Set(['fonts']);
const prunePublic = (): Plugin => ({
    name: 'connected-prune-public',
    apply: 'build',
    closeBundle() {
        const out = path.resolve(__dirname, 'out/connected');
        for (const name of readdirSync(path.resolve(__dirname, 'public'))) {
            if (!PUBLIC_KEEP.has(name)) rmSync(path.join(out, name), { recursive: true, force: true });
        }
    },
});

// The project handoff page (connected.html) on its own, for the native
// desktop app: almapack (desktop-native/cmd/almapack) stages out/connected
// as Resources/renderer, where internal/app/handoff_window.go serves it.
// The Electron build has it in out/renderer (electron.vite.config.ts); the
// native package has no Electron renderer build, so it needs this one.
export default defineConfig({
    root: __dirname,
    base: './',
    resolve: {
        alias: { '@': path.resolve(__dirname, './src') },
        dedupe: ['react', 'react-dom', '@codemirror/state', '@codemirror/view', '@codemirror/language'],
    },
    plugins: [tailwindcss(), react(), Icons({ compiler: 'jsx', jsx: 'react' }), prunePublic()],
    build: {
        outDir: 'out/connected',
        emptyOutDir: true,
        sourcemap: false,
        chunkSizeWarningLimit: 20_000,
        rollupOptions: { input: { connected: path.resolve(__dirname, 'connected.html') } },
    },
    optimizeDeps: {
        include: ['@codemirror/state', '@codemirror/view', '@codemirror/language'],
        exclude: ['shiki'],
    },
});
