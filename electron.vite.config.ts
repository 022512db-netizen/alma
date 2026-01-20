import { defineConfig, externalizeDepsPlugin } from 'electron-vite';
import path from 'node:path';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import { builtinModules } from 'node:module';
import { sentryVitePlugin } from '@sentry/vite-plugin';

const additionalExternalModules = ['electron-liquid-glass', 'playwright', 'playwright-core', 'esbuild', 'esbuild-wasm'];

export default defineConfig({
    main: {
        plugins: [externalizeDepsPlugin()],
        define: {
            'process.env.SENTRY_DSN': JSON.stringify(process.env.SENTRY_DSN || ''),
        },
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
                    properties: {
                        regex: /^_/,
                    },
                },
                format: {
                    comments: false,
                },
            },
            rollupOptions: {
                input: {
                    index: path.resolve(__dirname, 'electron/main.ts'),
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
                    comments: false,
                },
            },
            rollupOptions: {
                input: {
                    index: path.resolve(__dirname, 'electron/preload.ts'),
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
                    settings: path.resolve(__dirname, 'settings.html'),
                    gallery: path.resolve(__dirname, 'gallery.html'),
                    lightbox: path.resolve(__dirname, 'lightbox.html'),
                    'prompt-app-runner': path.resolve(__dirname, 'prompt-app-runner.html'),
                    livecoding: path.resolve(__dirname, 'livecoding.html'),
                    share: path.resolve(__dirname, 'share.html'),
                },
            },
        },
        resolve: {
            alias: {
                '@': path.resolve(__dirname, './src'),
            },
            // Dedupe Strudel packages to avoid "loaded more than once" warning
            dedupe: ['@strudel/core', '@strudel/mini', '@strudel/tonal', '@strudel/transpiler', '@strudel/webaudio', '@strudel/web'],
        },
        plugins: [
            tailwindcss(),
            react(),
            // Only upload source maps when SENTRY_AUTH_TOKEN is available (CI builds)
            process.env.SENTRY_AUTH_TOKEN
                ? sentryVitePlugin({
                      org: process.env.SENTRY_ORG || 'yetone-inc',
                      project: process.env.SENTRY_PROJECT || 'alma',
                      authToken: process.env.SENTRY_AUTH_TOKEN,
                      sourcemaps: {
                          filesToDeleteAfterUpload: ['**/*.js.map', './**/*.map', '.*/**/public/**/*.map', './dist/**/client/**/*.map'],
                      },
                      release: {
                          name: `alma@${process.env.npm_package_version}`,
                      },
                  })
                : null,
        ].filter(Boolean),
    },
});
