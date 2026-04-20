#!/usr/bin/env tsx
/**
 * Bundle the computer-use MCP server into a single self-contained ESM script.
 *
 * Output: bin/alma-computer-use-mcp.mjs
 * Source: electron/mcp-servers/computer-use.ts
 *
 * All dependencies (@modelcontextprotocol/sdk, zod) are inlined so the
 * resulting file can be spawned by Alma's MCP client (`node <path>`) without
 * needing node_modules at runtime.
 *
 * Usage: pnpm build:computer-use-mcp
 */

import * as esbuild from 'esbuild';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(__dirname, '..');

const result = await esbuild.build({
    entryPoints: [path.join(root, 'electron/mcp-servers/computer-use.ts')],
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node18',
    outfile: path.join(root, 'bin/alma-computer-use-mcp.mjs'),
    // Shim require() for CJS deps bundled into ESM (matches build-tui.ts).
    banner: {
        js: ['import { createRequire as __cu_createRequire } from "module";', 'const require = __cu_createRequire(import.meta.url);'].join('\n'),
    },
    // Per-app playbook .md files are imported as plain text so get_app_state
    // can auto-inject the relevant cheat sheet into its response. See the
    // `playbookFor` map in electron/mcp-servers/computer-use.ts.
    loader: {
        '.md': 'text',
    },
    minify: false,
    sourcemap: false,
    logLevel: 'info',
});

if (result.errors.length > 0) {
    console.error('Build failed');
    process.exit(1);
}

console.log('✅ Computer Use MCP server bundled → bin/alma-computer-use-mcp.mjs');
