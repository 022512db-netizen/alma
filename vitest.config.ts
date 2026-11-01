import { defineConfig } from 'vitest/config';
import path from 'node:path';

export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, 'src'),
            // The real `electron` entrypoint throws when the app binary is
            // absent (CI installs with --ignore-scripts). See the stub for
            // details; vi.mock('electron', factory) still overrides this.
            electron: path.resolve(__dirname, 'test/stubs/electron-stub.cjs'),
        },
    },
    test: {
        include: ['src/**/*.test.{ts,tsx}', 'electron/**/*.test.ts', 'bin/tui/**/*.test.ts'],
        // scripts/ contains standalone manual harnesses (they drive a live app
        // and call process.exit), not vitest suites.
        exclude: ['**/node_modules/**', 'scripts/**', 'community-api/**', 'community-web/**', 'relay-server/**', 'website/**', 'ios/**'],
    },
});
