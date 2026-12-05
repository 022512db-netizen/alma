import { defineConfig } from 'vitest/config';

/**
 * Native-runtime test config — for tests that load real native SQLite bindings
 * (`better-sqlite3`) under Node.js (`pnpm test:native`).
 */
export default defineConfig({
    test: {
        include: ['electron/**/*.etest.ts'],
        // One fork: these tests open real SQLite files; keep lifecycles serial
        // and deterministic instead of racing worker threads over tmpdirs.
        pool: 'forks',
        poolOptions: { forks: { singleFork: true } },
        testTimeout: 30000,
    },
});
