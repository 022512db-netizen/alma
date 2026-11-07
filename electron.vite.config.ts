import { defineConfig, externalizeDepsPlugin } from 'electron-vite';
import path from 'node:path';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import Icons from 'unplugin-icons/vite';
import { builtinModules } from 'node:module';
import { sentryVitePlugin } from '@sentry/vite-plugin';

const additionalExternalModules = ['electron-liquid-glass', 'playwright', 'playwright-core', 'esbuild', 'esbuild-wasm', 'alma-notifications'];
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

// Preserve Sentry debug ID comments (//# debugId=...) so source maps can be matched
const terserCommentsFilter = /debugId|sourceMappingURL/;

function createSentryPlugin(deletePatterns: string[]) {
    if (!process.env.SENTRY_AUTH_TOKEN) return null;
    return sentryVitePlugin({
        org: process.env.SENTRY_ORG || 'yetone-inc',
        project: process.env.SENTRY_PROJECT || 'alma',
        authToken: process.env.SENTRY_AUTH_TOKEN,
        sourcemaps: {
            filesToDeleteAfterUpload: deletePatterns,
        },
        release: {
            name: `alma@${process.env.npm_package_version}`,
        },
    });
}

export default defineConfig({
    main: {
        plugins: [externalizeDepsPlugin(), createSentryPlugin(['out/main/**/*.map'])].filter(Boolean),
        define: {
            'process.env.SENTRY_DSN': JSON.stringify(process.env.SENTRY_DSN || ''),
        },
        build: {
            sourcemap: 'hidden',
            minify: 'terser',
            terserOptions: {
                compress: {
                    drop_console: false,
                    drop_debugger: true,
                    passes: 2,
                },
                mangle: {
                    toplevel: true,
                    properties: {
                        regex: /^_/,
                        // `_`-prefixed names that cross a serialization boundary MUST keep
                        // their spelling: mangled names are stable within one bundle but
                        // change with every build, so anything written to disk or read
                        // off the wire under a mangled key is unreadable by the next
                        // version — and it only breaks in the built app, never in tests.
                        reserved: [
                            // ACP/MCP extension-metadata key (acp-extension-claude's
                            // `_meta.claudeCode.parentToolUseId` drives subagent nesting).
                            '_meta',
                            // Data export/import: message tree + timestamps inside
                            // threads.json (server.ts export/import handlers). Mangled,
                            // an older export imports flat: no parents, depth 0, now().
                            '_dbId',
                            '_parentId',
                            '_slotId',
                            '_depth',
                            '_metadata',
                            '_createdAt',
                            '_updatedAt',
                            // Persisted in chat_threads.metadata: the one-shot activePath
                            // rebuild marker. Mangled, every release saw a fresh key and
                            // re-ran the destructive one-time rebuild on all threads.
                            '_activePathRebuilt',
                        ],
                    },
                },
                format: {
                    comments: terserCommentsFilter,
                },
            },
            rollupOptions: {
                input: {
                    index: path.resolve(__dirname, 'electron/main.ts'),
                    // Worker threads — emitted as standalone bundles next to the
                    // main entry so they can be loaded via `new Worker(__dirname/…)`.
                    'jpegEncoder.worker': path.resolve(__dirname, 'electron/workers/jpegEncoder.worker.ts'),
                    'presentationCompiler.worker': path.resolve(__dirname, 'electron/workers/presentationCompiler.worker.ts'),
                    'presentationRenderer.worker': path.resolve(__dirname, 'electron/workers/presentationRenderer.worker.ts'),
                    'presentationMaterialExtractor.worker': path.resolve(__dirname, 'electron/workers/presentationMaterialExtractor.worker.ts'),
                    'whisper.worker': path.resolve(__dirname, 'electron/workers/whisper.worker.ts'),
                    'embedding.worker': path.resolve(__dirname, 'electron/workers/embedding.worker.ts'),
                    'messageScan.worker': path.resolve(__dirname, 'electron/workers/messageScan.worker.ts'),
                },
                external: ['electron', 'electron/common', ...builtinModules.flatMap(moduleId => [moduleId, `node:${moduleId}`]), ...additionalExternalModules],
            },
        },
    },
    preload: {
        plugins: [externalizeDepsPlugin()],
        build: {
            minify: 'terser',
            terserOptions: {
                compress: {
                    drop_console: false,
                    drop_debugger: true,
                    passes: 2,
                },
                mangle: {
                    toplevel: true,
                },
                format: {
                    comments: terserCommentsFilter,
                },
            },
            rollupOptions: {
                input: {
                    index: path.resolve(__dirname, 'electron/preload.ts'),
                    webview: path.resolve(__dirname, 'electron/webview-preload.ts'),
                },
                output: {
                    format: 'cjs',
                    entryFileNames: '[name].js',
                },
            },
        },
    },
    renderer: {
        root: '.',
        build: {
            sourcemap: 'hidden',
            rollupOptions: {
                input: {
                    index: path.resolve(__dirname, 'index.html'),
                    connected: path.resolve(__dirname, 'connected.html'),
                    settings: path.resolve(__dirname, 'settings.html'),
                    gallery: path.resolve(__dirname, 'gallery.html'),
                    lightbox: path.resolve(__dirname, 'lightbox.html'),
                    'prompt-app-runner': path.resolve(__dirname, 'prompt-app-runner.html'),
                    livecoding: path.resolve(__dirname, 'livecoding.html'),
                    share: path.resolve(__dirname, 'share.html'),
                    notifications: path.resolve(__dirname, 'notifications.html'),
                },
            },
        },
        resolve: {
            alias: {
                '@': path.resolve(__dirname, './src'),
            },
            // Dedupe packages to avoid multiple instances breaking instanceof checks
            dedupe: [
                '@strudel/core',
                '@strudel/mini',
                '@strudel/tonal',
                '@strudel/transpiler',
                '@strudel/webaudio',
                '@strudel/web',
                '@codemirror/state',
                '@codemirror/view',
                '@codemirror/language',
            ],
        },
        optimizeDeps: {
            entries: rendererHtmlEntries,
            // Force @codemirror/state to be a shared pre-bundled chunk so that
            // @uiw/react-codemirror and our code use the same instance
            include: ['@codemirror/state', '@codemirror/view', '@codemirror/language'],
            // streamdown needs Vite's CJS interop shim, but its Shiki dependency
            // creates many hashed dev chunks that can stale during HMR. Keep
            // streamdown optimized while leaving Shiki on stable ESM paths.
            exclude: ['shiki'],
        },
        plugins: [tailwindcss(), react(), Icons({ compiler: 'jsx', jsx: 'react' }), createSentryPlugin(['out/renderer/**/*.map'])].filter(Boolean),
    },
});
