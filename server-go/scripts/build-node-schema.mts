// Bundles node-schema.mts the way scripts/build-server.ts bundles the
// headless server (electron and sentry shims, native modules external), so
// the schema golden runs Node's real DatabaseService.
//   npx tsx server-go/scripts/build-node-schema.mts <outfile.mjs>
import * as esbuild from 'esbuild';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
await esbuild.build({
    entryPoints: [path.join(root, 'server-go/scripts/node-schema.mts')],
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node18',
    outfile: process.argv[2],
    banner: {
        js: [
            'import { createRequire as __server_createRequire } from "module";',
            'import { fileURLToPath as __server_fileURLToPath } from "url";',
            'import { dirname as __server_dirname } from "path";',
            'const require = __server_createRequire(import.meta.url);',
            'var __filename = __server_fileURLToPath(import.meta.url);',
            'var __dirname = __server_dirname(__filename);',
            'var module = { exports: {} };',
        ].join('\n'),
    },
    alias: {
        electron: path.join(root, 'electron/headless/electron-shim.ts'),
        '@sentry/electron/main': path.join(root, 'electron/headless/sentry-shim.ts'),
    },
    external: [
        'better-sqlite3', 'node-pty', 'bufferutil', 'utf-8-validate', '@fugood/whisper.node', 'jieba-wasm', '@napi-rs/canvas',
        'sqlite-vec-darwin-arm64', 'sqlite-vec-darwin-x64', 'sqlite-vec-linux-x64', 'sqlite-vec-linux-arm64', 'sqlite-vec-windows-x64',
        'font-list', '@huggingface/transformers', 'playwright', 'playwright-core', 'esbuild', 'esbuild-wasm',
        'electron-updater', 'electron-liquid-glass',
    ],
    plugins: [
        {
            name: 'stub-devtools',
            setup(build) {
                build.onResolve({ filter: /^react-devtools-core$/ }, () => ({ path: 'react-devtools-core', namespace: 'stub' }));
                build.onLoad({ filter: /.*/, namespace: 'stub' }, () => ({ contents: 'export default {};', loader: 'js' }));
            },
        },
        {
            name: 'raw-loader',
            setup(build) {
                build.onResolve({ filter: /\?raw$/ }, args => ({
                    path: path.resolve(args.resolveDir, args.path.replace(/\?raw$/, '')),
                    namespace: 'raw-file',
                }));
                build.onLoad({ filter: /.*/, namespace: 'raw-file' }, async args => ({
                    contents: `export default ${JSON.stringify(await fs.readFile(args.path, 'utf8'))};`,
                    loader: 'js',
                }));
            },
        },
    ],
    define: { __ALMA_VERSION__: JSON.stringify('0.0.0-schema') },
    logLevel: 'warning',
});
