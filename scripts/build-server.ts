#!/usr/bin/env tsx
/**
 * Build the headless server into a single bundled ESM file (bin/server.mjs)
 * so Alma can run without Electron on headless Linux servers.
 *
 * Usage: pnpm build:server
 *
 * The bundle replaces `import { ... } from 'electron'` with a lightweight
 * shim that provides mock/fallback implementations for all Electron APIs
 * used by the server. Native modules (better-sqlite3, node-pty, etc.) are
 * kept external and loaded at runtime from node_modules.
 */

import * as esbuild from 'esbuild';
import path from 'node:path';
import fs from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { asciiBundle } from '../electron/headless/ascii-bundle';
import { SERVER_WORKERS } from './server-workers';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '..');

const { version } = JSON.parse(await fs.readFile(path.join(root, 'package.json'), 'utf8')) as { version: string };

const result = await esbuild.build({
    entryPoints: [path.join(root, 'electron/headless/server-entry.ts')],
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node18',
    outfile: path.join(root, 'bin/server.mjs'),

    // Shim require(), __dirname, __filename for CJS deps bundled into ESM
    banner: {
        js: [
            // The Go server reads this line to answer /api/update/status
            // while the Node child is not started (server-go G22).
            `// alma-version: ${version}`,
            'import { createRequire as __server_createRequire } from "module";',
            'import { fileURLToPath as __server_fileURLToPath } from "url";',
            'import { dirname as __server_dirname } from "path";',
            'const require = __server_createRequire(import.meta.url);',
            'var __filename = __server_fileURLToPath(import.meta.url);',
            'var __dirname = __server_dirname(__filename);',
            // Some bundled CJS deps reference a bare top-level `module` (e.g.
            // `module.exports = …` outside esbuild's CJS wrapper); provide a
            // throwaway so the ESM bundle doesn't ReferenceError at startup.
            'var module = { exports: {} };',
        ].join('\n'),
    },

    // Native modules and heavy optional deps must stay external —
    // they're loaded from node_modules at runtime
    external: [
        // Native modules (compiled C++ addons)
        'better-sqlite3',
        'node-pty',
        'bufferutil',
        'utf-8-validate',
        '@fugood/whisper.node',
        'jieba-wasm',
        // @napi-rs/canvas dispatches at runtime to a platform-specific
        // `@napi-rs/canvas-<os>-<arch>` package that ships a raw .node binary.
        // esbuild has no loader for those, so bundling it fails the whole
        // build; keep the dispatcher external and let Node resolve the right
        // binary from node_modules on whatever host the server runs on.
        '@napi-rs/canvas',

        // sqlite-vec platform-specific packages
        'sqlite-vec-darwin-arm64',
        'sqlite-vec-darwin-x64',
        'sqlite-vec-linux-x64',
        'sqlite-vec-linux-arm64',
        'sqlite-vec-windows-x64',

        // Heavy optional dependencies
        'font-list',
        '@huggingface/transformers',
        'playwright',
        'playwright-core',

        // esbuild itself (used by server for skill bundling)
        'esbuild',
        'esbuild-wasm',
    ],

    plugins: [
        {
            name: 'stub-devtools',
            setup(build) {
                // Stub react-devtools-core (dev only)
                build.onResolve({ filter: /^react-devtools-core$/ }, () => ({
                    path: 'react-devtools-core',
                    namespace: 'stub',
                }));
                build.onLoad({ filter: /.*/, namespace: 'stub' }, () => ({
                    contents: 'export default {};',
                    loader: 'js',
                }));
            },
        },
        {
            // Vite-style `?raw` imports (file contents as a string) —
            // electron-vite handles these in the app build; mirror for headless.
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

    define: {
        __ALMA_VERSION__: JSON.stringify(version),
    },

    minify: true, // reduce bundle size for faster Node.js parse time
    sourcemap: false,
    logLevel: 'info',

    // Allow tree-shaking of dead code paths
    treeShaking: true,
});

if (result.errors.length > 0) {
    console.error('Build failed');
    process.exit(1);
}

// Pure ASCII keeps V8's copy of the source one byte a character.
const outfile = path.join(root, 'bin/server.mjs');
await fs.writeFile(outfile, asciiBundle(await fs.readFile(outfile, 'utf8'), outfile));

// Every worker the server starts from beside the bundle (scripts/server-workers.ts).
// A missing one fails only when the server reaches it, with "Cannot find
// module …/<name>.worker.js": presentations, local Whisper, or a quiet fallback
// to the main thread for the message scans, local embeddings and JPEG frames.
for (const worker of SERVER_WORKERS) {
    const built = await esbuild.build({
        entryPoints: [path.join(root, 'electron/workers', path.basename(worker.outfile, '.js') + '.ts')],
        bundle: true,
        platform: 'node',
        format: 'esm',
        target: 'node18',
        outfile: path.join(root, worker.outfile),
        // CJS deps bundled into ESM (pptxgenjs, jszip, xlsx, …) call require().
        banner: {
            js: [
                'import { createRequire as __worker_createRequire } from "module";',
                'import { fileURLToPath as __worker_fileURLToPath } from "url";',
                'import { dirname as __worker_dirname } from "path";',
                'const require = __worker_createRequire(import.meta.url);',
                'var __filename = __worker_fileURLToPath(import.meta.url);',
                'var __dirname = __worker_dirname(__filename);',
            ].join('\n'),
        },
        external: worker.external,
        minify: true,
        logLevel: 'warning',
    });
    if (built.errors.length > 0) {
        console.error(`${worker.outfile} build failed`);
        process.exit(1);
    }
}

console.log(`✅ Server bundled → bin/server.mjs, ${SERVER_WORKERS.map(w => w.outfile).join(', ')}`);
