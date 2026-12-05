import { defineConfig } from 'vitest/config';

export default defineConfig({
    test: {
        include: ['shared/**/*.test.ts', 'electron/**/*.test.ts', 'bin/tui/**/*.test.ts'],
        // scripts/ contains standalone manual harnesses (they drive a live app
        // and call process.exit), not vitest suites.
        exclude: ['**/node_modules/**', 'scripts/**', 'relay-server/**', 'website/**'],
    },
});
