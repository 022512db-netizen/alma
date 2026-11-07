// Bundles src/main.ts (origin's updater modules included) into out/main.mjs.
import { build } from 'esbuild';
await build({
    entryPoints: ['src/main.ts'],
    outfile: 'out/main.mjs',
    bundle: true,
    platform: 'node',
    format: 'esm',
    target: 'node22',
    external: ['electron', 'electron-updater'],
    logLevel: 'warning',
});
