import { defineConfig } from 'vite';
import { builtinModules } from 'node:module';

const additionalExternalModules = ['electron-liquid-glass', 'playwright', 'playwright-core'];

export default defineConfig({
    build: {
        lib: {
            entry: 'electron/main.ts',
            fileName: () => '[name].cjs',
            formats: ['cjs'],
        },
        rollupOptions: {
            external: ['electron', 'electron/common', ...builtinModules.flatMap(moduleId => [moduleId, `node:${moduleId}`]), ...additionalExternalModules],
        },
    },
});
