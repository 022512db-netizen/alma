#!/usr/bin/env tsx
/**
 * Build the TUI app into a single bundled ESM file (bin/tui.mjs)
 * so it can be shipped with the Alma Electron app without requiring
 * Node.js, tsx, or node_modules on the user's machine.
 *
 * Usage: pnpm build:tui
 */

import * as esbuild from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '..');

// Read version from package.json to inject at build time
const pkg = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8'));
const appVersion = pkg.version || '0.0.0';

// Read Alma icon and embed as base64 at build time (so release bundles don't need the file)
const iconPath = path.join(root, 'public', 'AppIcons', 'Assets.xcassets', 'AppIcon.appiconset', '128-mac.png');
const iconBase64 = fs.existsSync(iconPath) ? fs.readFileSync(iconPath).toString('base64') : '';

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
        js: ['import { createRequire as __tui_createRequire } from "module";', 'const require = __tui_createRequire(import.meta.url);'].join('\n'),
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
    // Inject constants at build time so we don't need runtime require for package.json
    define: {
        __APP_VERSION__: JSON.stringify(appVersion),
        __ICON_BASE64__: JSON.stringify(iconBase64),
    },
    minify: false, // keep readable for debugging; ~3.5MB is fine
    sourcemap: false,
    logLevel: 'info',
});

if (result.errors.length > 0) {
    console.error('Build failed');
    process.exit(1);
}

console.log('✅ TUI bundled → bin/tui.mjs');
