import { defineConfig } from 'vitest/config';
import path from 'node:path';

/**
 * Native-runtime test config — for tests that must load the app's REAL native
 * modules (better-sqlite3 et al., compiled against Electron's ABI, NODE_MODULE_
 * VERSION 139) and therefore cannot run under plain-Node vitest (ABI 127).
 *
 * Run with Electron itself as the Node runtime:
 *
 *   pnpm test:native
 *   # = ELECTRON_RUN_AS_NODE=1 electron node_modules/vitest/vitest.mjs run \
 *   #     --config vitest.electron.config.ts
 *
 * Files use the `.etest.ts` suffix so the main `vitest.config.ts` include
 * (`*.test.ts`) never picks them up — CI installs with --ignore-scripts and
 * has neither the Electron binary nor the native builds.
 */
export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, 'src'),
            // Under ELECTRON_RUN_AS_NODE, require('electron') returns the binary
            // path string, not the API — stub it exactly like the main config.
            electron: path.resolve(__dirname, 'test/stubs/electron-stub.cjs'),
        },
    },
    test: {
        include: ['electron/**/*.etest.ts'],
        // One fork: these tests open real SQLite files; keep lifecycles serial
        // and deterministic instead of racing worker threads over tmpdirs.
        pool: 'forks',
        poolOptions: { forks: { singleFork: true } },
        testTimeout: 30000,
    },
});
