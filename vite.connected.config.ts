import path from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';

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
    plugins: [tailwindcss(), react(), Icons({ compiler: 'jsx', jsx: 'react' })],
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
