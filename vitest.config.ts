import { defineConfig } from 'vitest/config';
import path from 'node:path';

export default defineConfig({
    resolve: {
        alias: {
            '@': path.resolve(__dirname, 'src'),
        },
    },
    test: {
        include: ['src/**/*.test.{ts,tsx}', 'electron/**/*.test.ts', 'bin/tui/**/*.test.ts'],
        // scripts/ contains standalone manual harnesses (they drive a live app
        // and call process.exit), not vitest suites.
        exclude: ['**/node_modules/**', 'scripts/**', 'community-api/**', 'community-web/**', 'relay-server/**', 'website/**', 'ios/**'],
    },
});
