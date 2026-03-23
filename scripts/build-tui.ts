#!/usr/bin/env tsx
/**
 * Build the TUI app into a single bundled ESM file (bin/tui.mjs)
 * so it can be shipped with the Alma Electron app without requiring
 * Node.js, tsx, or node_modules on the user's machine.
 *
 * Usage: pnpm build:tui
 */

import * as esbuild from 'esbuild';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '..');

const result = await esbuild.build({
    entryPoints: [path.join(root, 'bin/tui/index.tsx')],
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node18',
    jsx: 'automatic',
    outfile: path.join(root, 'bin/tui.mjs'),
    // Shim require() for CJS deps bundled into ESM (e.g. signal-exit)
    banner: {
        js: [
            'import { createRequire as __tui_createRequire } from "module";',
            'const require = __tui_createRequire(import.meta.url);',
        ].join('\n'),
    },
    // react-devtools-core is only used when DEV=true, but esbuild
    // statically analyzes the dynamic import and tries to resolve it.
    // We stub it with an empty module to avoid runtime errors.
    plugins: [
        {
            name: 'stub-devtools',
            setup(build) {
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
    ],
    minify: false, // keep readable for debugging; ~3.5MB is fine
    sourcemap: false,
    logLevel: 'info',
});

if (result.errors.length > 0) {
    console.error('Build failed');
    process.exit(1);
}

console.log('✅ TUI bundled → bin/tui.mjs');
